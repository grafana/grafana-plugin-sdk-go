package grpcplugin

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

func TestNewClientV3RequiresGroupsWithTokenExchange(t *testing.T) {
	exchanger := authn.NewStaticTokenExchanger("token")
	for _, groups := range [][]string{nil, {delegationGroup, ""}} {
		client, err := NewClientV3(&testClientProtocol{}, ClientV3Options{TokenExchanger: exchanger, Groups: groups})
		require.Nil(t, client)
		require.ErrorContains(t, err, "API groups")
	}
}

func TestClientV3ExchangeScope(t *testing.T) {
	user := &testCallerInfo{AuthInfo: authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{Rest: authn.AccessTokenClaims{Namespace: "stacks-1"}}), id: "user-id"}
	serviceIdentity := &testCallerInfo{AuthInfo: authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{Rest: authn.AccessTokenClaims{Namespace: "*"}})}
	object := func(ns string) []byte { return fmt.Appendf(nil, `{"metadata":{"namespace":%q}}`, ns) }
	admission := func(objects ...[]byte) func(context.Context, Client) error {
		return func(ctx context.Context, c Client) error {
			req := pluginproto.AdmissionReviewRequest_builder{Kind: pluginproto.GroupVersionKind_builder{Group: new(delegationGroup), Version: new("v1")}.Build(), ObjectBytes: objects[0]}.Build()
			if len(objects) > 1 {
				req.SetOldObjectBytes(objects[1])
			}
			_, err := c.AdmissionReview(ctx, req)
			return err
		}
	}
	admissionIn := func(namespace string, objects ...[]byte) func(context.Context, Client) error {
		return func(ctx context.Context, c Client) error {
			req := pluginproto.AdmissionReviewRequest_builder{Kind: pluginproto.GroupVersionKind_builder{Group: new(delegationGroup), Version: new("v1")}.Build(), Namespace: new(namespace), ObjectBytes: objects[0]}.Build()
			_, err := c.AdmissionReview(ctx, req)
			return err
		}
	}
	conversion := func(objects ...[]byte) func(context.Context, Client) error {
		return func(ctx context.Context, c Client) error {
			req := &pluginproto.ConvertObjectsRequest{}
			req.SetTarget(pluginproto.GroupVersionKind_builder{Group: new(delegationGroup), Version: new("v1")}.Build())
			req.SetObjects(objects)
			_, err := c.ConvertObjects(ctx, req)
			return err
		}
	}
	route := func(group, namespace string) func(context.Context, Client) error {
		return func(ctx context.Context, c Client) error {
			_, err := c.CallRoute(ctx, pluginproto.CallRouteRequest_builder{Group: new(group), Version: new("v1"), Namespace: new(namespace)}.Build())
			return err
		}
	}

	for _, tt := range []struct {
		name          string
		info          types.AuthInfo
		isService     func(context.Context) bool
		call          func(context.Context, Client) error
		wantNamespace string
		wantSubject   string
		wantErr       string
	}{
		{name: "user route", info: user, call: route(delegationGroup, "stacks-1"), wantNamespace: "stacks-1", wantSubject: "user-id"},
		{name: "user cluster route uses caller namespace", info: user, call: route(delegationGroup, ""), wantNamespace: "stacks-1", wantSubject: "user-id"},
		{name: "user route in other tenant", info: user, call: route(delegationGroup, "stacks-2"), wantErr: "does not cover the requested namespace"},
		{name: "group not served by plugin", info: user, call: route("other.app", "stacks-1"), wantErr: `API group "other.app" is not served`},
		{name: "user admission in other tenant", info: user, call: admission(object("stacks-2")), wantErr: "does not cover the requested namespace"},
		{name: "malformed admission object", info: user, call: admission([]byte("not json")), wantErr: "decode object metadata"},
		{name: "service route narrowed to request", info: serviceIdentity, isService: func(context.Context) bool { return true }, call: route(delegationGroup, "stacks-1"), wantNamespace: "stacks-1"},
		{name: "service admission narrowed to object", info: serviceIdentity, isService: func(context.Context) bool { return true }, call: admission(object("stacks-3")), wantNamespace: "stacks-3"},
		{name: "service admission narrowed to request namespace", info: serviceIdentity, isService: func(context.Context) bool { return true }, call: admissionIn("stacks-4", []byte("not parsed by the client")), wantNamespace: "stacks-4"},
		{name: "user admission in other request namespace", info: user, call: admissionIn("stacks-2", object("stacks-2")), wantErr: "does not cover the requested namespace"},
		{name: "service conversion across namespaces", info: serviceIdentity, isService: func(context.Context) bool { return true }, call: conversion(object("stacks-1"), object("stacks-2")), wantNamespace: "*"},
		{name: "service conversion in one namespace", info: serviceIdentity, isService: func(context.Context) bool { return true }, call: conversion(object("stacks-1"), object("stacks-1")), wantNamespace: "stacks-1"},
		{name: "unrecognized tokenless service", info: serviceIdentity, isService: func(context.Context) bool { return false }, call: route(delegationGroup, "stacks-1"), wantErr: "caller access or ID token is required"},
		{name: "tokenless service without hook", info: serviceIdentity, call: route(delegationGroup, "stacks-1"), wantErr: "caller access or ID token is required"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			exchanged := false
			// Nil RPC clients stop each call after the exchange.
			client := &authenticatedClientV3{next: &clientV3{}, groups: []string{delegationGroup}, isServiceIdentity: tt.isService, tokenExchange: tokenExchangerFunc(func(_ context.Context, req authn.TokenExchangeRequest) (*authn.TokenExchangeResponse, error) {
				exchanged = true
				require.Equal(t, tt.wantNamespace, req.Namespace)
				require.Equal(t, tt.wantSubject, req.SubjectToken)
				require.Equal(t, []string{delegationGroup}, req.Audiences)
				return nil, errStopAfterExchange
			})}
			err := tt.call(types.WithAuthInfo(context.Background(), tt.info), client)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.False(t, exchanged)
				return
			}
			require.ErrorIs(t, err, errStopAfterExchange)
			require.True(t, exchanged)
		})
	}
}

