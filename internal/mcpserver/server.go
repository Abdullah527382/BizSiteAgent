package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Abdullah527382/BizSiteAgent/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func New(registry *tools.Registry) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "bizdeploy", Version: "1.0.0"}, nil)
	for _, spec := range registry.Specs() {
		spec := spec
		server.AddTool(&mcp.Tool{
			Name: spec.Name, Description: spec.Description, InputSchema: spec.InputSchema,
		}, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			result, err := registry.Call(ctx, request.Params.Name, request.Params.Arguments)
			if err != nil {
				return nil, err
			}
			encoded, err := json.Marshal(result)
			if err != nil {
				return nil, fmt.Errorf("encode MCP tool result: %w", err)
			}
			return &mcp.CallToolResult{
				Content:           []mcp.Content{&mcp.TextContent{Text: string(encoded)}},
				StructuredContent: result,
			}, nil
		})
	}
	return server
}

func Serve(ctx context.Context, registry *tools.Registry) error {
	return New(registry).Run(ctx, &mcp.StdioTransport{})
}
