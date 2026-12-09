package openapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/common"
	"k8s.io/kube-openapi/pkg/validation/spec"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

func TestKubeDefinitions(t *testing.T) {
	gvk := schema.GroupVersionKind{
		Group:   "test.grafana.app",
		Version: "v1",
		Kind:    "Foo",
	}
	ref := func(path string) spec.Ref {
		r, e := spec.NewRef(path)
		if e != nil {
			panic(e)
		}
		return r
	}
	tests := []struct {
		name   string
		schema []byte
		gvk    schema.GroupVersionKind
		ref    common.ReferenceCallback
		want   map[string]common.OpenAPIDefinition
		err    error
	}{{
		name:   "empty",
		schema: []byte(`{}`),
		gvk:    gvk,
		ref:    ref,
		err:    errors.New("unable to locate openAPI definition for kind Foo"),
	}, {
		name:   "spec (CRD-shape)",
		schema: []byte(`{"spec":{"type":"object","properties":{"foo":{"type":"string"}}}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type: spec.StringOrArray{"object"},
					Properties: map[string]spec.Schema{
						"foo": {
							SchemaProps: spec.SchemaProps{
								Type: []string{"string"},
							},
						},
					},
				},
			}),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
		},
		err: nil,
	}, {
		name:   "spec (OpenAPI-shape)",
		schema: []byte(`{"components":{"schemas":{"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"foo":{"type":"string"}}}}}}}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type: spec.StringOrArray{"object"},
					Properties: map[string]spec.Schema{
						"foo": {
							SchemaProps: spec.SchemaProps{
								Type: []string{"string"},
							},
						},
					},
				},
			}),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
		},
		err: nil,
	}, {
		name:   "dependencies (CRD-shape)",
		schema: []byte(`{"#foo":{"type":"object","properties":{"foobar":{"type":"string"}}},"spec":{"type":"object","properties":{"foo":{"type":"string"},"bar":{"$ref":"#/components/schemas/#foo"}}}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type: spec.StringOrArray{"object"},
					Properties: map[string]spec.Schema{
						"foo": {
							SchemaProps: spec.SchemaProps{
								Type: []string{"string"},
							},
						},
						"bar": {
							SchemaProps: spec.SchemaProps{
								Ref: ref("test.grafana.app/v1.Foo#foo"),
							},
						},
					},
				},
			}, "test.grafana.app/v1.Foo#foo"),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
			"test.grafana.app/v1.Foo#foo": common.OpenAPIDefinition{
				Schema: spec.Schema{
					SchemaProps: spec.SchemaProps{
						Type: spec.StringOrArray{"object"},
						Properties: map[string]spec.Schema{
							"foobar": {
								SchemaProps: spec.SchemaProps{
									Type: []string{"string"},
								},
							},
						},
					},
				},
			},
		},
	}, {
		name:   "dependencies (OpenAPI-shape)",
		schema: []byte(`{"components":{"schemas":{"#foo":{"type":"object","properties":{"foobar":{"type":"string"}}},"Foo":{"type":"object","properties":{"spec":{"type":"object","properties":{"foo":{"type":"string"},"bar":{"$ref":"#/components/schemas/#foo"}}}}}}}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type: spec.StringOrArray{"object"},
					Properties: map[string]spec.Schema{
						"foo": {
							SchemaProps: spec.SchemaProps{
								Type: []string{"string"},
							},
						},
						"bar": {
							SchemaProps: spec.SchemaProps{
								Ref: ref("test.grafana.app/v1.Foo#foo"),
							},
						},
					},
				},
			}, "test.grafana.app/v1.Foo#foo"),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
			"test.grafana.app/v1.Foo#foo": common.OpenAPIDefinition{
				Schema: spec.Schema{
					SchemaProps: spec.SchemaProps{
						Type: spec.StringOrArray{"object"},
						Properties: map[string]spec.Schema{
							"foobar": {
								SchemaProps: spec.SchemaProps{
									Type: []string{"string"},
								},
							},
						},
					},
				},
			},
		},
	}, {
		name:   "additional subresources (CRD-shape)",
		schema: []byte(`{"status":{"type":"object","properties":{"foobar":{"type":"string"}}},"spec":{"type":"object","properties":{"foo":{"type":"string"}}}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type: spec.StringOrArray{"object"},
					Properties: map[string]spec.Schema{
						"foo": {
							SchemaProps: spec.SchemaProps{
								Type: []string{"string"},
							},
						},
					},
				},
				"status": {
					Type: spec.StringOrArray{"object"},
					Properties: map[string]spec.Schema{
						"foobar": {
							SchemaProps: spec.SchemaProps{
								Type: []string{"string"},
							},
						},
					},
				},
			}),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
		},
	}, {
		name:   "additional subresources (OpenAPI-shape)",
		schema: []byte(`{"components":{"schemas":{"Foo":{"type":"object","properties":{"status":{"type":"object","properties":{"foobar":{"type":"string"}}},"spec":{"type":"object","properties":{"foo":{"type":"string"}}}}}}}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type: spec.StringOrArray{"object"},
					Properties: map[string]spec.Schema{
						"foo": {
							SchemaProps: spec.SchemaProps{
								Type: []string{"string"},
							},
						},
					},
				},
				"status": {
					Type: spec.StringOrArray{"object"},
					Properties: map[string]spec.Schema{
						"foobar": {
							SchemaProps: spec.SchemaProps{
								Type: []string{"string"},
							},
						},
					},
				},
			}),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
		},
	}, {
		name:   "freeform additionalProperties (CRD-shape)",
		schema: []byte(`{"spec":{"type":"object","additionalProperties":true}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": withPreserveUnknownFields(kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type:                 spec.StringOrArray{"object"},
					AdditionalProperties: &spec.SchemaOrBool{Allows: true},
				},
			}), "spec"),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
		},
	}, {
		name:   "freeform additionalProperties (OpenAPI-shape)",
		schema: []byte(`{"components":{"schemas":{"Foo":{"type":"object","properties":{"spec":{"type":"object","additionalProperties":true}}}}}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": withPreserveUnknownFields(kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type:                 spec.StringOrArray{"object"},
					AdditionalProperties: &spec.SchemaOrBool{Allows: true},
				},
			}), "spec"),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
		},
	}, {
		name:   "defined additionalProperties (CRD-shape)",
		schema: []byte(`{"spec":{"type":"object","additionalProperties":{"type":"object","properties":{"foo":{"type":"string"}}}}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type: spec.StringOrArray{"object"},
					AdditionalProperties: &spec.SchemaOrBool{
						Allows: true,
						Schema: &spec.Schema{
							Type: spec.StringOrArray{"object"},
							Properties: map[string]spec.Schema{
								"foo": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
							},
						},
					},
				},
			}),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
		},
	}, {
		name:   "defined additionalProperties (OpenAPI-shape)",
		schema: []byte(`{"spec":{"type":"object","additionalProperties":{"type":"object","properties":{"foo":{"type":"string"}}}}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type: spec.StringOrArray{"object"},
					AdditionalProperties: &spec.SchemaOrBool{
						Allows: true,
						Schema: &spec.Schema{
							Type: spec.StringOrArray{"object"},
							Properties: map[string]spec.Schema{
								"foo": {
									SchemaProps: spec.SchemaProps{
										Type: []string{"string"},
									},
								},
							},
						},
					},
				},
			}),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
		},
	}, {
		name:   "defined additionalProperties",
		schema: []byte(`{"components":{"schemas":{"Foo":{"properties":{"spec":{"type":"object","x-kubernetes-preserve-unknown-fields":true}}}}}}`),
		gvk:    gvk,
		ref:    ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": withPreserveUnknownFields(kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type: spec.StringOrArray{"object"},
				},
			}), "spec"),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
		},
	}, {
		name: "full complex schema",
		schema: []byte(`{
	"components":{
		"schemas":{
			"#foo":{
				"type":"object",
				"x-kubernetes-preserve-unknown-fields":true
			},
			"#bar":{
				"type":"object",
				"properties": {
					"int": {
						"type":"number",
						"minimum": 5,
						"maximum": 10,
						"format": "integer"
					},
					"string": { "type":"string" },
					"bool": { "type":"boolean", "default": true },
					"float": { 
						"type":"number",
						"minimum": -0.5,
						"maximum": 0.5,
						"format": "decimal"
					}
				}
			},
			"#foobar":{
				"type":"string"
			},
			"Foo": {
				"type": "object",
				"properties": {
					"spec":{
						"type":"object",
						"properties":{
							"all": {
								"allOf": [{"$ref":"#/components/schemas/#foo"},{"$ref":"#/components/schemas/#bar"}]
							},
							"any": {
								"anyOf": [{"$ref":"#/components/schemas/#foo"},{"$ref":"#/components/schemas/#bar"},{"$ref":"#/components/schemas/#foobar"}]
							},
							"one": {
								"oneOf": [{"$ref":"#/components/schemas/#foo"},{"$ref":"#/components/schemas/#foobar"}]
							},
							"no": {
								"not": {
									"$ref": "#/components/schemas/#foo"
								}
							},
							"array": {
								"type":  "array",
								"items": {
									"type": "string"
								}
							},
							"refarray": {
								"type": "array",
								"items": {
									"$ref": "#/components/schemas/#foo"
								}
							}
						}
					},
					"status":{"type":"object","x-kubernetes-preserve-unknown-fields":true}
				}
			}
		}
	}
}`),
		gvk: gvk,
		ref: ref,
		want: map[string]common.OpenAPIDefinition{
			"test.grafana.app/v1.Foo": withPreserveUnknownFields(kubeOpenAPIKindWithProps(ref, map[string]spec.SchemaProps{
				"spec": {
					Type: spec.StringOrArray{"object"},
					Properties: map[string]spec.Schema{
						"all": {
							SchemaProps: spec.SchemaProps{
								AllOf: []spec.Schema{{
									Ref: ref("test.grafana.app/v1.Foo#foo"),
								}, {
									Ref: ref("test.grafana.app/v1.Foo#bar"),
								}},
							},
						},
						"any": {
							SchemaProps: spec.SchemaProps{
								AnyOf: []spec.Schema{{
									Ref: ref("test.grafana.app/v1.Foo#foo"),
								}, {
									Ref: ref("test.grafana.app/v1.Foo#bar"),
								}, {
									Ref: ref("test.grafana.app/v1.Foo#foobar"),
								}},
							},
						},
						"one": {
							SchemaProps: spec.SchemaProps{
								OneOf: []spec.Schema{{
									Ref: ref("test.grafana.app/v1.Foo#foo"),
								}, {
									Ref: ref("test.grafana.app/v1.Foo#foobar"),
								}},
							},
						},
						"no": {
							SchemaProps: spec.SchemaProps{
								Not: &spec.Schema{
									Ref: ref("test.grafana.app/v1.Foo#foo"),
								},
							},
						},
						"array": {
							SchemaProps: spec.SchemaProps{
								Type: []string{"array"},
								Items: &spec.SchemaOrArray{
									Schema: &spec.Schema{
										Type: spec.StringOrArray{"string"},
									},
								},
							},
						},
						"refarray": {
							SchemaProps: spec.SchemaProps{
								Type: []string{"array"},
								Items: &spec.SchemaOrArray{
									Schema: &spec.Schema{
										Ref: ref("test.grafana.app/v1.Foo#foo"),
									},
								},
							},
						},
					},
				},
				"status": {
					Type: spec.StringOrArray{"object"},
				},
			}, "test.grafana.app/v1.Foo#bar", "test.grafana.app/v1.Foo#foo", "test.grafana.app/v1.Foo#foobar"), "status"),
			"test.grafana.app/v1.FooList": kubeOpenAPIList(gvk, ref),
			"test.grafana.app/v1.Foo#foo": common.OpenAPIDefinition{
				Schema: spec.Schema{
					SchemaProps: spec.SchemaProps{
						Type: spec.StringOrArray{"object"},
					},
					VendorExtensible: spec.VendorExtensible{Extensions: spec.Extensions{"x-kubernetes-preserve-unknown-fields": true}},
				},
			},
			"test.grafana.app/v1.Foo#bar": common.OpenAPIDefinition{
				Schema: spec.Schema{
					SchemaProps: spec.SchemaProps{
						Type: spec.StringOrArray{"object"},
						Properties: map[string]spec.Schema{
							"int": {
								SchemaProps: spec.SchemaProps{
									Type:    []string{"number"},
									Minimum: new(float64(5)),
									Maximum: new(float64(10)),
									Format:  "integer",
								},
							},
							"string": {
								SchemaProps: spec.SchemaProps{
									Type: []string{"string"},
								},
							},
							"bool": {
								SchemaProps: spec.SchemaProps{
									Type:    []string{"boolean"},
									Default: true,
								},
							},
							"float": {
								SchemaProps: spec.SchemaProps{
									Type:    []string{"number"},
									Minimum: new(float64(-0.5)),
									Maximum: new(float64(0.5)),
									Format:  "decimal",
								},
							},
						},
					},
				},
			},
			"test.grafana.app/v1.Foo#foobar": common.OpenAPIDefinition{
				Schema: spec.Schema{
					SchemaProps: spec.SchemaProps{
						Type: spec.StringOrArray{"string"},
					},
				},
			},
		},
	}}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := make(map[string]any)
			require.Nil(t, json.Unmarshal(test.schema, &m))
			vs, err := app.VersionSchemaFromMap(m, test.gvk.Kind)
			require.Nil(t, err)
			res, err := KubeDefinitions(vs, test.gvk, test.ref, "test.grafana.app/v1")
			if test.err != nil {
				assert.Equal(t, test.err, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, test.want, res)
			}
		})
	}
}

