package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeViman serves canned API answers.
func fakeViman(t *testing.T, dockerUp bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	j := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	mux.HandleFunc("GET /api/v1/platform", func(w http.ResponseWriter, r *http.Request) {
		rt := map[string]any{"enabled": true, "reachable": dockerUp}
		if !dockerUp {
			rt["error"] = "pipe not found"
		}
		j(w, map[string]any{"baseDomain": "arjit.space", "runtime": rt,
			"proxy": map[string]any{"enabled": true, "reachable": true}, "github": map[string]any{"enabled": true, "reachable": true},
			"webhooks": map[string]any{"enabled": false}})
	})
	mux.HandleFunc("GET /api/v1/repositories", func(w http.ResponseWriter, r *http.Request) {
		j(w, []any{map[string]any{"fullName": "me/shop", "cloneUrl": "https://github.com/me/shop.git", "defaultBranch": "main"}})
	})
	mux.HandleFunc("GET /api/v1/apps", func(w http.ResponseWriter, r *http.Request) {
		j(w, []any{map[string]any{"name": "shop", "repo": "me/shop", "cloneUrl": "https://github.com/me/shop.git", "branch": "main",
			"subdomain": "shop", "domain": "shop.arjit.space", "status": "live", "containerPort": "3000", "liveDeploymentId": "d2"}})
	})
	mux.HandleFunc("POST /api/v1/deploy", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		// The existing app's settings must be reused.
		if req["name"] != "shop" || req["cloneUrl"] != "https://github.com/me/shop.git" || req["containerPort"] != "3000" {
			http.Error(w, `{"error":"unexpected request"}`, http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		j(w, map[string]any{"id": "d3", "app": "shop", "domain": "shop.arjit.space", "status": "queued"})
	})
	mux.HandleFunc("GET /api/v1/deployments/d3", func(w http.ResponseWriter, r *http.Request) {
		j(w, map[string]any{"id": "d3", "app": "shop", "branch": "main", "commit": "abc1234", "status": "failed", "trigger": "manual",
			"error": "the new container stopped during the health check: Error: Cannot find module 'express'",
			"logs": []any{
				map[string]any{"step": "build", "level": "success", "text": "Image shop:d3 built"},
				map[string]any{"step": "start", "level": "error", "text": "the new container stopped during the health check"},
				map[string]any{"step": "start", "level": "warn", "text": "The site was not touched: it is still serving the previous version."},
			}})
	})
	mux.HandleFunc("GET /api/v1/apps/shop/deployments", func(w http.ResponseWriter, r *http.Request) {
		j(w, []any{
			map[string]any{"id": "d3", "status": "failed", "image": "shop:d3"},
			map[string]any{"id": "d2", "status": "live", "image": "shop:d2"},
			map[string]any{"id": "d1", "status": "live", "image": "shop:d1", "commit": "1111111"},
		})
	})
	mux.HandleFunc("POST /api/v1/apps/shop/rollback", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.WriteHeader(http.StatusAccepted)
		j(w, map[string]any{"id": "d4", "app": "shop", "commit": req["deploymentId"]})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// session sends JSON-RPC lines and returns the responses by id.
func session(t *testing.T, api string, lines ...string) map[string]map[string]any {
	t.Helper()
	tools := NewTools(api)
	tools.Poll = 10 * time.Millisecond
	var out bytes.Buffer
	if err := NewServer(tools, &out).Serve(strings.NewReader(strings.Join(lines, "\n") + "\n")); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("stdout must carry JSON only, got %q", l)
		}
		got[string(mustJSON(m["id"]))] = m
	}
	return got
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func call(id int, tool string, args string) string {
	return `{"jsonrpc":"2.0","id":` + itoa(id) + `,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func toolText(t *testing.T, m map[string]any) (string, bool) {
	t.Helper()
	res, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", m)
	}
	content := res["content"].([]any)[0].(map[string]any)
	return content["text"].(string), res["isError"].(bool)
}

func TestHandshakeAndToolList(t *testing.T) {
	api := fakeViman(t, true)
	got := session(t, api.URL,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`,
		`not json`,
	)
	if len(got) != 5 { // 4 answers + 1 parse error; the notification gets none
		t.Fatalf("got %d responses: %v", len(got), got)
	}
	init := got["1"]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-03-26" || init["serverInfo"].(map[string]any)["name"] != "viman" {
		t.Fatalf("initialize = %v", init)
	}
	tools := got["2"]["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 9 {
		t.Fatalf("want 9 tools, got %d", len(tools))
	}
	for _, x := range tools {
		tool := x.(map[string]any)
		if tool["description"] == "" || tool["inputSchema"].(map[string]any)["type"] != "object" {
			t.Errorf("tool %v lacks description or schema", tool["name"])
		}
	}
	if got["4"]["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Errorf("unknown method: %v", got["4"])
	}
	if got["null"]["error"].(map[string]any)["code"].(float64) != -32700 {
		t.Errorf("bad JSON: %v", got["null"])
	}
}

