package grafanaclient_test

import (
	"context"
	"io"
	"net/http"
	"net/url"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/grafanaclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

// teamsRoute reads a team using the incoming request's identity. An app serves
// it as a custom route (app.RouteHandlerProvider). Passing the request's
// context preserves the caller and cancellation.
type teamsRoute struct {
	client *grafanaclient.Client
}

func (h *teamsRoute) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := "/apis/iam.grafana.app/v0alpha1/namespaces/{namespace}/teams/" + url.PathEscape(r.PathValue("name"))
	request, err := h.client.NewRequest(r.Context(), http.MethodGet, path, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// The request's caller is who the API server sees.
	resp, err := h.client.Do(request)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// Create one client when the plugin starts and share it across requests.
// Each request's audience is the API group in its URL, here iam.grafana.app.
func ExampleNew() {
	client, err := grafanaclient.New()
	if err != nil {
		logging.DefaultLogger.Error("no API access", "error", err)
		return
	}

	var handler http.Handler = &teamsRoute{client: client}
	_ = handler
}

// Background tasks use the same client with their own context. With no caller
// in that context, Grafana sees the plugin's identity. Scope the task to the
// namespace it is working for.
func ExampleClient_NewRequest() {
	client, err := grafanaclient.New()
	if err != nil {
		logging.DefaultLogger.Error("create Grafana client", "error", err)
		return
	}
	ctx, err := auth.WithRequestNamespace(context.Background(), "stacks-1")
	if err != nil {
		logging.DefaultLogger.Error("scope background task", "error", err)
		return
	}
	request, err := client.NewRequest(ctx, http.MethodGet, "/apis/iam.grafana.app/v0alpha1/namespaces/{namespace}/teams", nil)
	if err != nil {
		logging.DefaultLogger.Error("create request", "error", err)
		return
	}
	response, err := client.Do(request)
	if err != nil {
		logging.DefaultLogger.Error("call Grafana", "error", err)
		return
	}
	defer func() { _ = response.Body.Close() }()
	logging.DefaultLogger.Info("list teams", "status", response.StatusCode)
}