func TestKubeDefinitions_SecureValues(t *testing.T) {
	gvk := schema.GroupVersionKind{Group: "test.grafana.app", Version: "v1", Kind: "Foo"}
	ref := spec.MustCreateRef
	vs, err := app.VersionSchemaFromMap(map[string]any{
		"spec": map[string]any{"type": "object"},
	}, gvk.Kind)
	require.NoError(t, err)
	for _, test := range []struct {
		name   string
		values []app.ManifestVersionKindSecureValue
	}{
		{name: "multiple keys", values: []app.ManifestVersionKindSecureValue{
			{Key: "apiKey", Description: "API key supplied by the service."},
			{Key: "token"},
		}},
		{name: "nil"},
		{name: "empty", values: []app.ManifestVersionKindSecureValue{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			definitions, err := KubeDefinitions(vs, gvk, ref, "test.grafana.app/v1", test.values...)
			require.NoError(t, err)
			kind := definitions["test.grafana.app/v1.Foo"].Schema
			secure, exists := kind.Properties["secure"]
			if len(test.values) == 0 {
				assert.False(t, exists)
				return
			}
			require.True(t, exists)
			assert.Equal(t, spec.StringOrArray{"object"}, secure.Type)
			require.Len(t, secure.Properties, 2)
			assert.Equal(t, spec.StringOrArray{"object"}, secure.Properties["apiKey"].Type)
			assert.Equal(t, "API key supplied by the service.", secure.Properties["apiKey"].Description)
			assert.Equal(t, spec.StringOrArray{"object"}, secure.Properties["token"].Type)
			assert.Empty(t, secure.Properties["token"].Description)
			assert.Empty(t, secure.Required)
			assert.NotContains(t, kind.Required, "secure")
		})
	}
}

