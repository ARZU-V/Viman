package api

import (
	"context"
	"encoding/json"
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
	client  *github.Client
	runtime runtimert.Runtime // nil when no container engine is reachable
	proxy   proxy.Proxy       // nil when routing is disabled
	deploy  *deploy.Service
}

type RuntimeRequest struct {
	Name          string `json:"name"`
	CloneURL      string `json:"cloneUrl"`
	Branch        string `json:"branch"`
	ContainerPort string `json:"containerPort"`
	Action        string `json:"action"` // "build" | "start" | "stop"
}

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
	})
}

// RuntimeAction is the original low-level build/start/stop endpoint. The
// dashboard now uses POST /deploy, which runs all steps and routes a domain.
func (h *Handlers) RuntimeAction(w http.ResponseWriter, r *http.Request) {
	if h.runtime == nil {
		writeError(w, http.StatusServiceUnavailable, "container runtime is not configured")
		return
	}

	var req RuntimeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "repository name is required")
		return
	}

	var (
		res runtimert.Result
		err error
	)
	switch req.Action {
	case "build":
		res, err = h.runtime.BuildImage(r.Context(), runtimert.BuildOptions{
			Name: req.Name, CloneURL: req.CloneURL, Branch: req.Branch,
		})
	case "start":
		res, err = h.runtime.StartContainer(r.Context(), req.Name, req.ContainerPort)
	case "stop":
		res, err = h.runtime.StopContainer(r.Context(), req.Name)
	default:
		writeError(w, http.StatusBadRequest, "action must be build, start, or stop")
		return
	}
	if err != nil {
		log.Printf("runtime action %s failed for %s: %v", req.Action, req.Name, err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"action": req.Action,
		"data":   res,
	})
}

func InitRouter(h *Handlers) http.Handler {
	r := chi.NewRouter()

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"http://localhost:5173", "http://localhost:3000"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Content-Type", "Authorization"},
		AllowCredentials: true,
		MaxAge:           300,
	}))
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)

	r.Route("/api/v1", func(r chi.Router) {
		// Quiet routes: the dashboard polls these every few seconds.
		r.Get("/health", h.Health)
		r.Get("/sysinfo", h.SysInfo)
		r.Get("/deployments/{id}", h.GetDeployment)
		r.Get("/deployments", h.ListDeployments)
		r.Get("/apps", h.ListApps)

		r.Group(func(r chi.Router) {
			r.Use(middleware.Logger)
			r.Get("/platform", h.Platform)
			r.Get("/repositories", h.ListRepositories)
			r.Post("/deploy", h.Deploy)
			r.Post("/apps/{name}/stop", h.StopApp)
			r.With(middleware.Timeout(5*time.Minute)).Post("/runtime", h.RuntimeAction)
		})
	})
	return r
}
