package cuekind

import (
	"encoding/json/v2"
	"path/filepath"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"
	cuejson "cuelang.org/go/encoding/json"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/api"
)

func TestKindCapabilitiesSchema(t *testing.T) {
	dir, err := filepath.Abs("../../../kinds")
	require.NoError(t, err)
	ctx := cuecontext.New()
	instances := load.Instances([]string{"."}, &load.Config{Dir: dir})
	require.Len(t, instances, 1)
	root := ctx.BuildInstance(instances[0])
	schema := root.LookupPath(cue.ParsePath("#KindCapabilities"))
	require.NoError(t, schema.Err())
	kind := api.ManifestVersionKind{
		Kind: "Widget", Resource: "widgets", Scope: "Namespaced",
		Search:           &api.ManifestVersionKindSearch{Endpoint: new(false), Trash: new(true), Global: new(true), Hybrid: new(false)},
		SelectableFields: []string{"spec.title"},
		SearchFields:     []api.ManifestVersionKindSearchField{{Name: "title", Path: "spec.title", Type: "string", Capabilities: []string{"text", "retrieve"}}},
		Storage:          &api.ManifestVersionKindStorage{ListKeys: new(false)},
		Embed:            &api.ManifestVersionKindEmbed{Fields: []api.ManifestVersionKindEmbedField{{Name: "title", Path: "spec.title"}}},
		Extensions:       &api.ManifestVersionKindExtensions{Provisioning: &api.ManifestVersionKindProvisioning{Enabled: new(false)}, UI: &api.ManifestVersionKindUI{Icon: "apps", Route: "/widgets/{name}"}},
	}
	raw, err := json.Marshal(kind.Capabilities())
	require.NoError(t, err)
	expr, err := cuejson.Extract("capabilities.json", raw)
	require.NoError(t, err)
	value := ctx.BuildExpr(expr)
	require.NoError(t, schema.Unify(value).Validate(cue.Concrete(true)))
	// The full kind accepts the same fields, but the view rejects resource wrappers and other kind metadata.
	full := root.LookupPath(cue.ParsePath("groupDefinition.schema.#ManifestVersionKind"))
	require.NoError(t, full.Unify(value).Unify(ctx.CompileString(`{kind:"Widget",schemas:{Widget:{}}}`)).Validate(cue.Concrete(true)))
	for _, invalid := range []string{
		`{kind:"Widget"}`, `{apiVersion:"api.grafana.app/v1alpha1"}`, `{metadata:{}}`, `{spec:{}}`, `{status:{}}`, `{routes:{}}`, `{schemas:{}}`,
		`{search:{endpoint:"yes"}}`, `{searchFields:[{name:"x",type:"unknown",capabilities:[]}]}`, `{selectableFields:[1]}`, `{storage:{listKeys:"yes"}}`, `{embed:{fields:[{name:"x",path:""}]}}`,
	} {
		require.Error(t, schema.Unify(ctx.CompileString(invalid)).Validate(cue.Concrete(true)), invalid)
	}
	require.NoError(t, schema.Unify(ctx.CompileString(`{}`)).Validate(cue.Concrete(true)))
}
