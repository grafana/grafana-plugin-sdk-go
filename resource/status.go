package resource

import (
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/apistatus"
)

// StatusResult converts an admission or conversion failure to its protocol result.
// Unclassified errors become internal errors. A nil error returns nil.
func StatusResult(err error) *pluginproto.StatusResult {
	if err == nil {
		return nil
	}
	api, ok := apistatus.FromError(err)
	if !ok {
		api = apierrors.NewInternalError(err)
	}
	return apistatus.Result(api.Status())
}

// StatusError converts a failed admission or conversion result to an API error.
// A nil result returns nil.
func StatusError(result *pluginproto.StatusResult) error {
	if result == nil {
		return nil
	}
	return &apierrors.StatusError{ErrStatus: apistatus.Status(result)}
}
