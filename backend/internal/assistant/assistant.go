// Package assistant is the dashboard's chat helper ("Astro"): an AI model
// operates Viman through the same tools as the MCP server (internal/mcp).
//
// It is provider-neutral. Two adapters cover most of the market:
//   - "anthropic": Claude, through the official Anthropic Go SDK
//   - "openai":    any OpenAI-compatible Chat Completions API (OpenAI, Google
//     Gemini, Groq, OpenRouter, Mistral, local Ollama / LM Studio, …), chosen
//     by base URL
//
// Bring your own key: the browser sends the user's key with every request. It
// is used for that request only and never stored or logged.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/ARZU-V/viman/internal/mcp"
)

const (
	maxSteps     = 12   // model calls per user message
	maxChatWait  = 60   // seconds viman_deployment_status may block per call
	maxHistory   = 40   // turns of history kept
	maxTurnBytes = 8000 // per history message
)

const systemPrompt = `You are Viman's built-in assistant, shown as a small astronaut called Astro in the corner of the Viman dashboard.
Viman deploys GitHub repositories as Docker containers on this machine, routed by Caddy to https://<subdomain>.<base domain>, with zero-downtime swaps and rollbacks.

Use the viman_* tools to look things up and act; never guess app names, repos or deployment ids.
Before viman_deploy, viman_rollback or viman_stop_app, make sure the user asked for that action on that app; if it is unclear, ask first.
After starting a deploy or rollback, follow it with viman_deployment_status (wait_seconds up to 60).
Tool answers start with RESULT: and end with HOW TO CHECK. Tell the user plainly what worked, what failed and why, and how to check, in a few short lines or bullets. No long essays.`

// Providers the chat supports.
const (
	Anthropic = "anthropic"
	OpenAI    = "openai" // any OpenAI-compatible API
)

// Turn is one message of the visible conversation.
type Turn struct {
	Role string `json:"role"` // "user" or "assistant"
	Text string `json:"text"`
}

// Event is streamed to the browser while the assistant works.
type Event struct {
	Type   string `json:"type"` // "tool", "text", "error", "done"
	Text   string `json:"text,omitempty"`
	Tool   string `json:"tool,omitempty"`
	Failed bool   `json:"failed,omitempty"`
}

// Conn says which provider to talk to, as whom.
type Conn struct {
	Provider string `json:"provider"` // "anthropic" (default) or "openai"
	BaseURL  string `json:"baseUrl"`  // required for "openai"; optional override for "anthropic"
	APIKey   string `json:"apiKey"`   // may be empty for local servers such as Ollama
	Model    string `json:"model"`
}

// Request is one chat call.
type Request struct {
	Conn
	History []Turn // ends with the new user message
}

// Runner holds what a chat needs besides the request.
type Runner struct {
	Tools *mcp.Tools
	HTTP  *http.Client // for OpenAI-compatible APIs
	// Extra Anthropic SDK options (tests point it at a fake server).
	AnthropicOptions []option.RequestOption
}

// ErrBadRequest marks problems the user can fix (shown as-is).
var ErrBadRequest = errors.New("bad request")

func badf(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrBadRequest, fmt.Sprintf(format, a...))
}

/* ---------------- provider-neutral loop ---------------- */

type toolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

type toolResult struct {
	ID     string
	Name   string
	Text   string
	Failed bool
}

// reply is one model response.
type reply struct {
	Texts []string
	Calls []toolCall
	Stop  string // "", "refusal" or "max_tokens"
}

// session keeps the conversation in the provider's own format, so anything
// the provider needs replayed (such as Claude's thinking blocks) survives.
type session interface {
	step(ctx context.Context) (reply, error)
	addResults(results []toolResult)
}

type toolDef struct {
	Name        string
	Description string
	Schema      map[string]any // JSON Schema of the input object
}

func tools() []toolDef {
	var out []toolDef
	for _, t := range mcp.ToolList() {
		s, _ := t["inputSchema"].(map[string]any)
		out = append(out, toolDef{Name: t["name"].(string), Description: t["description"].(string), Schema: s})
	}
	return out
}

func (r *Runner) open(c Conn, turns []Turn) (session, error) {
	switch c.provider() {
	case Anthropic:
		return r.newAnthropic(c, turns)
	case OpenAI:
		return r.newOpenAI(c, turns)
	}
	return nil, badf("unknown provider %q (use anthropic or openai)", c.Provider)
}

