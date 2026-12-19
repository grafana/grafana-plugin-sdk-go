package auth

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/grafana/authlib/authn"
	"github.com/grafana/authlib/types"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"
)

func observationCount(t *testing.T, observer prometheus.Observer) uint64 {
	t.Helper()
	var metric dto.Metric
	require.NoError(t, observer.(prometheus.Metric).Write(&metric))
	return metric.GetHistogram().GetSampleCount()
}

func TestAuthenticationMetrics(t *testing.T) {
	m := authenticationMetrics()
	for _, tc := range []struct {
		name     string
		err      error
		observer prometheus.Observer
	}{
		{"success", nil, m.success},
		{"rejected", authn.ErrInvalidAudience, m.rejected},
		{"error", errors.New("unavailable"), m.failed},
		{"canceled", context.Canceled, m.canceled},
		{"deadline", context.DeadlineExceeded, m.canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := observationCount(t, tc.observer)
			a := authenticatorFunc(func(context.Context, authn.TokenProvider) (types.AuthInfo, error) {
				return authn.NewAccessTokenAuthInfo(authn.Claims[authn.AccessTokenClaims]{}), tc.err
			})
			_, err := AuthenticateAccessToken(t.Context(), a, "token")
			require.Equal(t, tc.err == nil, err == nil)
			require.Equal(t, before+1, observationCount(t, tc.observer))
		})
	}
}

func TestSigningKeyMetrics(t *testing.T) {
	m := signingKeyMetrics()
	keys, server, clock := newTestRemoteKeys(t, publicJWKS(t, testPublicKey(t, "a")))
	beforeWait, beforeHit := testutil.ToFloat64(m.wait), testutil.ToFloat64(m.hit)
	beforeSuccess := observationCount(t, m.success)
	_, err := keys.Get(t.Context(), "a")
	require.NoError(t, err)
	_, err = keys.Get(t.Context(), "a")
	require.NoError(t, err)
	require.Equal(t, beforeWait+1, testutil.ToFloat64(m.wait))
	require.Equal(t, beforeHit+1, testutil.ToFloat64(m.hit))
	require.Equal(t, beforeSuccess+1, observationCount(t, m.success))

	rejected := testutil.ToFloat64(m.rejected)
	_, err = keys.Get(t.Context(), "missing")
	require.Error(t, err)
	require.Equal(t, rejected+1, testutil.ToFloat64(m.rejected))

	background := testutil.ToFloat64(m.background)
	clock.Advance(jwksRefreshInterval)
	_, err = keys.Get(t.Context(), "a")
	require.NoError(t, err)
	waitForRefresh(t, keys, clock)
	require.Equal(t, background+1, testutil.ToFloat64(m.background))
	require.Equal(t, beforeSuccess+2, observationCount(t, m.success))

	failed := observationCount(t, m.failed)
	server.set(http.StatusServiceUnavailable, "")
	clock.Advance(jwksMaxAge + time.Second)
	_, err = keys.Get(t.Context(), "a")
	require.Error(t, err)
	require.Equal(t, failed+1, observationCount(t, m.failed))
}

func publicJWKS(t *testing.T, key jose.JSONWebKey) string {
	t.Helper()
	raw, err := key.MarshalJSON()
	require.NoError(t, err)
	return `{"keys":[` + string(raw) + `]}`
}

func BenchmarkAuthenticationMetric(b *testing.B) {
	m := authenticationMetrics()
	b.ReportAllocs()
	for b.Loop() {
		m.observe(time.Now(), nil)
	}
}
