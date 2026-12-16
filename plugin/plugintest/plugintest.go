// Package plugintest calls a plugin's v3 handlers in tests, as a host does,
// without a gRPC server.
//
// Requests are checked as the plugin's server checks them, and carry their
// namespace, so auth.RequestNamespace and grafanaclient's namespace paths work
// in the handler. Tokens are not verified: set the caller with
// types.WithAuthInfo, for example with User.
//
//	req, err := plugintest.NewRouteRequest(http.MethodGet, "/apis/example.grafana.app/v1/namespaces/default/hello", nil)
//	rsp, err := plugintest.CallRoute(types.WithAuthInfo(ctx, plugintest.User("default", "alice")), handlers.RouteHandler, req)
package plugintest

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v4/genproto/v3/plugin"
	internal "github.com/grafana/grafana-plugin-sdk-go/v4/internal/grpcplugin"
)

// User returns the caller a host's token names for a signed-in user, login, in
// namespace. Pass it to types.WithAuthInfo. It has no token to exchange, so a
// handler's calls to Grafana as this caller fail.
func User(namespace, login string) types.AuthInfo {
	return authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{
		Subject: string(types.TypeAccessPolicy) + ":grafana",
		Rest: authn.AccessTokenClaims{
			Namespace: namespace,
			Actor: &authn.ActorClaims{
				Subject:    string(types.TypeUser) + ":" + login,
				Identifier: login,
				Type:       types.TypeUser,
				Username:   login,
			},
		},
	})
}

// RouteOption changes a request NewRouteRequest builds.
type RouteOption func(*pluginproto.CallRouteRequest) error

// WithHeader adds a request header.
func WithHeader(name, value string) RouteOption {
	return func(req *pluginproto.CallRouteRequest) error {
		headers := req.GetHeaders()
		if headers == nil {
			headers = map[string]*pluginproto.StringList{}
		}
		values := headers[http.CanonicalHeaderKey(name)]
		headers[http.CanonicalHeaderKey(name)] = pluginproto.StringList_builder{Values: append(values.GetValues(), value)}.Build()
		req.SetHeaders(headers)
		return nil
	}
}

