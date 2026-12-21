package grpcplugin

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/grafana/authlib/authn"
	authlib "github.com/grafana/authlib/types"
	"github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	sdkstatus "github.com/grafana/grafana-plugin-sdk-go/v3/internal/status"
)

// ClientV3Options configures how requests to a plugin are authenticated.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
type ClientV3Options struct {
	// TokenExchanger exchanges the caller's signed access or ID token for an
	// access token scoped to the request's namespace and audience. Missing
	// caller credentials fail the request; they never fall back to service
	// access, except as allowed by IsServiceIdentity.
	// If nil, NewClientV3 sends no credentials, and plugins that authenticate
	// requests reject them.
	TokenExchanger authn.TokenExchanger

	// PluginID, if set, is the audience of every token, which the plugin accepts
	// for every API group it serves (see plugin.RunOpts.Manifest). Otherwise each
	// token's audience is the request's API group.
	PluginID string

	// Groups lists the API groups the plugin serves. Requests for other groups
	// fail before any token is minted. It is required without PluginID, so a
	// request routed to the wrong plugin cannot hand it a token for another app.
	Groups []string

	// IsServiceIdentity reports whether ctx carries the host's own in-process
	// service identity, which has no signed token to exchange. Such requests
	// use the host's service token instead of a delegated one. Grafana passes
	// identity.IsServiceIdentity. If nil, every request needs a caller token.
	IsServiceIdentity func(ctx context.Context) bool
}

func (opts ClientV3Options) validate() error {
	if opts.TokenExchanger == nil {
		return errors.New("plugin token exchange: a token exchanger is required")
	}
	if opts.PluginID == "" && len(opts.Groups) == 0 {
		return errors.New("plugin token exchange: the plugin ID or the plugin's API groups are required")
	}
	if slices.Contains(opts.Groups, "") {
		return errors.New("plugin token exchange: API groups must not be empty")
	}
	return nil
}

// clientV3 sends requests to the grafana.plugin.v3 services as given.
type clientV3 struct {
	admission  pluginproto.AdmissionServiceClient
	conversion pluginproto.ConversionServiceClient
	route      pluginproto.RouteServiceClient
	health     pluginproto.HealthServiceClient
	metrics    pluginproto.MetricsServiceClient
	data       pluginproto.DataServiceClient
}

var _ Client = (*clientV3)(nil)

// NewClientV3 dispenses clients for all grafana.plugin.v3 services from a
// negotiated go-plugin client connection. With a TokenExchanger, requests are
// authenticated as described by WithAuthentication.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func NewClientV3(rpcClient plugin.ClientProtocol, opts ClientV3Options) (Client, error) {
	if opts.TokenExchanger != nil {
		if err := opts.validate(); err != nil {
			return nil, err
		}
	}

	admission, err := dispense[pluginproto.AdmissionServiceClient](rpcClient, pluginKeyAdmission)
	if err != nil {
		return nil, err
	}

	conversion, err := dispense[pluginproto.ConversionServiceClient](rpcClient, pluginKeyConversion)
	if err != nil {
		return nil, err
	}

	router, err := dispense[pluginproto.RouteServiceClient](rpcClient, pluginKeyRouter)
	if err != nil {
		return nil, err
	}

	// Missing optional registrations return codes.Unimplemented.
	health, err := dispenseOptional(rpcClient, pluginKeyHealth, pluginproto.HealthServiceClient(unimplementedHealthClient{}))
	if err != nil {
		return nil, err
	}

	metrics, err := dispenseOptional(rpcClient, pluginKeyMetrics, pluginproto.MetricsServiceClient(unimplementedMetricsClient{}))
	if err != nil {
		return nil, err
	}

	data, err := dispenseOptional(rpcClient, pluginKeyData, pluginproto.DataServiceClient(unimplementedDataClient{}))
	if err != nil {
		return nil, err
	}

	client := &clientV3{admission: admission, conversion: conversion, route: router, health: health, metrics: metrics, data: data}
	if opts.TokenExchanger == nil {
		return client, nil
	}
	return WithAuthentication(client, opts)
}