func TestKubeDefinitions_ExactKindBeforeQualifiedDefinition(t *testing.T) {
	gvk := schema.GroupVersionKind{Group: "test.grafana.app", Version: "v1", Kind: "InlineSecureValue"}
	vs, err := app.VersionSchemaFromMap(map[string]any{
		"components": map[string]any{"schemas": map[string]any{
			"InlineSecureValue": map[string]any{
				"type":       "object",
				"properties": map[string]any{"spec": map[string]any{"type": "object"}},
			},
			"com.github.grafana.grafana-app-sdk.resource.InlineSecureValue": map[string]any{
				"type": "object",
				"oneOf": []any{
					map[string]any{"required": []string{"create"}},
					map[string]any{"required": []string{"name"}},
				},
			},
		}},
	}, gvk.Kind)
	require.NoError(t, err)
	// Map iteration must never select a qualified definition before the exact kind.
	for range 100 {
		definitions, err := KubeDefinitions(vs, gvk, spec.MustCreateRef, "example")
		require.NoError(t, err)
		require.Contains(t, definitions["example.InlineSecureValue"].Schema.Properties, "spec")
	}
}

func TestResolveCRDSchema(t *testing.T) {
	tests := []struct {
		name          string
		schemaName    string
		jsonData      []byte
		outputJSON    []byte
		expectedError error
	}{{
		name:          "empty document",
		schemaName:    "foo",
		jsonData:      []byte(`{}`),
		expectedError: fmt.Errorf("invalid components or schemas"),
	}, {
		name:          "missing schema",
		schemaName:    "foo",
		jsonData:      []byte(`{"components":{"schemas":{}}}`),
		expectedError: fmt.Errorf("schema foo not found"),
	}, {
		name:       "recursive schema",
		schemaName: "foo",
		jsonData:   []byte(`{"components":{"schemas":{"item":{"type":"object","properties":{"val":{"type":"string"},"next":{"type":"object","$ref":"#/components/schemas/item"}}},"foo":{"type":"object","properties":{"linked":{"type":"object","$ref":"#/components/schemas/item"}}}}}}`),
		outputJSON: []byte(`{"type":"object","properties":{"linked":{"type":"object","properties":{"val":{"type":"string"},"next":{"type":"object","x-kubernetes-preserve-unknown-fields":true}}}}}`),
	}, {
		name:       "additionalProperties replaced",
		schemaName: "foo",
		jsonData:   []byte(`{"components":{"schemas":{"foo":{"type":"object","additionalProperties":{"type":"object"}}}}}`),
		outputJSON: []byte(`{"type":"object","x-kubernetes-preserve-unknown-fields":true}`),
	}, {
		name:       "additionalProperties resolved",
		schemaName: "foo",
		jsonData:   []byte(`{"components":{"schemas":{"bar":{"type":"object","properties":{"baz":{"type":"string"}}},"foo":{"type":"object","additionalProperties":{"type":"object","$ref":"#/components/schemas/bar"}}}}}`),
		outputJSON: []byte(`{"type":"object","additionalProperties":{"type":"object","properties":{"baz":{"type":"string"}}}}`),
	}, {
		name:       "simple additionalProperties",
		schemaName: "foo",
		jsonData:   []byte(`{"components":{"schemas":{"foo":{"type":"object","properties":{"bar":{"type":"string"}},"additionalProperties":{}}}}}`),
		outputJSON: []byte(`{"type":"object","properties":{"bar":{"type":"string"}},"x-kubernetes-preserve-unknown-fields":true}`),
	}, {
		name:       "convert to structural schema: oneOf",
		schemaName: "foo",
		jsonData:   []byte(`{"components":{"schemas":{"foo":{"oneOf":[{"type":"object","properties":{"foo":{"type":"string"}},"required":["foo"]},{}]}}}}`),
		outputJSON: []byte(`{"type":"object","properties":{"foo":{"type":"string"}},"oneOf":[{"required":["foo"]},{"not":{"anyOf":[{"required":["foo"]}]}}]}`),
	}, {
		name:       "preserve oneOf primitive union",
		schemaName: "foo",
		jsonData:   []byte(`{"components":{"schemas":{"foo":{"oneOf":[{"type":"integer"},{"type":"number"},{"type":"string"},{"type":"boolean"}]}}}}`),
		outputJSON: []byte(`{"x-kubernetes-preserve-unknown-fields":true}`),
	}, {
		name:       "convert to structural schema: anyOf",
		schemaName: "foo",
		jsonData:   []byte(`{"components":{"schemas":{"foo":{"anyOf":[{"type":"object","properties":{"foo":{"type":"string"}},"required":["foo"]},{"properties":{"bar":{"type":"string"}},"required":["bar"]}]}}}}`),
		outputJSON: []byte(`{"type":"object","properties":{"foo":{"type":"string"},"bar":{"type":"string"}},"anyOf":[{"required":["foo"]},{"required":["bar"]}]}`),
	}, {
		name:       "convert to structural schema: allOf",
		schemaName: "foo",
		jsonData:   []byte(`{"components":{"schemas":{"foo":{"allOf":[{"type":"object","properties":{"foo":{"type":"string"}},"required":["foo"]},{"properties":{"bar":{"type":"string"}},"required":["bar"]}]}}}}`),
		outputJSON: []byte(`{"type":"object","properties":{"foo":{"type":"string"},"bar":{"type":"string"}},"allOf":[{"required":["foo"]},{"required":["bar"]}]}`),
	}, {
		// A field which references another type and also has a default is expressed as an allOf with a
		// single $ref, because in OpenAPI 3.0 a $ref cannot have any siblings.
		name:       "allOf with single ref keeps enum",
		schemaName: "foo",
		jsonData:   []byte(`{"components":{"schemas":{"routingType":{"type":"string","enum":["a","b"]},"foo":{"type":"object","properties":{"routing":{"allOf":[{"$ref":"#/components/schemas/routingType"}],"default":"a"}}}}}}`),
		outputJSON: []byte(`{"type":"object","properties":{"routing":{"type":"string","enum":["a","b"],"default":"a"}}}`),
	}, {
		name:       "allOf with single ref keeps other constraints",
		schemaName: "foo",
		jsonData:   []byte(`{"components":{"schemas":{"duration":{"type":"string","pattern":"^[0-9]+s$","minLength":2,"description":"a duration"},"foo":{"type":"object","properties":{"interval":{"allOf":[{"$ref":"#/components/schemas/duration"}],"default":"30s"}}}}}}`),
		outputJSON: []byte(`{"type":"object","properties":{"interval":{"type":"string","pattern":"^[0-9]+s$","minLength":2,"description":"a duration","default":"30s"}}}`),
	}, {
		name:       "allOf with shared ref keeps nested validation",
		schemaName: "foo",
		jsonData: []byte(`{"components":{"schemas":{
			"choice":{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"}},"anyOf":[{"required":["a"]},{"required":["b"]}],"not":{"required":["a","b"]}},
			"foo":{"allOf":[{"$ref":"#/components/schemas/choice"}],"description":"Choose one"}
		}}}`),
		outputJSON: []byte(`{"type":"object","description":"Choose one","properties":{"a":{"type":"string"},"b":{"type":"string"}},"allOf":[{"anyOf":[{"required":["a"]},{"required":["b"]}],"not":{"required":["a","b"]}}]}`),
	}}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			doc, err := openapi3.NewLoader().LoadFromData(test.jsonData)
			assert.NoError(t, err)
			output, err := ResolveCRDSchema(doc.Components, test.schemaName)
			if test.expectedError != nil {
				assert.Equal(t, test.expectedError, err)
			} else {
				require.NoError(t, err)
				m, err := json.MarshalIndent(output, "", "  ")
				require.NoError(t, err)
				assert.JSONEq(t, string(test.outputJSON), string(m))
			}
		})
	}
}

