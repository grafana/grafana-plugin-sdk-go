package cuekind

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/validation/spec"
	"k8s.io/kube-openapi/pkg/validation/strfmt"
	"k8s.io/kube-openapi/pkg/validation/validate"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/jennies"
	v1alpha2 "github.com/grafana/grafana-plugin-sdk-go/v3/apis/appmanifest/v1alpha2"
	"github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

func TestSecureValuesGeneration(t *testing.T) {
	c := testingCue(t)
	c.Root = c.Root.Context().CompileString(`manifest: {
  appName: "secure-example"
  versions: v1: kinds: [{
   kind: "Connection"
   schema: spec: endpoint: string
   secure: [{key: "apiKey", description: "API key from the service"}, {key: "token"}]
  }]
 }`)
	parser, err := NewParser(c, false)
	require.NoError(t, err)
	manifest, err := parser.ParseManifest("manifest")
	require.NoError(t, err)
	kind := manifest.Versions()[0].Kinds()[0]
	require.Len(t, kind.SecureValues, 2)
	generator := &jennies.ManifestGenerator{IncludeSchemas: true, Encoder: json.Marshal}
	files, err := generator.Generate(manifest)
	require.NoError(t, err)
	require.Len(t, files, 1)
	var document struct {
		Spec v1alpha2.AppManifestSpec `json:"spec"`
	}
	require.NoError(t, json.Unmarshal(files[0].Data, &document))
	require.Len(t, document.Spec.Versions[0].Kinds[0].Secure, 2)
	data, err := document.Spec.ToManifestData()
	require.NoError(t, err)
	converted := data.Versions[0].Kinds[0]
	openAPI, err := openapi.Components(converted.Schema)
	require.NoError(t, err)
	sharedName := resource.InlineSecureValue{}.OpenAPIModelName()
	require.Contains(t, openAPI.Schemas, sharedName)
	assert.Len(t, openAPI.Schemas[sharedName].Value.OneOf, 3)
	secureProperties := openAPI.Schemas["Connection"].Value.Properties["secure"].Value.Properties
	assert.Equal(t, "#/components/schemas/"+sharedName, secureProperties["token"].Ref)
	apiKey := secureProperties["apiKey"].Value
	assert.Equal(t, "API key from the service", apiKey.Description)
	require.Len(t, apiKey.AllOf, 1)
	assert.Equal(t, "#/components/schemas/"+sharedName, apiKey.AllOf[0].Ref)
	assert.Empty(t, apiKey.Properties)
	assert.Empty(t, apiKey.OneOf)
	assert.Equal(t, kind.SecureValues, converted.SecureValues)
	assert.NotContains(t, converted.Subresources(), "secure")
	definitions, err := openapi.KubeDefinitions(converted.Schema, schema.GroupVersionKind{Group: data.Group, Version: "v1", Kind: "Connection"}, spec.MustCreateRef, "example", converted.SecureValues...)
	require.NoError(t, err)
	secure := definitions["example.Connection"].Schema.Properties["secure"]
	assert.Equal(t, "API key from the service", secure.Properties["apiKey"].Description)
	require.NotNil(t, secure.AdditionalProperties)
	assert.False(t, secure.AdditionalProperties.Allows)
	assert.Nil(t, secure.AdditionalProperties.Schema)
	assert.Len(t, secure.Properties["apiKey"].OneOf, 3)
	for _, tc := range []struct {
		name  string
		value map[string]any
		valid bool
	}{
		{"declared key", map[string]any{"apiKey": map[string]any{"create": "secret"}}, true},
		{"undeclared key", map[string]any{"other": map[string]any{"create": "secret"}}, false},
		{"mixed keys", map[string]any{"apiKey": map[string]any{"name": "existing"}, "other": map[string]any{"remove": true}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := validate.NewSchemaValidator(&secure, nil, "", strfmt.Default).Validate(tc.value)
			assert.Equal(t, tc.valid, result.IsValid(), "%v", result.Errors)
		})
	}

	goFiles, err := ResourceGenerator("example.org/test", "generated", false).Generate(manifest)
	require.NoError(t, err)
	found := false
	for _, file := range goFiles {
		if file.RelativePath == "connection/v1/connection_codec_gen.go" {
			assert.Contains(t, string(file.Data), "resource.NewJSONCodec().Write(writer, from)")
		}
		if file.RelativePath == "connection/v1/connection_object_gen.go" {
			found = true
			assert.Contains(t, string(file.Data), "Secure resource.InlineSecureValues")
			assert.Contains(t, string(file.Data), "GetSecureValues()")
			assert.Contains(t, string(file.Data), "resource.CopySecureValues(o.Secure)")
			assert.NotContains(t, string(file.Data), `"secure": o.Secure`)
		}
	}
	assert.True(t, found)
	tsFiles, err := TypeScriptResourceGenerator().Generate(manifest)
	require.NoError(t, err)
	found = false
	for _, file := range tsFiles {
		if file.RelativePath == "connection/v1/connection_object_gen.ts" {
			found = true
			assert.Contains(t, string(file.Data), "secure?: Record<string, InlineSecureValue>")
		}
	}
	assert.True(t, found)

	// Check that Go manifest generation retains declarations as well as schemas.
	goManifest := &jennies.ManifestGoGenerator{Package: "manifestdata", ProjectRepo: "example.org/test", CodegenPath: "generated", GroupByKind: true, IncludeSchemas: true, SkipImportsProcess: true}
	manifestFiles, err := goManifest.Generate(manifest)
	require.NoError(t, err)
	require.Len(t, manifestFiles, 1)
	assert.Contains(t, string(manifestFiles[0].Data), "SecureValues: []app.ManifestVersionKindSecureValue")
	assert.Contains(t, string(manifestFiles[0].Data), `Key: "apiKey"`)
}