// WithParent makes the request a route on the object raw, the JSON the host
// stores: the target is …/{resource}/{name}/{route}. The object's namespace and
// resourceVersion come from its metadata; a stored object has a
// resourceVersion, so raw needs one.
func WithParent(raw []byte) RouteOption {
	return func(req *pluginproto.CallRouteRequest) error {
		segments := strings.Split(req.GetPath(), "/")
		if len(segments) < 3 {
			return errors.New("a route on an object names it: …/{resource}/{name}/{route}")
		}
		var object struct {
			Metadata struct {
				Namespace       string `json:"namespace"`
				ResourceVersion string `json:"resourceVersion"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal(raw, &object); err != nil {
			return fmt.Errorf("parent: %w", err)
		}
		if object.Metadata.ResourceVersion == "" {
			return errors.New("parent: set metadata.resourceVersion, which a stored object has")
		}
		req.SetResource(pluginproto.ResourceObject_builder{
			Group:     new(req.GetGroup()),
			Version:   new(req.GetVersion()),
			Namespace: new(object.Metadata.Namespace),
			Resource:  new(segments[0]),
			Name:      new(segments[1]),
			Rv:        new(object.Metadata.ResourceVersion),
			Raw:       raw,
		}.Build())
		req.SetPath(strings.Join(segments[2:], "/"))
		return nil
	}
}

// NewRouteRequest returns the request a host sends for an HTTP request to
// target: /apis/{group}/{version}/…, with /namespaces/{namespace}/ for a
// namespaced route, and an optional query. body may be nil.
func NewRouteRequest(method, target string, body []byte, opts ...RouteOption) (*pluginproto.CallRouteRequest, error) {
	path, _, _ := strings.Cut(target, "?")
	segments := strings.Split(strings.Trim(path, "/"), "/")
	if len(segments) < 3 || segments[0] != "apis" || segments[1] == "" || segments[2] == "" {
		return nil, fmt.Errorf("target %q: use /apis/{group}/{version}/…", target)
	}
	rest := segments[3:]
	namespace := ""
	if len(rest) >= 2 && rest[0] == "namespaces" {
		namespace, rest = rest[1], rest[2:]
	}
	req := pluginproto.CallRouteRequest_builder{
		Group:     new(segments[1]),
		Version:   new(segments[2]),
		Namespace: new(namespace),
		Path:      new(strings.Join(rest, "/")),
		Method:    new(method),
		Url:       new(target),
		Body:      body,
	}.Build()
	for _, opt := range opts {
		if err := opt(req); err != nil {
			return nil, err
		}
	}
	return req, nil
}

// RouteResponse is the HTTP response a route streamed.
type RouteResponse struct {
	Code   int
	Header http.Header
	Body   []byte
}

// CallRoute calls handler with req and collects the response it streams. It
// returns the error the call returns, as a gRPC status.
func CallRoute(ctx context.Context, handler pluginproto.RouteServiceServer, req *pluginproto.CallRouteRequest) (*RouteResponse, error) {
	_, _, route := internal.UnverifiedServices(nil, nil, handler)
	if route == nil {
		return nil, status.Error(codes.Unimplemented, "the plugin serves no routes")
	}
	stream := &routeStream{ctx: ctx}
	if err := route.CallRoute(req, stream); err != nil {
		return nil, err
	}
	rsp := &RouteResponse{Header: http.Header{}}
	for i, msg := range stream.messages {
		if i == 0 {
			rsp.Code = int(msg.GetCode())
			for name, values := range msg.GetHeaders() {
				rsp.Header[name] = values.GetValues()
			}
		}
		rsp.Body = append(rsp.Body, msg.GetBody()...)
	}
	return rsp, nil
}

// Admit sends handler the admission review a host sends for op on obj, with
// the stored old object for an update or delete. Either may be nil. They are
// encoded as JSON; their apiVersion and kind name the kind. Without a handler
// the request is allowed, as hosts allow it.
func Admit(ctx context.Context, handler pluginproto.AdmissionServiceServer, op pluginproto.AdmissionReviewRequest_Operation, obj, old any) (*pluginproto.AdmissionReviewResponse, error) {
	review := pluginproto.AdmissionReviewRequest_builder{Operation: op.Enum()}
	var gvk schema.GroupVersionKind
	for _, o := range []struct {
		obj any
		set *[]byte
	}{{obj, &review.ObjectBytes}, {old, &review.OldObjectBytes}} {
		if o.obj == nil {
			continue
		}
		raw, objGVK, err := encode(o.obj)
		if err != nil {
			return nil, err
		}
		*o.set = raw
		if gvk.Empty() {
			gvk = objGVK
		}
	}
	review.Kind = gvkMessage(gvk)
	admission, _, _ := internal.UnverifiedServices(handler, nil, nil)
	if admission == nil {
		return pluginproto.AdmissionReviewResponse_builder{Allowed: new(true)}.Build(), nil
	}
	return admission.AdmissionReview(ctx, review.Build())
}

// Convert sends handler the conversion request a host sends to convert objs
// to target. The objects are encoded as JSON. The request's namespace is the
// one the objects share, if they do.
func Convert(ctx context.Context, handler pluginproto.ConversionServiceServer, target schema.GroupVersionKind, objs ...any) (*pluginproto.ConvertObjectsResponse, error) {
	_, conversion, _ := internal.UnverifiedServices(nil, handler, nil)
	if conversion == nil {
		return nil, status.Error(codes.Unimplemented, "the plugin converts no objects")
	}
	req := pluginproto.ConvertObjectsRequest_builder{Target: gvkMessage(target)}
	namespace, shared := "", true
	for i, obj := range objs {
		raw, _, err := encode(obj)
		if err != nil {
			return nil, err
		}
		req.Objects = append(req.Objects, raw)
		ns, err := objectNamespace(raw)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			namespace = ns
		} else if ns != namespace {
			shared = false
		}
	}
	if shared && namespace != "" {
		req.Namespace = new(namespace)
	}
	return conversion.ConvertObjects(ctx, req.Build())
}

// encode returns obj as JSON and the kind its apiVersion and kind name. A
// []byte is taken as JSON already.
func encode(obj any) ([]byte, schema.GroupVersionKind, error) {
	raw, ok := obj.([]byte)
	if !ok {
		var err error
		if raw, err = json.Marshal(obj); err != nil {
			return nil, schema.GroupVersionKind{}, fmt.Errorf("encoding %T: %w", obj, err)
		}
	}
	var meta struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, schema.GroupVersionKind{}, fmt.Errorf("reading the object: %w", err)
	}
	if meta.APIVersion == "" || meta.Kind == "" {
		return nil, schema.GroupVersionKind{}, errors.New("the object needs an apiVersion and a kind")
	}
	gv, err := schema.ParseGroupVersion(meta.APIVersion)
	if err != nil {
		return nil, schema.GroupVersionKind{}, err
	}
	return raw, gv.WithKind(meta.Kind), nil
}

func objectNamespace(raw []byte) (string, error) {
	var object struct {
		Metadata struct {
			Namespace string `json:"namespace"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		return "", fmt.Errorf("reading the object: %w", err)
	}
	return object.Metadata.Namespace, nil
}

func gvkMessage(gvk schema.GroupVersionKind) *pluginproto.GroupVersionKind {
	return pluginproto.GroupVersionKind_builder{Group: new(gvk.Group), Version: new(gvk.Version), Kind: new(gvk.Kind)}.Build()
}

// routeStream collects the messages a route sends.
type routeStream struct {
	ctx      context.Context
	messages []*pluginproto.CallRouteResponse
}

var _ grpc.ServerStreamingServer[pluginproto.CallRouteResponse] = (*routeStream)(nil)

func (s *routeStream) Send(msg *pluginproto.CallRouteResponse) error {
	if err := s.ctx.Err(); err != nil {
		return status.FromContextError(err).Err()
	}
	s.messages = append(s.messages, msg)
	return nil
}

func (s *routeStream) Context() context.Context     { return s.ctx }
func (s *routeStream) SetHeader(metadata.MD) error  { return nil }
func (s *routeStream) SendHeader(metadata.MD) error { return nil }
func (s *routeStream) SetTrailer(metadata.MD)       {}
func (s *routeStream) SendMsg(any) error            { return errors.New("plugintest: use Send") }
func (s *routeStream) RecvMsg(any) error {
	return errors.New("plugintest: a route stream receives nothing")
}
