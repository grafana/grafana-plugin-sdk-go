package grpcplugin

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"io"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestServerRejectsCredentialConfusion(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	keys := testSigningKey{key: &jose.JSONWebKey{Key: &key.PublicKey, KeyID: "test"}}
	authenticator := authn.NewDefaultAuthenticator(
		authn.NewAccessTokenVerifier(authn.VerifierConfig{AllowedAudiences: []string{delegationGroup, "other.app"}}, keys),
		authn.NewIDTokenVerifier(authn.VerifierConfig{}, keys),
	)
	identity := authn.IDTokenClaims{Type: types.TypeUser, Identifier: "alice"}
	claims := authn.AccessTokenClaims{Namespace: "stacks-1", Actor: &authn.ActorClaims{
		Subject: "user:alice", IDTokenClaims: identity,
	}}
	token := signDelegationToken(t, key, authn.TokenTypeAccess, "access-policy:plugin", delegationGroup, claims)
	wrongAudience := signDelegationToken(t, key, authn.TokenTypeAccess, "access-policy:plugin", "other.app", claims)
	otherIdentity := signDelegationToken(t, key, authn.TokenTypeID, "user:bob", delegationGroup,
		authn.IDTokenClaims{Type: types.TypeUser, Identifier: "bob", Namespace: "stacks-1"})
	for _, method := range []string{pluginKeyAdmission, pluginKeyConversion, pluginKeyRouter} {
		for _, tt := range []struct {
			name string
			md   metadata.MD
			want codes.Code
		}{
			{"different request audience", metadata.Pairs("x-access-token", wrongAudience), codes.PermissionDenied},
			{"separate identity override", metadata.Pairs("x-access-token", token, "x-id-token", otherIdentity), codes.Unauthenticated},
			{"duplicate access tokens", metadata.Pairs("x-access-token", token, "x-access-token", wrongAudience), codes.Unauthenticated},
		} {
			t.Run(method+"/"+tt.name, func(t *testing.T) {
				called := make(chan struct{}, 1)
				server := &authenticationTestServer{check: func(context.Context) error { called <- struct{}{}; return nil }}
				protocol := delegationProtocol(t, testServerOptions{AdmissionServer: server, ConversionServer: server, RouteServer: server, Authenticator: authenticator})
				client, err := NewClientV3(protocol, ClientV3Options{})
				require.NoError(t, err)
				ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(context.Background(), tt.md), 5*time.Second)
				defer cancel()
				require.Equal(t, tt.want, status.Code(callDelegationMethod(ctx, client, method)))
				require.Empty(t, called, "rejected requests must not invoke handlers")
			})
		}
	}
}

