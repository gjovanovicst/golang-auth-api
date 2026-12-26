// Package aitest provides an offline, scripted HTTP provider for tests. It implements the
// OpenAI-compatible /chat/completions and Anthropic /messages streaming wire formats so
// provider, assistant, tool, confirmation and redaction tests do not need a real key or
// network access.
package aitest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

// ToolCall is one scripted tool call in a fake provider response.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// Response is one scripted HTTP response. Responses are consumed in order, one per request.
// Raw (when set) bypasses the SSE builder and is written verbatim; Status/Delay can be
// combined with it. Status >= 400 returns ErrorBody (or a safe default) as JSON.
type Response struct {
	Status       int
	Delay        time.Duration
	ErrorBody    string
	Raw          string
	ContentType  string
	Text         string
	ToolCalls    []ToolCall
	InputTokens  int
	OutputTokens int
	FinishReason string
	Model        string
}

// Request is one captured provider HTTP request.
type Request struct {
	Path   string
	Method string
	Header http.Header
	Body   []byte
}

// Server is a scripted httptest provider server.
type Server struct {
	server   *httptest.Server
	mu       sync.Mutex
	scripts  []Response
	requests []Request
}

// NewServer starts a fake provider. The returned server must be closed by the caller.
func NewServer(responses ...Response) *Server {
	s := &Server{scripts: append([]Response(nil), responses...)}
	s.server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

// Close stops the server.
func (s *Server) Close() { s.server.Close() }

// OpenAIBaseURL is the base URL for ai.ProviderConfig{Provider: "openai-compatible"}.
func (s *Server) OpenAIBaseURL() string { return s.server.URL + "/v1" }

// AnthropicBaseURL is the base URL for ai.ProviderConfig{Provider: "anthropic"}.
func (s *Server) AnthropicBaseURL() string { return s.server.URL + "/v1" }

// URL returns the underlying test server URL (useful for custom paths).
func (s *Server) URL() string { return s.server.URL }

// Requests returns a copy of the captured requests.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// LastRequest returns the most recent request, if any.
func (s *Server) LastRequest() *Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.requests) == 0 {
		return nil
	}
	last := s.requests[len(s.requests)-1]
	return &last
}

func (s *Server) next() (Response, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.scripts) == 0 {
		return Response{}, false
	}
	response := s.scripts[0]
	s.scripts = s.scripts[1:]
	return response, true
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	body := make([]byte, 0)
	if r.Body != nil {
		buf := make([]byte, 64*1024)
		for {
			n, err := r.Body.Read(buf)
			if n > 0 {
				body = append(body, buf[:n]...)
			}
			if err != nil {
				break
			}
		}
	}
	s.mu.Lock()
	s.requests = append(s.requests, Request{Path: r.URL.Path, Method: r.Method, Header: r.Header.Clone(), Body: append([]byte(nil), body...)})
	s.mu.Unlock()

	response, ok := s.next()
	if !ok {
		http.Error(w, `{"error":{"message":"no scripted fake provider response"}}`, http.StatusInternalServerError)
		return
	}
	if response.Delay > 0 {
		select {
		case <-time.After(response.Delay):
		case <-r.Context().Done():
			return
		}
	}
	status := response.Status
	if status == 0 {
		status = http.StatusOK
	}
	if status >= 400 {
		message := strings.TrimSpace(response.ErrorBody)
		if message == "" {
			message = "scripted provider error"
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": message}})
		return
	}
	if response.Raw != "" {
		contentType := response.ContentType
		if contentType == "" {
			contentType = "text/event-stream"
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response.Raw))
		return
	}
	var reqBody struct {
		Stream bool `json:"stream"`
	}
	_ = json.Unmarshal(body, &reqBody)
	if !reqBody.Stream {
		s.writeJSON(w, r.URL.Path, response)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	if strings.HasSuffix(r.URL.Path, "/messages") {
		s.writeAnthropicSSE(w, response)
	} else {
		s.writeOpenAISSE(w, response)
	}
}