// NewClientV3FromConn returns a client for the grafana.plugin.v3 services on
// conn, for plugins reached without go-plugin, such as a remote plugin host.
// With a TokenExchanger, requests are authenticated as described by
// WithAuthentication.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func NewClientV3FromConn(conn grpc.ClientConnInterface, opts ClientV3Options) (Client, error) {
	if conn == nil {
		return nil, errors.New("a gRPC connection is required")
	}
	client := &clientV3{
		admission:  pluginproto.NewAdmissionServiceClient(conn),
		conversion: pluginproto.NewConversionServiceClient(conn),
		route:      pluginproto.NewRouteServiceClient(conn),
		health:     pluginproto.NewHealthServiceClient(conn),
		metrics:    pluginproto.NewMetricsServiceClient(conn),
		data:       pluginproto.NewDataServiceClient(conn),
	}
	if opts.TokenExchanger == nil {
		return client, nil
	}
	return WithAuthentication(client, opts)
}

// go-plugin reports missing local registrations with this exact error and has no
// sentinel for it. Other errors (including wrong client types) must remain visible.
func dispenseOptional[T any](rpcClient plugin.ClientProtocol, key string, fallback T) (T, error) {
	client, err := dispense[T](rpcClient, key)
	if err != nil && errors.Unwrap(err) != nil && errors.Unwrap(err).Error() == "unknown plugin type: "+key {
		return fallback, nil
	}
	return client, err
}

func dispense[T any](rpcClient plugin.ClientProtocol, key string) (T, error) {
	var zero T
	raw, err := rpcClient.Dispense(key)
	if err != nil {
		return zero, fmt.Errorf("dispense plugin %q: %w", key, err)
	}

	client, ok := raw.(T)
	if !ok {
		return zero, fmt.Errorf("dispense plugin %q: unexpected client type %T", key, raw)
	}
	return client, nil
}

// AdmissionReview implements [Client]. A plugin without an admission handler
// does not register the admission service; its requests are allowed.
func (c *clientV3) AdmissionReview(ctx context.Context, in *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	rsp, err := c.admission.AdmissionReview(ctx, in)
	if status.Code(err) == codes.Unimplemented && sdkstatus.ExplicitSource(err) == "" {
		return pluginproto.AdmissionReviewResponse_builder{Allowed: new(true)}.Build(), nil
	}
	return rsp, err
}

// CallRoute implements [Client].
func (c *clientV3) CallRoute(ctx context.Context, in *pluginproto.CallRouteRequest) (grpc.ServerStreamingClient[pluginproto.CallRouteResponse], error) {
	return c.route.CallRoute(ctx, in)
}

// ConvertObjects implements [Client].
func (c *clientV3) ConvertObjects(ctx context.Context, in *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	return c.conversion.ConvertObjects(ctx, in)
}

// QueryChunkedData implements [Client].
func (c *clientV3) QueryChunkedData(ctx context.Context, in *pluginproto.QueryChunkedDataRequest) (grpc.ServerStreamingClient[pluginproto.QueryChunkedDataResponse], error) {
	return c.data.QueryChunkedData(ctx, in)
}

type unimplementedDataClient struct{}

func (unimplementedDataClient) QueryChunkedData(context.Context, *pluginproto.QueryChunkedDataRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[pluginproto.QueryChunkedDataResponse], error) {
	return nil, status.Error(codes.Unimplemented, "plugin does not serve data queries")
}

type unimplementedHealthClient struct{}

func (unimplementedHealthClient) CheckHealth(context.Context, *pluginproto.CheckHealthRequest, ...grpc.CallOption) (*pluginproto.CheckHealthResponse, error) {
	return nil, status.Error(codes.Unimplemented, "plugin does not serve health")
}

type unimplementedMetricsClient struct{}

func (unimplementedMetricsClient) CollectMetrics(context.Context, *pluginproto.CollectMetricsRequest, ...grpc.CallOption) (*pluginproto.CollectMetricsResponse, error) {
	return nil, status.Error(codes.Unimplemented, "plugin does not serve metrics")
}

// CheckHealth implements [Client].
func (c *clientV3) CheckHealth(ctx context.Context, in *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	return c.health.CheckHealth(ctx, in)
}

// CollectMetrics implements [Client].
func (c *clientV3) CollectMetrics(ctx context.Context, in *pluginproto.CollectMetricsRequest) (*pluginproto.CollectMetricsResponse, error) {
	return c.metrics.CollectMetrics(ctx, in)
}

