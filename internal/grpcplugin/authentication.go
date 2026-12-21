package grpcplugin

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/grafana/authlib/types"
	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/apistatus"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/requestcontext"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// authenticated reports whether the request's AuthInfo was verified, which the
// plugin SDK's server did before the request reached the service (see
// auth.RequestAuthenticator.UnaryServerInterceptor): the request's audience and
// namespaces are only checked then. A request that must be verified, but
// reached the service without an identity, is rejected.
func (a serverAuth) authenticated(ctx context.Context) (bool, error) {
	if a.verifies {
		if info, ok := types.AuthInfoFrom(ctx); !ok || info == nil {
			return false, status.Error(codes.Unauthenticated, "request was not authenticated")
		}
		return true, nil
	}
	// Serving without authentication requires auth.Settings.InsecureSkipAuthentication.
	if !a.insecure {
		return false, status.Error(codes.FailedPrecondition, "plugin has no authenticator configured")
	}
	return false, nil
}

// serverAuth configures how the service wrappers check authenticated requests.
type serverAuth struct {
	// verifies is set when the plugin SDK verifies tokens (auth.Settings.Authenticator).
	verifies bool
	// pluginID, if set, is an audience covering every API group the plugin serves.
	pluginID string
	// insecure serves requests the plugin SDK did not verify (see
	// auth.Settings.InsecureSkipAuthentication).
	insecure bool
}

type authenticatedAdmissionServer struct {
	pluginproto.AdmissionServiceServer
	auth serverAuth
}

func (s *authenticatedAdmissionServer) AdmissionReview(ctx context.Context, req *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	if err := validateRequestGroupVersion(req); err != nil {
		return nil, err
	}
	verified, err := s.auth.authenticated(ctx)
	if err != nil {
		return nil, err
	}
	if verified {
		if err := s.auth.checkAudience(ctx, req.GetKind().GetGroup()); err != nil {
			return nil, err
		}
		ctx, err = withObjectNamespaces(ctx, req.GetNamespace(), req.GetObjectBytes(), req.GetOldObjectBytes())
		if err != nil {
			return nil, err
		}
	}
	if !verified {
		namespace := req.GetNamespace()
		if namespace == "" {
			namespace, err = singleNamespace(req.GetObjectBytes(), req.GetOldObjectBytes())
			if err != nil {
				return nil, status.Error(codes.InvalidArgument, err.Error())
			}
		}
		ctx = requestcontext.WithNamespace(ctx, namespace)
	}
	return rpcResult(s.AdmissionServiceServer.AdmissionReview(ctx, req))
}

type authenticatedConversionServer struct {
	pluginproto.ConversionServiceServer
	auth serverAuth
}

func (s *authenticatedConversionServer) ConvertObjects(ctx context.Context, req *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	if err := validateRequestGroupVersion(req); err != nil {
		return nil, err
	}
	verified, err := s.auth.authenticated(ctx)
	if err != nil {
		return nil, err
	}
	if verified {
		target := req.GetTarget()
		if err := s.auth.checkAudience(ctx, target.GetGroup()); err != nil {
			return nil, err
		}

		if err := checkNamespace(ctx, req.GetNamespace()); err != nil {
			return nil, err
		}
	}
	ctx = requestcontext.WithNamespace(ctx, req.GetNamespace())
	return rpcResult(s.ConversionServiceServer.ConvertObjects(ctx, req))
}

type authenticatedRouteServer struct {
	pluginproto.RouteServiceServer
	auth serverAuth
}

func (s *authenticatedRouteServer) CallRoute(req *pluginproto.CallRouteRequest, stream grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
	if err := validateRequestGroupVersion(req); err != nil {
		return err
	}
	ctx := stream.Context()
	verified, err := s.auth.authenticated(ctx)
	if err != nil {
		return err
	}
	if verified {
		if err := s.auth.checkAudience(ctx, req.GetGroup()); err != nil {
			return err
		}
		if err := checkRouteNamespace(ctx, req.GetNamespace()); err != nil {
			return err
		}
	}
	ctx = requestcontext.WithNamespace(ctx, req.GetNamespace())
	return apistatus.RPCError(s.RouteServiceServer.CallRoute(WithRouteNamespace(req), &requestNamespaceStream[pluginproto.CallRouteResponse]{ServerStreamingServer: stream, ctx: ctx}))
}

