package v1alpha1

import (
	"encoding/json/v2"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/common"
	"k8s.io/kube-openapi/pkg/util"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

func componentRef(name string) spec.Ref { return spec.MustCreateRef("#/components/schemas/" + name) }

// TestSchemasMatchTypes checks each Go type against its schema, since both are generated from CUE
// but by different generators.
func TestSchemasMatchTypes(t *testing.T) {
	defs := GetOpenAPIDefinitions(componentRef)
	seen := map[reflect.Type]bool{}
	var check func(reflect.Type)
	check = func(typ reflect.Type) {
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map:
			check(typ.Elem())
			return
		case reflect.Struct:
		default:
			return
		}
		if seen[typ] {
			return
		}
		seen[typ] = true
		model, ok := reflect.TypeAssert[util.OpenAPIModelNamer](reflect.Zero(typ))
		require.True(t, ok, typ)
		def, ok := defs[model.OpenAPIModelName()]
		require.True(t, ok, "no schema for %s", typ)

		var fields, required, properties []string
		for field := range typ.Fields() {
			name, options, _ := strings.Cut(field.Tag.Get("json"), ",")
			fields = append(fields, name)
			if !strings.Contains(options, "omit") {
				required = append(required, name)
			}
			check(field.Type)
		}
		for name := range def.Schema.Properties {
			properties = append(properties, name)
		}
		require.ElementsMatch(t, fields, properties, typ)
		require.ElementsMatch(t, required, def.Schema.Required, typ)
	}
	check(reflect.TypeFor[PluginManifestSpec]())

	// The schemas that are left are not structs in Go.
	for name, def := range defs {
		for _, dependency := range def.Dependencies {
			require.Contains(t, defs, dependency)
		}
		if len(def.Schema.Properties) > 0 {
			require.True(t, slices.ContainsFunc(slices.Collect(maps.Keys(seen)), func(typ reflect.Type) bool {
				return strings.HasSuffix(name, "."+typ.Name())
			}), "no Go type for %s", name)
		}
	}
}

// TestSchemasKeepCUEConstraints checks what the Go types do not show.
func TestSchemasKeepCUEConstraints(t *testing.T) {
	defs := GetOpenAPIDefinitions(componentRef)
	property := func(model util.OpenAPIModelNamer, name string) spec.Schema {
		return defs[model.OpenAPIModelName()].Schema.Properties[name]
	}
	require.Equal(t, true, property(PluginManifestSearch{}, "endpoint").Default)
	require.Equal(t, false, property(PluginManifestSearch{}, "global").Default)
	require.Contains(t, property(PluginManifestSearchField{}, "type").Enum, "int64")
	require.NotEmpty(t, property(PluginManifestVersionDefinition{}, "name").Pattern)
}

func TestSchemasAcceptManifests(t *testing.T) {
	schema := manifestSchema(t, GetOpenAPIDefinitions(componentRef))
	for _, file := range []string{
		"../../../testapp/pkg/plugin.api.json",
		"../../../manifest/manifestio/testdata/plugin.api.json",
	} {
		t.Run(file, func(t *testing.T) {
			raw, err := os.ReadFile(file) //nolint:gosec // the files above
			require.NoError(t, err)
			var manifest struct {
				Spec map[string]any `json:"spec"`
			}
			require.NoError(t, json.Unmarshal(raw, &manifest))
			require.NoError(t, schema.VisitJSON(manifest.Spec))

			// The Go types write what the schema describes, too.
			var typed struct {
				Spec PluginManifestSpec `json:"spec"`
			}
			require.NoError(t, json.Unmarshal(raw, &typed))
			raw, err = json.Marshal(typed.Spec)
			require.NoError(t, err)
			var value any
			require.NoError(t, json.Unmarshal(raw, &value))
			require.NoError(t, schema.VisitJSON(value))
		})
	}

	manifest := func(target string) map[string]any {
		return map[string]any{"id": "my-app", "apis": []any{}, "server": true, "runnable": []any{map[string]any{"target": target}}}
	}
	require.NoError(t, schema.VisitJSON(manifest("sync")))
	for _, reserved := range []string{"all", "none", "Sync"} {
		require.Error(t, schema.VisitJSON(manifest(reserved)), reserved)
	}
}

func manifestSchema(t *testing.T, defs map[string]common.OpenAPIDefinition) *openapi3.Schema {
	t.Helper()
	schemas := map[string]spec.Schema{}
	for name, def := range defs {
		schemas[name] = def.Schema
	}
	raw, err := json.Marshal(map[string]any{
		"openapi": "3.0.0", "info": map[string]any{"title": "apps", "version": GroupVersion.Version},
		"paths": map[string]any{}, "components": map[string]any{"schemas": schemas},
	})
	require.NoError(t, err)
	doc, err := openapi3.NewLoader().LoadFromData(raw)
	require.NoError(t, err)
	return doc.Components.Schemas[PluginManifestSpec{}.OpenAPIModelName()].Value
}