func kubeOpenAPIKindWithProps(ref common.ReferenceCallback, props map[string]spec.SchemaProps, deps ...string) common.OpenAPIDefinition {
	required := []string{"kind", "apiVersion", "metadata"}
	if _, ok := props["spec"]; ok {
		required = append(required, "spec")
	}
	kind := common.OpenAPIDefinition{
		Schema: spec.Schema{
			SchemaProps: spec.SchemaProps{
				Type: []string{"object"},
				Properties: map[string]spec.Schema{
					"kind": {
						SchemaProps: spec.SchemaProps{
							Description: "Kind is a string value representing the REST resource this object represents. Servers may infer this from the endpoint the client submits requests to. Cannot be updated. In CamelCase. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#types-kinds",
							Type:        []string{"string"},
							Format:      "",
						},
					},
					"apiVersion": {
						SchemaProps: spec.SchemaProps{
							Description: "APIVersion defines the versioned schema of this representation of an object. Servers should convert recognized schemas to the latest internal value, and may reject unrecognized values. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#resources",
							Type:        []string{"string"},
							Format:      "",
						},
					},
					"metadata": {
						SchemaProps: spec.SchemaProps{
							Default: map[string]any{},
							Ref:     ref("io.k8s.apimachinery.pkg.apis.meta.v1.ObjectMeta"),
						},
					},
				},
				Required: required,
			},
		},
		Dependencies: make([]string, 0),
	}
	kind.Dependencies = append(kind.Dependencies, "io.k8s.apimachinery.pkg.apis.meta.v1.ObjectMeta")
	for k, prop := range props {
		kind.Schema.Properties[k] = spec.Schema{
			SchemaProps: prop,
		}
		if prop.Ref.String() != "" {
			kind.Dependencies = append(kind.Dependencies, prop.Ref.String())
		}
	}
	for _, dep := range deps {
		if slices.Contains(kind.Dependencies, dep) {
			continue
		}
		kind.Dependencies = append(kind.Dependencies, dep)
	}
	return kind
}

