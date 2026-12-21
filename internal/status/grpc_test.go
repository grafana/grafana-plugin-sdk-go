package status_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	sdkstatus "github.com/grafana/grafana-plugin-sdk-go/v3/internal/status"
)

func TestGRPCSource(t *testing.T) {
	require.Nil(t, sdkstatus.GRPCStatus(nil))
	for _, tc := range []struct {
		err    error
		code   codes.Code
		source sdkstatus.Source
	}{
		{errors.New("ordinary"), codes.Unknown, sdkstatus.SourcePlugin},
		{fmt.Errorf("wait: %w", context.Canceled), codes.Canceled, sdkstatus.SourceDownstream},
		{context.DeadlineExceeded, codes.DeadlineExceeded, sdkstatus.SourceDownstream},
		{sdkstatus.PluginError(context.DeadlineExceeded), codes.DeadlineExceeded, sdkstatus.SourcePlugin},
		{sdkstatus.DownstreamError(status.Error(codes.Unavailable, "busy")), codes.Unavailable, sdkstatus.SourceDownstream},
	} {
		st := sdkstatus.GRPCStatus(tc.err)
		require.Equal(t, tc.code, st.Code())
		require.Equal(t, tc.source, sdkstatus.SourceFromError(fmt.Errorf("received: %w", st.Err())))
		require.Len(t, sdkstatus.GRPCStatus(st.Err()).Details(), 1)
		changed := sdkstatus.GRPCStatus(sdkstatus.PluginError(st.Err()))
		require.Len(t, changed.Details(), 1)
		require.False(t, sdkstatus.IsDownstreamHTTPError(changed.Err()))
		require.Equal(t, sdkstatus.SourcePlugin, sdkstatus.SourceFromError(changed.Err()))
		require.Equal(t, tc.source, sdkstatus.SourceFromError(st.Err()))
	}
}

func TestOtherErrorInfoDoesNotSpecifyPluginSource(t *testing.T) {
	st, err := status.New(codes.PermissionDenied, "denied").WithDetails(&errdetails.ErrorInfo{
		Domain: "example.org", Reason: "ERROR_SOURCE", Metadata: map[string]string{"source": "downstream"},
	})
	require.NoError(t, err)
	require.Empty(t, sdkstatus.ExplicitSource(st.Err()))
}
