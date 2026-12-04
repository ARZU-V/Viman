package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/ARZU-V/viman/internal/deploy"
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
