package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

type Request struct {
	Messages     []Message
	Tools        []ToolSpec
	OutputSchema json.RawMessage
	MaxTokens    int
}

type Completion struct {
	Content    string
	ToolCalls  []ToolCall
	TokensUsed int
}

type ChatProvider interface {
	Complete(context.Context, Request) (Completion, error)
}

type MockProvider struct {
	Responses []Completion
	Requests  []Request
}

func (p *MockProvider) Complete(ctx context.Context, request Request) (Completion, error) {
	if err := ctx.Err(); err != nil {
		return Completion{}, err
	}
	recorded := request
	recorded.Messages = append([]Message(nil), request.Messages...)
	for i := range recorded.Messages {
		recorded.Messages[i].ToolCalls = append([]ToolCall(nil), request.Messages[i].ToolCalls...)
	}
	recorded.Tools = append([]ToolSpec(nil), request.Tools...)
	p.Requests = append(p.Requests, recorded)
	if len(p.Responses) == 0 {
		return Completion{}, errors.New("mock LLM has no scripted response")
	}
	response := p.Responses[0]
	p.Responses = p.Responses[1:]
	return response, nil
}

type DemoProvider struct{}

func (DemoProvider) Complete(ctx context.Context, request Request) (Completion, error) {
	if err := ctx.Err(); err != nil {
		return Completion{}, err
	}
	if len(request.Messages) == 0 {
		return Completion{}, errors.New("LLM request has no messages")
	}
	last := request.Messages[len(request.Messages)-1]
	if last.Role == "tool" {
		return Completion{Content: "Completed the requested task. Result: " + last.Content}, nil
	}
	prompt := ""
	for i := len(request.Messages) - 1; i >= 0; i-- {
		if request.Messages[i].Role == "user" {
			prompt = request.Messages[i].Content
			break
		}
	}
	lower := strings.ToLower(prompt)
	if strings.Contains(lower, "recent") || strings.Contains(lower, "this week") || strings.Contains(lower, "discovered") {
		return Completion{ToolCalls: []ToolCall{{ID: "demo-1", Name: "get_recent_leads",
			Arguments: json.RawMessage(`{"days":7,"limit":20}`)}}}, nil
	}
	if strings.Contains(lower, "find") || strings.Contains(lower, "discover") || strings.Contains(lower, "search") {
		args, err := json.Marshal(map[string]any{"query": prompt, "limit": 5})
		if err != nil {
			return Completion{}, fmt.Errorf("encode demo tool call: %w", err)
		}
		return Completion{ToolCalls: []ToolCall{{ID: "demo-1", Name: "discover_businesses", Arguments: args}}}, nil
	}
	return Completion{Content: "I’m running in offline demonstration mode. Try asking me to find businesses or show recent leads."}, nil
}