var errStopAfterExchange = fmt.Errorf("stop after exchange")

func TestClientV3PluginIDAudience(t *testing.T) {
	caller := &testCallerInfo{AuthInfo: authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{Rest: authn.AccessTokenClaims{Namespace: "stacks-1"}}), access: "access"}
	for _, tt := range []struct {
		name    string
		groups  []string
		group   string
		wantErr string
	}{
		{name: "any group without an allowlist", group: "second.grafana.app"},
		{name: "allowlisted group", groups: []string{delegationGroup}, group: delegationGroup},
		{name: "group outside the allowlist", groups: []string{delegationGroup}, group: "second.grafana.app", wantErr: "is not served by this plugin"},
		{name: "missing group", wantErr: "requires group and version"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			exchanged := false
			client, err := WithAuthentication(&clientV3{}, ClientV3Options{PluginID: "example-app", Groups: tt.groups, TokenExchanger: tokenExchangerFunc(func(_ context.Context, req authn.TokenExchangeRequest) (*authn.TokenExchangeResponse, error) {
				exchanged = true
				require.Equal(t, []string{"example-app"}, req.Audiences, "the plugin ID is the audience for every group")
				require.Equal(t, "stacks-1", req.Namespace)
				return nil, errStopAfterExchange
			})})
			require.NoError(t, err)
			_, err = client.CallRoute(types.WithAuthInfo(context.Background(), caller), pluginproto.CallRouteRequest_builder{Group: new(tt.group), Version: new("v1"), Namespace: new("stacks-1")}.Build())
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.False(t, exchanged)
				return
			}
			require.ErrorIs(t, err, errStopAfterExchange)
			require.True(t, exchanged)
		})
	}
}

func TestClientV3CheckHealthAudience(t *testing.T) {
	caller := &testCallerInfo{AuthInfo: authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{Rest: authn.AccessTokenClaims{Namespace: "stacks-1"}}), access: "access"}
	for _, tt := range []struct {
		name, pluginID, group, want, wantErr string
		groups                               []string
		resourceLess                         bool
	}{
		{name: "settings group without a plugin ID", groups: []string{delegationGroup}, group: delegationGroup, want: delegationGroup},
		{name: "settings group outside the allowlist", groups: []string{delegationGroup}, group: "second.grafana.app", wantErr: "is not served by this plugin"},
		{name: "settings group with a plugin ID", pluginID: "example-app", group: delegationGroup, want: "example-app"},
		{name: "process health", pluginID: "example-app", want: "example-app", resourceLess: true},
		{name: "no settings group", pluginID: "example-app", wantErr: "requires group and version"},
		{name: "no settings group or plugin ID", groups: []string{delegationGroup}, wantErr: "requires group and version"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			exchanged := false
			client, err := WithAuthentication(&clientV3{}, ClientV3Options{PluginID: tt.pluginID, Groups: tt.groups, TokenExchanger: tokenExchangerFunc(func(_ context.Context, req authn.TokenExchangeRequest) (*authn.TokenExchangeResponse, error) {
				exchanged = true
				require.Equal(t, []string{tt.want}, req.Audiences)
				require.Equal(t, "stacks-1", req.Namespace)
				return nil, errStopAfterExchange
			})})
			require.NoError(t, err)
			settings := pluginproto.ResourceObject_builder{Group: new(tt.group), Version: new("v1"), Namespace: new("stacks-1")}.Build()
			if tt.resourceLess {
				settings = nil
			}
			_, err = client.CheckHealth(types.WithAuthInfo(context.Background(), caller), pluginproto.CheckHealthRequest_builder{Resource: settings}.Build())
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.False(t, exchanged)
				return
			}
			require.ErrorIs(t, err, errStopAfterExchange)
			require.True(t, exchanged)
		})
	}
}