// Run answers the last user message, calling tools as needed, and reports
// progress through emit.
func (r *Runner) Run(ctx context.Context, req Request, emit func(Event)) error {
	turns, err := clean(req.History)
	if err != nil {
		return err
	}
	s, err := r.open(req.Conn, turns)
	if err != nil {
		return err
	}
	for step := 0; step < maxSteps; step++ {
		rep, err := s.step(ctx)
		if err != nil {
			return err
		}
		for _, t := range rep.Texts {
			if strings.TrimSpace(t) != "" {
				emit(Event{Type: "text", Text: t})
			}
		}
		switch rep.Stop {
		case "refusal":
			emit(Event{Type: "error", Text: "The model declined to answer that request."})
			return nil
		case "max_tokens":
			emit(Event{Type: "error", Text: "The answer was cut off (too long). Ask for a shorter answer."})
			return nil
		}
		if len(rep.Calls) == 0 {
			return nil
		}
		results := make([]toolResult, 0, len(rep.Calls))
		for _, c := range rep.Calls {
			text, failed := r.call(c.Name, c.Input)
			emit(Event{Type: "tool", Tool: c.Name, Failed: failed})
			results = append(results, toolResult{ID: c.ID, Name: c.Name, Text: text, Failed: failed})
		}
		s.addResults(results)
	}
	emit(Event{Type: "error", Text: fmt.Sprintf("Stopped after %d steps without a final answer. Ask again, more specifically.", maxSteps)})
	return nil
}

// ListModels asks the provider which models this key can use.
func (r *Runner) ListModels(ctx context.Context, c Conn) ([]string, error) {
	switch c.provider() {
	case Anthropic:
		return r.anthropicModels(ctx, c)
	case OpenAI:
		return r.openAIModels(ctx, c)
	}
	return nil, badf("unknown provider %q", c.Provider)
}

// call runs one Viman tool. Long waits are capped so a chat answer comes back
// within a minute or so; the model can call again to keep following.
func (r *Runner) call(name string, input json.RawMessage) (string, bool) {
	if name == "viman_deployment_status" {
		var a map[string]any
		if json.Unmarshal(input, &a) == nil {
			if w, ok := a["wait_seconds"].(float64); ok && w > maxChatWait {
				a["wait_seconds"] = maxChatWait
				input, _ = json.Marshal(a)
			}
		}
	}
	text, failed, known := r.Tools.Call(name, input)
	if !known {
		return "Unknown tool " + name, true
	}
	return text, failed
}

/* ---------------- helpers ---------------- */

func (c Conn) provider() string {
	p := strings.ToLower(strings.TrimSpace(c.Provider))
	if p == "" {
		return Anthropic
	}
	return p
}

func (c Conn) key() string { return strings.TrimSpace(c.APIKey) }

// baseURL validates a user-supplied API base URL.
func (c Conn) baseURL() (string, error) {
	u, err := url.Parse(strings.TrimSpace(c.BaseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", badf("the API base URL must look like https://api.example.com/v1")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func (r *Runner) httpClient() *http.Client {
	if r.HTTP != nil {
		return r.HTTP
	}
	return &http.Client{Timeout: 3 * time.Minute}
}

// clean makes the history start with the user, alternate roles, and end with
// the new user message.
func clean(turns []Turn) ([]Turn, error) {
	if len(turns) > maxHistory {
		turns = turns[len(turns)-maxHistory:]
	}
	var out []Turn
	for _, t := range turns {
		text := strings.TrimSpace(t.Text)
		if len(text) > maxTurnBytes {
			text = text[:maxTurnBytes]
		}
		role := "user"
		if t.Role == "assistant" {
			role = "assistant"
		}
		if text == "" || (len(out) == 0 && role != "user") {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Text += "\n\n" + text
			continue
		}
		out = append(out, Turn{Role: role, Text: text})
	}
	if len(out) == 0 || out[len(out)-1].Role != "user" {
		return nil, badf("the last message must be from the user")
	}
	return out, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// explainStatus turns a provider's HTTP error into a sentence the user can act on.
func explainStatus(provider string, code int, msg string) error {
	msg = firstLine(msg)
	switch code {
	case 401:
		return badf("%s rejected the API key (401). Check the key in the chat settings", provider)
	case 402:
		return badf("%s says the account has no credit left (402): %s", provider, msg)
	case 403:
		return badf("this key may not use that model (403): %s", msg)
	case 404:
		return badf("not found (404): check the model name and base URL. %s", msg)
	case 429:
		return fmt.Errorf("rate limited or out of quota at %s (429): %s", provider, msg)
	case 529, 503:
		return fmt.Errorf("%s is overloaded right now (%d). Try again shortly", provider, code)
	}
	if code == 400 && strings.Contains(strings.ToLower(msg), "api key") { // Gemini says 400
		return badf("%s rejected the API key: %s. Check the key in the chat settings", provider, msg)
	}
	if code == 400 && strings.Contains(strings.ToLower(msg), "credit") {
		return badf("%s says the account has no credit left: %s", provider, msg)
	}
	return fmt.Errorf("%s API error %d: %s", provider, code, msg)
}

func unreachable(provider string, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	return fmt.Errorf("could not reach %s: %s. Check the base URL and this machine's internet connection (or that the local model server is running)", provider, strings.TrimRight(err.Error(), "."))
}
