package llm

import (
	"context"
	"encoding/json"
	"testing"
)

func TestMockProviderReturnsScriptedToolCalls(t *testing.T) {
	provider := &MockProvider{Responses: []Completion{{
		ToolCalls: []ToolCall{{ID: "test-call", Name: "get_recent_leads",
			Arguments: json.RawMessage(`{"days":7}`)}},
	}}}
	response, err := provider.Complete(context.Background(), Request{
		Messages: []Message{{Role: "user", Content: "show recent leads"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(response.ToolCalls) != 1 || response.ToolCalls[0].Name != "get_recent_leads" {
		t.Fatalf("unexpected mocked response: %+v", response)
	}
	if len(provider.Responses) != 0 || len(provider.Requests) != 1 {
		t.Fatalf("mock did not consume and record the request: %+v", provider)
	}
}

func TestDemoProviderSelectsToolsOffline(t *testing.T) {
	provider := DemoProvider{}
	response, err := provider.Complete(context.Background(), Request{Messages: []Message{
		{Role: "user", Content: "Show me all leads discovered this week"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(response.ToolCalls) != 1 || response.ToolCalls[0].Name != "get_recent_leads" {
		t.Fatalf("offline demo did not choose recent leads tool: %+v", response)
	}
}
