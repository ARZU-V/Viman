package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

// OpenAI-compatible Chat Completions (POST {base}/chat/completions), which
// OpenAI, Google Gemini, Groq, OpenRouter, Mistral, DeepSeek, Ollama, LM
// Studio, vLLM and others all serve. Plain HTTP, no SDK: one wire format for
// every one of them.

type oaMessage struct {
	Role       string       `json:"role"`
	Content    *string      `json:"content"`
	ToolCalls  []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

type oaToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"` // a JSON document, as a string
	} `json:"function"`
}

type oaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type openAISession struct {
	r     *Runner
	base  string
	key   string
	model string
	tools []oaTool
	msgs  []oaMessage
}

func text(s string) *string { return &s }

func (r *Runner) newOpenAI(c Conn, turns []Turn) (session, error) {
	base, err := c.baseURL()
	if err != nil {
		return nil, err
	}
	model := strings.TrimSpace(c.Model)
	if model == "" {
		return nil, badf("pick a model in the chat settings (Load models lists what this key can use)")
	}
	s := &openAISession{r: r, base: base, key: c.key(), model: model}
	for _, t := range tools() {
		var tool oaTool
		tool.Type = "function"
		tool.Function.Name, tool.Function.Description, tool.Function.Parameters = t.Name, t.Description, t.Schema
		s.tools = append(s.tools, tool)
	}
	s.msgs = append(s.msgs, oaMessage{Role: "system", Content: text(systemPrompt)})
	for _, t := range turns {
		s.msgs = append(s.msgs, oaMessage{Role: t.Role, Content: text(t.Text)})
	}
	return s, nil
}

func (s *openAISession) step(ctx context.Context) (reply, error) {
	body := map[string]any{"model": s.model, "messages": s.msgs, "tools": s.tools}
	var resp struct {
		Choices []struct {
			Message      oaMessage `json:"message"`
			FinishReason string    `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := s.r.oaDo(ctx, http.MethodPost, s.base+"/chat/completions", s.key, body, &resp); err != nil {
		return reply{}, err
	}
	if len(resp.Choices) == 0 {
		return reply{}, fmt.Errorf("the model returned no answer (empty choices)")
	}
	msg := resp.Choices[0].Message
	msg.Role = "assistant"
	if msg.Content == nil && len(msg.ToolCalls) == 0 {
		msg.Content = text("")
	}
	s.msgs = append(s.msgs, msg)

	var rep reply
	if msg.Content != nil {
		rep.Texts = append(rep.Texts, *msg.Content)
	}
	// Decide by the tool calls present, not finish_reason: some providers
	// answer "stop" even when they call tools.
	for i, tc := range msg.ToolCalls {
		args := strings.TrimSpace(tc.Function.Arguments)
		if args == "" {
			args = "{}"
		}
		if tc.ID == "" { // a few local servers leave it out
			tc.ID = fmt.Sprintf("call_%d_%d", len(s.msgs), i)
			s.msgs[len(s.msgs)-1].ToolCalls[i].ID = tc.ID
		}
		rep.Calls = append(rep.Calls, toolCall{ID: tc.ID, Name: tc.Function.Name, Input: json.RawMessage(args)})
	}
	switch resp.Choices[0].FinishReason {
	case "content_filter":
		rep.Stop, rep.Calls = "refusal", nil
	case "length":
		if len(rep.Calls) == 0 {
			rep.Stop = "max_tokens"
		}
	}
	return rep, nil
}

func (s *openAISession) addResults(results []toolResult) {
	for _, r := range results {
		s.msgs = append(s.msgs, oaMessage{Role: "tool", ToolCallID: r.ID, Content: text(r.Text)})
	}
}

func (r *Runner) openAIModels(ctx context.Context, c Conn) ([]string, error) {
	base, err := c.baseURL()
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := r.oaDo(ctx, http.MethodGet, base+"/models", c.key(), nil, &resp); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(resp.Data))
	for _, m := range resp.Data {
		ids = append(ids, m.ID)
	}
	sort.Strings(ids)
	return ids, nil
}

// oaDo sends one request and decodes the JSON answer, turning HTTP errors into
// explanations.
func (r *Runner) oaDo(ctx context.Context, method, url, key string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return badf("bad base URL: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := r.httpClient().Do(req)
	if err != nil {
		return unreachable(url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return explainStatus(hostOf(url), resp.StatusCode, errorMessage(data))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s answered something that is not an OpenAI-compatible response (is the base URL right?): %s", hostOf(url), firstLine(string(data)))
	}
	return nil
}

// errorMessage pulls the message out of the usual error shapes:
// {"error":{"message":…}}, {"error":"…"}, [{"error":{…}}] (Gemini).
func errorMessage(data []byte) string {
	var one struct {
		Error json.RawMessage `json:"error"`
	}
	var many []struct {
		Error json.RawMessage `json:"error"`
	}
	var raw json.RawMessage
	if json.Unmarshal(data, &one) == nil && len(one.Error) > 0 {
		raw = one.Error
	} else if json.Unmarshal(data, &many) == nil && len(many) > 0 {
		raw = many[0].Error
	}
	var obj struct {
		Message string `json:"message"`
	}
	var str string
	switch {
	case json.Unmarshal(raw, &obj) == nil && obj.Message != "":
		return obj.Message
	case json.Unmarshal(raw, &str) == nil && str != "":
		return str
	}
	return strings.TrimSpace(string(data))
}

func hostOf(u string) string {
	s := u
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	return s
}
