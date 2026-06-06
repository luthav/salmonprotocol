package north

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/luthav/salmonprotocol/internal/gateway"
	"github.com/luthav/salmonprotocol/pkg/salmonproto"
)

// Federation exposes the gateway's connected workers to MCP consumers via a fixed
// set of meta-tools (get_connected_workers / invoke_worker / invoke_workers) plus
// per-worker context resources. Worker tools are NOT federated as individual MCP
// tools; consumers discover capabilities and invoke them through the meta-tools.
type Federation struct {
	gw         *gateway.Gateway
	server     *mcp.Server
	mu         sync.Mutex
	currentRes map[string]bool // per-worker resource URIs currently registered
}

func New(gw *gateway.Gateway) *Federation {
	f := &Federation{
		gw:         gw,
		server:     mcp.NewServer(&mcp.Implementation{Name: "salmon-gateway", Version: "v0.1.0"}, nil),
		currentRes: make(map[string]bool),
	}
	// Static list resource: all connected workers, rendered live on read.
	f.server.AddResource(
		&mcp.Resource{URI: workersURI, Name: "workers", Description: "All connected Salmon workers", MIMEType: "application/json"},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			body := workersListJSON(f.gw.Registry().List())
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: workersURI, MIMEType: "application/json", Text: string(body)}}}, nil
		},
	)
	f.registerMetaTools()
	return f
}

func (f *Federation) Server() *mcp.Server { return f.server }

// Reconcile keeps the per-worker context resources in sync with the registry.
// AddResource/RemoveResources cause the SDK to emit resources/list_changed.
func (f *Federation) Reconcile() {
	desiredRes := map[string]string{} // uri -> alias
	for _, e := range f.gw.Registry().List() {
		desiredRes[workerURI(e.Worker.Alias)] = e.Worker.Alias
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	for uri, alias := range desiredRes {
		if !f.currentRes[uri] {
			f.addWorkerResource(uri, alias)
			f.currentRes[uri] = true
		}
	}
	var removeRes []string
	for uri := range f.currentRes {
		if _, ok := desiredRes[uri]; !ok {
			removeRes = append(removeRes, uri)
			delete(f.currentRes, uri)
		}
	}
	if len(removeRes) > 0 {
		f.server.RemoveResources(removeRes...)
	}
}

func (f *Federation) addWorkerResource(uri, alias string) {
	f.server.AddResource(
		&mcp.Resource{URI: uri, Name: alias, Description: "Salmon worker context", MIMEType: "application/json"},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			e, ok := f.gw.Registry().GetByAlias(alias)
			if !ok {
				return nil, mcp.ResourceNotFoundError(uri)
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(workerContextJSON(e))}}}, nil
		},
	)
}

// progressForwarder returns an onProgress callback that relays worker progress to
// the calling MCP session (no-op if the consumer supplied no progress token).
func (f *Federation) progressForwarder(ctx context.Context, req *mcp.CallToolRequest) func(salmonproto.ProgressPayload) {
	token := req.Params.GetProgressToken()
	return func(p salmonproto.ProgressPayload) {
		if token == nil {
			return
		}
		params := &mcp.ProgressNotificationParams{ProgressToken: token, Progress: p.Progress, Message: p.Message}
		if p.Total != nil {
			params.Total = *p.Total
		}
		_ = req.Session.NotifyProgress(ctx, params)
	}
}

// runTask dispatches one task to a worker and maps the outcome to a CallToolResult.
// Shared by the invoke_worker and invoke_workers meta-tools.
func (f *Federation) runTask(ctx context.Context, alias, tool string, input json.RawMessage, onProgress func(salmonproto.ProgressPayload)) (*mcp.CallToolResult, error) {
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	oc, err := f.gw.Dispatch(ctx, alias, tool, input, onProgress)
	if err != nil {
		return errorResult(classifyErr(err), err.Error()), nil
	}
	if oc.Err != nil {
		return errorResult(oc.Err.Code, oc.Err.Message), nil
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(oc.Result)}}}, nil
}

// classifyErr extracts a machine-readable error code from a dispatch error.
func classifyErr(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "TIMEOUT"
	case errors.Is(err, context.Canceled):
		return "CANCELLED"
	}
	s := err.Error()
	if i := strings.IndexByte(s, ':'); i > 0 {
		return s[:i]
	}
	return s
}

// errorResult builds an MCP tool error carrying the machine-readable code in _meta.
func errorResult(code, msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Meta:    mcp.Meta{"salmon_error_code": code},
		Content: []mcp.Content{&mcp.TextContent{Text: code + ": " + msg}},
	}
}

// Run reconciles once, then on every registry change until ctx is cancelled.
func (f *Federation) Run(ctx context.Context) {
	ch := f.gw.Registry().Subscribe()
	f.Reconcile()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			f.Reconcile()
		}
	}
}
