package v1alpha2

import (
	"encoding/json/v2"
	"path"
	"reflect"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/common"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/v3/apis/apps/v1alpha1"
)

// loadSchemas returns the generated schemas by type name, with those of the manifest types they
// refer to. It fails when one refers to a schema that is not there.
func loadSchemas(t *testing.T) openapi3.Schemas {
	t.Helper()
	// A definition's name is an import path or its dotted form, and both end in the type's name.
	short := func(name string) string { return path.Ext(name)[1:] }
	schemas := map[string]spec.Schema{}
	ref := func(name string) spec.Ref { return spec.MustCreateRef("#/components/schemas/" + short(name)) }
	for _, defs := range []map[string]common.OpenAPIDefinition{GetOpenAPIDefinitions(ref), v1alpha1.GetOpenAPIDefinitions(ref)} {
		for name, def := range defs {
			require.NotContains(t, schemas, short(name))
			schemas[short(name)] = def.Schema
		}
	}
	raw, err := json.Marshal(map[string]any{
		"openapi": "3.0.0", "info": map[string]any{"title": "discovery", "version": APIVersion},
		"paths": map[string]any{}, "components": map[string]any{"schemas": schemas},
	})
	require.NoError(t, err)
	doc, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	return doc.Components.Schemas
}

// TestSchemasMatchDocuments checks the generated schemas against what the types encode to. The
// empty values have only the fields that are always there: one that fails with a missing
// property has a field without +optional.
func TestSchemasMatchDocuments(t *testing.T) {
	schemas := loadSchemas(t)
	var groups GroupSummaryList
	require.NoError(t, json.Unmarshal([]byte(groupList), &groups))
	var plugins PluginSummaryList
	require.NoError(t, json.Unmarshal([]byte(pluginList), &plugins))

	backend := BackendSummary{Handler: BackendManaged}
	for _, doc := range []any{
		groups, plugins,
		NewGroupSummaryList(GroupSummary{Backend: backend}), NewPluginSummaryList(PluginSummary{}),
		GroupSummary{Backend: backend}, backend, RouteSummary{}, KindSummary{}, HookSummary{}, PluginSummary{},
		v1alpha1.PluginManifestGroupDefinition{
			Versions: []v1alpha1.PluginManifestVersionDefinition{{Name: "v1"}},
			Kinds: map[string]v1alpha1.PluginManifestKindDefinition{
				"Widget": {Resource: "widgets", Versions: map[string]v1alpha1.PluginManifestVersionedKindDefinition{"v1": {}}},
			},
		},
	} {
		typ := reflect.Indirect(reflect.ValueOf(doc)).Type()
		raw, err := json.Marshal(doc)
		require.NoError(t, err)
		var value any
		require.NoError(t, json.Unmarshal(raw, &value))
		schema := schemas[typ.Name()]
		require.NotNil(t, schema, typ.Name())
		require.NoError(t, schema.Value.VisitJSON(value), "%s: %s", typ.Name(), raw)
	}
	// The schema does check: a group needs a name.
	require.Error(t, schemas["GroupSummary"].Value.VisitJSON(map[string]any{}))
}