type authenticatedHealthServer struct {
	pluginproto.HealthServiceServer
	auth serverAuth
}

func (s *authenticatedHealthServer) CheckHealth(ctx context.Context, req *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	if err := validateRequestGroupVersion(req); err != nil {
		return nil, err
	}
	ctx, err := s.auth.pluginContext(ctx, "health", req.GetResource().GetGroup(), req.GetResource().GetNamespace(), false)
	if err != nil {
		return nil, err
	}
	return rpcResult(s.HealthServiceServer.CheckHealth(ctx, req))
}

type authenticatedMetricsServer struct {
	pluginproto.MetricsServiceServer
	auth serverAuth
}

func (s *authenticatedMetricsServer) CollectMetrics(ctx context.Context, req *pluginproto.CollectMetricsRequest) (*pluginproto.CollectMetricsResponse, error) {
	// Metrics are process-wide and may describe every tenant, so they need a
	// token for all namespaces.
	ctx, err := s.auth.pluginContext(ctx, "metrics", "", "", true)
	if err != nil {
		return nil, err
	}
	return rpcResult(s.MetricsServiceServer.CollectMetrics(ctx, req))
}

type authenticatedDataServer struct {
	pluginproto.DataServiceServer
	auth serverAuth
}

func (s *authenticatedDataServer) QueryChunkedData(req *pluginproto.QueryChunkedDataRequest, stream grpc.ServerStreamingServer[pluginproto.QueryChunkedDataResponse]) error {
	if err := validateRequestGroupVersion(req); err != nil {
		return err
	}
	ctx, err := s.auth.pluginContext(stream.Context(), "data queries", req.GetResource().GetGroup(), req.GetResource().GetNamespace(), false)
	if err != nil {
		return err
	}
	return apistatus.RPCError(s.DataServiceServer.QueryChunkedData(req, &requestNamespaceStream[pluginproto.QueryChunkedDataResponse]{ServerStreamingServer: stream, ctx: ctx}))
}

// pluginContext checks a health, metrics or data request. group is the API group of
// the settings object the request carries: a verified token must name it or the
// plugin ID, as for the other services. Without a group, such as for metrics, the
// token must name the plugin ID. The namespace is checked as for routes;
// allNamespaces requires a wildcard token. service names the requests in errors.
func (a serverAuth) pluginContext(ctx context.Context, service, group, namespace string, allNamespaces bool) (context.Context, error) {
	verified, err := a.authenticated(ctx)
	if err != nil {
		return ctx, err
	}
	if !verified {
		if allNamespaces {
			return ctx, nil
		}
		return requestcontext.WithNamespace(ctx, namespace), nil
	}
	if group != "" {
		if err := a.checkAudience(ctx, group); err != nil {
			return nil, err
		}
	} else if info, _ := types.AuthInfoFrom(ctx); a.pluginID == "" || !slices.Contains(info.GetAudience(), a.pluginID) {
		return nil, status.Errorf(codes.PermissionDenied, "access token does not cover this plugin's %s", service)
	}
	if allNamespaces {
		if err := checkNamespace(ctx, ""); err != nil {
			return nil, err
		}
		return ctx, nil
	}
	if err := checkRouteNamespace(ctx, namespace); err != nil {
		return nil, err
	}
	return withRequestNamespace(ctx, namespace)
}

