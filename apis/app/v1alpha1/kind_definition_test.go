package v1alpha1

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func TestKindDefinitionResponse(t *testing.T) {
	const group = "example.ext.grafana.app"
	schema, err := manifest.RawSchemaFromMap(map[string]any{"Widget": map[string]any{
		"type": "object", "properties": map[string]any{"spec": map[string]any{"type": "object"}},
	}}, "Widget")
	require.NoError(t, err)
	m := manifest.PluginManifest{ID: "example-app", APIs: []manifest.GroupDefinition{
		{Group: "other.ext.grafana.app", Kinds: map[string]manifest.KindDefinition{"Widget": {Resource: "other"}}},
		{Group: group, Kinds: map[string]manifest.KindDefinition{"Widget": {
			Plural: "Widgets", Resource: "widgets",
			Versions: map[string]manifest.VersionedKindDefinition{"v1": {Schema: schema}},
		}}},
	}}
	obj, err := NewKindDefinition(m, group, "Widget")
	require.NoError(t, err)
	raw, err := json.Marshal(obj)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"apiVersion":"app.grafana.app/v1alpha1","kind":"KindDefinition",
		"spec":{"plugin":"example-app","group":"example.ext.grafana.app","kind":"Widget",
		"resource":"widgets","plural":"Widgets","versions":{"v1":{"schemas":{"Widget":{"type":"object","properties":{"spec":{"type":"object"}}}}}}}
	}`, string(raw))
	var decoded KindDefinition
	require.NoError(t, json.Unmarshal(raw, &decoded, json.RejectUnknownMembers(true)))
	require.Equal(t, *obj, decoded)
	delete(*obj.Spec.Versions["v1"].Schemas, "Widget")
	require.Contains(t, schema.AsOpenAPI3SchemasMap(), "Widget")
	_, err = NewKindDefinition(m, group, "Missing")
	require.Error(t, err)
	_, err = NewKindDefinition(m, "missing.ext.grafana.app", "Widget")
	require.Error(t, err)
}

func TestKindDefinitionOmitsDefaultSchema(t *testing.T) {
	const group = "example.ext.grafana.app"
	m := manifest.PluginManifest{ID: "example-app", APIs: []manifest.GroupDefinition{{Group: group, Kinds: map[string]manifest.KindDefinition{"Widget": {
		Plural: "Widgets", Resource: "widgets",
		Versions: map[string]manifest.VersionedKindDefinition{"v1": {Schema: manifest.DefaultSchema("Widget")}, "v2": {}},
	}}}}}
	obj, err := NewKindDefinition(m, group, "Widget")
	require.NoError(t, err)
	raw, err := json.Marshal(obj)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"apiVersion":"app.grafana.app/v1alpha1","kind":"KindDefinition",
		"spec":{"plugin":"example-app","group":"example.ext.grafana.app","kind":"Widget",
		"resource":"widgets","plural":"Widgets","versions":{"v1":{},"v2":{}}}
	}`, string(raw))
}
