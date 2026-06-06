package north

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/luthav/salmonprotocol/internal/gateway"
	"github.com/luthav/salmonprotocol/pkg/salmonproto"
)

// Federation exposes the gateway's connected workers as a single dynamic MCP server.
// Worker tools are federated as "alias__tool"; calls route to the owning worker via
// gateway.Dispatch. AddTool/RemoveTools cause the SDK to emit tools/list_changed.
type Federation struct {
	gw         *gateway.Gateway
	server     *mcp.Server
	mu         sync.Mutex
	current    map[string]bool // set of MCP tool names currently registered
	currentRes map[string]bool // set of per-worker resource URIs currently registered
}

func New(gw *gateway.Gateway) *Federation {
	f := &Federation{
		gw:         gw,
		server:     mcp.NewServer(&mcp.Implementation{Name: "salmon-gateway", Version: "v0.1.0"}, nil),
		current:    make(map[string]bool),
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

func toolName(alias, tool string) string { return alias + "__" + tool }

// Reconcile diffs the registry's federated tool set against what the MCP server
// currently exposes, adding new tools and removing departed ones.
func (f *Federation) Reconcile() {
	type desiredTool struct {
		alias string
		tool  salmonproto.Tool
	}
	desired := map[string]desiredTool{}
	for _, e := range f.gw.Registry().List() {
		for _, t := range e.Tools {
			desired[toolName(e.Worker.Alias, t.Name)] = desiredTool{alias: e.Worker.Alias, tool: t}
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	for name, d := range desired {
		if !f.current[name] {
			f.addTool(name, d.alias, d.tool)
			f.current[name] = true
		}
	}
	var remove []string
	for name := range f.current {
		if _, ok := desired[name]; !ok {
			remove = append(remove, name)
			delete(f.current, name)
		}
	}
	if len(remove) > 0 {
		f.server.RemoveTools(remove...)
	}

	// --- resources (one per worker) ---
	desiredRes := map[string]string{} // uri -> alias
	for _, e := range f.gw.Registry().List() {
		desiredRes[workerURI(e.Worker.Alias)] = e.Worker.Alias
	}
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

func (f *Federation) addTool(name, alias string, t salmonproto.Tool) {
	schema := &jsonschema.Schema{Type: "object"}
	if len(t.InputSchema) > 0 {
		var s jsonschema.Schema
		if json.Unmarshal(t.InputSchema, &s) == nil {
			schema = &s
			if schema.Type == "" {
				schema.Type = "object"
			}
		}
	}
	mcpTool := &mcp.Tool{Name: name, Description: t.Description, InputSchema: schema}
	workerTool := t.Name
	f.server.AddTool(mcpTool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return f.dispatch(ctx, alias, workerTool, req)
	})
}

func (f *Federation) dispatch(ctx context.Context, alias, tool string, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return f.runTask(ctx, alias, tool, req.Params.Arguments, f.progressForwarder(ctx, req))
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
// Shared by the federated alias__tool handlers and the invoke_worker meta-tool.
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
