package jennies

import (
	"go/format"
	"testing"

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
	files, err := jenny.generateCustomRouteKinds("v1", "v1", "", route, func(name string) string { return "com.example.v1." + name })
	require.NoError(t, err)

	var paths []string
	for _, f := range files {
		paths = append(paths, f.RelativePath)
		formatted, err := format.Source(f.Data)
		require.NoError(t, err, f.RelativePath)
		assert.Equal(t, string(formatted), string(f.Data), "%s is not formatted", f.RelativePath)
	}
	assert.NotContains(t, paths, "v1/gethello_request_params_object_gen.go")
	assert.Contains(t, paths, "v1/gethello_response_object_types_gen.go")
	route.ResponseMetadata = codegen.CustomRouteResponseMetadata{}
	files, err = jenny.generateCustomRouteKinds("v1", "v1", "", route, func(name string) string { return name })
	require.NoError(t, err)
	require.Len(t, files, 3)
	for _, f := range files {
		assert.NotContains(t, string(f.Data), "OpenAPIModelName")
		assert.NotContains(t, string(f.Data), "runtime.Object")
		assert.NotContains(t, string(f.Data), "TypeMeta")
	}
}

func TestOpenMapResponseType(t *testing.T) {
	value := cuecontext.New().CompileString(`{[string]: _}`)
	generated, err := GoTypesFromCUE(value, CUEGoConfig{PackageName: "example", Name: "Response", NamePrefix: "Lookup"}, 0, nil)
	require.NoError(t, err)
	require.Contains(t, string(generated), "type LookupResponse map[string]any")
	require.NotContains(t, string(generated), "struct{}")
}
