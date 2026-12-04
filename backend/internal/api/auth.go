package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/ARZU-V/viman/internal/auth"
)

const sessionCookie = "viman_session"

type ctxKey int

const (
	userKey ctxKey = iota
	peerKey
	sessionKey
)

// SetAuth turns on login protection for the API.
func (h *Handlers) SetAuth(a *auth.Service) { h.auth = a }

// rememberPeer records the TCP peer address before RealIP rewrites
// RemoteAddr from (spoofable) headers. First-run setup trusts only this.
func rememberPeer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), peerKey, r.RemoteAddr)))
	})
}

func fromThisMachine(r *http.Request) bool {
	peer, _ := r.Context().Value(peerKey).(string)
	host, _, err := net.SplitHostPort(peer)
	if err != nil {
		host = peer
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// requireAuth lets a request through with a valid API token or session.
func (h *Handlers) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.auth == nil {
			next.ServeHTTP(w, r)
			return
		}
		if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			if h.auth.CheckToken(r.Context(), strings.TrimSpace(tok)) {
				next.ServeHTTP(w, r)
				return
			}
			writeError(w, http.StatusUnauthorized, "invalid API token")
			return
		}
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		u, ok := h.auth.Session(r.Context(), c.Value)
		if !ok {
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		// Cookie-authenticated writes must come from the dashboard itself.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "cross-site request refused")
			return
		}
		ctx := context.WithValue(r.Context(), userKey, u)
		ctx = context.WithValue(ctx, sessionKey, c.Value)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// sameOrigin refuses cookie-authenticated writes that another page started.
//
// Browsers send Sec-Fetch-Site on every request and pages cannot change it:
// "same-origin" is the dashboard itself (on any host or port, also behind the
// Vite proxy), "none" is the user typing a URL. "same-site" is refused too:
// deployed apps and PR previews run on sibling subdomains and are untrusted.
// Clients without the header (older browsers, curl) fall back to Origin.
func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "same-site", "cross-site":
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	if u.Host == r.Host {
		return true
	}
	for _, allowed := range allowedOrigins {
		if o == allowed {
			return true
		}
	}
	return false
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true, // scripts cannot read it
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// AuthStatus tells the dashboard whether to show setup, login or the app.
func (h *Handlers) AuthStatus(w http.ResponseWriter, r *http.Request) {
	if h.auth == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "authenticated": true})
		return
	}
	setup, err := h.auth.SetupNeeded(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := map[string]any{"enabled": true, "setupNeeded": setup, "setupAllowed": setup && fromThisMachine(r), "authenticated": false}
	if c, err := r.Cookie(sessionCookie); err == nil {
		if u, ok := h.auth.Session(r.Context(), c.Value); ok {
			out["authenticated"], out["username"] = true, u.Username
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// AuthSetup creates the owner account. Only from this machine, only once.
func (h *Handlers) AuthSetup(w http.ResponseWriter, r *http.Request) {
	if !fromThisMachine(r) {
		writeError(w, http.StatusForbidden, "create the owner account from the machine running Viman (http://localhost)")
		return
	}
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	u, err := h.auth.Setup(r.Context(), c.Username, c.Password)
	if errors.Is(err, auth.ErrSetupDone) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sid, _, err := h.auth.Login(r.Context(), clientIP(r), u.Username, c.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	setSessionCookie(w, r, sid, int(auth.SessionTTL.Seconds()))
	writeJSON(w, http.StatusCreated, map[string]any{"username": u.Username})
}

func (h *Handlers) AuthLogin(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	sid, u, err := h.auth.Login(r.Context(), clientIP(r), c.Username, c.Password)
	switch {
	case errors.Is(err, auth.ErrLocked):
		writeError(w, http.StatusTooManyRequests, err.Error())
		return
	case errors.Is(err, auth.ErrBadLogin):
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	setSessionCookie(w, r, sid, int(auth.SessionTTL.Seconds()))
	writeJSON(w, http.StatusOK, map[string]any{"username": u.Username})
}

func (h *Handlers) AuthLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && h.auth != nil {
		_ = h.auth.Logout(r.Context(), c.Value)
	}
	setSessionCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) AuthPassword(w http.ResponseWriter, r *http.Request) {
	u, ok := r.Context().Value(userKey).(auth.User)
	if !ok {
		writeError(w, http.StatusForbidden, "change the password from the dashboard")
		return
	}
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !decode(w, r, &body) {
		return
	}
	sid, _ := r.Context().Value(sessionKey).(string)
	if err := h.auth.ChangePassword(r.Context(), u.ID, sid, body.Current, body.New); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Tokens can only be managed from a logged-in browser, not with a token.
func (h *Handlers) sessionOnly(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := r.Context().Value(userKey).(auth.User); !ok {
		writeError(w, http.StatusForbidden, "manage API tokens from the dashboard (Settings)")
		return false
	}
	return true
}

func (h *Handlers) ListTokens(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOnly(w, r) {
		return
	}
	ts, err := h.auth.Tokens(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ts)
}

func (h *Handlers) CreateToken(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOnly(w, r) {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &body) {
		return
	}
	t, value, err := h.auth.CreateToken(r.Context(), body.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": t, "value": value})
}

func (h *Handlers) DeleteToken(w http.ResponseWriter, r *http.Request) {
	if !h.sessionOnly(w, r) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad token id")
		return
	}
	if err := h.auth.DeleteToken(r.Context(), id); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "no such token")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clientIP is the caller's address for login throttling.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
