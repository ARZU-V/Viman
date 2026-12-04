package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func sign(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerify(t *testing.T) {
	body := []byte(`{"zen":"hi"}`)
	good := sign("s3cret", string(body))
	cases := map[string]struct {
		secret, header string
		want           bool
	}{
		"valid":        {"s3cret", good, true},
		"wrong secret": {"other", good, false},
		"no prefix":    {"s3cret", strings.TrimPrefix(good, "sha256="), false},
		"sha1 header":  {"s3cret", "sha1=abc", false},
		"not hex":      {"s3cret", "sha256=zz", false},
		"empty secret": {"", sign("", string(body)), false},
	}
	for name, c := range cases {
		if got := Verify([]byte(c.secret), body, c.header); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

// Only POST /github with a valid signature gets past the handler; nothing
// else of the API is reachable on the webhook listener.
func TestHandlerRejectsUnsignedAndOtherPaths(t *testing.T) {
	h := New("s3cret", nil, nil)
	body := `{"zen":"hi"}`

	do := func(method, path, sig string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-GitHub-Event", "ping")
		if sig != "" {
			req.Header.Set("X-Hub-Signature-256", sig)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if c := do("POST", "/api/v1/deploy", sign("s3cret", body)); c != http.StatusNotFound {
		t.Errorf("other path: %d", c)
	}
	if c := do("GET", "/github", ""); c != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", c)
	}
	if c := do("POST", "/github", ""); c != http.StatusUnauthorized {
		t.Errorf("unsigned: %d", c)
	}
	if c := do("POST", "/github", sign("wrong", body)); c != http.StatusUnauthorized {
		t.Errorf("bad signature: %d", c)
	}
	if c := do("POST", "/github", sign("s3cret", body)); c != http.StatusAccepted {
		t.Errorf("signed ping: %d", c)
	}
}
