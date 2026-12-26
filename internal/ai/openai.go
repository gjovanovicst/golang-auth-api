package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

type openAIProvider struct {
	cfg    ProviderConfig
	client *http.Client
}

func (p *openAIProvider) Name() string { return "openai-compatible" }

func (p *openAIProvider) endpoint() string {
	if p.cfg.APIVersion != "" {
		return p.cfg.BaseURL + "/openai/deployments/" + url.PathEscape(p.cfg.Model) +
			"/chat/completions?api-version=" + url.QueryEscape(p.cfg.APIVersion)
	}
	return p.cfg.BaseURL + "/chat/completions"
}

func (p *openAIProvider) applyAuth(req *http.Request) {
	if p.cfg.APIVersion != "" {
		req.Header.Set("api-key", p.cfg.APIKey)
	} else if p.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}
}

func (p *openAIProvider) payload(req ChatRequest, stream bool) map[string]interface{} {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = p.cfg.MaxOutputTokens
	}
	if maxTokens <= 0 {
		maxTokens = 1024
	}
	temperature := p.cfg.Temperature
	if req.Temperature != nil {
		temperature = *req.Temperature
	}
	messages := make([]map[string]interface{}, 0, len(req.Messages))
	for _, msg := range req.Messages {
		item := map[string]interface{}{"role": msg.Role}
		if msg.Role == "user" && len(msg.Images) > 0 {
			parts := make([]map[string]interface{}, 0, len(msg.Images)+1)
			if msg.Content != "" {
				parts = append(parts, map[string]interface{}{"type": "text", "text": msg.Content})
			}
			for _, image := range msg.Images {
				parts = append(parts, map[string]interface{}{
					"type": "image_url",
					"image_url": map[string]interface{}{
						"url": "data:" + image.MIME + ";base64," + base64.StdEncoding.EncodeToString(image.Data),
					},
				})
			}
			item["content"] = parts
		} else if msg.Role == "assistant" && len(msg.ToolCalls) > 0 {
			if msg.Content != "" {
				item["content"] = msg.Content
			} else {
				item["content"] = nil
			}
			calls := make([]map[string]interface{}, 0, len(msg.ToolCalls))
			for _, call := range msg.ToolCalls {
				args := "{}"
				if len(call.Arguments) > 0 {
					args = string(call.Arguments)
				}
				calls = append(calls, map[string]interface{}{
					"id": call.ID, "type": "function",
					"function": map[string]interface{}{"name": call.Name, "arguments": args},
				})
			}
			item["tool_calls"] = calls
		} else {
			item["content"] = msg.Content
		}
		if msg.Role == "tool" {
			item["tool_call_id"] = msg.ToolCallID
			if msg.Name != "" {
				item["name"] = msg.Name
			}
		}
		messages = append(messages, item)
	}
	body := map[string]interface{}{
		"messages":    messages,
		"stream":      stream,
		"max_tokens":  maxTokens,
		"temperature": temperature,
	}
	if p.cfg.APIVersion == "" {
		body["model"] = p.cfg.Model
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]interface{}, 0, len(req.Tools))
		for _, tool := range req.Tools {
			params := tool.Parameters
			if len(params) == 0 {
				params = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			tools = append(tools, map[string]interface{}{
				"type": "function",
				"function": map[string]interface{}{
					"name": tool.Name, "description": tool.Description, "parameters": params,
				},
			})
		}
		body["tools"] = tools
		body["tool_choice"] = "auto"
	}
	return body
}

func (p *openAIProvider) do(ctx context.Context, req ChatRequest) (*http.Response, error) {
	encoded, err := json.Marshal(p.payload(req, req.Stream))
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint(), bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	p.applyAuth(httpReq)
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("AI provider request failed: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, &ProviderError{Status: resp.StatusCode, Message: sanitizeProviderMessage(string(body), p.cfg.APIKey)}
	}
	return resp, nil
}

func (p *openAIProvider) StreamChat(ctx context.Context, req ChatRequest, emit func(StreamEvent) error) error {
	req.Stream = true
	resp, err := p.do(ctx, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "application/json") {
		return p.emitNonStreamJSON(resp.Body, emit)
	}
	return p.emitSSE(resp.Body, emit)
}

type openAIToolAccum struct {
	id   string
	name string
	args strings.Builder
}

