package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/fingerprint"
	"github.com/Abdullah527382/BizSiteAgent/internal/llm"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
	"github.com/Abdullah527382/BizSiteAgent/internal/storage"
	"github.com/Abdullah527382/BizSiteAgent/internal/tools"
)

func TestExecutorRunsToolsAndKeepsSessionHistory(t *testing.T) {
	store, err := storage.Open(t.TempDir() + "/agent.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	discoveryProvider, err := discovery.NewFixtureProvider()
	if err != nil {
		t.Fatal(err)
	}
	provider := &llm.MockProvider{Responses: []llm.Completion{
		{ToolCalls: []llm.ToolCall{{ID: "call-1", Name: "discover_businesses",
			Arguments: json.RawMessage(`{"query":"wix","location":"Blacktown","limit":5}`)}}},
		{Content: "Found the Blacktown Wix business.", TokensUsed: 4},
		{ToolCalls: []llm.ToolCall{{ID: "call-2", Name: "search_lead_database",
			Arguments: json.RawMessage(`{"query":"Wix","limit":5}`)}}},
		{Content: "The discovered lead is still available.", TokensUsed: 5},
	}}
	executor := Executor{
		Provider: provider, Tools: tools.NewRegistry(discoveryProvider, fingerprint.HTMLDetector{}, store),
		Store: store, Timeout: time.Second, MaxToolCalls: 2, MaxRequests: 3, MaxTokens: 32,
	}
	answer, err := executor.Run(context.Background(), "test-session", "Find Wix businesses in Blacktown")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(answer, "Blacktown") {
		t.Fatalf("unexpected answer %q", answer)
	}
	answer, err = executor.Run(context.Background(), "test-session", "Show that lead again")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(answer, "still available") {
		t.Fatalf("unexpected follow-up answer %q", answer)
	}
	if len(provider.Requests) != 4 {
		t.Fatalf("made %d model requests, want 4", len(provider.Requests))
	}
	if len(provider.Requests[2].Messages) < 4 ||
		provider.Requests[2].Messages[len(provider.Requests[2].Messages)-1].Content != "Show that lead again" {
		t.Fatalf("follow-up did not include prior session context: %+v", provider.Requests[2].Messages)
	}
	leads, err := store.SearchLeads(context.Background(), "Wix", "Blacktown", time.Time{}, 10)
	if err != nil || len(leads) != 1 {
		t.Fatalf("expected one persisted lead, got %d, error %v", len(leads), err)
	}
	history, err := store.History(context.Background(), "test-session", 10)
	if err != nil || len(history) != 4 || history[0].Role != "user" || history[3].Role != "assistant" {
		t.Fatalf("unexpected persisted history: %+v, error %v", history, err)
	}
}

func TestExecutorEnforcesToolAndRequestLimits(t *testing.T) {
	store, err := storage.Open(t.TempDir() + "/agent.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	discoveryProvider, err := discovery.NewFixtureProvider()
	if err != nil {
		t.Fatal(err)
	}
	provider := &llm.MockProvider{Responses: []llm.Completion{{ToolCalls: []llm.ToolCall{
		{ID: "one", Name: "score_leads", Arguments: json.RawMessage(`{"limit":1}`)},
		{ID: "two", Name: "score_leads", Arguments: json.RawMessage(`{"limit":1}`)},
	}}}}
	executor := Executor{
		Provider: provider, Tools: tools.NewRegistry(discoveryProvider, fingerprint.HTMLDetector{}, store),
		Store: store, MaxToolCalls: 1, MaxRequests: 1, Timeout: time.Second,
	}
	if _, err := executor.Run(context.Background(), "test-session", "Rank leads"); err == nil ||
		!strings.Contains(err.Error(), "tool-call limit") {
		t.Fatalf("expected tool-call bound, got %v", err)
	}
	provider.Responses = []llm.Completion{{ToolCalls: []llm.ToolCall{{ID: "one", Name: "score_leads",
		Arguments: json.RawMessage(`{"limit":1}`)}}}}
	if _, err := executor.Run(context.Background(), "test-session-2", "Rank leads"); err == nil ||
		!strings.Contains(err.Error(), "request limit") {
		t.Fatalf("expected request bound, got %v", err)
	}
}

func TestExecutorDoesNotRequestMoreTokensAfterBudgetIsUsed(t *testing.T) {
	store, err := storage.Open(t.TempDir() + "/agent.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	discoveryProvider, err := discovery.NewFixtureProvider()
	if err != nil {
		t.Fatal(err)
	}
	provider := &llm.MockProvider{Responses: []llm.Completion{
		{TokensUsed: 8, ToolCalls: []llm.ToolCall{{ID: "call", Name: "score_leads",
			Arguments: json.RawMessage(`{"limit":1}`)}}},
		{Content: "should not be requested"},
	}}
	executor := Executor{
		Provider: provider, Tools: tools.NewRegistry(discoveryProvider, fingerprint.HTMLDetector{}, store),
		Store: store, MaxToolCalls: 2, MaxRequests: 2, MaxTokens: 8, Timeout: time.Second,
	}
	if _, err := executor.Run(context.Background(), "token-session", "Rank leads"); err == nil ||
		!strings.Contains(err.Error(), "token limit") {
		t.Fatalf("expected exhausted token budget, got %v", err)
	}
	if len(provider.Requests) != 1 {
		t.Fatalf("made %d model requests after exhausting token budget", len(provider.Requests))
	}
}

func TestTrimHistoryKeepsToolCallsWithTheirResults(t *testing.T) {
	messages := []llm.Message{
		{Role: "system", Content: "system"},
		{Role: "user", Content: "older prompt"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "call", Name: "score_leads",
			Arguments: json.RawMessage(`{"limit":1}`)}}},
		{Role: "tool", ToolCallID: "call", Content: "a result that does not fit"},
		{Role: "user", Content: "new"},
	}
	trimmed := trimHistory(messages, 10)
	for _, message := range trimmed {
		if message.Role == "tool" {
			t.Fatalf("trimmed history retained orphaned tool result: %+v", trimmed)
		}
	}
	if trimmed[len(trimmed)-1].Content != "new" {
		t.Fatalf("trimmed history lost the latest user message: %+v", trimmed)
	}
	complete := trimHistory(messages[:4], 100)
	if len(complete) != 4 || complete[2].Role != "assistant" || complete[3].Role != "tool" {
		t.Fatalf("trimmed history split a complete tool-call unit: %+v", complete)
	}
}

type liveStub struct{}

func (liveStub) Inspect(_ context.Context, c discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
	return c, []model.Technology{{Name: "Wix", Confidence: "high", Evidence: "live"}}, nil
}

func TestExecutorLiveModeKeepsNoHistory(t *testing.T) {
	store, err := storage.Open(t.TempDir() + "/agent.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	fixtures, err := discovery.NewFixtureProvider()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendHistory(context.Background(), "live", "user", "old stored message"); err != nil {
		t.Fatal(err)
	}
	provider := &llm.MockProvider{Responses: []llm.Completion{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "discover_businesses", Arguments: json.RawMessage(`{"limit":5}`)}}},
		{Content: "Found https://secret-live.example", TokensUsed: 1},
	}}
	registry := tools.NewRegistry(fixtures, fingerprint.HTMLDetector{}, store).WithLiveInspector(liveStub{})
	executor := Executor{Provider: provider, Tools: registry, Store: store, Timeout: time.Second}
	answer, err := executor.Run(context.Background(), "live", "find https://prior-result.example")
	if err != nil || !strings.Contains(answer, "secret-live") {
		t.Fatalf("caller should still receive the answer: %q %v", answer, err)
	}
	first := provider.Requests[0]
	if len(first.Messages) != 2 || !strings.Contains(first.Messages[0].Content, "live mode") {
		t.Fatalf("live request should hold only the live system prompt and prompt: %+v", first.Messages)
	}
	history, err := store.History(context.Background(), "live", 10)
	if err != nil || len(history) != 1 {
		t.Fatalf("live run changed stored history: %+v %v", history, err)
	}
	if leads, _ := store.SearchLeads(context.Background(), "", "", time.Time{}, 10); len(leads) != 0 {
		t.Fatalf("live leads persisted: %+v", leads)
	}
}
