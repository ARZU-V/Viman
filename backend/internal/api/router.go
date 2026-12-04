package api

import (
	"context"
	"github.com/ARZU-V/viman/internal/assistant"
	"github.com/ARZU-V/viman/internal/auth"
	"log"
	"net/http"
	"time"

	"github.com/ARZU-V/viman/internal/deploy"
	"github.com/ARZU-V/viman/internal/github"
	"github.com/ARZU-V/viman/internal/proxy"
	runtimert "github.com/ARZU-V/viman/internal/runtime"
	"github.com/ARZU-V/viman/internal/sysinfo"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

type Handlers struct {
	assistant *assistant.Runner
	auth      *auth.Service
	client    *github.Client
	runtime   runtimert.Runtime // nil when no container engine is reachable
	proxy     proxy.Proxy       // nil when routing is disabled
	deploy    *deploy.Service
	// webhooks describes the webhook receiver for the dashboard.
	webhooks WebhookInfo
}

type WebhookInfo struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url,omitempty"`
}

// SetWebhookInfo tells the dashboard where GitHub should send webhooks.
func (h *Handlers) SetWebhookInfo(w WebhookInfo) { h.webhooks = w }

func NewHandlers(client *github.Client, rt runtimert.Runtime, px proxy.Proxy, svc *deploy.Service) *Handlers {
	return &Handlers{
		client:  client,
		runtime: rt,
		proxy:   px,
		deploy:  svc,
	}
}

func (h *Handlers) Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handlers) SysInfo(w http.ResponseWriter, r *http.Request) {
	info, err := sysinfo.NewCollector().Collect()
	if err != nil {
		log.Printf("collect sysinfo: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to collect server info")
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (h *Handlers) ListRepositories(w http.ResponseWriter, r *http.Request) {
	if h.client == nil {
		writeError(w, http.StatusServiceUnavailable, "GitHub integration is not configured")
		return
	}

	repositories, err := h.client.ListRepositories(r.Context())
	if err != nil {
		log.Printf("list repositories: %v", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, repositories)
}

// Platform reports what is configured and reachable, so the dashboard can
// show the base domain and warn when Docker or Caddy is down.
func (h *Handlers) Platform(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	type component struct {
		Enabled   bool   `json:"enabled"`
		Reachable bool   `json:"reachable"`
		Error     string `json:"error,omitempty"`
	}
	check := func(enabled bool, ping func(context.Context) error) component {
		c := component{Enabled: enabled}
		if !enabled {
			return c
		}
		if err := ping(ctx); err != nil {
			c.Error = err.Error()
			return c
		}
		c.Reachable = true
		return c
	}

	var runtimeComp component
	if p, ok := h.runtime.(interface{ Ping(context.Context) error }); ok && h.runtime != nil {
		runtimeComp = check(true, p.Ping)
	} else {
		runtimeComp = component{Enabled: h.runtime != nil, Reachable: h.runtime != nil}
	}

	var proxyComp component
	if h.proxy != nil {
		proxyComp = check(true, h.proxy.Ping)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"baseDomain": h.deploy.BaseDomain(),
		"runtime":    runtimeComp,
		"proxy":      proxyComp,
		"github":     component{Enabled: h.client != nil, Reachable: h.client != nil},
		"webhooks":   h.webhooks,
	})
}

// Origins the dashboard is served from (Vite dev server, built app).
var allowedOrigins = []string{"http://localhost:5173", "http://localhost:3000"}

func InitRouter(h *Handlers) http.Handler {
	r := chi.NewRouter()

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   allowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Content-Type", "Authorization"},
		AllowCredentials: true,
		MaxAge:           300,
	}))
	r.Use(middleware.RequestID)
	r.Use(rememberPeer) // before RealIP rewrites RemoteAddr
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)

	r.Route("/api/v1", func(r chi.Router) {
		// Public: health check and login.
		r.Get("/health", h.Health)
		r.Get("/auth/status", h.AuthStatus)
		r.With(middleware.Logger).Post("/auth/setup", h.AuthSetup)
		r.With(middleware.Logger).Post("/auth/login", h.AuthLogin)
		r.Post("/auth/logout", h.AuthLogout)

		// Everything else needs a session cookie or an API token.
		r.Group(func(r chi.Router) {
			r.Use(h.requireAuth)

			// Quiet routes: the dashboard polls these every few seconds.
			r.Get("/sysinfo", h.SysInfo)
			r.Get("/platform", h.Platform)
			r.Get("/deployments/{id}", h.GetDeployment)
			r.Get("/deployments", h.ListDeployments)
			r.Get("/apps", h.ListApps)
			r.Get("/apps/{name}/deployments", h.ListAppDeployments)
			r.Get("/apps/{name}/logs", h.AppLogs)

			r.Group(func(r chi.Router) {
				r.Use(middleware.Logger)
				r.Get("/repositories", h.ListRepositories)
				r.Post("/deploy", h.Deploy)
				r.Get("/repositories/{owner}/{repo}/branches", h.ListBranches)
				r.Get("/repositories/{owner}/{repo}/commits", h.ListCommits)
				r.Post("/apps/{name}/stop", h.StopApp)
				r.Delete("/apps/{name}", h.DeleteApp)
				r.Patch("/apps/{name}/settings", h.UpdateAppSettings)
				r.Post("/apps/{name}/rollback", h.RollbackApp)
				r.Get("/apps/{name}/env", h.GetAppEnv)
				r.Get("/assistant", h.AssistantInfo)
				r.Post("/assistant/chat", h.AssistantChat)
				r.Post("/assistant/models", h.AssistantModels)
				r.Post("/auth/password", h.AuthPassword)
				r.Get("/auth/tokens", h.ListTokens)
				r.Post("/auth/tokens", h.CreateToken)
				r.Delete("/auth/tokens/{id}", h.DeleteToken)
			})
		})
	})
	return r
}
