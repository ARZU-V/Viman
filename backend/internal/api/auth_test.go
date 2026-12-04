package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ARZU-V/viman/internal/auth"
	"github.com/ARZU-V/viman/internal/db"
)

func authRouter(t *testing.T) (http.Handler, *auth.Service) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	a := auth.New(d)
	a.SetBcryptCost(4)
	h := &Handlers{}
	h.SetAuth(a)
	return InitRouter(h), a
}

type call struct {
	method, path, body string
	remote             string
	header             map[string]string
	cookie             *http.Cookie
}

func do(t *testing.T, r http.Handler, c call) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if c.body != "" {
		body = strings.NewReader(c.body)
	}
	req := httptest.NewRequest(c.method, c.path, body)
	req.RemoteAddr = "127.0.0.1:5555"
	if c.remote != "" {
		req.RemoteAddr = c.remote
	}
	for k, v := range c.header {
		req.Header.Set(k, v)
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func sessionFrom(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	return nil
}

func TestProtectedRoutesNeedLogin(t *testing.T) {
	r, _ := authRouter(t)
	for _, p := range []string{"/api/v1/apps", "/api/v1/deployments", "/api/v1/platform", "/api/v1/auth/tokens"} {
		if w := do(t, r, call{method: "GET", path: p}); w.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without login = %d", p, w.Code)
		}
	}
	if w := do(t, r, call{method: "POST", path: "/api/v1/deploy", body: "{}"}); w.Code != http.StatusUnauthorized {
		t.Errorf("POST /deploy without login = %d", w.Code)
	}
	if w := do(t, r, call{method: "GET", path: "/api/v1/health"}); w.Code == http.StatusUnauthorized {
		t.Error("health must stay public")
	}
}

func TestSetupOnlyFromThisMachine(t *testing.T) {
	r, _ := authRouter(t)
	body := `{"username":"arjit","password":"correct horse battery"}`
	// A remote client, even one claiming to be local through a header.
	w := do(t, r, call{method: "POST", path: "/api/v1/auth/setup", body: body, remote: "203.0.113.9:4000",
		header: map[string]string{"X-Real-IP": "127.0.0.1", "X-Forwarded-For": "127.0.0.1"}})
	if w.Code != http.StatusForbidden {
		t.Fatalf("remote setup = %d", w.Code)
	}
	w = do(t, r, call{method: "POST", path: "/api/v1/auth/setup", body: body})
	if w.Code != http.StatusCreated || sessionFrom(w) == nil {
		t.Fatalf("local setup = %d %s", w.Code, w.Body)
	}
	c := sessionFrom(w)
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie flags: %+v", c)
	}
	if w := do(t, r, call{method: "POST", path: "/api/v1/auth/setup", body: body}); w.Code != http.StatusConflict {
		t.Errorf("second setup = %d", w.Code)
	}
}

func TestLoginCookieTokensAndCSRF(t *testing.T) {
	r, a := authRouter(t)
	_, _ = a.Setup(context.Background(), "arjit", "correct horse battery")

	if w := do(t, r, call{method: "POST", path: "/api/v1/auth/login", body: `{"username":"arjit","password":"nope nope nope"}`}); w.Code != http.StatusUnauthorized {
		t.Errorf("bad login = %d", w.Code)
	}
	w := do(t, r, call{method: "POST", path: "/api/v1/auth/login", body: `{"username":"arjit","password":"correct horse battery"}`})
	cookie := sessionFrom(w)
	if w.Code != http.StatusOK || cookie == nil {
		t.Fatalf("login = %d", w.Code)
	}

	st := do(t, r, call{method: "GET", path: "/api/v1/auth/status", cookie: cookie})
	if !strings.Contains(st.Body.String(), `"authenticated":true`) {
		t.Errorf("status = %s", st.Body)
	}

	// A logged-in browser can create a token; a token cannot create tokens.
	w = do(t, r, call{method: "POST", path: "/api/v1/auth/tokens", body: `{"name":"mcp"}`, cookie: cookie,
		header: map[string]string{"Origin": "http://localhost:5173"}})
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"value":"vmn_`) {
		t.Fatalf("create token = %d %s", w.Code, w.Body)
	}
	var created struct {
		Value string `json:"value"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	value := created.Value
	bearer := map[string]string{"Authorization": "Bearer " + value}
	if w := do(t, r, call{method: "GET", path: "/api/v1/auth/tokens", header: bearer}); w.Code != http.StatusForbidden {
		t.Errorf("token managing tokens = %d", w.Code)
	}
	if w := do(t, r, call{method: "GET", path: "/api/v1/auth/tokens", header: map[string]string{"Authorization": "Bearer vmn_wrong"}}); w.Code != http.StatusUnauthorized {
		t.Errorf("bad token = %d", w.Code)
	}

	// Cookie writes started by other pages are refused; the dashboard's own
	// are accepted on any host/port (Sec-Fetch-Site: same-origin).
	for _, c := range []struct {
		header map[string]string
		want   int
	}{
		{map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "http://localhost:5173"}, http.StatusForbidden},
		{map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "https://preview-pr-1.arjit.space"}, http.StatusForbidden},
		{map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://127.0.0.1:5199"}, http.StatusCreated},
	} {
		if w := do(t, r, call{method: "POST", path: "/api/v1/auth/tokens", body: `{"name":"x"}`, cookie: cookie, header: c.header}); w.Code != c.want {
			t.Errorf("%v: got %d, want %d", c.header, w.Code, c.want)
		}
	}

	// Logout ends the session.
	do(t, r, call{method: "POST", path: "/api/v1/auth/logout", cookie: cookie})
	if w := do(t, r, call{method: "GET", path: "/api/v1/auth/tokens", cookie: cookie}); w.Code != http.StatusUnauthorized {
		t.Errorf("after logout = %d", w.Code)
	}
}
