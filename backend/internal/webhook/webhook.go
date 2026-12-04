// Package webhook receives GitHub webhooks.
//
// It is served on its own listener (webhooks.listen, 127.0.0.1:3001 by
// default) and published as https://hooks.<base>/github through Caddy and
// the tunnel. The dashboard API stays private: nothing else is reachable on
// this listener, and every delivery must carry a valid HMAC signature made
// with the GitHub App's webhook secret.
package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/ARZU-V/viman/internal/deploy"
)

const maxBody = 10 << 20 // GitHub caps payloads at 25 MB; pushes are far smaller

// Commenter posts the preview URL on a pull request. Optional.
type Commenter interface {
	CommentOnPR(ctx context.Context, owner, repo string, number int, body string) error
}

type Handler struct {
	secret    []byte
	deploy    *deploy.Service
	commenter Commenter
}

func New(secret string, svc *deploy.Service, c Commenter) *Handler {
	return &Handler{secret: []byte(secret), deploy: svc, commenter: c}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/github" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		http.Error(w, "payload too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}
	if !Verify(h.secret, body, r.Header.Get("X-Hub-Signature-256")) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}

	event := r.Header.Get("X-GitHub-Event")
	delivery := r.Header.Get("X-GitHub-Delivery")
	// Deploys run in the background; Deploy only validates and queues, so
	// the request context is enough here.
	var lines []string
	switch event {
	case "ping":
		lines = []string{"pong"}
	case "push":
		lines, err = h.push(r.Context(), body)
	case "pull_request":
		lines, err = h.pullRequest(r.Context(), body)
	default:
		lines = []string{"ignored event " + event}
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	log.Printf("webhook %s %s: %s", event, delivery, strings.Join(lines, "; "))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"event": event, "results": lines})
}

// Verify checks GitHub's X-Hub-Signature-256 header ("sha256=<hex HMAC>")
// in constant time. An empty secret never verifies.
func Verify(secret, body []byte, header string) bool {
	if len(secret) == 0 {
		return false
	}
	sig, ok := strings.CutPrefix(header, "sha256=")
	if !ok {
		return false
	}
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

type repoJSON struct {
	FullName string `json:"full_name"`
}

func (h *Handler) push(ctx context.Context, body []byte) ([]string, error) {
	var p struct {
		Ref        string   `json:"ref"`
		After      string   `json:"after"`
		Deleted    bool     `json:"deleted"`
		Repository repoJSON `json:"repository"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("decode push: %w", err)
	}
	branch, ok := strings.CutPrefix(p.Ref, "refs/heads/")
	if !ok || p.Deleted || strings.Trim(p.After, "0") == "" {
		return []string{"not a branch update; ignored"}, nil
	}
	return h.deploy.OnPush(ctx, deploy.PushEvent{Repo: p.Repository.FullName, Branch: branch, SHA: p.After}), nil
}

func (h *Handler) pullRequest(ctx context.Context, body []byte) ([]string, error) {
	type ref struct {
		Ref  string   `json:"ref"`
		SHA  string   `json:"sha"`
		Repo repoJSON `json:"repo"`
	}
	var p struct {
		Action      string `json:"action"`
		Number      int    `json:"number"`
		PullRequest struct {
			Head ref `json:"head"`
			Base ref `json:"base"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("decode pull_request: %w", err)
	}
	ev := deploy.PullRequestEvent{
		Action:     p.Action,
		Number:     p.Number,
		BaseRepo:   p.PullRequest.Base.Repo.FullName,
		BaseBranch: p.PullRequest.Base.Ref,
		HeadRepo:   p.PullRequest.Head.Repo.FullName,
		HeadBranch: p.PullRequest.Head.Ref,
		HeadSHA:    p.PullRequest.Head.SHA,
	}
	lines, previews := h.deploy.OnPullRequest(ctx, ev)

	// Comment the preview URL once, when the PR is opened.
	if h.commenter != nil && len(previews) > 0 && (ev.Action == "opened" || ev.Action == "reopened") {
		owner, repo, _ := strings.Cut(ev.BaseRepo, "/")
		var b strings.Builder
		b.WriteString("🚀 **Viman preview**\n\n")
		for _, pv := range previews {
			fmt.Fprintf(&b, "- `%s` → %s\n", pv.App, pv.URL)
		}
		b.WriteString("\nRebuilt on every push to this PR, removed when it closes.")
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := h.commenter.CommentOnPR(ctx, owner, repo, ev.Number, b.String()); err != nil {
				log.Printf("comment preview URL on %s#%d (needs Pull requests: write): %v", ev.BaseRepo, ev.Number, err)
			}
		}()
	}
	return lines, nil
}
