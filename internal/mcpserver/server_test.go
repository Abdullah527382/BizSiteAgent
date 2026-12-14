package mcpserver

import (
	"context"
	"testing"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/fingerprint"
	"github.com/Abdullah527382/BizSiteAgent/internal/storage"
	"github.com/Abdullah527382/BizSiteAgent/internal/tools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPServerExposesWorkingTools(t *testing.T) {
	store, err := storage.Open(t.TempDir() + "/leads.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	provider, err := discovery.NewFixtureProvider()
	if err != nil {
		t.Fatal(err)
	}
	server := New(tools.NewRegistry(provider, fingerprint.HTMLDetector{}, store))
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = server.Run(serverCtx, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	ctx, timeout := context.WithTimeout(context.Background(), 5*time.Second)
	defer timeout()
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 8 {
		t.Fatalf("MCP server exposes %d tools, want 8", len(list.Tools))
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "discover_businesses", Arguments: map[string]any{"query": "wix", "location": "Blacktown", "limit": 5},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || result.StructuredContent == nil {
		t.Fatalf("MCP tool returned no structured result: %+v", result)
	}
}
