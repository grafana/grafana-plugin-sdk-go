package plugin

import (
	"context"
	"net/http"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

// foldersRequest asks Grafana for the folders the caller can see, with the caller's ID token.
func foldersRequest(ctx context.Context, grafanaURL string, req *backend.CallResourceRequest) (*http.Request, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, grafanaURL+"/api/folders", nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("X-Grafana-Id", req.GetHTTPHeader("X-Grafana-Id"))
	return r, nil
}
