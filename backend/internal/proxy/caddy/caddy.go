// Package caddy implements proxy.Proxy by driving a running Caddy server
// through its admin API (http://localhost:2019 by default).
//
// Viman owns one Caddy HTTP server named "viman" that listens on :80 and holds
// one route per app:
//
//	{
//	  "@id": "viman-myapp-arjit-space",
//	  "match":  [{"host": ["myapp.arjit.space"]}],
//	  "handle": [{"handler": "reverse_proxy", "upstreams": [{"dial": "127.0.0.1:49153"}]}],
//	  "terminal": true
//	}
//
// TLS is not handled here: Cloudflare terminates HTTPS at its edge and the
// tunnel delivers plain HTTP to :80, so automatic HTTPS is switched off.
// Anything else in the Caddy config (other servers, other apps) is preserved.
package caddy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ARZU-V/viman/internal/proxy"
)

const serverName = "viman"

type Caddy struct {
	adminURL string
	listen   string
	http     *http.Client
	mu       sync.Mutex // serialises read-modify-write of the config
}

var _ proxy.Proxy = (*Caddy)(nil)

// New returns a client for the Caddy admin API at adminURL. listen is the
// address the "viman" server binds to, e.g. ":80".
func New(adminURL, listen string) *Caddy {
	return &Caddy{
		adminURL: strings.TrimRight(adminURL, "/"),
		listen:   listen,
		http:     &http.Client{Timeout: 10 * time.Second},
	}
}

func routeID(domain string) string {
	return "viman-" + strings.NewReplacer(".", "-", ":", "-").Replace(strings.ToLower(domain))
}

func (c *Caddy) Ping(ctx context.Context) error {
	_, err := c.getConfig(ctx)
	return err
}

func (c *Caddy) AddRoute(ctx context.Context, domain, upstream string) error {
	id := routeID(domain)
	route := map[string]any{
		"@id":   id,
		"match": []any{map[string]any{"host": []any{strings.ToLower(domain)}}},
		"handle": []any{map[string]any{
			"handler":   "reverse_proxy",
			"upstreams": []any{map[string]any{"dial": upstream}},
		}},
		"terminal": true,
	}

	return c.updateRoutes(ctx, func(routes []any) []any {
		return append(withoutRoute(routes, id), route)
	})
}

func (c *Caddy) RemoveRoute(ctx context.Context, domain string) error {
	id := routeID(domain)
	return c.updateRoutes(ctx, func(routes []any) []any {
		return withoutRoute(routes, id)
	})
}

func withoutRoute(routes []any, id string) []any {
	kept := make([]any, 0, len(routes))
	for _, r := range routes {
		if m, ok := r.(map[string]any); ok && m["@id"] == id {
			continue
		}
		kept = append(kept, r)
	}
	return kept
}

// updateRoutes reads Caddy's whole config, changes only the routes of the
// "viman" server, and loads the result back. POST /load applies a config
// gracefully (no dropped connections) and rolls back if it is invalid.
func (c *Caddy) updateRoutes(ctx context.Context, change func([]any) []any) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	cfg, err := c.getConfig(ctx)
	if err != nil {
		return err
	}

	apps := child(cfg, "apps")
	httpApp := child(apps, "http")
	servers := child(httpApp, "servers")

	// Caddy refuses two servers on one address. If another server (e.g.
	// "srv0" from a Caddyfile) already listens on our address, put Viman's
	// routes into it instead of creating a clashing "viman" server.
	name := ownerOf(servers, c.listen)
	if name == "" {
		name = serverName
	}
	server := child(servers, name)
	if name == serverName {
		server["listen"] = []any{c.listen}
		server["automatic_https"] = map[string]any{"disable": true}
	}

	routes, _ := server["routes"].([]any)
	server["routes"] = vimanFirst(change(routes))

	return c.load(ctx, cfg)
}

// ownerOf returns the server that already listens on addr's port, preferring
// Viman's own server, or "" when none does.
func ownerOf(servers map[string]any, addr string) string {
	if s, ok := servers[serverName].(map[string]any); ok && listensOn(s, addr) {
		return serverName
	}
	for name, v := range servers {
		if s, ok := v.(map[string]any); ok && listensOn(s, addr) {
			return name
		}
	}
	return ""
}

func listensOn(server map[string]any, addr string) bool {
	list, _ := server["listen"].([]any)
	for _, l := range list {
		if str, ok := l.(string); ok && port(str) == port(addr) {
			return true
		}
	}
	return false
}

// port turns ":80", "0.0.0.0:80" or "tcp/:80" into "80".
func port(addr string) string {
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		return addr[i+1:]
	}
	return addr
}

// vimanFirst moves Viman's host-matched routes ahead of any others. A shared
// server may hold a catch-all terminal route (Caddyfiles produce one), and
// routes after it would never run.
func vimanFirst(routes []any) []any {
	ours := make([]any, 0, len(routes))
	rest := make([]any, 0, len(routes))
	for _, r := range routes {
		if m, ok := r.(map[string]any); ok {
			if id, _ := m["@id"].(string); strings.HasPrefix(id, "viman-") {
				ours = append(ours, r)
				continue
			}
		}
		rest = append(rest, r)
	}
	return append(ours, rest...)
}

// child returns m[key] as a map, creating it when missing.
func child(m map[string]any, key string) map[string]any {
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	v := map[string]any{}
	m[key] = v
	return v
}

func (c *Caddy) getConfig(ctx context.Context) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.adminURL+"/config/", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("caddy admin API unreachable at %s (is `caddy run` running?): %w", c.adminURL, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read caddy config: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("caddy GET /config/: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	// An empty Caddy returns the JSON literal null.
	cfg := map[string]any{}
	if trimmed := bytes.TrimSpace(body); len(trimmed) > 0 && string(trimmed) != "null" {
		if err := json.Unmarshal(trimmed, &cfg); err != nil {
			return nil, fmt.Errorf("decode caddy config: %w", err)
		}
	}
	return cfg, nil
}

func (c *Caddy) load(ctx context.Context, cfg map[string]any) error {
	payload, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.adminURL+"/load", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("caddy POST /load: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("caddy rejected config: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}
