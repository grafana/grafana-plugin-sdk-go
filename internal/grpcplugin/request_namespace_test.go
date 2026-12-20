package grpcplugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/config/env"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// A handler only forwards its context. The service adapter must attach the
// request namespace so a wildcard caller can make a scoped outgoing API call.
func TestServerScopesOutgoingRequests(t *testing.T) {
	exchanges := make(chan authn.TokenExchangeRequest, 1)
	exchangeAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request authn.TokenExchangeRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		exchanges <- request
		_, _ = w.Write([]byte(`{"data":{"token":"exchanged"}}`))
	}))
	t.Cleanup(exchangeAPI.Close)
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer exchanged" {
			t.Errorf("unexpected authorization: %q", r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(api.Close)
	t.Setenv(env.APIAccessCAPToken, "test-cap")
	t.Setenv(env.APIAccessTokenExchangeURL, exchangeAPI.URL)
	wrap, err := auth.NewTransportWrapper(auth.TransportConfig{Audiences: []string{delegationGroup}})
	require.NoError(t, err)
	client := &http.Client{Transport: wrap(nil)}
	claims := jwt.Claims{Audience: jwt.Audience{delegationGroup}}
	caller := &testCallerInfo{
		AuthInfo: authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{
			Claims: claims,
			Rest:   authn.AccessTokenClaims{Namespace: "*"},
		}),
		access: "caller-access-token",
	}
	ctx := types.WithAuthInfo(context.Background(), caller)
	server := &authenticationTestServer{check: func(ctx context.Context) error {
		info, ok := types.AuthInfoFrom(ctx)
		require.True(t, ok)
		require.Same(t, caller, info, "namespace scoping must retain the caller")
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, api.URL, nil)
		if err != nil {
			return err
		}
		response, err := client.Do(request)
		if err != nil {
			return err
		}
		return response.Body.Close()
	}}
	object := []byte(`{"metadata":{"namespace":"stacks-2"}}`)
	other := []byte(`{"metadata":{"namespace":"stacks-3"}}`)
	for _, tc := range []struct {
		name, method, namespace string
		object, oldObject       []byte
		wantErr                 bool
	}{
		{name: "admission", method: pluginKeyAdmission, object: object},
		{name: "delete admission", method: pluginKeyAdmission, oldObject: object},
		{name: "update admission", method: pluginKeyAdmission, object: object, oldObject: object},
		{name: "mixed admission stays unscoped", method: pluginKeyAdmission, object: object, oldObject: other, wantErr: true},
		{name: "conversion", method: pluginKeyConversion, namespace: "stacks-2"},
		{name: "wildcard conversion stays unscoped", method: pluginKeyConversion, namespace: "*", wantErr: true},
		{name: "route", method: pluginKeyRouter, namespace: "stacks-2"},
		{name: "cluster route stays unscoped", method: pluginKeyRouter, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := calls.Load()
			kind := pluginproto.GroupVersionKind_builder{Group: new(delegationGroup), Version: new("v1")}.Build()
			var err error
			switch tc.method {
			case pluginKeyAdmission:
				adapter := authenticatedAdmissionServer{AdmissionServiceServer: server, auth: serverAuth{verifies: true}}
				_, err = adapter.AdmissionReview(ctx, pluginproto.AdmissionReviewRequest_builder{Kind: kind, ObjectBytes: tc.object, OldObjectBytes: tc.oldObject}.Build())
			case pluginKeyConversion:
				adapter := authenticatedConversionServer{ConversionServiceServer: server, auth: serverAuth{verifies: true}}
				_, err = adapter.ConvertObjects(ctx, pluginproto.ConvertObjectsRequest_builder{Target: kind, Namespace: new(tc.namespace)}.Build())
			case pluginKeyRouter:
				adapter := authenticatedRouteServer{RouteServiceServer: server, auth: serverAuth{verifies: true}}
				err = adapter.CallRoute(pluginproto.CallRouteRequest_builder{Group: new(delegationGroup), Version: new("v1"), Namespace: new(tc.namespace)}.Build(), &authenticationTestStream{ctx: ctx})
			}
			if tc.wantErr {
				require.ErrorIs(t, err, auth.ErrNamespace)
				require.Empty(t, exchanges)
				require.Equal(t, before, calls.Load())
				return
			}
			require.NoError(t, err)
			require.Len(t, exchanges, 1)
			require.Equal(t, authn.TokenExchangeRequest{Namespace: "stacks-2", Audiences: []string{delegationGroup}, SubjectToken: "caller-access-token"}, <-exchanges)
			require.Equal(t, before+1, calls.Load())
		})
	}
}

func TestLocalRequestsCarryNamespaceWithoutCaller(t *testing.T) {
	calls := 0
	server := &authenticationTestServer{check: func(ctx context.Context) error {
		ns, err := auth.RequestNamespace(ctx)
		require.NoError(t, err)
		require.Equal(t, "tenant", ns)
		_, hasCaller := types.AuthInfoFrom(ctx)
		require.False(t, hasCaller)
		calls++
		return nil
	}}
	a := serverAuth{insecure: true}
	kind := pluginproto.GroupVersionKind_builder{Group: new("example.app"), Version: new("v1")}.Build()
	parent := pluginproto.ResourceObject_builder{Group: new("example.app"), Version: new("v1"), Namespace: new("tenant")}.Build()
	admission := authenticatedAdmissionServer{server, a}
	_, err := admission.AdmissionReview(t.Context(), pluginproto.AdmissionReviewRequest_builder{Kind: kind, ObjectBytes: []byte(`{"metadata":{"namespace":"tenant"}}`)}.Build())
	require.NoError(t, err)
	conversion := authenticatedConversionServer{server, a}
	_, err = conversion.ConvertObjects(t.Context(), pluginproto.ConvertObjectsRequest_builder{Target: kind, Namespace: new("tenant")}.Build())
	require.NoError(t, err)
	route := authenticatedRouteServer{server, a}
	require.NoError(t, route.CallRoute(pluginproto.CallRouteRequest_builder{Group: new("example.app"), Version: new("v1"), Namespace: new("tenant")}.Build(), &authenticationTestStream{ctx: t.Context()}))
	health := authenticatedHealthServer{server, a}
	_, err = health.CheckHealth(t.Context(), pluginproto.CheckHealthRequest_builder{Resource: parent}.Build())
	require.NoError(t, err)
	data := authenticatedDataServer{server, a}
	require.NoError(t, data.QueryChunkedData(pluginproto.QueryChunkedDataRequest_builder{Resource: parent}.Build(), validationDataStream{ctx: t.Context()}))
	require.Equal(t, 5, calls)
}
