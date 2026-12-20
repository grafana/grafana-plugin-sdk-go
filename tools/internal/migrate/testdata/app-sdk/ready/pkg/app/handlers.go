package app

import (
	"context"
	"errors"

	"github.com/grafana/grafana-app-sdk/app"
	"github.com/grafana/grafana-app-sdk/resource"
)

// Echo is a custom route handler.
func Echo(ctx context.Context, w app.CustomRouteResponseWriter, r *app.CustomRouteRequest) error {
	_, err := w.Write([]byte(r.Path))
	return err
}

// Validate denies creating objects without a name.
func Validate(ctx context.Context, req *resource.AdmissionRequest) error {
	if req.Action == resource.AdmissionActionCreate && req.Object.GetStaticMetadata().Name == "" {
		return errors.New("name is required")
	}
	return nil
}

// Mutate returns the object as it is.
func Mutate(ctx context.Context, req *resource.AdmissionRequest) (*resource.MutatingResponse, error) {
	return &resource.MutatingResponse{UpdatedObject: req.Object}, nil
}
