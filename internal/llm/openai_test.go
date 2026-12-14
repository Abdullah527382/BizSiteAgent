package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
)

func TestOpenAIProviderSupportsToolsAndStructuredResponses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if len(body["tools"].([]any)) != 1 || body["response_format"] == nil {
			t.Errorf("request omitted tools or structured output: %#v", body)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"id":"test","object":"chat.completion","created":0,"model":"gpt-4o-mini","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call-1","type":"function","function":{"name":"score_leads","arguments":"{\"limit\":5}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}`))
	}))
	defer server.Close()
	provider := &OpenAIProvider{
		client: openai.NewClient(option.WithAPIKey("test-key"), option.WithBaseURL(server.URL), option.WithMaxRetries(0)),
		model:  "gpt-4o-mini",
	}
	response, err := provider.Complete(context.Background(), Request{
		Messages: []Message{{Role: "user", Content: "rank leads"}},
		Tools: []ToolSpec{{Name: "score_leads", Description: "Rank leads",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer"}}}`)}},
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"answer":{"type":"string"}},"required":["answer"],"additionalProperties":false}`),
		MaxTokens:    64,
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.TokensUsed != 12 || len(response.ToolCalls) != 1 || response.ToolCalls[0].Name != "score_leads" {
		t.Fatalf("unexpected OpenAI response: %+v", response)
	}
}

func TestNewOpenAIProviderRequiresAPIKey(t *testing.T) {
	if _, err := NewOpenAIProvider("", ""); err == nil {
		t.Fatal("expected missing API key to be rejected")
	}
}

func TestOpenAIProviderRejectsMalformedToolCalls(t *testing.T) {
	for _, test := range []struct {
		name string
		call string
	}{
		{"missing ID", `{"id":"","type":"function","function":{"name":"score_leads","arguments":"{}"}}`},
		{"missing name", `{"id":"call-1","type":"function","function":{"name":"","arguments":"{}"}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(`{"id":"test","object":"chat.completion","created":0,"model":"test","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[` + test.call + `]},"finish_reason":"tool_calls"}],"usage":{"total_tokens":1}}`))
			}))
			defer server.Close()
			provider := &OpenAIProvider{
				client: openai.NewClient(option.WithAPIKey("test-key"), option.WithBaseURL(server.URL), option.WithMaxRetries(0)),
				model:  "test",
			}
			_, err := provider.Complete(context.Background(), Request{
				Messages: []Message{{Role: "user", Content: "call a tool"}}, MaxTokens: 8,
			})
			if err == nil {
				t.Fatal("expected malformed tool call to be rejected")
			}
		})
	}
}
