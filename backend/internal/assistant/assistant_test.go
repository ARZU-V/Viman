package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/ARZU-V/viman/internal/mcp"
)

// recorder serves canned answers in order and keeps the request bodies.
type recorder struct {
	mu   sync.Mutex
	seen []map[string]any
	auth []string
}

func (rc *recorder) server(t *testing.T, routes map[string][]string, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		rc.mu.Lock()
		rc.seen = append(rc.seen, req)
		rc.auth = append(rc.auth, r.Header.Get("Authorization")+r.Header.Get("X-Api-Key"))
		answers := routes[r.Method+" "+r.URL.Path]
		n := len(rc.seen) - 1 // the nth call gets the nth answer
		rc.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if status != 200 {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":{"type":"authentication_error","message":"invalid api key"}}`)
			return
		}
		if len(answers) == 0 {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		if n >= len(answers) {
			n = len(answers) - 1
		}
		_, _ = io.WriteString(w, answers[n])
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fakeViman(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[{"name":"shop","status":"live","domain":"shop.arjit.space","branch":"main"}]`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newRunner(t *testing.T, anthropicURL string) *Runner {
	r := &Runner{Tools: mcp.NewTools(fakeViman(t).URL)}
	if anthropicURL != "" {
		r.AnthropicOptions = []option.RequestOption{option.WithBaseURL(anthropicURL), option.WithMaxRetries(0)}
	}
	return r
}

func run(r *Runner, c Conn, turns ...Turn) ([]Event, error) {
	var events []Event
	err := r.Run(context.Background(), Request{Conn: c, History: turns}, func(e Event) { events = append(events, e) })
	return events, err
}

var wantEvents = []Event{{Type: "text", Text: "Checking."}, {Type: "tool", Tool: "viman_list_apps"}, {Type: "text", Text: "You have one app: shop, live."}}

func checkEvents(t *testing.T, got []Event) {
	t.Helper()
	if len(got) != len(wantEvents) {
		t.Fatalf("events = %+v", got)
	}
	for i := range wantEvents {
		if got[i] != wantEvents[i] {
			t.Errorf("event %d = %+v, want %+v", i, got[i], wantEvents[i])
		}
	}
}

func TestAnthropicToolLoop(t *testing.T) {
	var rc recorder
	srv := rc.server(t, map[string][]string{"POST /v1/messages": {
		`{"id":"m1","type":"message","role":"assistant","model":"claude-opus-5-5","stop_reason":"tool_use",
			"content":[{"type":"text","text":"Checking."},{"type":"tool_use","id":"tu1","name":"viman_list_apps","input":{}}],
			"usage":{"input_tokens":1,"output_tokens":1}}`,
		`{"id":"m2","type":"message","role":"assistant","model":"claude-opus-5-5","stop_reason":"end_turn",
			"content":[{"type":"text","text":"You have one app: shop, live."}],"usage":{"input_tokens":1,"output_tokens":1}}`,
	}}, 200)
	events, err := run(newRunner(t, srv.URL), Conn{Provider: "anthropic", APIKey: "sk-ant-test"},
		Turn{"assistant", "Hi! I'm Astro."}, // dropped: history must start with the user
		Turn{"user", "what is deployed?"})
	if err != nil {
		t.Fatal(err)
	}
	checkEvents(t, events)

	if len(rc.seen) != 2 || !strings.Contains(rc.auth[0], "sk-ant-test") {
		t.Fatalf("calls = %d, auth = %v", len(rc.seen), rc.auth)
	}
	first := rc.seen[0]
	if first["model"] != DefaultAnthropicModel || first["fallbacks"] != "default" || len(first["tools"].([]any)) != 9 {
		t.Errorf("first request: model %v, fallbacks %v, tools %d", first["model"], first["fallbacks"], len(first["tools"].([]any)))
	}
	if msgs := first["messages"].([]any); len(msgs) != 1 {
		t.Errorf("history should start at the user turn: %v", msgs)
	}
	msgs := rc.seen[1]["messages"].([]any)
	last := msgs[len(msgs)-1].(map[string]any)["content"].([]any)[0].(map[string]any)
	if last["type"] != "tool_result" || last["tool_use_id"] != "tu1" {
		t.Errorf("tool_result = %v", last)
	}
}

func TestOpenAICompatibleToolLoop(t *testing.T) {
	var rc recorder
	srv := rc.server(t, map[string][]string{"POST /v1/chat/completions": {
		// finish_reason "stop" with tool calls, as some providers send it.
		`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Checking.",
			"tool_calls":[{"id":"c1","type":"function","function":{"name":"viman_list_apps","arguments":""}}]}}]}`,
		`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"You have one app: shop, live."}}]}`,
	}}, 200)
	events, err := run(newRunner(t, ""), Conn{Provider: "openai", BaseURL: srv.URL + "/v1/", APIKey: "k-123", Model: "some-model"},
		Turn{"user", "what is deployed?"})
	if err != nil {
		t.Fatal(err)
	}
	checkEvents(t, events)

	if rc.auth[0] != "Bearer k-123" {
		t.Errorf("auth = %q", rc.auth[0])
	}
	first := rc.seen[0]
	tools := first["tools"].([]any)
	if first["model"] != "some-model" || len(tools) != 9 || tools[0].(map[string]any)["type"] != "function" {
		t.Errorf("first request = %v", first)
	}
	if m := first["messages"].([]any)[0].(map[string]any); m["role"] != "system" {
		t.Errorf("first message should be the system prompt: %v", m)
	}
	msgs := rc.seen[1]["messages"].([]any)
	last := msgs[len(msgs)-1].(map[string]any)
	if last["role"] != "tool" || last["tool_call_id"] != "c1" || !strings.Contains(last["content"].(string), "shop") {
		t.Errorf("tool message = %v", last)
	}
}

func TestListModels(t *testing.T) {
	var rc recorder
	srv := rc.server(t, map[string][]string{
		"GET /v1/models": {`{"object":"list","data":[{"id":"zeta"},{"id":"alpha"}]}`},
	}, 200)
	ids, err := newRunner(t, "").ListModels(context.Background(), Conn{Provider: "openai", BaseURL: srv.URL + "/v1"})
	if err != nil || strings.Join(ids, ",") != "alpha,zeta" {
		t.Errorf("openai models = %v, %v", ids, err)
	}
	if rc.auth[0] != "" {
		t.Errorf("no key given, but sent auth %q", rc.auth[0])
	}

	var rc2 recorder
	srv2 := rc2.server(t, map[string][]string{
		"GET /v1/models": {`{"data":[{"id":"claude-sonnet-5-5","type":"model"},{"id":"claude-opus-5-5","type":"model"}],"has_more":false}`},
	}, 200)
	ids, err = newRunner(t, srv2.URL).ListModels(context.Background(), Conn{APIKey: "sk-ant-test"})
	if err != nil || len(ids) != 2 || ids[0] != DefaultAnthropicModel {
		t.Errorf("anthropic models = %v, %v", ids, err)
	}
}

func TestErrorsAreExplained(t *testing.T) {
	r := newRunner(t, "")
	cases := []struct {
		conn Conn
		want string
	}{
		{Conn{Provider: "anthropic"}, "starts with sk-ant-"},
		{Conn{Provider: "openai", Model: "m"}, "base URL must look like"},
		{Conn{Provider: "openai", BaseURL: "https://x.test/v1"}, "pick a model"},
		{Conn{Provider: "nope"}, "unknown provider"},
	}
	for _, c := range cases {
		_, err := run(r, c.conn, Turn{"user", "hi"})
		if !errors.Is(err, ErrBadRequest) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.conn, err)
		}
	}

	var rc recorder
	srv := rc.server(t, nil, 401)
	_, err := run(r, Conn{Provider: "openai", BaseURL: srv.URL, Model: "m", APIKey: "bad"}, Turn{"user", "hi"})
	if err == nil || !strings.Contains(err.Error(), "rejected the API key (401)") {
		t.Errorf("401: %v", err)
	}
	_, err = run(r, Conn{Provider: "openai", BaseURL: "http://127.0.0.1:1/v1", Model: "m"}, Turn{"user", "hi"})
	if err == nil || !strings.Contains(err.Error(), "could not reach") {
		t.Errorf("unreachable: %v", err)
	}

	if got := errorMessage([]byte(`[{"error":{"code":400,"message":"API key not valid"}}]`)); got != "API key not valid" {
		t.Errorf("gemini-style error = %q", got)
	}
	if got := errorMessage([]byte(`{"error":"model not found"}`)); got != "model not found" {
		t.Errorf("string error = %q", got)
	}
}