func kubeOpenAPIList(gvk schema.GroupVersionKind, ref common.ReferenceCallback) common.OpenAPIDefinition {
	return common.OpenAPIDefinition{
		Schema: spec.Schema{
			SchemaProps: spec.SchemaProps{
				Type: []string{"object"},
				Properties: map[string]spec.Schema{
					"kind": {
						SchemaProps: spec.SchemaProps{
							Description: "Kind is a string value representing the REST resource this object represents. Servers may infer this from the endpoint the client submits requests to. Cannot be updated. In CamelCase. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#types-kinds",
							Type:        []string{"string"},
							Format:      "",
						},
					},
					"apiVersion": {
						SchemaProps: spec.SchemaProps{
							Description: "APIVersion defines the versioned schema of this representation of an object. Servers should convert recognized schemas to the latest internal value, and may reject unrecognized values. More info: https://git.k8s.io/community/contributors/devel/sig-architecture/api-conventions.md#resources",
							Type:        []string{"string"},
							Format:      "",
						},
					},
					"metadata": {
						SchemaProps: spec.SchemaProps{
							Default: map[string]any{},
							Ref:     ref("io.k8s.apimachinery.pkg.apis.meta.v1.ListMeta"),
						},
					},
					"items": {
						SchemaProps: spec.SchemaProps{
							Type: []string{"array"},
							Items: &spec.SchemaOrArray{
								Schema: &spec.Schema{
									Default: map[string]any{},
									Ref:     ref(fmt.Sprintf("%s/%s.%s", gvk.Group, gvk.Version, gvk.Kind)),
								},
							},
						},
					},
				},
				Required: []string{"metadata", "items"},
			},
		},
		Dependencies: []string{
			"io.k8s.apimachinery.pkg.apis.meta.v1.ListMeta", fmt.Sprintf("%s/%s.%s", gvk.Group, gvk.Version, gvk.Kind)},
	}
}