func TestServerAdmissionObjectNamespaces(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	keys := testSigningKey{key: &jose.JSONWebKey{Key: &key.PublicKey, KeyID: "test"}}
	authenticator := authn.NewAccessTokenAuthenticator(authn.NewAccessTokenVerifier(authn.VerifierConfig{AllowedAudiences: []string{delegationGroup}}, keys))
	object := func(ns string) []byte { return fmt.Appendf(nil, `{"metadata":{"namespace":%q}}`, ns) }
	for _, tt := range []struct {
		name             string
		tokenNamespace   string
		requestNamespace string
		objects          [][]byte // admission: new, old
		want             codes.Code
	}{
		{"same tenant", "stacks-1", "", [][]byte{object("stacks-1")}, codes.OK},
		{"delete carries only the old object", "stacks-1", "", [][]byte{nil, object("stacks-1")}, codes.OK},
		{"other tenant", "stacks-1", "", [][]byte{object("stacks-2")}, codes.PermissionDenied},
		{"old object in other tenant", "stacks-1", "", [][]byte{object("stacks-1"), object("stacks-2")}, codes.PermissionDenied},
		{"cluster-scoped object from tenant", "stacks-1", "", [][]byte{object("")}, codes.PermissionDenied},
		{"cluster-scoped object with wildcard", "*", "", [][]byte{object("")}, codes.OK},
		{"no objects", "stacks-1", "", [][]byte{nil}, codes.InvalidArgument},
		{"malformed object", "stacks-1", "", [][]byte{[]byte("not json")}, codes.InvalidArgument},
		{"request namespace", "stacks-1", "stacks-1", [][]byte{object("stacks-1"), object("stacks-1")}, codes.OK},
		{"request namespace in other tenant", "stacks-1", "stacks-2", [][]byte{object("stacks-2")}, codes.PermissionDenied},
		{"object outside the request namespace", "*", "stacks-1", [][]byte{object("stacks-2")}, codes.InvalidArgument},
		{"old object outside the request namespace", "*", "stacks-1", [][]byte{object("stacks-1"), object("stacks-2")}, codes.InvalidArgument},
		{"cluster-scoped object in a request namespace", "*", "stacks-1", [][]byte{object("")}, codes.InvalidArgument},
	} {
		t.Run(tt.name, func(t *testing.T) {
			received := make(chan struct{}, 1)
			server := &authenticationTestServer{check: func(context.Context) error { received <- struct{}{}; return nil }}
			protocol := delegationProtocol(t, testServerOptions{AdmissionServer: server, Authenticator: authenticator})
			token := signDelegationToken(t, key, authn.TokenTypeAccess, "access-policy:plugin", delegationGroup, authn.AccessTokenClaims{Namespace: tt.tokenNamespace})
			ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-access-token", token)), 5*time.Second)
			defer cancel()
			kind := pluginproto.GroupVersionKind_builder{Group: new(delegationGroup), Version: new("v1")}.Build()
			req := pluginproto.AdmissionReviewRequest_builder{Kind: kind, Namespace: new(tt.requestNamespace), ObjectBytes: tt.objects[0]}.Build()
			if len(tt.objects) > 1 {
				req.SetOldObjectBytes(tt.objects[1])
			}
			_, err = protocol.plugins[pluginKeyAdmission].(pluginproto.AdmissionServiceClient).AdmissionReview(ctx, req)
			require.Equal(t, tt.want, status.Code(err))
			if tt.want != codes.OK {
				require.Empty(t, received, "rejected requests must not invoke handlers")
			}
		})
	}
}