func TestWildcardSecureValuesGeneration(t *testing.T) {
	for _, tc := range []struct {
		name, declarations string
		named              bool
	}{
		{"wildcard only", `[{key: "*", description: "Any credential"}]`, false},
		{"wildcard first", `[{key: "*", description: "Any credential"}, {key: "apiKey", description: "Specific credential"}]`, true},
		{"wildcard last", `[{key: "apiKey", description: "Specific credential"}, {key: "*", description: "Any credential"}]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testingCue(t)
			c.Root = c.Root.Context().CompileString(`manifest: {
    appName: "secure-example"
    versions: v1: kinds: [{
     kind: "Connection"
     schema: spec: endpoint: string
     secure: ` + tc.declarations + `
    }]
   }`)
			parser, err := NewParser(c, false)
			require.NoError(t, err)
			manifest, err := parser.ParseManifest("manifest")
			require.NoError(t, err)
			kind := manifest.Versions()[0].Kinds()[0]
			generator := &jennies.ManifestGenerator{IncludeSchemas: true, Encoder: json.Marshal}
			files, err := generator.Generate(manifest)
			require.NoError(t, err)
			require.Len(t, files, 1)
			var document struct {
				Spec v1alpha2.AppManifestSpec `json:"spec"`
			}
			require.NoError(t, json.Unmarshal(files[0].Data, &document))
			data, err := document.Spec.ToManifestData()
			require.NoError(t, err)
			converted := data.Versions[0].Kinds[0]
			openAPI, err := openapi.Components(converted.Schema)
			require.NoError(t, err)
			sharedName := resource.InlineSecureValue{}.OpenAPIModelName()
			require.Contains(t, openAPI.Schemas, sharedName)
			wildcard := openAPI.Schemas["Connection"].Value.Properties["secure"].Value.AdditionalProperties.Schema.Value
			assert.Equal(t, "Any credential", wildcard.Description)
			require.Len(t, wildcard.AllOf, 1)
			assert.Equal(t, "#/components/schemas/"+sharedName, wildcard.AllOf[0].Ref)
			assert.Empty(t, wildcard.Properties)
			assert.Equal(t, kind.SecureValues, converted.SecureValues)
			definitions, err := openapi.KubeDefinitions(converted.Schema, schema.GroupVersionKind{Group: data.Group, Version: "v1", Kind: "Connection"}, spec.MustCreateRef, "example", converted.SecureValues...)
			require.NoError(t, err)
			secure := definitions["example.Connection"].Schema.Properties["secure"]
			require.NotNil(t, secure.AdditionalProperties)
			assert.True(t, secure.AdditionalProperties.Allows)
			require.NotNil(t, secure.AdditionalProperties.Schema)
			assert.Equal(t, "Any credential", secure.AdditionalProperties.Schema.Description)
			assert.NotContains(t, secure.Properties, "*")
			if tc.named {
				assert.Equal(t, "Specific credential", secure.Properties["apiKey"].Description)
			} else {
				assert.Empty(t, secure.Properties)
			}

			// The served OpenAPI accepts every secure operation under an arbitrary key, and nothing else.
			for _, value := range []map[string]any{
				{"create": "secret", "description": "new credential"}, {"name": "existing"}, {"remove": true},
			} {
				result := validate.NewSchemaValidator(&secure, nil, "", strfmt.Default).Validate(map[string]any{"arbitrary": value})
				assert.True(t, result.IsValid(), "%v", result.Errors)
			}
			for _, value := range []any{"plaintext", map[string]any{"create": "secret", "name": "existing"}, map[string]any{"name": "existing", "description": "not allowed"}} {
				result := validate.NewSchemaValidator(&secure, nil, "", strfmt.Default).Validate(map[string]any{"arbitrary": value})
				assert.False(t, result.IsValid())
			}
		})
	}
}