// withPreserveUnknownFields marks the named properties of a kind definition as open objects, which KubeDefinitions
// publishes with x-kubernetes-preserve-unknown-fields rather than additionalProperties.
func withPreserveUnknownFields(def common.OpenAPIDefinition, props ...string) common.OpenAPIDefinition {
	for _, name := range props {
		prop := def.Schema.Properties[name]
		prop.AddExtension("x-kubernetes-preserve-unknown-fields", true)
		def.Schema.Properties[name] = prop
	}
	return def
}

func TestKubeDefinitions_OpenObjects(t *testing.T) {
	gvk := schema.GroupVersionKind{Group: "test.grafana.app", Version: "v1", Kind: "Foo"}
	m := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(`{"spec":{"type":"object","properties":{
		"bool":{"type":"object","additionalProperties":true},
		"emptyObject":{"type":"object","additionalProperties":{"type":"object"}},
		"untyped":{"type":"object","additionalProperties":{}},
		"typed":{"type":"object","additionalProperties":{"type":"string"}},
		"closed":{"type":"object","additionalProperties":false}
	}}}`), &m))
	vs, err := app.VersionSchemaFromMap(m, "Foo")
	require.NoError(t, err)
	defs, err := KubeDefinitions(vs, gvk, spec.MustCreateRef, "test.grafana.app/v1")
	require.NoError(t, err)

	props := defs["test.grafana.app/v1.Foo"].Schema.Properties["spec"].Properties
	for _, name := range []string{"bool", "emptyObject", "untyped"} {
		require.NotNil(t, props[name].AdditionalProperties, name)
		assert.Equal(t, true, props[name].Extensions["x-kubernetes-preserve-unknown-fields"], name)
	}
	require.NotNil(t, props["typed"].AdditionalProperties)
	assert.NotNil(t, props["typed"].AdditionalProperties.Schema)
	assert.Nil(t, props["typed"].Extensions["x-kubernetes-preserve-unknown-fields"])
	require.NotNil(t, props["closed"].AdditionalProperties)
	assert.False(t, props["closed"].AdditionalProperties.Allows)
	assert.Nil(t, props["closed"].Extensions["x-kubernetes-preserve-unknown-fields"])
}