func TestServerRequestScope(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	keys := testSigningKey{key: &jose.JSONWebKey{Key: &key.PublicKey, KeyID: "test"}}
	authenticator := authn.NewAccessTokenAuthenticator(authn.NewAccessTokenVerifier(authn.VerifierConfig{AllowedAudiences: []string{delegationGroup}}, keys))
	for _, tt := range []struct {
		name, tokenNamespace, requestNamespace string
		want                                   codes.Code
	}{
		{"same tenant", "stacks-1", "stacks-1", codes.OK},
		{"different tenant", "stacks-1", "stacks-2", codes.PermissionDenied},
		{"cluster request from tenant", "stacks-1", "", codes.OK},
		{"wildcard request from tenant", "stacks-1", "*", codes.PermissionDenied},
		{"wildcard token for tenant", "*", "stacks-1", codes.OK},
		{"wildcard token for cluster", "*", "", codes.OK},
		{"missing token namespace", "", "", codes.PermissionDenied},
	} {
		t.Run(tt.name, func(t *testing.T) {
			received := make(chan struct{}, 1)
			server := &authenticationTestServer{check: func(context.Context) error { received <- struct{}{}; return nil }}
			protocol := delegationProtocol(t, testServerOptions{RouteServer: server, Authenticator: authenticator})
			client := protocol.plugins[pluginKeyRouter].(pluginproto.RouteServiceClient)
			token := signDelegationToken(t, key, authn.TokenTypeAccess, "access-policy:plugin", delegationGroup, authn.AccessTokenClaims{Namespace: tt.tokenNamespace})
			ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-access-token", token)), 5*time.Second)
			defer cancel()
			req := &pluginproto.CallRouteRequest{}
			req.SetGroup(delegationGroup)
			req.SetVersion("v1")
			req.SetNamespace(tt.requestNamespace)
			stream, err := client.CallRoute(ctx, req)
			require.NoError(t, err)
			_, err = stream.Recv()
			require.Equal(t, tt.want, status.Code(err))
			if tt.want != codes.OK {
				require.Empty(t, received)
			}
		})
	}

	for _, tt := range []struct {
		name   string
		target *pluginproto.GroupVersionKind
		want   codes.Code
	}{
		{name: "missing conversion target", want: codes.InvalidArgument},
		{name: "missing target group", target: &pluginproto.GroupVersionKind{}, want: codes.InvalidArgument},
		{name: "target group outside token audience", target: pluginproto.GroupVersionKind_builder{Group: new("other.app"), Version: new("v1")}.Build(), want: codes.PermissionDenied},
	} {
		t.Run(tt.name, func(t *testing.T) {
			received := make(chan struct{}, 1)
			server := &authenticationTestServer{check: func(context.Context) error { received <- struct{}{}; return nil }}
			protocol := delegationProtocol(t, testServerOptions{ConversionServer: server, Authenticator: authenticator})
			client := protocol.plugins[pluginKeyConversion].(pluginproto.ConversionServiceClient)
			token := signDelegationToken(t, key, authn.TokenTypeAccess, "access-policy:plugin", delegationGroup, authn.AccessTokenClaims{Namespace: "stacks-1"})
			ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-access-token", token)), 5*time.Second)
			defer cancel()
			req := &pluginproto.ConvertObjectsRequest{}
			req.SetTarget(tt.target)
			req.SetNamespace("stacks-1")
			req.SetObjects([][]byte{delegationObject})
			_, err := client.ConvertObjects(ctx, req)
			require.Equal(t, tt.want, status.Code(err))
			require.Empty(t, received)
		})
	}
}

func TestServerDiagnosticsScope(t *testing.T) {
	const pluginID = "example-app"
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	keys := testSigningKey{key: &jose.JSONWebKey{Key: &key.PublicKey, KeyID: "test"}}
	authenticator := authn.NewAccessTokenAuthenticator(authn.NewAccessTokenVerifier(authn.VerifierConfig{AllowedAudiences: []string{pluginID, delegationGroup}}, keys))
	for _, tt := range []struct {
		name, audience, tokenNamespace, requestNamespace, group string
		health, metrics                                         codes.Code
	}{
		{"plugin audience, same tenant", pluginID, "stacks-1", "stacks-1", delegationGroup, codes.OK, codes.PermissionDenied},
		{"plugin audience, other tenant", pluginID, "stacks-1", "stacks-2", delegationGroup, codes.PermissionDenied, codes.PermissionDenied},
		{"plugin audience, wildcard token", pluginID, "*", "stacks-1", delegationGroup, codes.OK, codes.OK},
		{"plugin audience, settings group", pluginID, "stacks-1", "stacks-1", delegationGroup, codes.OK, codes.PermissionDenied},
		{"group audience, no settings group", delegationGroup, "*", "stacks-1", "", codes.InvalidArgument, codes.PermissionDenied},
		{"group audience, settings group", delegationGroup, "stacks-1", "stacks-1", delegationGroup, codes.OK, codes.PermissionDenied},
		{"group audience, other settings group", delegationGroup, "stacks-1", "stacks-1", "other.app", codes.PermissionDenied, codes.PermissionDenied},
	} {
		t.Run(tt.name, func(t *testing.T) {
			received := make(chan struct{}, 2)
			server := &authenticationTestServer{check: func(context.Context) error { received <- struct{}{}; return nil }}
			protocol := delegationProtocol(t, testServerOptions{HealthServer: server, MetricsServer: server, Authenticator: authenticator, PluginID: pluginID})
			client := protocol.plugins[pluginKeyHealth].(pluginproto.HealthServiceClient)
			token := signDelegationToken(t, key, authn.TokenTypeAccess, "access-policy:plugin", tt.audience, authn.AccessTokenClaims{Namespace: tt.tokenNamespace})
			ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-access-token", token)), 5*time.Second)
			defer cancel()

			req := &pluginproto.CheckHealthRequest{}
			req.SetResource(pluginproto.ResourceObject_builder{Group: new(tt.group), Version: new("v1"), Namespace: new(tt.requestNamespace)}.Build())
			_, err := client.CheckHealth(ctx, req)
			require.Equal(t, tt.health, status.Code(err), "CheckHealth")

			_, err = protocol.plugins[pluginKeyMetrics].(pluginproto.MetricsServiceClient).CollectMetrics(ctx, &pluginproto.CollectMetricsRequest{})
			require.Equal(t, tt.metrics, status.Code(err), "CollectMetrics")

			want := 0
			for _, c := range []codes.Code{tt.health, tt.metrics} {
				if c == codes.OK {
					want++
				}
			}
			require.Len(t, received, want)
		})
	}
}