// WithAuthentication returns a client that sends each request through next with
// an access token exchanged for the caller in the request context's AuthInfo.
// It prefers the caller's signed access token, preserving an existing actor
// chain, and otherwise exchanges the caller's signed ID token. The token is
// scoped to the request's namespace when it has a single one, and otherwise to
// the caller's. See ClientV3Options for the audience and service identities.
//
// Experimental: Plugin protocol v3 is a work in progress and may change or be
// removed without notice.
func WithAuthentication(next Client, opts ClientV3Options) (Client, error) {
	if next == nil {
		return nil, errors.New("plugin token exchange: a client is required")
	}
	if err := opts.validate(); err != nil {
		return nil, err
	}
	return &authenticatedClientV3{
		next:              next,
		tokenExchange:     opts.TokenExchanger,
		pluginID:          opts.PluginID,
		groups:            slices.Clone(opts.Groups),
		isServiceIdentity: opts.IsServiceIdentity,
	}, nil
}

// authenticatedClientV3 adds the caller's exchanged access token to requests.
type authenticatedClientV3 struct {
	next Client

	tokenExchange     authn.TokenExchanger
	pluginID          string
	groups            []string
	isServiceIdentity func(ctx context.Context) bool
}

var _ Client = (*authenticatedClientV3)(nil)

// addMetadataToContext attaches an access token for a request to group. The
// token is scoped to namespace when the request has a single one, and otherwise
// to the caller's.
func (c *authenticatedClientV3) addMetadataToContext(ctx context.Context, group, namespace string) (context.Context, error) {
	if group == "" {
		return nil, errors.New("plugin token exchange: API group is required")
	}
	if len(c.groups) > 0 && !slices.Contains(c.groups, group) {
		return nil, fmt.Errorf("plugin token exchange: API group %q is not served by this plugin", group)
	}
	audience := group
	if c.pluginID != "" {
		audience = c.pluginID
	}
	return c.withAudience(ctx, audience, namespace)
}

// withAudience attaches an access token for audience, scoped to namespace, or
// to the caller's namespace when it is empty.
func (c *authenticatedClientV3) withAudience(ctx context.Context, audience, namespace string) (context.Context, error) {
	caller, ok := authlib.AuthInfoFrom(ctx)
	if !ok || caller == nil {
		return nil, errors.New("plugin token exchange: caller auth info is required")
	}
	// An empty subject token requests the host's own service token.
	subjectToken := ""
	if c.isServiceIdentity == nil || !c.isServiceIdentity(ctx) {
		// Prefer the access token to preserve an existing delegation chain.
		// An ID token starts a new on-behalf-of exchange for a user.
		subjectToken = caller.GetAccessToken()
		if subjectToken == "" {
			subjectToken = caller.GetIDToken()
		}
		if subjectToken == "" {
			return nil, errors.New("plugin token exchange: caller access or ID token is required")
		}
	}
	if caller.GetNamespace() == "" {
		return nil, errors.New("plugin token exchange: caller namespace is required")
	}
	if namespace == "" {
		namespace = caller.GetNamespace()
	} else if !authlib.NamespaceMatches(caller.GetNamespace(), namespace) {
		return nil, errors.New("plugin token exchange: caller namespace does not cover the requested namespace")
	}
	rsp, err := c.tokenExchange.Exchange(ctx, authn.TokenExchangeRequest{
		Namespace:    namespace,
		Audiences:    []string{audience},
		SubjectToken: subjectToken,
	})
	if err != nil {
		return nil, fmt.Errorf("plugin token exchange: %w", err)
	}
	if rsp == nil || rsp.Token == "" {
		return nil, errors.New("plugin token exchange: empty access token")
	}

	md, _ := metadata.FromOutgoingContext(ctx)
	md = md.Copy()
	md.Set("x-access-token", rsp.Token)
	// Identity is embedded in the exchanged token. A stale ID token must not
	// override it when the server authenticates the request.
	md.Delete("x-id-token")
	return metadata.NewOutgoingContext(ctx, md), nil
}

