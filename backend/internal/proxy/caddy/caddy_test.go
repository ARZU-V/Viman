package caddy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// fakeCaddy mimics the two admin endpoints Viman uses.
type fakeCaddy struct {
	mu  sync.Mutex
	cfg json.RawMessage
}

func (f *fakeCaddy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/config/":
		if f.cfg == nil {
			_, _ = w.Write([]byte("null\n"))
			return
		}
		_, _ = w.Write(f.cfg)
	case r.Method == http.MethodPost && r.URL.Path == "/load":
		f.cfg, _ = io.ReadAll(r.Body)
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
	}
}

func (f *fakeCaddy) routes(t *testing.T) []map[string]any {
	t.Helper()
	var cfg struct {
		Apps struct {
			HTTP struct {
				Servers map[string]struct {
					Listen []string         `json:"listen"`
					Routes []map[string]any `json:"routes"`
				} `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(f.cfg, &cfg); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return cfg.Apps.HTTP.Servers["viman"].Routes
}

func TestAddReplaceRemoveRoute(t *testing.T) {
	fake := &fakeCaddy{}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	c := New(srv.URL, ":80")
	ctx := context.Background()

	if err := c.AddRoute(ctx, "app.arjit.space", "127.0.0.1:49153"); err != nil {
		t.Fatal(err)
	}
	if err := c.AddRoute(ctx, "api.arjit.space", "127.0.0.1:49154"); err != nil {
		t.Fatal(err)
	}
	// Redeploy: same domain, new port. Must replace, not duplicate.
	if err := c.AddRoute(ctx, "app.arjit.space", "127.0.0.1:50000"); err != nil {
		t.Fatal(err)
	}

	routes := fake.routes(t)
	if len(routes) != 2 {
		t.Fatalf("want 2 routes, got %d: %v", len(routes), routes)
	}
	last := routes[1]
	if last["@id"] != "viman-app-arjit-space" {
		t.Errorf("unexpected id %v", last["@id"])
	}
	dial := last["handle"].([]any)[0].(map[string]any)["upstreams"].([]any)[0].(map[string]any)["dial"]
	if dial != "127.0.0.1:50000" {
		t.Errorf("dial = %v, want new port", dial)
	}

	if err := c.RemoveRoute(ctx, "app.arjit.space"); err != nil {
		t.Fatal(err)
	}
	if routes := fake.routes(t); len(routes) != 1 || routes[0]["@id"] != "viman-api-arjit-space" {
		t.Fatalf("after remove: %v", routes)
	}
}

func TestPreservesOtherConfig(t *testing.T) {
	fake := &fakeCaddy{cfg: json.RawMessage(`{"apps":{"http":{"servers":{"other":{"listen":[":8080"]}}}},"logging":{"x":1}}`)}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	if err := New(srv.URL, ":80").AddRoute(context.Background(), "a.arjit.space", "127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	_ = json.Unmarshal(fake.cfg, &cfg)
	servers := cfg["apps"].(map[string]any)["http"].(map[string]any)["servers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Error("existing server was dropped")
	}
	if _, ok := cfg["logging"]; !ok {
		t.Error("existing top-level config was dropped")
	}
}

func TestUnreachable(t *testing.T) {
	c := New("http://127.0.0.1:1", ":80")
	if err := c.Ping(context.Background()); err == nil {
		t.Fatal("expected error for unreachable admin API")
	}
}

// A Caddyfile-started Caddy already has "srv0" on :80; Viman must join it,
// ahead of its catch-all route, instead of adding a second :80 server.
func TestJoinsExistingServerOnSamePort(t *testing.T) {
	fake := &fakeCaddy{cfg: json.RawMessage(`{"apps":{"http":{"servers":{"srv0":{"listen":[":80"],"routes":[{"handle":[{"handler":"subroute"}],"terminal":true}]}}}}}`)}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	if err := New(srv.URL, ":80").AddRoute(context.Background(), "a.arjit.space", "127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Apps struct {
			HTTP struct {
				Servers map[string]struct {
					Routes []map[string]any `json:"routes"`
				} `json:"servers"`
			} `json:"http"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(fake.cfg, &cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Apps.HTTP.Servers["viman"]; ok {
		t.Fatal("created a second server on :80")
	}
	routes := cfg.Apps.HTTP.Servers["srv0"].Routes
	if len(routes) != 2 || routes[0]["@id"] != "viman-a-arjit-space" {
		t.Fatalf("viman route not first in srv0: %v", routes)
	}
}
