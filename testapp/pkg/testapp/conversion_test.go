package testapp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/conversion"
	"github.com/grafana/grafana-plugin-sdk-go/v3/conversion/conversiontest"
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

func TestWidgetRoundTrip(t *testing.T) {
	c := widgetConversions(t)
	widget := func(version string, size any) map[string]any {
		return map[string]any{
			"apiVersion": version, "kind": "Widget",
			"metadata": map[string]any{"name": "gizmo"},
			"spec":     map[string]any{"title": "Gizmo", "size": size},
		}
	}
	medium := widget(v1.GroupVersion.String(), "medium")
	fifty := widget(alpha.GroupVersion.String(), int64(50))
	conversiontest.RoundTrip(t, c, fifty, medium)

	// Size classes lose precision. Explicitly check the representative size.
	fortyTwo := widget(alpha.GroupVersion.String(), int64(42))
	conversiontest.Check(t, c, fortyTwo, medium, fifty)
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
// Only paths returning JSON need to decode the results.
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
		for _, mode := range []string{"unstructured", "local", "direct", "grpc"} {
			b.Run(fmt.Sprintf("%s/%d", mode, n), func(b *testing.B) {
				ctx := b.Context()
				for b.Loop() {
					objects := make([]unstructured.Unstructured, n)
					for i, data := range req.GetObjects() {
						if err := json.Unmarshal(data, &objects[i]); err != nil {
							b.Fatal(err)
						}
					}
					if mode == "unstructured" {
						for i := range objects {
							dst, _, err := convert.Convert(ctx, objects[i].Object, "v1")
							if err != nil {
								b.Fatal(err)
							}
							dst["metadata"] = objects[i].Object["metadata"]
							objects[i].Object = dst
						}
						continue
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
						var dst unstructured.Unstructured
						if err := json.Unmarshal(item.GetRaw(), &dst); err != nil {
							b.Fatal(err)
						}
						dst.Object["metadata"] = objects[i].Object["metadata"]
						objects[i] = dst
					}
				}
			})
		}
	}
}
