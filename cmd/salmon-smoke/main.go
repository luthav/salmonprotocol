// Command salmon-smoke is a real MCP client that connects to a running Salmon
// gateway's north endpoint (/mcp): it lists the meta-tools, discovers connected
// workers via get_connected_workers, then invokes one worker tool end-to-end via
// invoke_worker. Used for manual end-to-end verification.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type workersResult struct {
	Count   int `json:"count"`
	Workers []struct {
		Alias string `json:"alias"`
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	} `json:"workers"`
}

func textOf(r *mcp.CallToolResult) string {
	if len(r.Content) == 0 {
		return ""
	}
	if tc, ok := r.Content[0].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}

func main() {
	endpoint := os.Getenv("SALMON_MCP_URL")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8080/mcp"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "salmon-smoke", Version: "v0"}, &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, r *mcp.ProgressNotificationClientRequest) {
			fmt.Printf("  [progress] %.0f%%\n", r.Params.Progress*100)
		},
	})
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint}, nil)
	if err != nil {
		log.Fatalf("connect /mcp: %v", err)
	}
	defer func() { _ = cs.Close() }()

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		log.Fatalf("list tools: %v", err)
	}
	fmt.Println("TOOLS (fixed meta-tools):")
	for _, tl := range tools.Tools {
		fmt.Printf("  - %s\n", tl.Name)
	}

	// Discover connected workers via the meta-tool.
	gw, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_connected_workers", Arguments: map[string]any{}})
	if err != nil {
		log.Fatalf("get_connected_workers: %v", err)
	}
	fmt.Printf("WORKERS = %s\n", textOf(gw))

	var wr workersResult
	if err := json.Unmarshal([]byte(textOf(gw)), &wr); err != nil {
		log.Fatalf("decode workers: %v", err)
	}
	if wr.Count == 0 {
		log.Fatal("no workers connected")
	}
	worker := wr.Workers[0]
	if len(worker.Tools) == 0 {
		log.Fatalf("worker %s has no tools", worker.Alias)
	}
	tool := worker.Tools[0].Name

	fmt.Printf("INVOKE invoke_worker{worker:%q, tool:%q, input:{text:\"hello end-to-end\"}} with progressToken...\n", worker.Alias, tool)
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "invoke_worker",
		Arguments: map[string]any{
			"worker": worker.Alias,
			"tool":   tool,
			"input":  map[string]any{"text": "hello end-to-end"},
		},
		Meta: mcp.Meta{"progressToken": "smoke-1"},
	})
	if err != nil {
		log.Fatalf("invoke_worker: %v", err)
	}
	if res.IsError {
		log.Fatalf("tool error: %s", textOf(res))
	}
	fmt.Printf("RESULT = %s\n", textOf(res))
}
