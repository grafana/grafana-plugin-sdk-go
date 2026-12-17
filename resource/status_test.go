package resource_test

import (
	jsonv1 "encoding/json"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestAccessorStatusContainers(t *testing.T) {
	type catalog struct {
		State string `json:"status"`
	}
	for name, obj := range map[string]any{
		"catalog":      &resource.TypedObject[any, catalog]{},
		"map catalog":  &resource.TypedObject[any, map[string]string]{},
		"unstructured": &unstructured.Unstructured{},
	} {
		t.Run(name, func(t *testing.T) {
			accessor, err := resource.Accessor(obj)
			require.NoError(t, err)
			require.NoError(t, accessor.SetStatus("ready"))
			status, err := accessor.GetStatus()
			require.NoError(t, err)
			require.Equal(t, "ready", status)
		})
	}
	t.Run("wrong type", func(t *testing.T) {
		obj := &resource.TypedObject[any, catalog]{}
		accessor, err := resource.Accessor(obj)
		require.NoError(t, err)
		require.Error(t, accessor.SetStatus(42))
		require.Error(t, accessor.SetStatus(nil))
		require.Empty(t, obj.Subresources.State)
	})
	t.Run("missing status", func(t *testing.T) {
		accessor, err := resource.Accessor(&resource.TypedSpecObject[any]{})
		require.NoError(t, err)
		_, err = accessor.GetStatus()
		require.Error(t, err)
		require.Error(t, accessor.SetStatus("ready"))
	})
	t.Run("untyped", func(t *testing.T) {
		obj := &resource.UntypedObject{}
		accessor, err := resource.Accessor(obj)
		require.NoError(t, err)
		for _, input := range []any{map[string]string{"state": "ready"}, []byte(`{"state":"ready"}`), jsonv1.RawMessage(`{"state":"ready"}`)} {
			require.NoError(t, accessor.SetStatus(input))
			status, err := accessor.GetStatus()
			require.NoError(t, err)
			require.JSONEq(t, `{"state":"ready"}`, string(status.(jsonv1.RawMessage)))
		}
	})
}
