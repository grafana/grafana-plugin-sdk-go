package manifest

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

func TestManifestVersionOpenAPI_OmitZero(t *testing.T) {
	for _, tc := range []struct {
		name string
		doc  VersionOpenAPI
		want string
	}{
		{name: "zero", want: `{}`},
		{
			name: "empty maps",
			doc: VersionOpenAPI{
				Paths: map[string]spec3.PathProps{},
				Components: ManifestVersionOpenAPIComponents{
					Schemas: map[string]spec.Schema{}, Responses: map[string]*spec3.Response{},
				},
			},
			want: `{}`,
		},
		{
			name: "paths only",
			doc: VersionOpenAPI{
				Paths: map[string]spec3.PathProps{
					"/test": {}}},
			want: `{"openapi":{"paths":{"/test":{}}}}`,
		},
		{
			name: "schemas only",
			doc: VersionOpenAPI{Components: ManifestVersionOpenAPIComponents{
				Schemas: map[string]spec.Schema{"Test": {}},
			}},
			want: `{"openapi":{"components":{"schemas":{"Test":{}}}}}`,
		},
		{
			name: "responses only",
			doc: VersionOpenAPI{Components: ManifestVersionOpenAPIComponents{
				Responses: map[string]*spec3.Response{"OK": {ResponseProps: spec3.ResponseProps{Description: "success"}}},
			}},
			want: `{"openapi":{"components":{"responses":{"OK":{"description":"success"}}}}}`,
		},
		{
			name: "response reference",
			doc: VersionOpenAPI{Components: ManifestVersionOpenAPIComponents{
				Responses: map[string]*spec3.Response{"OK": {Refable: spec.Refable{Ref: spec.MustCreateRef("#/components/responses/Success")}}},
			}},
			want: `{"openapi":{"components":{"responses":{"OK":{"$ref":"#/components/responses/Success"}}}}}`,
		},
		{
			name: "examples only",
			doc: VersionOpenAPI{Components: ManifestVersionOpenAPIComponents{
				Examples: map[string]*spec3.Example{"Example": {ExampleProps: spec3.ExampleProps{Value: "sample"}}},
			}},
			want: `{"openapi":{"components":{"examples":{"Example":{"value":"sample"}}}}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := struct {
				OpenAPI VersionOpenAPI `json:"openapi,omitzero"`
			}{OpenAPI: tc.doc}
			data, err := json.Marshal(value)
			require.NoError(t, err)
			assert.JSONEq(t, tc.want, string(data))
		})
	}
}

func TestSecureValuesOpenAPISchema_IndependentValues(t *testing.T) {
	schema := SecureValuesOpenAPISchema([]ManifestVersionKindSecureValue{
		{Key: "apiKey"}, {Key: "token"}, {Key: "*"},
	})
	apiKey := schema.Properties["apiKey"]
	delete(apiKey.Properties, "create")
	apiKey.OneOf[0].Required[0] = "changed"
	for _, other := range []spec.Schema{schema.Properties["token"], *schema.AdditionalProperties.Schema} {
		assert.Contains(t, other.Properties, "create")
		assert.Equal(t, []string{"create"}, other.OneOf[0].Required)
	}
}
