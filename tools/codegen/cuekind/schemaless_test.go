package cuekind

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/jennies"
)

func TestSchemalessKindGeneration(t *testing.T) {
	c := testingCue(t)
	c.Root = c.Root.Context().CompileString(`manifest: {
  group: "schemaless"
  versions: v1: kinds: [{
   kind: "Plain"
  }, {
   kind: "Open"
   schema: spec: {...}
  }, {
   kind: "Secured"
   secure: [{key: "token"}]
  }, {
   kind: "Titled"
   schema: spec: title: string
  }]
 }`)
	p, err := NewParser(c)
	require.NoError(t, err)
	manifest, err := p.ParseManifest("manifest")
	require.NoError(t, err)

	// A kind without a declared spec, or with an open one, has the default schema.
	data, err := roundTripGroup(manifest, true)
	require.NoError(t, err)
	for kind, declared := range map[string]bool{"Plain": false, "Open": false, "Secured": true, "Titled": true} {
		version := data.Kinds[kind].Versions["v1"]
		require.Equal(t, declared, version.Schema != nil, kind)
		if declared {
			require.Contains(t, version.Schema.AsOpenAPI3SchemasMap(), kind)
		}
	}
	// With manifestSchemas: false, every kind has it.
	data, err = roundTripGroup(manifest, false)
	require.NoError(t, err)
	for kind := range data.Kinds {
		require.Nil(t, data.Kinds[kind].Versions["v1"].Schema, kind)
	}

	// The Go manifest leaves out the default schema too, so it matches plugin.api.json.
	goManifest, err := (&jennies.ManifestGoGenerator{Package: "manifestdata", IncludeSchemas: true, SkipImportsProcess: true}).Generate(manifest)
	require.NoError(t, err)
	require.Len(t, goManifest, 1)
	for kind, declared := range map[string]bool{"Plain": false, "Open": false, "Secured": true, "Titled": true} {
		require.Equal(t, declared, strings.Contains(string(goManifest[0].Data), "rawSchema"+kind+"v1 "), kind)
	}

	// Both get a spec type that holds any JSON object.
	files, err := ResourceGenerator("example.org/test", "generated", false).Generate(manifest)
	require.NoError(t, err)
	specs := map[string]string{}
	for _, file := range files {
		specs[file.RelativePath] = string(file.Data)
		if _, err := parser.ParseFile(token.NewFileSet(), file.RelativePath, file.Data, 0); err != nil {
			t.Errorf("%s: %v", file.RelativePath, err)
		}
	}
	for kind, file := range map[string]string{"Plain": "schemaless/v1/plain_spec_gen.go", "Open": "schemaless/v1/open_spec_gen.go"} {
		require.Contains(t, specs[file], "type "+kind+"Spec map[string]any", file)
		require.Contains(t, specs[file], "func New"+kind+"Spec() *"+kind+"Spec", file)
	}
	require.Contains(t, specs["schemaless/v1/titled_spec_gen.go"], "Title string")
}
