package caddy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRealCaddy talks to a real Caddy. It is skipped unless CADDY_IT_ADMIN is
// set. Run it with:
//
//	$env:CADDY_ADMIN="localhost:2999"; caddy run          # terminal 1
//	$env:CADDY_IT_ADMIN="http://localhost:2999"
//	$env:CADDY_IT_LISTEN=":8088"
//	go test ./internal/proxy/caddy -run TestRealCaddy -v  # terminal 2
func TestRealCaddy(t *testing.T) {
	admin := os.Getenv("CADDY_IT_ADMIN")
	if admin == "" {
		t.Skip("set CADDY_IT_ADMIN to run against a real Caddy")
	}
	listen := os.Getenv("CADDY_IT_LISTEN")
	if listen == "" {
		listen = ":8088"
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello from upstream, host=%s", r.Host)
	}))
	defer upstream.Close()

	c := New(admin, listen)
	ctx := context.Background()
	domain := "it-test.arjit.space"
	if err := c.AddRoute(ctx, domain, strings.TrimPrefix(upstream.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	defer c.RemoveRoute(ctx, domain)

	// Send the request to Caddy with the Host header Cloudflare would send.
	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1"+listen+"/", nil)
	req.Host = domain

	var body string
	for i := 0; i < 20; i++ { // config loads asynchronously; give it a moment
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			body = string(b)
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(body, "hello from upstream, host="+domain) {
		t.Fatalf("proxy did not reach upstream; body=%q", body)
	}
	t.Logf("Caddy routed %s → %s: %q", domain, upstream.URL, body)
}
