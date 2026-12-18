package cuekind

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"
	cuejson "cuelang.org/go/encoding/json"
	"github.com/stretchr/testify/require"
)

func TestPluginManifestSchema(t *testing.T) {
	dir, err := filepath.Abs("../../../kinds")
	require.NoError(t, err)
	ctx := cuecontext.New()
	instances := load.Instances([]string{"."}, &load.Config{Dir: dir})
	require.Len(t, instances, 1)
	schema := ctx.BuildInstance(instances[0]).LookupPath(cue.ParsePath("pluginManifest.schema.spec"))
	require.NoError(t, schema.Err())
	raw, err := os.ReadFile("../../../testapp/pkg/testapp/plugin.api.json")
	require.NoError(t, err)
	document, err := cuejson.Extract("plugin.api.json", raw)
	require.NoError(t, err)
	spec := ctx.BuildExpr(document).LookupPath(cue.ParsePath("spec"))
	require.NoError(t, schema.Unify(spec).Validate(cue.Concrete(true)))
}

func TestPluginManifestRunnableNames(t *testing.T) {
	dir, err := filepath.Abs("../../../kinds")
	require.NoError(t, err)
	ctx := cuecontext.New()
	instances := load.Instances([]string{"."}, &load.Config{Dir: dir})
	schema := ctx.BuildInstance(instances[0]).LookupPath(cue.ParsePath("pluginManifest.schema.spec"))
	require.NoError(t, schema.Err())
	for _, tc := range []struct {
		name  string
		valid bool
	}{
		{"a", true}, {"0", true}, {"sync-data", true}, {"abcdefghijklmno", true},
		{"abcdefghijklmnop", false}, {"", false}, {"all", false}, {"none", false},
		{"../sync", false}, {"sync/job", false}, {"sync_job", false}, {"sync.job", false},
		{"Sync", false}, {"-sync", false}, {"sync-", false}, {"同步", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := ctx.CompileString(fmt.Sprintf(`{id: "example", server: false, apis: [], runnable: [{target: %q, description: "Work"}]}`, tc.name))
			err := schema.Unify(spec).Validate(cue.Concrete(true))
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}
