package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
)

type OpenAIProvider struct {
	client openai.Client
	model  string
}

func NewOpenAIProvider(apiKey, model string) (*OpenAIProvider, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("OpenAI API key is required")
	}
	if model == "" {
		model = "gpt-4o-mini"
	}
	return &OpenAIProvider{
		client: openai.NewClient(option.WithAPIKey(apiKey), option.WithMaxRetries(0)),
		model:  model,
	}, nil
}

func (p *OpenAIProvider) Complete(ctx context.Context, request Request) (Completion, error) {
	params := openai.ChatCompletionNewParams{
		Model:               openai.ChatModel(p.model),
		Messages:            make([]openai.ChatCompletionMessageParamUnion, 0, len(request.Messages)),
		MaxCompletionTokens: openai.Int(int64(request.MaxTokens)),
	}
	for _, message := range request.Messages {
		switch message.Role {
		case "system":
			params.Messages = append(params.Messages, openai.SystemMessage(message.Content))
		case "user":
			params.Messages = append(params.Messages, openai.UserMessage(message.Content))
		case "assistant":
			item := openai.AssistantMessage(message.Content)
			for _, call := range message.ToolCalls {
				item.OfAssistant.ToolCalls = append(item.OfAssistant.ToolCalls, openai.ChatCompletionMessageToolCallParam{
					ID: call.ID, Type: "function",
					Function: openai.ChatCompletionMessageToolCallFunctionParam{
						Name: call.Name, Arguments: string(call.Arguments),
					},
				})
			}
			params.Messages = append(params.Messages, item)
		case "tool":
			params.Messages = append(params.Messages, openai.ToolMessage(message.Content, message.ToolCallID))
		default:
			return Completion{}, fmt.Errorf("unsupported LLM message role %q", message.Role)
		}
	}
	for _, tool := range request.Tools {
		var schema openai.FunctionParameters
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			return Completion{}, fmt.Errorf("decode schema for tool %s: %w", tool.Name, err)
		}
		params.Tools = append(params.Tools, openai.ChatCompletionToolParam{
			Type: "function",
			Function: openai.FunctionDefinitionParam{
				Name: tool.Name, Description: openai.String(tool.Description), Parameters: schema,
			},
		})
	}
	if len(request.OutputSchema) > 0 {
		var schema map[string]any
		if err := json.Unmarshal(request.OutputSchema, &schema); err != nil {
			return Completion{}, fmt.Errorf("decode structured-output schema: %w", err)
		}
		params.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &openai.ResponseFormatJSONSchemaParam{
				JSONSchema: openai.ResponseFormatJSONSchemaJSONSchemaParam{
					Name: "bizdeploy_response", Strict: openai.Bool(true), Schema: schema,
				},
			},
		}
	}
	if len(params.Tools) > 0 {
		params.ToolChoice.OfAuto = openai.String("auto")
	}
	response, err := p.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return Completion{}, fmt.Errorf("OpenAI chat completion: %w", err)
	}
	if len(response.Choices) == 0 {
		return Completion{}, fmt.Errorf("OpenAI returned no completion choices")
	}
	result := Completion{Content: response.Choices[0].Message.Content, TokensUsed: int(response.Usage.TotalTokens)}
	for _, call := range response.Choices[0].Message.ToolCalls {
		if strings.TrimSpace(call.ID) == "" || strings.TrimSpace(call.Function.Name) == "" {
			return Completion{}, fmt.Errorf("OpenAI returned a tool call without an ID or function name")
		}
		result.ToolCalls = append(result.ToolCalls, ToolCall{
			ID: call.ID, Name: call.Function.Name, Arguments: json.RawMessage(call.Function.Arguments),
		})
	}
	return result, nil
}