func TestKubeDefinitions_PreservesMapSchemas(t *testing.T) {
	gvk := schema.GroupVersionKind{Group: "test.grafana.app", Version: "v1", Kind: "Foo"}
	for _, tc := range []struct {
		name   string
		schema string
		want   string
	}{
		{
			name:   "object limits",
			schema: `{"type":"object","additionalProperties":{"type":"object","minProperties":1,"maxProperties":2}}`,
		},
		{
			name:   "untyped enum",
			schema: `{"type":"object","additionalProperties":{"enum":["one","two"]}}`,
		},
		{
			name:   "required fields",
			schema: `{"type":"object","additionalProperties":{"type":"object","required":["name"]}}`,
		},
		{
			name:   "value default",
			schema: `{"type":"object","additionalProperties":{"type":"object","default":{"enabled":true}}}`,
		},
		{
			name:   "untyped string constraint",
			schema: `{"type":"object","additionalProperties":{"pattern":"^allowed-"}}`,
		},
		{
			name:   "negated schema",
			schema: `{"type":"object","additionalProperties":{"not":{}}}`,
		},
		{
			name:   "object composition",
			schema: `{"type":"object","additionalProperties":{"allOf":[{"type":"object","required":["name"]}]}}`,
		},
		{
			name:   "value description",
			schema: `{"type":"object","additionalProperties":{"type":"object","description":"Per-tenant settings"}}`,
		},
		{
			name:   "nested open map",
			schema: `{"type":"object","additionalProperties":{"type":"object","additionalProperties":true}}`,
			want:   `{"type":"object","additionalProperties":{"type":"object","additionalProperties":true,"x-kubernetes-preserve-unknown-fields":true}}`,
		},
		{
			name:   "typed values with explicit preservation",
			schema: `{"type":"object","x-kubernetes-preserve-unknown-fields":true,"additionalProperties":{"type":"string"}}`,
		},
		{
			name:   "closed map with explicit preservation",
			schema: `{"type":"object","x-kubernetes-preserve-unknown-fields":true,"additionalProperties":false}`,
		},
		{
			name:   "open array items",
			schema: `{"type":"array","items":{"type":"object","additionalProperties":true}}`,
			want:   `{"type":"array","items":{"type":"object","additionalProperties":true,"x-kubernetes-preserve-unknown-fields":true}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var field map[string]any
			require.NoError(t, json.Unmarshal([]byte(tc.schema), &field))
			vs, err := app.VersionSchemaFromMap(map[string]any{"spec": field}, "Foo")
			require.NoError(t, err)
			defs, err := KubeDefinitions(vs, gvk, spec.MustCreateRef, "test.grafana.app/v1")
			require.NoError(t, err)
			got, err := json.Marshal(defs["test.grafana.app/v1.Foo"].Schema.Properties["spec"])
			require.NoError(t, err)
			want := tc.want
			if want == "" {
				want = tc.schema
			}
			assert.JSONEq(t, want, string(got))
		})
	}
}

func TestKubeDefinitions_OpenMapReference(t *testing.T) {
	gvk := schema.GroupVersionKind{Group: "test.grafana.app", Version: "v1", Kind: "Foo"}
	var vs app.VersionSchema
	require.NoError(t, json.Unmarshal([]byte(`{
		"Foo":{"type":"object","properties":{
			"spec":{"type":"object","x-kubernetes-preserve-unknown-fields":true,
				"additionalProperties":{"$ref":"#/components/schemas/Value"}}
		}},
		"Value":{"type":"object","additionalProperties":true}
	}`), &vs))
	defs, err := KubeDefinitions(&vs, gvk, spec.MustCreateRef, "test.grafana.app/v1")
	require.NoError(t, err)

	kind := defs["test.grafana.app/v1.Foo"]
	field := kind.Schema.Properties["spec"]
	require.NotNil(t, field.AdditionalProperties)
	require.NotNil(t, field.AdditionalProperties.Schema)
	assert.Equal(t, "test.grafana.app/v1.FooValue", field.AdditionalProperties.Schema.Ref.String())
	assert.Contains(t, kind.Dependencies, "test.grafana.app/v1.FooValue")
	assert.Equal(t, true, field.Extensions[extKubernetesPreserveUnknownFields])
	value := defs["test.grafana.app/v1.FooValue"].Schema
	require.NotNil(t, value.AdditionalProperties)
	assert.True(t, value.AdditionalProperties.Allows)
	assert.Equal(t, true, value.Extensions[extKubernetesPreserveUnknownFields])
}
