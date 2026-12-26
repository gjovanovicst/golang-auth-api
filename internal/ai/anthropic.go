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
	"sort"
	"strings"
)

type anthropicProvider struct {
	cfg    ProviderConfig
	client *http.Client
}

func (p *anthropicProvider) Name() string { return "anthropic" }

func (p *anthropicProvider) applyAuth(req *http.Request) {
	req.Header.Set("x-api-key", p.cfg.APIKey)
	version := defaultAnthropicVersion
	if p.cfg.APIVersion != "" {
		version = p.cfg.APIVersion
	}
	req.Header.Set("anthropic-version", version)
	req.Header.Set("Content-Type", "application/json")
}

func (p *anthropicProvider) payload(req ChatRequest, stream bool) (map[string]interface{}, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = p.cfg.MaxOutputTokens
	}
	if maxTokens <= 0 {
		maxTokens = 1024
	}
	var systemParts []string
	messages := make([]map[string]interface{}, 0, len(req.Messages))
	appendBlocks := func(role string, blocks []map[string]interface{}) {
		if len(blocks) == 0 {
			return
		}
		if len(messages) > 0 {
			if lastRole, _ := messages[len(messages)-1]["role"].(string); lastRole == role {
				existing, _ := messages[len(messages)-1]["content"].([]map[string]interface{})
				messages[len(messages)-1]["content"] = append(existing, blocks...)
				return
			}
		}
		messages = append(messages, map[string]interface{}{"role": role, "content": blocks})
	}
	for _, msg := range req.Messages {
		switch msg.Role {
		case "system":
			if strings.TrimSpace(msg.Content) != "" {
				systemParts = append(systemParts, msg.Content)
			}
		case "user":
			blocks := make([]map[string]interface{}, 0, len(msg.Images)+1)
			if msg.Content != "" {
				blocks = append(blocks, map[string]interface{}{"type": "text", "text": msg.Content})
			}
			for _, image := range msg.Images {
				blocks = append(blocks, map[string]interface{}{
					"type": "image",
					"source": map[string]interface{}{
						"type": "base64", "media_type": image.MIME,
						"data": base64.StdEncoding.EncodeToString(image.Data),
					},
				})
			}
			if len(blocks) > 0 {
				appendBlocks("user", blocks)
			}
		case "assistant":
			var blocks []map[string]interface{}
			if msg.Content != "" {
				blocks = append(blocks, map[string]interface{}{"type": "text", "text": msg.Content})
			}
			for _, call := range msg.ToolCalls {
				input := map[string]interface{}{}
				if len(call.Arguments) > 0 {
					if err := json.Unmarshal(call.Arguments, &input); err != nil {
						return nil, fmt.Errorf("tool call arguments for %s are not valid JSON", call.Name)
					}
				}
				blocks = append(blocks, map[string]interface{}{
					"type": "tool_use", "id": call.ID, "name": call.Name, "input": input,
				})
			}
			appendBlocks("assistant", blocks)
		case "tool":
			appendBlocks("user", []map[string]interface{}{{
				"type": "tool_result", "tool_use_id": msg.ToolCallID, "content": msg.Content,
			}})
		default:
			appendBlocks("user", []map[string]interface{}{{"type": "text", "text": msg.Content}})
		}
	}
	body := map[string]interface{}{
		"model":      p.cfg.Model,
		"max_tokens": maxTokens,
		"messages":   messages,
		"stream":     stream,
	}
	if len(systemParts) > 0 {
		body["system"] = strings.Join(systemParts, "\n\n")
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]interface{}, 0, len(req.Tools))
		for _, tool := range req.Tools {
			schema := tool.Parameters
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			tools = append(tools, map[string]interface{}{
				"name": tool.Name, "description": tool.Description, "input_schema": schema,
			})
		}
		body["tools"] = tools
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	} else if p.cfg.Temperature != 0 {
		body["temperature"] = p.cfg.Temperature
	}
	return body, nil
}

func (p *anthropicProvider) do(ctx context.Context, req ChatRequest) (*http.Response, error) {
	payload, err := p.payload(req, req.Stream)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+"/messages", bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	p.applyAuth(httpReq)
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("AI provider request failed: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		message := strings.TrimSpace(string(body))
		// Anthropic error bodies are {"type":"error","error":{"type":...,"message":...}}.
		var envelope struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &envelope) == nil && envelope.Error != nil && envelope.Error.Message != "" {
			message = envelope.Error.Message
		}
		return nil, &ProviderError{Status: resp.StatusCode, Message: sanitizeProviderMessage(message, p.cfg.APIKey)}
	}
	return resp, nil
}