func TestServerConversionNamespaces(t *testing.T) {
	for _, tt := range []struct {
		name, tokenNamespace, requestNamespace string
		objects                                [][]byte
		want                                   codes.Code
	}{
		{name: "same tenant", tokenNamespace: "stacks-1", requestNamespace: "stacks-1", objects: [][]byte{delegationObject}, want: codes.OK},
		{name: "other tenant", tokenNamespace: "stacks-1", requestNamespace: "stacks-2", objects: [][]byte{delegationObject}, want: codes.PermissionDenied},
		{name: "missing request namespace from tenant", tokenNamespace: "stacks-1", objects: [][]byte{delegationObject}, want: codes.PermissionDenied},
		{name: "wildcard request from tenant", tokenNamespace: "stacks-1", requestNamespace: "*", want: codes.PermissionDenied},
		{name: "wildcard token for tenant", tokenNamespace: "*", requestNamespace: "stacks-1", objects: [][]byte{delegationObject}, want: codes.OK},
		{name: "wildcard token without request namespace", tokenNamespace: "*", objects: [][]byte{delegationObject}, want: codes.OK},
		{name: "missing token namespace", want: codes.PermissionDenied},
		{name: "empty batch with namespace", tokenNamespace: "stacks-1", requestNamespace: "stacks-1", want: codes.OK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			server := &authenticatedConversionServer{
				ConversionServiceServer: &authenticationTestServer{check: func(context.Context) error {
					called = true
					return nil
				}},
				auth: serverAuth{verifies: true},
			}
			req := pluginproto.ConvertObjectsRequest_builder{
				Target:    pluginproto.GroupVersionKind_builder{Group: new(delegationGroup), Version: new("v1")}.Build(),
				Namespace: new(tt.requestNamespace),
				Objects:   tt.objects,
			}.Build()
			// The plugin SDK's server has authenticated the caller.
			claims := jwt.Claims{Audience: jwt.Audience{delegationGroup}}
			ctx := types.WithAuthInfo(context.Background(), authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{
				Claims: claims,
				Rest:   authn.AccessTokenClaims{Namespace: tt.tokenNamespace},
			}))
			_, err := server.ConvertObjects(ctx, req)
			require.Equal(t, tt.want, status.Code(err))
			require.Equal(t, tt.want == codes.OK, called)
		})
	}
}

func TestServerPluginIDAudience(t *testing.T) {
	const pluginID = "example-app"
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	keys := testSigningKey{key: &jose.JSONWebKey{Key: &key.PublicKey, KeyID: "test", Algorithm: string(jose.ES256)}}
	authenticator := authn.NewAccessTokenAuthenticator(authn.NewAccessTokenVerifier(authn.VerifierConfig{AllowedAudiences: []string{pluginID, "other-app", delegationGroup, "second.grafana.app"}}, keys))
	for _, tt := range []struct {
		name, pluginID, audience, group, namespace string
		want                                       codes.Code
	}{
		{name: "plugin ID covers the group", pluginID: pluginID, audience: pluginID, group: delegationGroup, namespace: "stacks-1", want: codes.OK},
		{name: "plugin ID covers another served group", pluginID: pluginID, audience: pluginID, group: "second.grafana.app", namespace: "stacks-1", want: codes.OK},
		{name: "plugin ID still checks namespace", pluginID: pluginID, audience: pluginID, group: delegationGroup, namespace: "stacks-2", want: codes.PermissionDenied},
		{name: "another plugin's ID", pluginID: pluginID, audience: "other-app", group: delegationGroup, namespace: "stacks-1", want: codes.PermissionDenied},
		{name: "plugin ID not configured", audience: pluginID, group: delegationGroup, namespace: "stacks-1", want: codes.PermissionDenied},
		{name: "group token for another group", pluginID: pluginID, audience: delegationGroup, group: "second.grafana.app", namespace: "stacks-1", want: codes.PermissionDenied},
		{name: "group token", pluginID: pluginID, audience: delegationGroup, group: delegationGroup, namespace: "stacks-1", want: codes.OK},
	} {
		for _, method := range []string{pluginKeyAdmission, pluginKeyConversion, pluginKeyRouter} {
			t.Run(method+"/"+tt.name, func(t *testing.T) {
				received := make(chan struct{}, 1)
				server := &authenticationTestServer{check: func(context.Context) error { received <- struct{}{}; return nil }}
				protocol := delegationProtocol(t, testServerOptions{AdmissionServer: server, ConversionServer: server, RouteServer: server, Authenticator: authenticator, PluginID: tt.pluginID})
				token := signDelegationToken(t, key, authn.TokenTypeAccess, "access-policy:grafana", tt.audience, authn.AccessTokenClaims{Namespace: "stacks-1"})
				ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-access-token", token)), 5*time.Second)
				defer cancel()
				kind := pluginproto.GroupVersionKind_builder{Group: new(tt.group), Version: new("v1")}.Build()
				object := fmt.Appendf(nil, `{"metadata":{"namespace":%q}}`, tt.namespace)
				switch method {
				case pluginKeyAdmission:
					_, err = protocol.plugins[method].(pluginproto.AdmissionServiceClient).AdmissionReview(ctx, pluginproto.AdmissionReviewRequest_builder{Kind: kind, ObjectBytes: object}.Build())
				case pluginKeyConversion:
					_, err = protocol.plugins[method].(pluginproto.ConversionServiceClient).ConvertObjects(ctx, pluginproto.ConvertObjectsRequest_builder{
						Target:    kind,
						Namespace: new(tt.namespace),
						Objects:   [][]byte{object},
					}.Build())
				default:
					var stream grpc.ServerStreamingClient[pluginproto.CallRouteResponse]
					stream, err = protocol.plugins[method].(pluginproto.RouteServiceClient).CallRoute(ctx, pluginproto.CallRouteRequest_builder{Group: new(tt.group), Version: new("v1"), Namespace: new(tt.namespace)}.Build())
					require.NoError(t, err)
					_, err = stream.Recv()
				}
				require.Equal(t, tt.want, status.Code(err), "%v", err)
				if tt.want != codes.OK {
					require.Empty(t, received, "rejected requests must not invoke handlers")
				}
			})
		}
	}
}

