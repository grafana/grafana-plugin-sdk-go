package grpcplugin

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resourceclient"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const testGroup = "example.grafana.app"

type signingKey struct{ key *jose.JSONWebKey }

func (k signingKey) Get(context.Context, string) (*jose.JSONWebKey, error) { return k.key, nil }

type admissionFunc func(context.Context, *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error)

func (f admissionFunc) AdmissionReview(ctx context.Context, req *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
	return f(ctx, req)
}

func admissionRequest() *pluginproto.AdmissionReviewRequest {
	return pluginproto.AdmissionReviewRequest_builder{
		Kind:        pluginproto.GroupVersionKind_builder{Group: new(testGroup), Version: new("v1"), Kind: new("Example")}.Build(),
		ObjectBytes: []byte(`{"metadata":{"namespace":"stacks-1"}}`),
	}.Build()
}

// testTokens signs access tokens for alice, and verifies them for the plugin ID and testGroup.
func testTokens(t *testing.T) (sign func(audience string) string, authenticator authn.Authenticator) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	keys := signingKey{key: &jose.JSONWebKey{Key: &key.PublicKey, KeyID: "test"}}
	sign = func(audience string) string {
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(authn.TokenTypeAccess)).WithHeader("kid", "test"))
		require.NoError(t, err)
		claims := authn.AccessTokenClaims{Namespace: "stacks-1", Actor: &authn.ActorClaims{
			Subject: "user:alice", Type: types.TypeUser, Identifier: "alice",
		}}
		token, err := jwt.Signed(signer).Claims(jwt.Claims{Subject: "access-policy:app", Audience: jwt.Audience{audience}, Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour))}).Claims(claims).Serialize()
		require.NoError(t, err)
		return token
	}
	return sign, authn.NewAccessTokenAuthenticator(authn.NewAccessTokenVerifier(authn.VerifierConfig{AllowedAudiences: []string{"example-app", testGroup}}, keys))
}

func withToken(ctx context.Context, token string) context.Context {
	return metadata.NewOutgoingContext(ctx, metadata.Pairs("x-access-token", token))
}

func TestNewInProcessClient(t *testing.T) {
	sign, authenticator := testTokens(t)
	withToken := func(token string) context.Context { return withToken(t.Context(), token) }

	var caller string
	handlers := plugin.Handlers{Admission: admissionFunc(func(ctx context.Context, _ *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
		if info, ok := types.AuthInfoFrom(ctx); ok {
			caller = info.GetUID()
		}
		return pluginproto.AdmissionReviewResponse_builder{}.Build(), nil
	})}
	client, stop, err := NewInProcessClient(handlers, ServiceOptions{
		PluginID:       "example-app",
		Authentication: auth.Settings{Authenticator: authenticator},
	})
	require.NoError(t, err)
	defer stop()

	t.Run("the caller reaches the handler", func(t *testing.T) {
		_, err := client.AdmissionReview(withToken(sign(testGroup)), admissionRequest())
		require.NoError(t, err)
		require.Equal(t, "user:alice", caller)
	})
	t.Run("an unsigned request is rejected", func(t *testing.T) {
		_, err := client.AdmissionReview(t.Context(), admissionRequest())
		require.Equal(t, codes.Unauthenticated, status.Code(err), err)
	})
	t.Run("a token for another group is rejected", func(t *testing.T) {
		_, err := client.AdmissionReview(withToken(sign("other.grafana.app")), admissionRequest())
		require.Error(t, err)
	})
	t.Run("a request without a group and version is rejected", func(t *testing.T) {
		_, err := client.AdmissionReview(withToken(sign(testGroup)), pluginproto.AdmissionReviewRequest_builder{}.Build())
		require.Equal(t, codes.InvalidArgument, status.Code(err), err)
	})
	t.Run("health without a resource is healthy", func(t *testing.T) {
		resp, err := client.CheckHealth(withToken(sign("example-app")), pluginproto.CheckHealthRequest_builder{}.Build())
		require.NoError(t, err)
		require.Equal(t, pluginproto.CheckHealthResponse_HEALTH_STATUS_OK, resp.GetStatus())
	})
	t.Run("unconfigured services are unimplemented", func(t *testing.T) {
		_, err := client.ConvertObjects(withToken(sign(testGroup)), pluginproto.ConvertObjectsRequest_builder{}.Build())
		require.Equal(t, codes.Unimplemented, status.Code(err), err)
	})
}

func TestNewInProcessClientAllowsWithoutAdmission(t *testing.T) {
	client, stop, err := NewInProcessClient(plugin.Handlers{}, ServiceOptions{Authentication: auth.Settings{InsecureSkipAuthentication: true}})
	require.NoError(t, err)
	t.Cleanup(stop)

	rsp, err := client.AdmissionReview(t.Context(), admissionRequest())
	require.NoError(t, err)
	require.True(t, rsp.GetAllowed())
}

