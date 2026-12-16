package resourceclient

import (
	"context"
	"errors"
	"github.com/grafana/grafana-plugin-sdk-go/v4/resource"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"testing"
)

func TestTypedListAll(t *testing.T) {
	for _, mode := range []string{"success", "failure", "repeated token", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			failure := errors.New("page failed")
			calls := 0
			opts := resource.ListOptions{Continue: "start", Limit: 2, ResourceVersion: "42", LabelFilters: []string{"a=b"}, FieldSelectors: []string{"spec.x=1"}}
			cli := &mockClient{ListFunc: func(_ context.Context, ns string, got resource.ListOptions) (resource.ListObject, error) {
				require.Equal(t, "tenant", ns)
				expected := opts
				if calls > 0 {
					expected.Continue = "next"
				}
				require.Equal(t, expected, got)
				calls++
				if calls == 2 && mode == "failure" {
					return nil, failure
				}
				page := &resource.UntypedList{}
				page.SetItems([]runtime.Object{&resource.UntypedObject{}})
				page.SetResourceVersion("42")
				if calls == 1 || mode == "repeated token" {
					page.SetContinue("next")
				}
				if mode == "canceled" {
					cancel()
				}
				return page, nil
			}}
			typed := NewTypedClient[*resource.UntypedObject, *resource.UntypedList](cli, resource.Kind{})
			result, err := NewNamespaced(typed, "tenant").ListAll(ctx, opts)
			switch mode {
			case "success":
				require.NoError(t, err)
				require.Len(t, result.GetItems(), 2)
				require.Empty(t, result.GetContinue())
				require.Equal(t, 2, calls)
			case "failure":
				require.ErrorIs(t, err, failure)
				require.Nil(t, result)
			case "repeated token":
				require.ErrorContains(t, err, "repeated continuation")
				require.Nil(t, result)
				require.Equal(t, 2, calls)
			case "canceled":
				require.ErrorIs(t, err, context.Canceled)
				require.Nil(t, result)
				require.Equal(t, 1, calls)
			}
			require.Equal(t, "start", opts.Continue)
		})
	}
}
