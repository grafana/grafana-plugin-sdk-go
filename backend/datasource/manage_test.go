package datasource

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/backend/instancemgmt"
)

func TestManageAppliesLicensing(t *testing.T) {
	licensingErr := errors.New("licensing failed")
	called := false

	err := Manage("my-datasource", func(context.Context, backend.DataSourceInstanceSettings) (instancemgmt.Instance, error) {
		return struct{}{}, nil
	}, ManageOpts{
		GRPCSettings: backend.GRPCSettings{MaxReceiveMsgSize: 1},
		Licensing: func(pluginID string, opts backend.ServeOpts) (backend.ServeOpts, error) {
			called = true
			require.Equal(t, "my-datasource", pluginID)
			require.NotNil(t, opts.CheckHealthHandler)
			require.NotNil(t, opts.CallResourceHandler)
			require.NotNil(t, opts.QueryDataHandler)
			require.NotNil(t, opts.StreamHandler)
			require.Equal(t, 1, opts.GRPCSettings.MaxReceiveMsgSize)
			return backend.ServeOpts{}, licensingErr
		},
	})

	require.True(t, called)
	require.ErrorIs(t, err, licensingErr)
}
