package plugin

import (
	"net/http"
	"strconv"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
)

// handleProjects forwards a project request for the caller.
func (a *App) handleProjects(w http.ResponseWriter, r *http.Request) {
	pc := backend.PluginConfigFromContext(r.Context())
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, a.apiURL+"/projects", nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("X-Org-Id", strconv.FormatInt(pc.OrgID, 10))
	if pc.User != nil {
		req.Header.Set("X-User-Email", pc.User.Email)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		log.DefaultLogger.FromContext(r.Context()).Warn("projects request failed", "error", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	w.WriteHeader(resp.StatusCode)
}
