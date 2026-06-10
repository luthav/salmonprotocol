package north

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/luthav/salmonprotocol/internal/registry"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Meta-tool names. These are fixed (independent of how many workers connect) and
// complement the dynamic alias__tool federation: discovery + single/fan-out invoke.
const (
	ToolGetWorkers    = "get_connected_workers"
	ToolInvokeWorker  = "invoke_worker"
	ToolInvokeWorkers = "invoke_workers"
)

func mustSchema(jsonLit string) *jsonschema.Schema {
	var s jsonschema.Schema
	if err := json.Unmarshal([]byte(jsonLit), &s); err != nil {
		panic("north: bad meta-tool schema: " + err.Error())
	}
	return &s
}

func (f *Federation) registerMetaTools() {
	f.server.AddTool(
		&mcp.Tool{
			Name:        ToolGetWorkers,
			Description: "List all connected Salmon workers and their tools (with input schemas). Use this to discover capabilities before calling invoke_worker / invoke_workers.",
			InputSchema: mustSchema(`{"type":"object"}`),
		},
		f.handleGetWorkers,
	)

	f.server.AddTool(
		&mcp.Tool{
			Name:        ToolInvokeWorker,
			Description: "Invoke one tool on one worker. `worker` is the worker alias, `tool` its tool name, `input` the tool arguments.",
			InputSchema: mustSchema(`{
				"type":"object",
				"properties":{
					"worker":{"type":"string","description":"worker alias"},
					"tool":{"type":"string","description":"tool name on that worker"},
					"input":{"type":"object","description":"arguments for the tool"}
				},
				"required":["worker","tool"]
			}`),
		},
		f.handleInvokeWorker,
	)

	f.server.AddTool(
		&mcp.Tool{
			Name:        ToolInvokeWorkers,
			Description: "Invoke several worker tools in parallel (scatter-gather). Returns one result per call, in order; a failure in one call does not abort the others.",
			InputSchema: mustSchema(`{
				"type":"object",
				"properties":{
					"calls":{
						"type":"array",
						"items":{
							"type":"object",
							"properties":{
								"worker":{"type":"string"},
								"tool":{"type":"string"},
								"input":{"type":"object"}
							},
							"required":["worker","tool"]
						}
					}
				},
				"required":["calls"]
			}`),
		},
		f.handleInvokeWorkers,
	)
}

// --- get_connected_workers ---

type detailedTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type detailedWorker struct {
	Alias          string         `json:"alias"`
	ID             string         `json:"id"`
	Version        string         `json:"version"`
	Tags           []string       `json:"tags"`
	MaxConcurrency int            `json:"max_concurrency"`
	CostHint       float64        `json:"cost_hint"`
	InFlight       int            `json:"in_flight"`
	Tools          []detailedTool `json:"tools"`
}

func detailedOf(e registry.Entry) detailedWorker {
	tools := make([]detailedTool, 0, len(e.Tools))
	for _, t := range e.Tools {
		schema := t.InputSchema
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object"}`)
		}
		tools = append(tools, detailedTool{Name: t.Name, Description: t.Description, InputSchema: schema})
	}
	tags := e.Worker.Tags
	if tags == nil {
		tags = []string{}
	}
	return detailedWorker{
		Alias:          e.Worker.Alias,
		ID:             e.Worker.ID,
		Version:        e.Worker.Version,
		Tags:           tags,
		MaxConcurrency: e.Worker.MaxConcurrency,
		CostHint:       e.Worker.CostHint,
		InFlight:       e.InFlight,
		Tools:          tools,
	}
}

func (f *Federation) handleGetWorkers(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	entries := f.gw.Registry().List()
	workers := make([]detailedWorker, 0, len(entries))
	for _, e := range entries {
		workers = append(workers, detailedOf(e))
	}
	body, _ := json.Marshal(map[string]any{"workers": workers, "count": len(workers)})
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(body)}}}, nil
}

// --- invoke_worker ---

type invokeArgs struct {
	Worker string          `json:"worker"`
	Tool   string          `json:"tool"`
	Input  json.RawMessage `json:"input"`
}

func (f *Federation) handleInvokeWorker(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var a invokeArgs
	if err := json.Unmarshal(req.Params.Arguments, &a); err != nil {
		return errorResult("BAD_INPUT", "invalid arguments: "+err.Error()), nil
	}
	if a.Worker == "" || a.Tool == "" {
		return errorResult("BAD_INPUT", "`worker` and `tool` are required"), nil
	}
	return f.runTask(ctx, a.Worker, a.Tool, a.Input, f.progressForwarder(ctx, req))
}

// --- invoke_workers (fan-out) ---

type invokeWorkersArgs struct {
	Calls []invokeArgs `json:"calls"`
}

type callResult struct {
	Worker string          `json:"worker"`
	Tool   string          `json:"tool"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func (f *Federation) handleInvokeWorkers(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var a invokeWorkersArgs
	if err := json.Unmarshal(req.Params.Arguments, &a); err != nil {
		return errorResult("BAD_INPUT", "invalid arguments: "+err.Error()), nil
	}
	if len(a.Calls) == 0 {
		return errorResult("BAD_INPUT", "`calls` must be a non-empty array"), nil
	}

	results := make([]callResult, len(a.Calls))
	var wg sync.WaitGroup
	for i, c := range a.Calls {
		wg.Add(1)
		go func(i int, c invokeArgs) {
			defer wg.Done()
			res := callResult{Worker: c.Worker, Tool: c.Tool}
			if c.Worker == "" || c.Tool == "" {
				res.Error = "BAD_INPUT: `worker` and `tool` are required"
				results[i] = res
				return
			}
			// No progress forwarding for fan-out (multiple concurrent tasks).
			tr, _ := f.runTask(ctx, c.Worker, c.Tool, c.Input, nil)
			if tr.IsError {
				res.Error = textOf(tr)
			} else {
				res.OK = true
				res.Result = json.RawMessage(textOf(tr))
			}
			results[i] = res
		}(i, c)
	}
	wg.Wait()

	body, _ := json.Marshal(map[string]any{"results": results})
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(body)}}}, nil
}

// textOf extracts the first TextContent string from a CallToolResult.
func textOf(r *mcp.CallToolResult) string {
	if len(r.Content) == 0 {
		return ""
	}
	if tc, ok := r.Content[0].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}