func (p *anthropicProvider) StreamChat(ctx context.Context, req ChatRequest, emit func(StreamEvent) error) error {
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

type anthropicToolAccum struct {
	id   string
	name string
	args strings.Builder
}

func (p *anthropicProvider) emitSSE(body io.Reader, emit func(StreamEvent) error) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	tools := map[int]*anthropicToolAccum{}
	model := p.cfg.Model
	inputTokens := 0
	outputTokens := 0
	finishReason := ""
	doneEmitted := false

	emitTools := func() error {
		indices := make([]int, 0, len(tools))
		for index := range tools {
			indices = append(indices, index)
		}
		sort.Ints(indices)
		for _, index := range indices {
			acc := tools[index]
			args := strings.TrimSpace(acc.args.String())
			if args == "" {
				args = "{}"
			}
			call := &ToolCall{ID: acc.id, Name: acc.name, Arguments: json.RawMessage(args)}
			if err := emit(StreamEvent{Type: EventToolCall, ToolCall: call}); err != nil {
				return err
			}
		}
		tools = map[int]*anthropicToolAccum{}
		return nil
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		var event struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message *struct {
				Model string `json:"model"`
				Usage *struct {
					InputTokens int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			ContentBlock *struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta *struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Usage *struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			continue
		}
		if event.Error != nil {
			return fmt.Errorf("AI provider stream error: %s", sanitizeProviderMessage(event.Error.Message, p.cfg.APIKey))
		}
		switch event.Type {
		case "message_start":
			if event.Message != nil {
				if event.Message.Model != "" {
					model = event.Message.Model
				}
				if event.Message.Usage != nil {
					inputTokens = event.Message.Usage.InputTokens
				}
			}
		case "content_block_start":
			if event.ContentBlock != nil && event.ContentBlock.Type == "tool_use" {
				tools[event.Index] = &anthropicToolAccum{id: event.ContentBlock.ID, name: event.ContentBlock.Name}
			}
		case "content_block_delta":
			if event.Delta != nil {
				if event.Delta.Type == "text_delta" && event.Delta.Text != "" {
					if err := emit(StreamEvent{Type: EventDelta, Text: event.Delta.Text, Model: model}); err != nil {
						return err
					}
				}
				if event.Delta.Type == "input_json_delta" {
					if acc := tools[event.Index]; acc != nil {
						acc.args.WriteString(event.Delta.PartialJSON)
					}
				}
			}
		case "content_block_stop":
			if acc, ok := tools[event.Index]; ok && acc != nil {
				args := strings.TrimSpace(acc.args.String())
				if args == "" {
					args = "{}"
				}
				call := &ToolCall{ID: acc.id, Name: acc.name, Arguments: json.RawMessage(args)}
				delete(tools, event.Index)
				if err := emit(StreamEvent{Type: EventToolCall, ToolCall: call}); err != nil {
					return err
				}
			}
		case "message_delta":
			if event.Usage != nil {
				if event.Usage.InputTokens > 0 {
					inputTokens = event.Usage.InputTokens
				}
				outputTokens = event.Usage.OutputTokens
			}
			if event.Delta != nil && event.Delta.StopReason != "" {
				finishReason = event.Delta.StopReason
			}
		case "message_stop":
			if err := emitTools(); err != nil {
				return err
			}
			if err := emit(StreamEvent{Type: EventUsage, Usage: &Usage{InputTokens: inputTokens, OutputTokens: outputTokens, TotalTokens: inputTokens + outputTokens}}); err != nil {
				return err
			}
			if err := emit(StreamEvent{Type: EventDone, Model: model, FinishReason: finishReason}); err != nil {
				return err
			}
			doneEmitted = true
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("AI provider stream read failed: %w", err)
	}
	if !doneEmitted {
		if err := emitTools(); err != nil {
			return err
		}
		if err := emit(StreamEvent{Type: EventUsage, Usage: &Usage{InputTokens: inputTokens, OutputTokens: outputTokens, TotalTokens: inputTokens + outputTokens}}); err != nil {
			return err
		}
		if err := emit(StreamEvent{Type: EventDone, Model: model, FinishReason: finishReason}); err != nil {
			return err
		}
	}
	return nil
}

func (p *anthropicProvider) emitNonStreamJSON(body io.Reader, emit func(StreamEvent) error) error {
	var response struct {
		Model   string `json:"model"`
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      *struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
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
	for _, block := range response.Content {
		switch block.Type {
		case "text":
			if block.Text != "" {
				if err := emit(StreamEvent{Type: EventDelta, Text: block.Text, Model: response.Model}); err != nil {
					return err
				}
			}
		case "tool_use":
			args := strings.TrimSpace(string(block.Input))
			if args == "" {
				args = "{}"
			}
			if err := emit(StreamEvent{Type: EventToolCall, ToolCall: &ToolCall{ID: block.ID, Name: block.Name, Arguments: json.RawMessage(args)}}); err != nil {
				return err
			}
		}
	}
	if response.Usage != nil {
		if err := emit(StreamEvent{Type: EventUsage, Usage: &Usage{InputTokens: response.Usage.InputTokens, OutputTokens: response.Usage.OutputTokens, TotalTokens: response.Usage.InputTokens + response.Usage.OutputTokens}}); err != nil {
			return err
		}
	}
	return emit(StreamEvent{Type: EventDone, Model: response.Model, FinishReason: response.StopReason})
}

func (p *anthropicProvider) TestConnection(ctx context.Context) (string, error) {
	req := ChatRequest{
		Messages:  []ChatMessage{{Role: "user", Content: "ping"}},
		MaxTokens: 16,
		Stream:    false,
	}
	resp, err := p.do(ctx, req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var result struct {
		Model string `json:"model"`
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
	if result.Model == "" {
		return p.cfg.Model, nil
	}
	return result.Model, nil
}
