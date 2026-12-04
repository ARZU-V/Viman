package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/ARZU-V/viman/internal/deploy"
	runtimert "github.com/ARZU-V/viman/internal/runtime"
	"github.com/go-chi/chi/v5"
)

// Deploy starts a deployment and returns 202 with its ID right away.
// Poll GET /deployments/{id} for progress and logs.
func (h *Handlers) Deploy(w http.ResponseWriter, r *http.Request) {
	var req deploy.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	d, err := h.deploy.Deploy(r.Context(), req)
	if err != nil {
		writeError(w, deployErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, d)
}

// GetDeployment returns a deployment with its logs. Pass ?after=<log id> to
// get only lines newer than the ones already shown.
func (h *Handlers) GetDeployment(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	d, ok := h.deploy.Store().DeploymentWithLogs(chi.URLParam(r, "id"), after)
	if !ok {
		writeError(w, http.StatusNotFound, "deployment not found")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (h *Handlers) ListDeployments(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.deploy.Store().Deployments())
}

func (h *Handlers) ListApps(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.deploy.Store().Apps())
}

func (h *Handlers) StopApp(w http.ResponseWriter, r *http.Request) {
	app, err := h.deploy.Stop(r.Context(), chi.URLParam(r, "name"))
	if err != nil {
		writeError(w, deployErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, app)
}

// GetAppEnv returns an app's environment variables with secret values
// blanked. An app that was never deployed has none.
func (h *Handlers) GetAppEnv(w http.ResponseWriter, r *http.Request) {
	env, err := h.deploy.Store().Env(runtimert.Slug(chi.URLParam(r, "name")))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, deploy.MaskSecrets(append([]deploy.EnvVar{}, env...)))
}

func (h *Handlers) ListAppDeployments(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.deploy.Store().AppDeployments(runtimert.Slug(chi.URLParam(r, "name")), 50))
}

func (h *Handlers) DeleteApp(w http.ResponseWriter, r *http.Request) {
	if err := h.deploy.Delete(r.Context(), chi.URLParam(r, "name")); err != nil {
		writeError(w, deployErrorStatus(err), err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) UpdateAppSettings(w http.ResponseWriter, r *http.Request) {
	var in deploy.Settings
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	app, err := h.deploy.UpdateSettings(chi.URLParam(r, "name"), in)
	if err != nil {
		writeError(w, deployErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, app)
}

// RollbackApp puts an earlier deployment's image back live (no rebuild).
func (h *Handlers) RollbackApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeploymentID string `json:"deploymentId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.DeploymentID == "" {
		writeError(w, http.StatusBadRequest, "deploymentId is required")
		return
	}
	d, err := h.deploy.Rollback(r.Context(), chi.URLParam(r, "name"), in.DeploymentID)
	if err != nil {
		writeError(w, deployErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, d)
}

// AppLogs returns the live container's recent output (?tail=, default 300).
func (h *Handlers) AppLogs(w http.ResponseWriter, r *http.Request) {
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	container, lines, err := h.deploy.Logs(r.Context(), chi.URLParam(r, "name"), tail)
	if err != nil {
		status := deployErrorStatus(err)
		if status == http.StatusInternalServerError {
			status = http.StatusBadGateway // usually: container gone
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"container": container, "lines": lines})
}

func (h *Handlers) ListBranches(w http.ResponseWriter, r *http.Request) {
	if h.client == nil {
		writeError(w, http.StatusServiceUnavailable, "GitHub App is not configured")
		return
	}
	branches, err := h.client.ListBranches(r.Context(), chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, branches)
}

// ListCommits returns ?branch= history, 30 per ?page=.
func (h *Handlers) ListCommits(w http.ResponseWriter, r *http.Request) {
	if h.client == nil {
		writeError(w, http.StatusServiceUnavailable, "GitHub App is not configured")
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	commits, more, err := h.client.ListCommits(r.Context(), chi.URLParam(r, "owner"), chi.URLParam(r, "repo"),
		r.URL.Query().Get("branch"), page)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commits": commits, "more": more})
}

func deployErrorStatus(err error) int {
	var invalid deploy.ErrInvalid
	var unavailable deploy.ErrUnavailable
	switch {
	case errors.As(err, &unavailable):
		return http.StatusServiceUnavailable
	case errors.As(err, &invalid):
		return http.StatusBadRequest
	case errors.Is(err, deploy.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, deploy.ErrInProgress):
		return http.StatusConflict
	case errors.Is(err, deploy.ErrNoRuntime):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}