func TestServerDataScope(t *testing.T) {
	const pluginID = "example-datasource"
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	keys := testSigningKey{key: &jose.JSONWebKey{Key: &key.PublicKey, KeyID: "test"}}
	authenticator := authn.NewAccessTokenAuthenticator(authn.NewAccessTokenVerifier(authn.VerifierConfig{AllowedAudiences: []string{pluginID, delegationGroup}}, keys))
	for _, tt := range []struct {
		name, audience, tokenNamespace, requestNamespace, group string
		want                                                    codes.Code
	}{
		{"plugin audience, same tenant", pluginID, "stacks-1", "stacks-1", delegationGroup, codes.OK},
		{"plugin audience, other tenant", pluginID, "stacks-1", "stacks-2", delegationGroup, codes.PermissionDenied},
		{"plugin audience, wildcard token", pluginID, "*", "stacks-1", delegationGroup, codes.OK},
		{"group audience, no settings group", delegationGroup, "*", "stacks-1", "", codes.InvalidArgument},
		{"group audience, settings group", delegationGroup, "stacks-1", "stacks-1", delegationGroup, codes.OK},
		{"group audience, other settings group", delegationGroup, "stacks-1", "stacks-1", "other.app", codes.PermissionDenied},
		{"group audience, settings group, other tenant", delegationGroup, "stacks-1", "stacks-2", delegationGroup, codes.PermissionDenied},
	} {
		t.Run(tt.name, func(t *testing.T) {
			received := make(chan string, 1)
			server := &authenticationTestServer{check: func(ctx context.Context) error {
				info, _ := types.AuthInfoFrom(ctx)
				received <- info.GetNamespace()
				return nil
			}}
			protocol := delegationProtocol(t, testServerOptions{DataServer: server, Authenticator: authenticator, PluginID: pluginID})
			client := protocol.plugins[pluginKeyData].(pluginproto.QueryChunkedDataClient)
			token := signDelegationToken(t, key, authn.TokenTypeAccess, "access-policy:plugin", tt.audience, authn.AccessTokenClaims{Namespace: tt.tokenNamespace})
			ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-access-token", token)), 5*time.Second)
			defer cancel()

			req := &pluginproto.QueryChunkedDataRequest{}
			req.SetResource(pluginproto.ResourceObject_builder{Group: new(tt.group), Version: new("v1"), Namespace: new(tt.requestNamespace)}.Build())
			stream, err := client.QueryChunkedData(ctx, req)
			require.NoError(t, err)
			_, err = stream.Recv()
			if tt.want == codes.OK {
				require.ErrorIs(t, err, io.EOF)
				require.Len(t, received, 1)
				return
			}
			require.Equal(t, tt.want, status.Code(err))
			require.Empty(t, received)
		})
	}
}