// The verifier checks the service's configured audiences. Also bind the token
// to this particular request, as a plugin may serve more than one API group:
// the token must name the request's group, or the plugin, which covers all of them.
func (a serverAuth) checkAudience(ctx context.Context, group string) error {
	if group == "" {
		return status.Error(codes.InvalidArgument, "API group is required")
	}
	info, _ := types.AuthInfoFrom(ctx)
	audience := info.GetAudience()
	if !slices.Contains(audience, group) && (a.pluginID == "" || !slices.Contains(audience, a.pluginID)) {
		return status.Error(codes.PermissionDenied, "access token does not cover the requested API group")
	}
	return nil
}

// checkNamespace requires the token to cover namespace. Cluster-scoped
// requests, with an empty namespace, need a wildcard token.
func checkNamespace(ctx context.Context, namespace string) error {
	info, _ := types.AuthInfoFrom(ctx)
	if !types.NamespaceMatches(info.GetNamespace(), namespace) {
		return status.Error(codes.PermissionDenied, "access token does not cover the requested namespace")
	}
	return nil
}

// checkRouteNamespace also lets a tenant's token call a cluster-scoped route.
// The client scopes such calls to the caller's namespace, and the handler acts
// with that identity, so the token grants no access beyond its own tenant.
// Cluster-scoped objects in admission and conversion still need a wildcard
// token, as those requests carry the objects themselves.
func checkRouteNamespace(ctx context.Context, namespace string) error {
	if namespace == "" {
		info, _ := types.AuthInfoFrom(ctx)
		if info.GetNamespace() == "" {
			return status.Error(codes.PermissionDenied, "access token does not cover the requested namespace")
		}
		return nil
	}
	return checkNamespace(ctx, namespace)
}

// withObjectNamespaces checks every object's namespace before scoping the
// handler's outgoing calls. When the request names a namespace, every object
// must be in it. Mixed-namespace requests have no single scope; their handlers
// must scope individual calls explicitly.
func withObjectNamespaces(ctx context.Context, namespace string, raws ...[]byte) (context.Context, error) {
	namespaces, err := objectNamespaces(raws...)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if len(namespaces) == 0 {
		return nil, status.Error(codes.InvalidArgument, "request carries no objects")
	}
	if namespace != "" {
		for _, ns := range namespaces {
			if ns != namespace {
				return nil, status.Errorf(codes.InvalidArgument, "object namespace %q does not match the request namespace %q", ns, namespace)
			}
		}
	}
	common := namespaces[0]
	for _, ns := range namespaces {
		if err := checkNamespace(ctx, ns); err != nil {
			return nil, err
		}
		if ns != common {
			common = ""
		}
	}
	return withRequestNamespace(ctx, common)
}

// Keep cluster-wide requests unscoped. The SDK can derive a concrete scope
// from the caller, or require the handler to choose one for outgoing work.
func withRequestNamespace(ctx context.Context, namespace string) (context.Context, error) {
	if namespace == "" || namespace == "*" {
		return ctx, nil
	}
	ctx, err := auth.WithRequestNamespace(ctx, namespace)
	if err != nil {
		return nil, status.Error(codes.PermissionDenied, err.Error())
	}
	return ctx, nil
}

// requestNamespaceStream is a server stream with the request's checked context.
type requestNamespaceStream[T any] struct {
	grpc.ServerStreamingServer[T]
	ctx context.Context
}

func (s *requestNamespaceStream[T]) Context() context.Context { return s.ctx }

// objectNamespaces returns metadata.namespace of each non-empty JSON object.
func objectNamespaces(raws ...[]byte) ([]string, error) {
	namespaces := make([]string, 0, len(raws))
	for _, raw := range raws {
		if len(raw) == 0 {
			continue
		}
		var obj struct {
			Metadata struct {
				Namespace string `json:"namespace"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal(raw, &obj, jsonv1.DefaultOptionsV1()); err != nil {
			return nil, fmt.Errorf("decode object metadata: %w", err)
		}
		namespaces = append(namespaces, obj.Metadata.Namespace)
	}
	return namespaces, nil
}

// Normalize handler failures here so host-registered services and standalone
// plugins send the same details. Successful responses, including denials, pass through.
func rpcResult[T any](response T, err error) (T, error) {
	return response, apistatus.RPCError(err)
}
