package cuekind

import (
	"bytes"
	"encoding/json/v2"
	"path/filepath"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"
	cuejson "cuelang.org/go/encoding/json"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/plugin"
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
	capabilities := app.KindCapabilities{
		Search:       &app.ManifestVersionKindSearch{Endpoint: new(false), Trash: new(true), Global: new(true), Hybrid: new(false)},
		Storage:      &app.ManifestVersionKindStorage{ListKeys: new(false)},
		Embed:        &app.ManifestResourceEmbed{ReembedVersion: 1},
		Provisioning: &app.ManifestVersionKindProvisioning{Enabled: new(false)},
		UI:           &app.ManifestVersionKindUI{Icon: "apps", Route: "/widgets/{name}"},
	}
	raw, err := json.Marshal(capabilities)
	require.NoError(t, err)
	expr, err := cuejson.Extract("capabilities.json", raw)
	require.NoError(t, err)
	value := ctx.BuildExpr(expr)
	require.NoError(t, schema.Unify(value).Validate(cue.Concrete(true)))
	version := root.LookupPath(cue.ParsePath("groupDefinition.schema.#VersionedKindDefinition"))
	require.Error(t, version.Unify(value).Validate())
	require.NoError(t, version.Unify(ctx.CompileString(`{schemas:{Widget:{}}, selectableFields:["spec.title"], searchFields:[], embed:{fields:[{name:"title",path:"spec.title"}]}}`)).Validate(cue.Concrete(true)))
	for _, invalid := range []string{
		`{searchFields:[]}`, `{selectableFields:[]}`, `{embed:{reembedVersion:0}}`, `{kind:"Widget"}`, `{apiVersion:"app.grafana.app/v1alpha1"}`, `{metadata:{}}`, `{spec:{}}`, `{status:{}}`, `{routes:{}}`, `{schemas:{}}`,
		`{search:{endpoint:"yes"}}`, `{searchFields:[{name:"x",type:"unknown",capabilities:[]}]}`, `{selectableFields:[1]}`, `{storage:{listKeys:"yes"}}`, `{embed:{fields:[{name:"x",path:""}]}}`,
	} {
		require.Error(t, schema.Unify(ctx.CompileString(invalid)).Validate(cue.Concrete(true)), invalid)
	}
	require.NoError(t, schema.Unify(ctx.CompileString(`{}`)).Validate(cue.Concrete(true)))
}

func TestPluginSharedCapabilities(t *testing.T) {
	const shared = `
plugin: apis: "one.ext.grafana.app": kinds: Widget: capabilities: {
	storage: listKeys: false
	search: {hybrid: true, trash: false}
	provisioning: enabled: false
	ui: {icon: "apps", label: "widget", labelPlural:"widgets", route:"/widgets/{name}", createRoute:"/widgets/new"}
	embed: reembedVersion: 3
}`
	source := strings.NewReplacer(
		"schema: spec: title: string", "schema: spec: title: string, embed: fields: [{name: \"title\", path: \"spec.title\"}]",
		"schema: spec: displayName: string", "schema: spec: displayName: string, embed: fields: [{name: \"title\", path: \"spec.displayName\"}]",
	).Replace(conversionPlugin)
	raw, err := pluginParser(t, source+shared).PluginManifestJSON("plugin", true)
	require.NoError(t, err)
	require.Equal(t, 1, bytes.Count(raw, []byte(`"reembedVersion"`)))
	m, err := plugin.ReadPluginManifest(bytes.NewReader(raw))
	require.NoError(t, err)
	widget := m.APIs[0].Kinds["Widget"]
	c := widget.Capabilities
	require.False(t, c.HasListKeysEndpoint())
	require.False(t, c.HasTrashEndpoint())
	require.True(t, c.HasSearchEndpoint())
	require.True(t, c.HasHybridEndpoint())
	require.False(t, c.IsProvisionable())
	require.Equal(t, "/widgets/new", c.UI.CreateRoute)
	require.Equal(t, 3, c.Embed.ReembedVersion)
	require.Equal(t, "spec.title", widget.Versions["v1"].Embed.Fields[0].Path)
	require.Equal(t, "spec.displayName", widget.Versions["v2"].Embed.Fields[0].Path)
	var out bytes.Buffer
	require.NoError(t, plugin.WritePluginManifest(m, &out))
	reloaded, err := plugin.ReadPluginManifest(&out)
	require.NoError(t, err)
	require.Equal(t, c, reloaded.APIs[0].Kinds["Widget"].Capabilities)
}

func TestRejectMisplacedCapabilities(t *testing.T) {
	for _, field := range []string{"storage: {}", "listKeys: false", "search: {}", "extensions: {}", "capabilities: {}"} {
		source := strings.Replace(conversionPlugin, `kind: "Widget",`, `kind: "Widget", `+field+",", 1)
		_, err := pluginParser(t, source).PluginManifestJSON("plugin", true)
		require.ErrorContains(t, err, "kinds.<Kind>.capabilities")
	}
}