func TestNewInProcessClientRecoversPanics(t *testing.T) {
	handlers := plugin.Handlers{Admission: admissionFunc(func(context.Context, *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
		panic("boom")
	})}
	client, stop, err := NewInProcessClient(handlers, ServiceOptions{Authentication: auth.Settings{InsecureSkipAuthentication: true}})
	require.NoError(t, err)
	defer stop()
	_, err = client.AdmissionReview(t.Context(), admissionRequest())
	require.Equal(t, codes.Unknown, status.Code(err), err)
}

func TestNewInProcessClientNeedsAnAuthenticator(t *testing.T) {
	handlers := plugin.Handlers{Admission: admissionFunc(func(context.Context, *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
		t.Fatal("the handler must not be called")
		return nil, nil
	})}
	client, stop, err := NewInProcessClient(handlers, ServiceOptions{})
	require.NoError(t, err)
	defer stop()
	_, err = client.AdmissionReview(t.Context(), admissionRequest())
	require.Equal(t, codes.FailedPrecondition, status.Code(err), err)
}

// A host that serves the handlers on its own server verifies tokens with its interceptors.
func TestRegisterServices(t *testing.T) {
	sign, authenticator := testTokens(t)
	settings := auth.Settings{Authenticator: authenticator}
	reqAuth := auth.NewRequestAuthenticator(settings)
	server := grpc.NewServer(grpc.UnaryInterceptor(reqAuth.UnaryServerInterceptor()), grpc.StreamInterceptor(reqAuth.StreamServerInterceptor()))
	called := false
	handlers := plugin.Handlers{Admission: admissionFunc(func(context.Context, *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
		called = true
		return pluginproto.AdmissionReviewResponse_builder{}.Build(), nil
	})}
	require.NoError(t, RegisterServices(server, handlers, ServiceOptions{PluginID: "example-app", Authentication: settings}))
	lis := bufconn.Listen(1 << 20)
	go func() { _ = server.Serve(lis) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///test",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	client, err := NewClientV3FromConn(conn, ClientV3Options{})
	require.NoError(t, err)

	_, err = client.AdmissionReview(withToken(t.Context(), sign(testGroup)), admissionRequest())
	require.NoError(t, err)
	require.True(t, called)
	_, err = client.AdmissionReview(t.Context(), admissionRequest())
	require.Equal(t, codes.Unauthenticated, status.Code(err), err)
}

func TestHandlerErrorsOverGRPC(t *testing.T) {
	st, err := status.New(codes.Unimplemented, "unsupported operation").WithDetails(&errdetails.ErrorInfo{
		Domain: "example.com", Reason: "UNSUPPORTED",
	})
	require.NoError(t, err)
	handlers := plugin.Handlers{
		Admission: admissionFunc(func(context.Context, *pluginproto.AdmissionReviewRequest) (*pluginproto.AdmissionReviewResponse, error) {
			return nil, backend.DownstreamError(st.Err())
		}),
		CallRoute: plugin.CallRouteHandlerFunc(func(*pluginproto.CallRouteRequest, grpc.ServerStreamingServer[pluginproto.CallRouteResponse]) error {
			return &apierrors.StatusError{ErrStatus: metav1.Status{
				Code: http.StatusUnprocessableEntity, Reason: metav1.StatusReasonInvalid, Message: "check the title",
				Details: &metav1.StatusDetails{Causes: []metav1.StatusCause{{Field: "spec.title", Message: "required"}}},
			}}
		}),
	}
	client, stop, err := NewInProcessClient(handlers, ServiceOptions{Authentication: auth.Settings{InsecureSkipAuthentication: true}})
	require.NoError(t, err)
	t.Cleanup(stop)

	// An implemented admission handler returning Unimplemented must not turn into an allow.
	_, err = client.AdmissionReview(t.Context(), admissionRequest())
	require.Equal(t, codes.Unimplemented, status.Code(err))
	require.Equal(t, "unsupported operation", status.Convert(err).Message())
	require.Equal(t, backend.ErrorSourceDownstream, backend.ErrorSourceFromError(err))
	require.True(t, backend.IsDownstreamError(err))
	require.Equal(t, backend.ErrorSourceDownstream, backend.ErrorResponseWithErrorSource(err).ErrorSource)
	details := status.Convert(err).Details()
	require.Len(t, details, 2)
	require.Equal(t, "example.com", details[0].(*errdetails.ErrorInfo).GetDomain())

	stream, err := client.CallRoute(t.Context(), pluginproto.CallRouteRequest_builder{
		Group: new(testGroup), Version: new("v1"), Path: new("example"),
	}.Build())
	require.NoError(t, err)
	_, err = stream.Recv()
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.True(t, backend.IsPluginError(err))
	result, ok := resourceclient.StatusFromError(err)
	require.True(t, ok)
	require.EqualValues(t, http.StatusUnprocessableEntity, result.Status().Code)
	require.Equal(t, metav1.StatusReasonInvalid, result.Status().Reason)
	require.Equal(t, "check the title", result.Status().Message)
	require.Equal(t, "spec.title", result.Status().Details.Causes[0].Field)
}
