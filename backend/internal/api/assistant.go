package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ARZU-V/viman/internal/assistant"
)

// SetAssistant enables the dashboard chat.
func (h *Handlers) SetAssistant(r *assistant.Runner) { h.assistant = r }

// AssistantInfo says whether the chat is available.
func (h *Handlers) AssistantInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":      h.assistant != nil,
		"providers":    []string{assistant.Anthropic, assistant.OpenAI},
		"defaultModel": assistant.DefaultAnthropicModel,
	})
}

// AssistantModels lists the models the given key can use. POST, so the key
// travels in the body rather than the URL.
func (h *Handlers) AssistantModels(w http.ResponseWriter, r *http.Request) {
	if h.assistant == nil {
		writeError(w, http.StatusServiceUnavailable, "the assistant is not enabled")
		return
	}
	var c assistant.Conn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	models, err := h.assistant.ListModels(r.Context(), c)
	if err != nil {
		writeError(w, http.StatusBadGateway, userMessage(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}

func userMessage(err error) string {
	msg := err.Error()
	if errors.Is(err, assistant.ErrBadRequest) {
		msg = strings.TrimPrefix(msg, assistant.ErrBadRequest.Error()+": ")
	}
	return msg
}

// AssistantChat runs one chat turn and streams NDJSON events:
// {"type":"tool"|"text"|"error"|"done", ...}.
//
// The provider, base URL, model and API key come in the body with every request. It is passed to the
// Anthropic client for this request only: never stored, never logged.
func (h *Handlers) AssistantChat(w http.ResponseWriter, r *http.Request) {
	if h.assistant == nil {
		writeError(w, http.StatusServiceUnavailable, "the assistant is not enabled")
		return
	}
	var body struct {
		assistant.Conn
		Messages []assistant.Turn `json:"messages"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	// A turn may wait on a deployment; let it run past the server's write timeout.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Minute))

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	emit := func(e assistant.Event) {
		_ = enc.Encode(e)
		_ = rc.Flush()
	}

	err := h.assistant.Run(r.Context(), assistant.Request{Conn: body.Conn, History: body.Messages}, emit)
	if err != nil && !errors.Is(err, context.Canceled) {
		emit(assistant.Event{Type: "error", Text: userMessage(err)})
	}
	emit(assistant.Event{Type: "done"})
}
