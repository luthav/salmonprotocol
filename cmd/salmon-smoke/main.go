// Command salmon-smoke is a real MCP client that connects to a running Salmon
// gateway's north endpoint (/mcp), lists federated tools + worker resources, and
// calls one worker tool end-to-end. Used for manual end-to-end verification.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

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
	defer cs.Close()

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		log.Fatalf("list tools: %v", err)
	}
	fmt.Println("TOOLS:")
	var target string
	for _, tl := range tools.Tools {
		fmt.Printf("  - %s\n", tl.Name)
		if strings.HasSuffix(tl.Name, "__echo") {
			target = tl.Name
		}
	}

	ress, err := cs.ListResources(ctx, nil)
	if err != nil {
		log.Fatalf("list resources: %v", err)
	}
	fmt.Println("RESOURCES:")
	for _, r := range ress.Resources {
		fmt.Printf("  - %s\n", r.URI)
	}
	rr, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "salmon://workers"})
	if err != nil {
		log.Fatalf("read workers: %v", err)
	}
	fmt.Printf("CONTEXT salmon://workers = %s\n", rr.Contents[0].Text)

	if target == "" {
		log.Fatal("no *__echo tool found — is a worker connected?")
	}
	fmt.Printf("CALL %s {text:\"hello end-to-end\"} with progressToken...\n", target)
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      target,
		Arguments: map[string]any{"text": "hello end-to-end"},
		Meta:      mcp.Meta{"progressToken": "smoke-1"},
	})
	if err != nil {
		log.Fatalf("call: %v", err)
	}
	if res.IsError {
		log.Fatalf("tool error: %v", res.Content)
	}
	tc := res.Content[0].(*mcp.TextContent)
	fmt.Printf("RESULT = %s\n", tc.Text)
}