func TestStatusExplainsWhatIsBrokenAndTheFix(t *testing.T) {
	got := session(t, fakeViman(t, false).URL, call(1, "viman_status", `{}`))
	text, isErr := toolText(t, got["1"])
	for _, want := range []string{"RESULT: FAILED", "✗ Docker not reachable: pipe not found", "✓ Caddy reachable", "HOW TO CHECK", "Start Docker Desktop"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if !isErr {
		t.Error("a broken component must set isError")
	}

	got = session(t, fakeViman(t, true).URL, call(1, "viman_status", `{}`))
	if text, isErr := toolText(t, got["1"]); isErr || !strings.HasPrefix(text, "RESULT: OK") {
		t.Errorf("healthy status:\n%s", text)
	}
}

func TestDeployThenFailedStatusPointsAtTheStep(t *testing.T) {
	api := fakeViman(t, true)
	got := session(t, api.URL,
		call(1, "viman_deploy", `{"repo":"me/shop"}`),
		call(2, "viman_deployment_status", `{"deployment_id":"d3","wait_seconds":1}`),
	)
	text, isErr := toolText(t, got["1"])
	if isErr || !strings.Contains(text, "RESULT: IN PROGRESS") || !strings.Contains(text, "deployment_id=d3") {
		t.Fatalf("deploy:\n%s", text)
	}
	text, isErr = toolText(t, got["2"])
	for _, want := range []string{"RESULT: FAILED", "✓ clone", "✓ build", "✗ start + health check", "· switch traffic",
		"Cannot find module 'express'", "⚠ The site was not touched", "previous version (if any) is still live"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if !isErr {
		t.Error("failed deployment must set isError")
	}
}

func TestUnknownRepoAndRollbackDefault(t *testing.T) {
	api := fakeViman(t, true)
	got := session(t, api.URL,
		call(1, "viman_deploy", `{"repo":"me/unknown"}`),
		call(2, "viman_rollback", `{"app":"shop"}`),
		call(3, "viman_nope", `{}`),
	)
	if text, isErr := toolText(t, got["1"]); !isErr || !strings.Contains(text, "not visible to the Viman GitHub App") {
		t.Errorf("unknown repo:\n%s", text)
	}
	// Default rollback target: the newest earlier live version (d1), not the current d2.
	if text, _ := toolText(t, got["2"]); !strings.Contains(text, "back to deployment d1") {
		t.Errorf("rollback:\n%s", text)
	}
	if got["3"]["error"] == nil {
		t.Error("unknown tool must be a protocol error")
	}
}

func TestBackendDownIsExplained(t *testing.T) {
	got := session(t, "http://127.0.0.1:1", call(1, "viman_list_apps", `{}`))
	text, isErr := toolText(t, got["1"])
	if !isErr || !strings.Contains(text, "not reachable") || !strings.Contains(text, "go run ./cmd/server") || !strings.Contains(text, "VIMAN_URL") {
		t.Errorf("backend down:\n%s", text)
	}
}

func TestTokenIsSentAndMissingTokenIsExplained(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer vmn_good" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"login required"}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	tools := NewTools(srv.URL)
	text, failed, _ := tools.Call("viman_list_apps", nil)
	if !failed || !strings.Contains(text, "VIMAN_TOKEN") || !strings.Contains(text, "Settings → API tokens") {
		t.Errorf("missing token:\n%s", text)
	}
	tools.Token = "vmn_good"
	if text, failed, _ := tools.Call("viman_list_apps", nil); failed {
		t.Errorf("with token:\n%s", text)
	}
}
