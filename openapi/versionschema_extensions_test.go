package openapi

import (
	"encoding/json/v2"
	"testing"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

func TestKubeDefinitions_VendorExtensions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		schema string
		want   string
	}{
		{
			name: "JSON values",
			schema: `{"type":"string","minLength":2,"x-catalog-type":"relationship",
				"x-catalog-ref":{"kind":"Team","verb":"ownedBy","direction":"outgoing"},
				"x-catalog-options":["one",{"two":2}],"x-catalog-enabled":true,"x-catalog-order":3,"x-catalog-empty":null}`,
		},
		{
			name: "properties",
			schema: `{"type":"object","properties":{"owner":{"type":"string",
				"x-catalog-ref":{"kind":"Team"}}},"x-catalog-type":"form"}`,
		},
		{
			name:   "array items",
			schema: `{"type":"array","items":{"type":"string","x-catalog-type":"relationship"}}`,
		},
		{
			name:   "map values",
			schema: `{"type":"object","additionalProperties":{"type":"object","x-catalog-ref":{"kind":"Team"}}}`,
			want:   `{"type":"object","additionalProperties":{"type":"object","x-catalog-ref":{"kind":"Team"}},"x-kubernetes-preserve-unknown-fields":true}`,
		},
		{
			name:   "allOf",
			schema: `{"allOf":[{"type":"string","x-catalog-ref":{"kind":"Team"}}]}`,
		},
		{
			name:   "anyOf",
			schema: `{"anyOf":[{"type":"string","x-catalog-ref":{"kind":"Team"}},{"type":"integer"}]}`,
		},
		{
			name:   "oneOf",
			schema: `{"oneOf":[{"type":"string","x-catalog-ref":{"kind":"Team"}},{"type":"integer"}]}`,
		},
		{
			name:   "not",
			schema: `{"not":{"type":"string","x-catalog-ref":{"kind":"Team"}}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var field map[string]any
			require.NoError(t, json.Unmarshal([]byte(tc.schema), &field))
			vs, err := sdkmanifest.RawSchemaFromMap(map[string]any{
				"Widget": map[string]any{"type": "object", "properties": map[string]any{"spec": field}},
			}, "Widget")
			require.NoError(t, err)
			defs, err := KubeDefinitions(vs, schema.GroupVersionKind{Kind: "Widget"}, spec.MustCreateRef, "test")
			require.NoError(t, err)
			got, err := json.Marshal(defs["test.Widget"].Schema.Properties["spec"])
			require.NoError(t, err)
			want := tc.want
			if want == "" {
				want = tc.schema
			}
			assert.JSONEq(t, want, string(got))
		})
	}
}

func TestKubeDefinitions_VendorExtensionsOnKindAndReferences(t *testing.T) {
	var vs sdkmanifest.RawSchema
	require.NoError(t, json.Unmarshal([]byte(`{
		"Widget":{"type":"object","x-catalog-type":"entity","properties":{
			"spec":{"$ref":"#/components/schemas/Owner"}
		}},
		"Owner":{"type":"string","x-catalog-ref":{"kind":"Team"}}
	}`), &vs))
	defs, err := KubeDefinitions(&vs, schema.GroupVersionKind{Kind: "Widget"}, spec.MustCreateRef, "test")
	require.NoError(t, err)
	assert.Equal(t, "entity", defs["test.Widget"].Schema.Extensions["x-catalog-type"])
	field := defs["test.Widget"].Schema.Properties["spec"]
	assert.Equal(t, "test.WidgetOwner", field.Ref.String())
	assert.Equal(t, map[string]any{"kind": "Team"}, defs["test.WidgetOwner"].Schema.Extensions["x-catalog-ref"])
}

func TestKubeDefinitions_PlatformExtensions(t *testing.T) {
	var vs sdkmanifest.RawSchema
	require.NoError(t, json.Unmarshal([]byte(`{
		"Widget":{"type":"object","x-grafana-unknown":true,"properties":{
			"spec":{"type":"object","x-kubernetes-preserve-unknown-fields":true,
				"x-kubernetes-validations":[{"rule":"false"}],"x-grafana-unknown":true,
				"x-":true,"x-catalog-type":"form"}
		}}
	}`), &vs))
	defs, err := KubeDefinitions(&vs, schema.GroupVersionKind{Kind: "Widget"}, spec.MustCreateRef, "test")
	require.NoError(t, err)
	assert.Empty(t, defs["test.Widget"].Schema.Extensions)
	assert.Equal(t, spec.Extensions{
		"x-kubernetes-preserve-unknown-fields": true,
		"x-catalog-type":                       "form",
	}, defs["test.Widget"].Schema.Properties["spec"].Extensions)
}
