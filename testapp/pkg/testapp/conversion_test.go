package testapp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/conversion"
	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/plugintest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/manifestdata"
	v1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
	alpha "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1alpha1"
)

func widgetConversions(tb testing.TB) *conversion.Converter {
	tb.Helper()
	group := manifestdata.PluginManifest().APIs[0]
	c, err := conversion.New(group, nil)
	require.NoError(tb, err)
	return c
}

func TestWidgetConversions(t *testing.T) {
	c := widgetConversions(t)
	handler := newConfig(t).Handlers.Conversion
	for _, n := range []int64{10, 11, 100, 101} {
		input := map[string]any{"kind": "Widget", "apiVersion": alpha.GroupVersion.String(), "metadata": map[string]any{"name": "w1"}, "spec": map[string]any{"title": "Gizmo", "size": n}}
		raw, err := json.Marshal(input)
		require.NoError(t, err)
		for _, target := range []schema.GroupVersionKind{v1.GroupVersion.WithKind("Widget"), alpha.GroupVersion.WithKind("Widget")} {
			local, err := plugintest.Convert(t.Context(), c, target, raw)
			require.NoError(t, err)
			require.Nil(t, local.GetError())
			backend, err := plugintest.Convert(t.Context(), handler, target, raw)
			require.NoError(t, err)
			require.Nil(t, backend.GetError())
			var got, want struct {
				Spec jsontext.Value `json:"spec"`
			}
			raw = local.GetConverted()[0].GetRaw()
			require.NoError(t, json.Unmarshal(raw, &got))
			require.NoError(t, json.Unmarshal(backend.GetConverted()[0].GetRaw(), &want))
			require.JSONEq(t, string(want.Spec), string(got.Spec))
		}
	}
}

// BenchmarkWidgetConversion includes decoding stored objects on every path.
// All paths also decode the objects returned by one call per batch.
func BenchmarkWidgetConversion(b *testing.B) {
	config := newConfig(b)
	handler := config.Handlers.Conversion
	client := serveWithOptions(b, config).conversion
	convert := widgetConversions(b)
	raw := []byte(`{"apiVersion":"testapp-app/v1alpha1","kind":"Widget","metadata":{"name":"w1"},"spec":{"title":"Gizmo","size":42}}`)
	for _, n := range []int{1, 100} {
		req := pluginproto.ConvertObjectsRequest_builder{
			Target:  pluginproto.GroupVersionKind_builder{Group: new(v1.APIGroup), Kind: new("Widget"), Version: new("v1")}.Build(),
			Objects: slices.Repeat([][]byte{raw}, n),
		}.Build()
		for _, mode := range []string{"local", "direct", "grpc"} {
			b.Run(fmt.Sprintf("%s/%d", mode, n), func(b *testing.B) {
				ctx := b.Context()
				for b.Loop() {
					objects := make([]map[string]any, n)
					for i, data := range req.GetObjects() {
						if err := json.Unmarshal(data, &objects[i]); err != nil {
							b.Fatal(err)
						}
					}
					var rsp *pluginproto.ConvertObjectsResponse
					var err error
					switch mode {
					case "local":
						rsp, err = convert.ConvertObjects(ctx, req)
					case "direct":
						rsp, err = handler.ConvertObjects(ctx, req)
					case "grpc":
						rsp, err = client.ConvertObjects(ctx, req)
					}
					if err != nil || len(rsp.GetConverted()) != n {
						b.Fatal(err, rsp.GetError())
					}
					for i, item := range rsp.GetConverted() {
						var dst map[string]any
						if err := json.Unmarshal(item.GetRaw(), &dst); err != nil {
							b.Fatal(err)
						}
						dst["metadata"] = objects[i]["metadata"]
						objects[i] = dst
					}
				}
			})
		}
	}
}
