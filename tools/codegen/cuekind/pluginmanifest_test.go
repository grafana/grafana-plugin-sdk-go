package cuekind

import (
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
	dir, err := filepath.Abs("../../../kinds/pluginmanifest")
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