func (p *openAIProvider) emitSSE(body io.Reader, emit func(StreamEvent) error) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	toolCalls := map[int]*openAIToolAccum{}
	var usage *Usage
	finishReason := ""
	doneEmitted := false

	emitToolCalls := func() error {
		indices := make([]int, 0, len(toolCalls))
		for index := range toolCalls {
			indices = append(indices, index)
		}
		sort.Ints(indices)
		for _, index := range indices {
			acc := toolCalls[index]
			args := strings.TrimSpace(acc.args.String())
			if args == "" {
				args = "{}"
			}
			id := acc.id
			if id == "" {
				id = fmt.Sprintf("ai_call_%d", index)
			}
			call := &ToolCall{ID: id, Name: acc.name, Arguments: json.RawMessage(args)}
			if err := emit(StreamEvent{Type: EventToolCall, ToolCall: call}); err != nil {
				return err
			}
		}
		toolCalls = map[int]*openAIToolAccum{}
		return nil
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			if err := emitToolCalls(); err != nil {
				return err
			}
			if usage != nil {
				if err := emit(StreamEvent{Type: EventUsage, Usage: usage}); err != nil {
					return err
				}
			}
			if err := emit(StreamEvent{Type: EventDone, FinishReason: finishReason}); err != nil {
				return err
			}
			doneEmitted = true
			break
		}
		var chunk struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
				TotalTokens      int `json:"total_tokens"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil {
			return fmt.Errorf("AI provider stream error: %s", sanitizeProviderMessage(chunk.Error.Message, p.cfg.APIKey))
		}
		if chunk.Usage != nil {
			usage = &Usage{InputTokens: chunk.Usage.PromptTokens, OutputTokens: chunk.Usage.CompletionTokens, TotalTokens: chunk.Usage.TotalTokens}
		}
		for _, choice := range chunk.Choices {
			if choice.Delta.Content != "" {
				if err := emit(StreamEvent{Type: EventDelta, Text: choice.Delta.Content, Model: chunk.Model}); err != nil {
					return err
				}
			}
			for _, delta := range choice.Delta.ToolCalls {
				acc := toolCalls[delta.Index]
				if acc == nil {
					acc = &openAIToolAccum{}
					toolCalls[delta.Index] = acc
				}
				if delta.ID != "" {
					acc.id = delta.ID
				}
				if delta.Function.Name != "" {
					acc.name += delta.Function.Name
				}
				if delta.Function.Arguments != "" {
					acc.args.WriteString(delta.Function.Arguments)
				}
			}
			if choice.FinishReason != nil && *choice.FinishReason != "" {
				finishReason = *choice.FinishReason
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("AI provider stream read failed: %w", err)
	}
	if !doneEmitted {
		if err := emitToolCalls(); err != nil {
			return err
		}
		if usage != nil {
			if err := emit(StreamEvent{Type: EventUsage, Usage: usage}); err != nil {
				return err
			}
		}
		if err := emit(StreamEvent{Type: EventDone, FinishReason: finishReason}); err != nil {
			return err
		}
	}
	return nil
}

func (p *openAIProvider) emitNonStreamJSON(body io.Reader, emit func(StreamEvent) error) error {
	var response struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			TotalTokens      int `json:"total_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(body, 4*1024*1024)).Decode(&response); err != nil {
		return fmt.Errorf("AI provider response decode failed: %w", err)
	}
	if response.Error != nil {
		return fmt.Errorf("AI provider error: %s", sanitizeProviderMessage(response.Error.Message, p.cfg.APIKey))
	}
	for _, choice := range response.Choices {
		if choice.Message.Content != "" {
			if err := emit(StreamEvent{Type: EventDelta, Text: choice.Message.Content, Model: response.Model}); err != nil {
				return err
			}
		}
		for index, call := range choice.Message.ToolCalls {
			args := strings.TrimSpace(call.Function.Arguments)
			if args == "" {
				args = "{}"
			}
			id := call.ID
			if id == "" {
				id = fmt.Sprintf("ai_call_%d", index)
			}
			if err := emit(StreamEvent{Type: EventToolCall, ToolCall: &ToolCall{ID: id, Name: call.Function.Name, Arguments: json.RawMessage(args)}}); err != nil {
				return err
			}
		}
		if response.Usage != nil {
			if err := emit(StreamEvent{Type: EventUsage, Usage: &Usage{InputTokens: response.Usage.PromptTokens, OutputTokens: response.Usage.CompletionTokens, TotalTokens: response.Usage.TotalTokens}}); err != nil {
				return err
			}
		}
		if err := emit(StreamEvent{Type: EventDone, FinishReason: choice.FinishReason}); err != nil {
			return err
		}
	}
	return nil
}

func (p *openAIProvider) TestConnection(ctx context.Context) (string, error) {
	req := ChatRequest{
		Messages: []ChatMessage{{Role: "user", Content: "ping"}},
		Stream:   false,
	}
	resp, err := p.do(ctx, req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var result struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1024*1024)).Decode(&result); err != nil {
		return "", fmt.Errorf("AI provider test response decode failed: %w", err)
	}
	if result.Error != nil {
		return "", fmt.Errorf("AI provider error: %s", sanitizeProviderMessage(result.Error.Message, p.cfg.APIKey))
	}
	model := result.Model
	if model == "" {
		model = p.cfg.Model
	}
	return model, nil
}

func sanitizeProviderMessage(message, apiKey string) string {
	message = strings.TrimSpace(message)
	if apiKey != "" {
		message = strings.ReplaceAll(message, apiKey, "[redacted]")
	}
	if len(message) > 500 {
		message = message[:500] + "…"
	}
	return message
}
