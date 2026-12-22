package jennies

import (
	"go/format"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

func TestToExportedFieldName(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		expect string
	}{
		{
			name:   "already exported",
			input:  "Alerts",
			expect: "Alerts",
		},
		{
			name:   "lowercase first letter",
			input:  "alerts",
			expect: "Alerts",
		},
		{
			name:   "single character",
			input:  "a",
			expect: "A",
		},
		{
			name:   "special characters removed",
			input:  "alerts/urgent",
			expect: "Alertsurgent",
		},
		{
			name:   "hyphens removed",
			input:  "alerts-v2",
			expect: "Alertsv2",
		},
		{
			name:   "underscores preserved",
			input:  "alerts_v2",
			expect: "Alerts_v2",
		},
		{
			name:   "empty string",
			input:  "",
			expect: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := toExportedFieldName(tt.input)
			assert.Equal(t, tt.expect, got)
		})
	}
}

func TestCustomRouteGoTypesAreFormatted(t *testing.T) {
	ctx := cuecontext.New()
	route := codegen.CustomRoute{
		OperationID: "getHello",
		Request: codegen.CustomRouteRequest{
			Parameters: []codegen.CustomRouteParam{{Name: "name", In: "query"}},
			Body:       ctx.CompileString(`{message: string}`),
		},
		Response:         ctx.CompileString(`{message: string}`),
		ResponseMetadata: codegen.CustomRouteResponseMetadata{TypeMeta: true},
	}
	jenny := &CustomRouteGoTypesJenny{SkipImportsProcess: true}
	generate := func() string {
		t.Helper()
		version := &codegen.Version{Name: "v1", Routes: codegen.VersionCustomRoutes{Cluster: map[string]map[string]codegen.CustomRoute{"/hello": {"POST": route}}}}
		files, err := jenny.Generate(&codegen.GroupDefinition{Group: "example", Versions: map[string]*codegen.Version{"v1": version}})
		require.NoError(t, err)
		require.Len(t, files, 1)
		require.Equal(t, "example/v1/routes_gen.go", files[0].RelativePath)
		formatted, err := format.Source(files[0].Data)
		require.NoError(t, err)
		require.Equal(t, string(formatted), string(files[0].Data))
		return string(formatted)
	}
	jenny.OpenAPINamer = func(info OpenAPINamerInfo) string { return "com.example.v1." + info.TypeName }
	assert.Contains(t, generate(), "TypeMeta")
	route.ResponseMetadata = codegen.CustomRouteResponseMetadata{}
	src := generate()
	assert.Contains(t, src, "type GetHelloRequestParams")
	assert.Contains(t, src, "type GetHelloRequestBody")
	assert.Contains(t, src, "type GetHelloResponse")
	assert.NotContains(t, src, "func NewGetHello")
	assert.NotContains(t, src, "OpenAPIModelName")
	assert.NotContains(t, src, "runtime.Object")
	assert.NotContains(t, src, "TypeMeta")
}

func TestOpenMapResponseType(t *testing.T) {
	value := cuecontext.New().CompileString(`{[string]: _}`)
	generated, err := GoTypesFromCUE(value, CUEGoConfig{PackageName: "example", Name: "Response", NamePrefix: "Lookup"}, 0, nil)
	require.NoError(t, err)
	require.Contains(t, string(generated), "type LookupResponse map[string]any")
	require.NotContains(t, string(generated), "struct{}")
}

func TestUndeclaredSpecType(t *testing.T) {
	value := cuecontext.New().CompileString(`{spec: _}`).LookupPath(cue.ParsePath("spec"))
	generated, err := GoTypesFromCUE(value, CUEGoConfig{PackageName: "example", Name: "Spec", NamePrefix: "Gadget"}, 0, nil)
	require.NoError(t, err)
	require.Contains(t, string(generated), "type GadgetSpec map[string]any")
	require.Contains(t, string(generated), "func NewGadgetSpec() *GadgetSpec")
}
