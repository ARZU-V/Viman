package api

import (
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/ARZU-V/viman/internal/github"
	dockerrt "github.com/ARZU-V/viman/internal/runtime/docker"
	"github.com/ARZU-V/viman/internal/sysinfo"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

type Handlers struct {
	client  *github.Client
	runtime *dockerrt.Runtime
}

type RuntimeRequest struct {
	Name          string `json:"name"`
	CloneURL      string `json:"cloneUrl"`
	Branch        string `json:"branch"`
	ContainerPort string `json:"containerPort"`
	Action        string `json:"action"` // "build" | "start" | "stop"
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

func NewHandlers(client *github.Client, rt *dockerrt.Runtime) *Handlers {
	return &Handlers{
		client:  client,
		runtime: rt,
	}
}

func (h *Handlers) ListRepositories(w http.ResponseWriter, r *http.Request) {
	if h.client == nil {
		writeError(w, http.StatusServiceUnavailable, "GitHub integration is not configured")
		return
	}

	repositories, err := h.client.ListRepositories(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(repositories)
}

func (h *Handlers) RuntimeAction(w http.ResponseWriter, r *http.Request) {
	if h.runtime == nil {
		writeError(w, http.StatusServiceUnavailable, "Docker runtime is not configured")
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
		res dockerrt.Result
		err error
	)

	switch req.Action {
	case "build":
		res, err = h.runtime.BuildImage(r.Context(), req.Name, req.CloneURL, req.Branch)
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
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	// Docker image builds can exceed 10s; use per-route timeouts if needed instead of global 10s.

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/health", h.Health)
		r.Get("/sysinfo", h.SysInfo)
		r.Get("/repositories", h.ListRepositories)

		r.With(middleware.Timeout(5*time.Minute)).Post("/runtime", h.RuntimeAction)
	})
	return r
}
