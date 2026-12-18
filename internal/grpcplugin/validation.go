package grpcplugin

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// validateRequestGroupVersion applies independently of authentication and handler type.
// Process health and metrics requests have no API identity to validate.
func validateRequestGroupVersion(request any) error {
	require := func(field, group, version string) error {
		if group == "" || version == "" {
			return status.Errorf(codes.InvalidArgument, "%s requires group and version", field)
		}
		return nil
	}
	switch req := request.(type) {
	case *pluginproto.AdmissionReviewRequest:
		return require("kind", req.GetKind().GetGroup(), req.GetKind().GetVersion())
	case *pluginproto.ConvertObjectsRequest:
		return require("target", req.GetTarget().GetGroup(), req.GetTarget().GetVersion())
	case *pluginproto.CallRouteRequest:
		if err := require("route", req.GetGroup(), req.GetVersion()); err != nil {
			return err
		}
		if parent := req.GetResource(); parent != nil {
			if err := require("resource", parent.GetGroup(), parent.GetVersion()); err != nil {
				return err
			}
			if parent.GetGroup() != req.GetGroup() {
				return status.Error(codes.InvalidArgument, "parent group does not match route group")
			}
			// Older app-sdk hosts omit resource.namespace. The request namespace
			// remains authoritative, but a supplied parent must not contradict it.
			if parent.GetNamespace() != "" && parent.GetNamespace() != req.GetNamespace() {
				return status.Error(codes.InvalidArgument, "parent namespace does not match route namespace")
			}
		}
	case *pluginproto.QueryChunkedDataRequest:
		return require("resource", req.GetResource().GetGroup(), req.GetResource().GetVersion())
	case *pluginproto.CheckHealthRequest:
		if parent := req.GetResource(); parent != nil {
			return require("resource", parent.GetGroup(), parent.GetVersion())
		}
	}
	return nil
}
