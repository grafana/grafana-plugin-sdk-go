package auth

import (
	"context"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/requestcontext"
	"testing"

	"github.com/grafana/authlib/types"
	"github.com/stretchr/testify/require"
)

func TestWithRequestNamespace(t *testing.T) {
	for name, tc := range map[string]struct {
		caller    *callerInfo
		namespace string
		wantErr   bool
	}{
		"background work": {namespace: "stacks-1"},
		"matching caller": {caller: &callerInfo{accessToken: "access", namespace: "stacks-1"}, namespace: "stacks-1"},
		"wildcard caller": {caller: &callerInfo{accessToken: "access", namespace: "*"}, namespace: "stacks-1"},
		"another tenant":  {caller: &callerInfo{accessToken: "access", namespace: "stacks-2"}, namespace: "stacks-1", wantErr: true},
		"unscoped caller": {caller: &callerInfo{accessToken: "access"}, namespace: "stacks-1", wantErr: true},
		"empty namespace": {wantErr: true},
		"wildcard scope":  {namespace: "*", wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.caller != nil {
				ctx = types.WithAuthInfo(ctx, tc.caller)
			}
			scoped, err := WithRequestNamespace(ctx, tc.namespace)
			if tc.wantErr {
				require.ErrorIs(t, err, ErrNamespace)
				require.Nil(t, scoped)
				return
			}
			require.NoError(t, err)
			caller, ok := types.AuthInfoFrom(scoped)
			if tc.caller != nil {
				require.True(t, ok)
				require.Same(t, tc.caller, caller, "scoping preserves the caller")
			} else {
				require.False(t, ok, "scoping does not create an identity")
			}
			namespace, err := requestNamespace(scoped, caller)
			require.NoError(t, err)
			require.Equal(t, tc.namespace, namespace)
			require.Empty(t, requestcontext.Namespace(ctx), "the parent context is unchanged")
			cancel()
			require.ErrorIs(t, scoped.Err(), context.Canceled)
		})
	}
}
