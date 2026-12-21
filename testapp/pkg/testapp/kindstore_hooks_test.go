package testapp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/admission"
	"github.com/grafana/grafana-plugin-sdk-go/v3/conversion"
	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/grpcplugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin/manifestcheck"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/manifestdata"
)

func TestKindStoreHooks(t *testing.T) {
	group := manifestdata.PluginManifest().APIs[0]
	hooks := group.Kinds["Widget"].Hooks
	m := hooks.Mutation.Versions["v1alpha1"]
	m.Script = `{...object, spec: {...object.spec, size: math.sqrt(2500)}}`
	hooks.Mutation.Versions["v1alpha1"] = m
	hooks.Validation[0].Default.Script = `len(object.spec.title) > 0 && time.duration("2s") > time.duration("1s")`
	for i, rule := range hooks.Conversions {
		if rule.Source == "v1alpha1" && rule.Target == "v1" {
			hooks.Conversions[i].Script = `{...object, spec: {title: base64.encode(object.spec.title), size: json.stringify(object.spec.size)}}`
		}
	}
	require.Empty(t, manifestcheck.Scripts(hooks))
	reviewer, err := admission.New(group, nil)
	require.NoError(t, err)
	converter, err := conversion.New(group, nil)
	require.NoError(t, err)

	// Stores retain the compiled revision while a replacement is being installed.
	clear(hooks.Mutation.Versions)
	clear(hooks.Conversions)
	var review grpcplugin.AdmissionClient = reviewer
	var convert grpcplugin.ConversionClient = converter
	for range 8 {
		t.Run("request", func(t *testing.T) {
			t.Parallel()
			req := pluginproto.AdmissionReviewRequest_builder{
				Kind:        pluginproto.GroupVersionKind_builder{Group: &group.Group, Version: new("v1alpha1"), Kind: new("Widget")}.Build(),
				Operation:   pluginproto.AdmissionReviewRequest_OPERATION_CREATE.Enum(),
				ObjectBytes: []byte(`{"apiVersion":"testapp-app/v1alpha1","kind":"Widget","metadata":{"name":"test"},"spec":{"title":"test"}}`),
			}.Build()
			rsp, err := review.AdmissionReview(t.Context(), req)
			require.NoError(t, err)
			require.True(t, rsp.GetAllowed(), rsp.GetError())
			batch := pluginproto.ConvertObjectsRequest_builder{
				Target:  pluginproto.GroupVersionKind_builder{Group: &group.Group, Version: new("v1"), Kind: new("Widget")}.Build(),
				Objects: [][]byte{rsp.GetObjectBytes()},
			}.Build()
			out, err := convert.ConvertObjects(t.Context(), batch)
			require.NoError(t, err)
			require.Len(t, out.GetConverted(), 1)
			require.JSONEq(t, `{"apiVersion":"testapp-app/v1","kind":"Widget","metadata":{"name":"test"},"spec":{"title":"dGVzdA==","size":"50"}}`, string(out.GetConverted()[0].GetRaw()))
		})
	}
}