func (s *Server) writeJSON(w http.ResponseWriter, path string, response Response) {
	model := response.Model
	if model == "" {
		model = "fake-model"
	}
	w.Header().Set("Content-Type", "application/json")
	if strings.HasSuffix(path, "/messages") {
		content := []map[string]any{}
		if response.Text != "" {
			content = append(content, map[string]any{"type": "text", "text": response.Text})
		}
		for _, call := range response.ToolCalls {
			var input any = map[string]any{}
			_ = json.Unmarshal([]byte(call.Arguments), &input)
			content = append(content, map[string]any{"type": "tool_use", "id": call.ID, "name": call.Name, "input": input})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": model, "content": content, "usage": map[string]any{"input_tokens": response.InputTokens, "output_tokens": response.OutputTokens}})
		return
	}
	message := map[string]any{"role": "assistant", "content": response.Text}
	if len(response.ToolCalls) > 0 {
		calls := make([]map[string]any, 0, len(response.ToolCalls))
		for _, call := range response.ToolCalls {
			calls = append(calls, map[string]any{"id": call.ID, "type": "function", "function": map[string]any{"name": call.Name, "arguments": call.Arguments}})
		}
		message["tool_calls"] = calls
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"model": model, "choices": []map[string]any{{"message": message, "finish_reason": response.FinishReason}},
		"usage": map[string]any{"prompt_tokens": response.InputTokens, "completion_tokens": response.OutputTokens, "total_tokens": response.InputTokens + response.OutputTokens},
	})
}

func chunkRunes(text string, size int) []string {
	if size <= 0 {
		size = 4
	}
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	out := make([]string, 0, (len(runes)+size-1)/size)
	for start := 0; start < len(runes); start += size {
		end := start + size
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, string(runes[start:end]))
	}
	return out
}

func (s *Server) writeOpenAISSE(w http.ResponseWriter, response Response) {
	model := response.Model
	if model == "" {
		model = "fake-model"
	}
	finish := response.FinishReason
	if finish == "" {
		if len(response.ToolCalls) > 0 {
			finish = "tool_calls"
		} else {
			finish = "stop"
		}
	}
	write := func(chunk map[string]any) {
		payload, _ := json.Marshal(chunk)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
	}
	for _, part := range chunkRunes(response.Text, 4) {
		write(map[string]any{"model": model, "choices": []map[string]any{{"delta": map[string]any{"content": part}}}})
	}
	for _, call := range response.ToolCalls {
		write(map[string]any{"model": model, "choices": []map[string]any{{"delta": map[string]any{"tool_calls": []map[string]any{{
			"index": 0, "id": call.ID, "type": "function",
			"function": map[string]any{"name": call.Name, "arguments": call.Arguments},
		}}}}}})
	}
	write(map[string]any{
		"model":   model,
		"choices": []map[string]any{{"delta": map[string]any{}, "finish_reason": finish}},
		"usage":   map[string]any{"prompt_tokens": response.InputTokens, "completion_tokens": response.OutputTokens, "total_tokens": response.InputTokens + response.OutputTokens},
	})
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
}

func (s *Server) writeAnthropicSSE(w http.ResponseWriter, response Response) {
	model := response.Model
	if model == "" {
		model = "fake-model"
	}
	write := func(event map[string]any) {
		eventType, _ := event["type"].(string)
		payload, _ := json.Marshal(event)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, payload)
	}
	write(map[string]any{"type": "message_start", "message": map[string]any{"model": model, "usage": map[string]any{"input_tokens": response.InputTokens}}})
	index := 0
	if response.Text != "" {
		write(map[string]any{"type": "content_block_start", "index": index, "content_block": map[string]any{"type": "text", "text": ""}})
		for _, part := range chunkRunes(response.Text, 4) {
			write(map[string]any{"type": "content_block_delta", "index": index, "delta": map[string]any{"type": "text_delta", "text": part}})
		}
		write(map[string]any{"type": "content_block_stop", "index": index})
		index++
	}
	for _, call := range response.ToolCalls {
		write(map[string]any{"type": "content_block_start", "index": index, "content_block": map[string]any{"type": "tool_use", "id": call.ID, "name": call.Name}})
		write(map[string]any{"type": "content_block_delta", "index": index, "delta": map[string]any{"type": "input_json_delta", "partial_json": call.Arguments}})
		write(map[string]any{"type": "content_block_stop", "index": index})
		index++
	}
	stopReason := response.FinishReason
	if stopReason == "" {
		if len(response.ToolCalls) > 0 {
			stopReason = "tool_use"
		} else {
			stopReason = "end_turn"
		}
	}
	write(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stopReason}, "usage": map[string]any{"output_tokens": response.OutputTokens}})
	write(map[string]any{"type": "message_stop"})
}
