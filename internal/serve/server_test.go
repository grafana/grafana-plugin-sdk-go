package serve

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdminProbes(t *testing.T) {
	var ready atomic.Bool
	healthyErr, readyErr := error(nil), error(nil)
	healthyCalls, readyCalls := 0, 0
	handler := AdminHandler(&ready, false,
		func(context.Context) error { healthyCalls++; return healthyErr },
		func(context.Context) error { readyCalls++; return readyErr },
	)
	check := func(path string, code int) {
		t.Helper()
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, code, res.Code)
	}
	check("/healthz", 200)
	check("/readyz", 503)
	require.Equal(t, 0, readyCalls)
	ready.Store(true)
	check("/readyz", 200)
	readyErr = errors.New("warming up")
	check("/readyz", 503)
	check("/healthz", 200)
	healthyErr = errors.New("stuck")
	check("/healthz", 503)
	require.Equal(t, 3, healthyCalls)
	ready.Store(false)
	readyErr = nil
	check("/readyz", 503)
}
