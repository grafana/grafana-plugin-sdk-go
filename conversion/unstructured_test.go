package conversion

import (
	"context"
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestConvertParity(t *testing.T) {
	c, err := New(chainGroup(t, script("v0", "v1", "object"), script("v1", "v2", `{...object, status: {count: (object?.status?.count ?? 0) + 1}}`)), nil)
	require.NoError(t, err)
	for _, version := range []string{"v0", "v1", "v2", "v3"} {
		t.Run(version, func(t *testing.T) {
			in := &unstructured.Unstructured{Object: thing(int64(4))}
			in.SetAPIVersion("example.test/" + version)
			original := in.DeepCopy()
			direct, warnings, err := c.Convert(t.Context(), in.Object, "v2")
			require.NoError(t, err)
			require.Empty(t, warnings)
			raw, err := json.Marshal(original.Object)
			require.NoError(t, err)
			rsp, err := c.ConvertObjects(t.Context(), request(string(raw)))
			require.NoError(t, err)
			var decoded unstructured.Unstructured
			require.NoError(t, json.Unmarshal(rsp.GetConverted()[0].GetRaw(), &decoded))
			require.Equal(t, decoded.Object, direct)
			direct["metadata"].(map[string]any)["name"] = "changed"
			direct["spec"].(map[string]any)["values"].([]any)[0] = int64(100)
			require.Equal(t, original, in)
		})
	}
}

func TestConvertErrors(t *testing.T) {
	c := withBackend(t, nil)
	in := &unstructured.Unstructured{Object: thing(int64(1))}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err := c.Convert(ctx, in.Object, "v2")
	require.ErrorIs(t, err, context.Canceled)
	_, _, err = c.Convert(t.Context(), nil, "v2")
	require.Error(t, err)
	_, _, err = c.Convert(t.Context(), in.Object, "v9")
	require.Error(t, err)
	in.SetGeneration(1 << 53)
	_, _, err = c.Convert(t.Context(), in.Object, "v2")
	require.ErrorContains(t, err, "safe integer range")
	in.SetAPIVersion("other/v1")
	_, _, err = c.Convert(t.Context(), in.Object, "v2")
	require.Error(t, err)
	in.SetAPIVersion("example.test/v0")
	_, _, err = c.Convert(t.Context(), in.Object, "v2")
	require.ErrorContains(t, err, "plugin backend")
}

func TestMapWithoutDefinitions(t *testing.T) {
	c, err := New(group(t, `const {title,...rest}=object.spec; {...object,spec:{...rest,displayName:title}}`), nil)
	require.NoError(t, err)
	in := map[string]any{"apiVersion": "example.test/v1", "kind": "Thing", "spec": map[string]any{"title": "Gizmo", "custom": false}}
	got, _, err := c.Convert(t.Context(), in, "v2")
	require.NoError(t, err)
	require.Equal(t, map[string]any{"displayName": "Gizmo", "custom": false}, got["spec"])
	require.Contains(t, in["spec"], "title")
	in["spec"] = map[string]any{"custom": false}
	_, _, err = c.Convert(t.Context(), in, "v2")
	require.Error(t, err)
}