func TestInsecureSkipAuthenticationParsesUnverifiedTokens(t *testing.T) {
	// Signed by a key the plugin has never seen, as a local host would.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	identity := authn.IDTokenClaims{Identifier: "42", Type: types.TypeUser, Username: "alice"}
	actor := &authn.ActorClaims{Subject: "user:42", IDTokenClaims: identity}
	// Neither the audience nor the namespace match the request; they are not checked.
	token := signDelegationToken(t, key, authn.TokenTypeAccess, "access-policy:grafana", "other.app", authn.AccessTokenClaims{Namespace: "stacks-9", Actor: actor})
	idToken := signDelegationToken(t, key, authn.TokenTypeID, "user:42", delegationGroup, authn.IDTokenClaims{Identifier: "42", Type: types.TypeUser})

	for _, method := range []string{pluginKeyAdmission, pluginKeyConversion, pluginKeyRouter} {
		for _, tt := range []struct {
			name     string
			md       metadata.MD
			want     codes.Code
			wantUser string
		}{
			{name: "unverified token", md: metadata.Pairs("x-access-token", token), wantUser: "alice"},
			{name: "no token", md: metadata.MD{}},
			{name: "malformed token", md: metadata.Pairs("x-access-token", "not-a-token"), want: codes.Unauthenticated},
			{name: "ID token instead of an access token", md: metadata.Pairs("x-access-token", idToken), want: codes.Unauthenticated},
			{name: "separate ID token", md: metadata.Pairs("x-access-token", token, "x-id-token", idToken), want: codes.Unauthenticated},
		} {
			t.Run(method+"/"+tt.name, func(t *testing.T) {
				received := make(chan context.Context, 1)
				server := &authenticationTestServer{check: func(ctx context.Context) error { received <- ctx; return nil }}
				protocol := delegationProtocol(t, testServerOptions{AdmissionServer: server, ConversionServer: server, RouteServer: server, InsecureSkipAuthentication: true})
				client, err := NewClientV3(protocol, ClientV3Options{})
				require.NoError(t, err)
				ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(context.Background(), tt.md), 5*time.Second)
				defer cancel()
				require.Equal(t, tt.want, status.Code(callDelegationMethod(ctx, client, method)))
				if tt.want != codes.OK {
					require.Empty(t, received, "rejected requests must not invoke handlers")
					return
				}
				info, ok := types.AuthInfoFrom(<-received)
				if tt.wantUser == "" {
					require.False(t, ok, "a request without a token has no identity")
					return
				}
				require.True(t, ok)
				require.Equal(t, tt.wantUser, info.GetUsername())
				require.Equal(t, "user:42", info.GetSubject())
				require.Equal(t, token, info.GetAccessToken(), "the token is kept for onward requests")
			})
		}
	}
}
