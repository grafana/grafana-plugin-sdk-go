package jennies

import (
	"testing"

	"cuelang.org/go/cue/cuecontext"
	"github.com/grafana/cog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A kind's object file imports Spec, so a spec without fields must still declare it.
func TestGenerateTypescriptBytesWithoutFields(t *testing.T) {
	for _, tc := range []struct{ schema, want string }{
		{`{...}`, "export type Spec = {\n\t[key: string]: unknown;\n};\n\nexport const defaultSpec = (): Spec => ({});\n"},
		{`{[string]: _}`, "export type Spec = {\n\t[key: string]: unknown;\n};\n"},
		{`close({})`, "export type Spec = Record<string, never>;\n\nexport const defaultSpec = (): Spec => ({});\n"},
	} {
		t.Run(tc.schema, func(t *testing.T) {
			v := cuecontext.New().CompileString(tc.schema)
			require.NoError(t, v.Err())
			data, err := generateTypescriptBytes(v, "v0alpha1", "Spec", cog.TypescriptConfig{})
			require.NoError(t, err)
			assert.Contains(t, string(data), tc.want)
		})
	}

	v := cuecontext.New().CompileString(`{a: string, ...}`)
	data, err := generateTypescriptBytes(v, "v0alpha1", "Spec", cog.TypescriptConfig{})
	require.NoError(t, err)
	assert.Contains(t, string(data), "export interface Spec {\n\ta: string;\n}")
	assert.NotContains(t, string(data), "[key: string]")
}
