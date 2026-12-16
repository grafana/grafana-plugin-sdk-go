package grpcplugin

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
)

// validateRequestGroupVersion applies independently of authentication and handler type.
// Process-wide diagnostics have no API identity to validate.
func validateRequestGroupVersion(request any) error {
	require := func(field, group, version string) error {
		if group == "" || version == "" {
			return status.Errorf(codes.InvalidArgument, "%s requires group and version", field)
		}
		return nil
	}
	switch req := request.(type) {
	case *pluginv3.AdmissionReviewRequest:
		return require("kind", req.GetKind().GetGroup(), req.GetKind().GetVersion())
	case *pluginv3.ConvertObjectsRequest:
		return require("target", req.GetTarget().GetGroup(), req.GetTarget().GetVersion())
	case *pluginv3.CallRouteRequest:
		if err := require("route", req.GetGroup(), req.GetVersion()); err != nil {
			return err
		}
		if parent := req.GetResource(); parent != nil {
			return require("resource", parent.GetGroup(), parent.GetVersion())
		}
	case *pluginv3.QueryChunkedDataRequest:
		return require("resource", req.GetResource().GetGroup(), req.GetResource().GetVersion())
	case *pluginv3.CheckHealthRequest:
		if parent := req.GetResource(); parent != nil {
			return require("resource", parent.GetGroup(), parent.GetVersion())
		}
	}
	return nil
}