// AdmissionReview implements [Client].
// The token is scoped to the request's namespace, or, when the request names
// none, to the namespace its objects share.
func (c *authenticatedClientV3) AdmissionReview(ctx context.Context, in *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	if err := validateRequestGroupVersion(in); err != nil {
		return nil, err
	}
	namespace := in.GetNamespace()
	if namespace == "" {
		var err error
		if namespace, err = singleNamespace(in.GetObjectBytes(), in.GetOldObjectBytes()); err != nil {
			return nil, err
		}
	}
	ctx, err := c.addMetadataToContext(ctx, in.GetKind().GetGroup(), namespace)
	if err != nil {
		return nil, err
	}
	return c.next.AdmissionReview(ctx, in)
}

// CallRoute implements [Client].
func (c *authenticatedClientV3) CallRoute(ctx context.Context, in *pluginproto.CallRouteRequest) (grpc.ServerStreamingClient[pluginproto.CallRouteResponse], error) {
	if err := validateRequestGroupVersion(in); err != nil {
		return nil, err
	}
	ctx, err := c.addMetadataToContext(ctx, in.GetGroup(), in.GetNamespace())
	if err != nil {
		return nil, err
	}
	return c.next.CallRoute(ctx, in)
}

// ConvertObjects implements [Client].
func (c *authenticatedClientV3) ConvertObjects(ctx context.Context, in *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	if err := validateRequestGroupVersion(in); err != nil {
		return nil, err
	}
	group := in.GetTarget().GetGroup()
	raws := in.GetObjects()
	namespace, err := singleNamespace(raws...)
	if err != nil {
		return nil, err
	}
	ctx, err = c.addMetadataToContext(ctx, group, namespace)
	if err != nil {
		return nil, err
	}
	return c.next.ConvertObjects(ctx, in)
}

// CheckHealth implements [Client]. The token audience is the API group
// of the settings object, as for the other calls, or ClientV3Options.PluginID
// when the request has no resource (a process health check).
func (c *authenticatedClientV3) CheckHealth(ctx context.Context, in *pluginproto.CheckHealthRequest) (*pluginproto.CheckHealthResponse, error) {
	if err := validateRequestGroupVersion(in); err != nil {
		return nil, err
	}
	settings := in.GetResource()
	var err error
	if group := settings.GetGroup(); group != "" {
		ctx, err = c.addMetadataToContext(ctx, group, settings.GetNamespace())
	} else {
		ctx, err = c.addProcessMetadata(ctx, settings.GetNamespace())
	}
	if err != nil {
		return nil, err
	}
	return c.next.CheckHealth(ctx, in)
}

// QueryChunkedData implements [Client]. The token is scoped to the settings
// resource's group and namespace.
func (c *authenticatedClientV3) QueryChunkedData(ctx context.Context, in *pluginproto.QueryChunkedDataRequest) (grpc.ServerStreamingClient[pluginproto.QueryChunkedDataResponse], error) {
	if err := validateRequestGroupVersion(in); err != nil {
		return nil, err
	}
	settings := in.GetResource()
	ctx, err := c.addMetadataToContext(ctx, settings.GetGroup(), settings.GetNamespace())
	if err != nil {
		return nil, err
	}
	return c.next.QueryChunkedData(ctx, in)
}

// CollectMetrics implements [Client]. Metrics are process-wide, so the
// plugin requires a token for all namespaces, which only a caller with a
// wildcard namespace (such as the host's service identity) can get.
func (c *authenticatedClientV3) CollectMetrics(ctx context.Context, in *pluginproto.CollectMetricsRequest) (*pluginproto.CollectMetricsResponse, error) {
	ctx, err := c.addProcessMetadata(ctx, "*")
	if err != nil {
		return nil, err
	}
	return c.next.CollectMetrics(ctx, in)
}

func (c *authenticatedClientV3) addProcessMetadata(ctx context.Context, namespace string) (context.Context, error) {
	if c.pluginID == "" {
		return nil, errors.New("plugin token exchange: process requests need the plugin ID as the token audience")
	}
	return c.withAudience(ctx, c.pluginID, namespace)
}

// singleNamespace returns the namespace shared by all non-empty objects, or ""
// if they span several namespaces or are cluster-scoped. The token is then
// scoped to the caller's namespace, which the server checks against each object.
func singleNamespace(raws ...[]byte) (string, error) {
	namespaces, err := objectNamespaces(raws...)
	if err != nil {
		return "", err
	}
	if len(namespaces) == 0 {
		return "", nil
	}
	for _, ns := range namespaces[1:] {
		if ns != namespaces[0] {
			return "", nil
		}
	}
	return namespaces[0], nil
}
