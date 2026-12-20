package conversion

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	groupapi "github.com/grafana/grafana-plugin-sdk-go/v3/apis/app/groupdefinition/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

func group(t *testing.T, source string) app.GroupDefinition {
	t.Helper()
	var schema app.VersionSchema
	require.NoError(t, json.Unmarshal([]byte(`{
 "Thing":{"required":["spec"],"properties":{"spec":{"$ref":"#/components/schemas/spec"},"status":{"type":"object","properties":{"count":{"type":"integer"}}}}},
 "spec":{"type":"object","additionalProperties":false,"required":["values"],
 "properties":{"values":{"type":"array","items":{"type":"integer"}}}}
 }`), &schema))
	k := app.ManifestVersionKind{Schema: &schema}
	g := app.GroupDefinition{Group: "example.test", Versions: []app.ManifestVersion{
		{Name: "v1", Served: true, Kinds: map[string]app.ManifestVersionKind{"Thing": k}},
		{Name: "v2", Served: true, Kinds: map[string]app.ManifestVersionKind{"Thing": k}},
	}}
	g.Kinds = map[string]app.KindDefinition{"Thing": {Plural: "Things", Resource: "things", Namespaced: true, Conversions: []app.ObjectConversion{{Source: "v1", Target: "v2", Engine: "risor", Script: source}}}}
	return g
}

func thing(value any) map[string]any {
	return map[string]any{
		"apiVersion": "example.test/v1", "kind": "Thing",
		"metadata": map[string]any{"name": "test", "generation": int64(12)},
		"spec":     map[string]any{"values": []any{value}},
		"status":   map[string]any{"count": int64(1)},
	}
}

func TestFullObject(t *testing.T) {
	c, err := New(group(t, `{
 ...object,
 spec: {values: [object?.metadata?.generation ?? 0]},
 status: {count: (object?.status?.count ?? 0) + 1}
 }`), nil)
	require.NoError(t, err)
	in := thing(5)
	fn := c.lookup("Thing", "v1", "v2")
	out, err := fn(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, "example.test/v2", out["apiVersion"])
	require.Equal(t, "Thing", out["kind"])
	require.Equal(t, in["metadata"], out["metadata"])
	require.Equal(t, map[string]any{"values": []any{int64(12)}}, out["spec"])
	require.Equal(t, map[string]any{"count": int64(2)}, out["status"])
	out["metadata"].(map[string]any)["name"] = "changed"
	require.Equal(t, thing(5), in)
	in["apiVersion"] = "example.test/v2"
	_, err = fn(t.Context(), in)
	require.Error(t, err)
	in["apiVersion"] = "example.test/v1"
	in["kind"] = "Other"
	_, err = fn(t.Context(), in)
	require.Error(t, err)
}

func TestConversion(t *testing.T) {
	wire, err := groupapi.SpecFromGroupDefinition(group(t, "object"))
	require.NoError(t, err)
	raw, err := json.Marshal(wire)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"conversions":[{"source":"v1","target":"v2","engine":"risor","script":"object"}]`)
	var loaded groupapi.Spec
	require.NoError(t, json.Unmarshal(raw, &loaded))
	g, err := loaded.ToGroupDefinition()
	require.NoError(t, err)
	c, err := New(g, nil)
	require.NoError(t, err)
	require.Nil(t, c.lookup("Thing", "v2", "v1"))
	require.Nil(t, c.lookup("Thing", "v1", "v1"))
	require.Nil(t, c.lookup("Other", "v1", "v2"))
	fn := c.lookup("Thing", "v1", "v2")
	require.NotNil(t, fn)
	in := thing(float64(3))
	out, err := fn(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, []any{int64(3)}, out["spec"].(map[string]any)["values"])
	out["spec"].(map[string]any)["values"].([]any)[0] = int64(4)
	require.Equal(t, []any{float64(3)}, in["spec"].(map[string]any)["values"])
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = fn(ctx, in)
	require.ErrorIs(t, err, context.Canceled)
	for _, v := range []any{"bad", int64(1 << 53), 1.5} {
		_, err = fn(t.Context(), thing(v))
		require.Error(t, err, "%v", v)
	}
}

func TestUnsupportedEngine(t *testing.T) {
	g := group(t, "object")
	g.Kinds["Thing"].Conversions[0].Engine = "other"
	_, err := New(g, nil)
	require.ErrorContains(t, err, "unsupported engine")
}

func TestInvalidConversion(t *testing.T) {
	for _, expr := range []string{"", "{", "object.spec.missing", "metadata", "{values: true}", "{...object, status: {count: false}}", strings.Repeat(" ", 17000) + "object"} {
		c, err := New(group(t, expr), nil)
		require.ErrorContains(t, err, "Thing v1 to v2")
		require.Nil(t, c)
	}
	for _, target := range []string{"v1", "unknown", "alias", "", "v2"} {
		g := group(t, "object")
		g.Versions = append(g.Versions, app.ManifestVersion{Name: "alias", Rewrite: "v2"})
		d := g.Kinds["Thing"]
		d.Conversions = append(d.Conversions, app.ObjectConversion{Source: "v1", Target: target, Engine: "risor", Script: "object"})
		g.Kinds["Thing"] = d
		c, err := New(g, nil)
		require.Error(t, err)
		require.Nil(t, c)
	}
}

func TestGroupConversions(t *testing.T) {
	g := group(t, "object")
	for _, v := range g.Versions {
		schemas := v.Kinds["Thing"].Schema.AsOpenAPI3SchemasMap()
		schemas["Other"] = schemas["Thing"]
	}
	for i := range g.Versions {
		v := &g.Versions[i]
		v.Kinds["Other"] = v.Kinds["Thing"]
	}
	g.Kinds["Other"] = app.KindDefinition{Plural: "Others", Resource: "others", Namespaced: true, Conversions: []app.ObjectConversion{g.Kinds["Thing"].Conversions[0]}}
	c, err := New(g, nil)
	require.NoError(t, err)
	require.NotNil(t, c.lookup("Thing", "v1", "v2"))
	require.NotNil(t, c.lookup("Other", "v1", "v2"))
	delete(g.Versions[0].Kinds, "Other")
	_, err = New(g, nil)
	require.ErrorContains(t, err, "unknown source")
}

func TestConcurrentConversion(t *testing.T) {
	c, err := New(group(t, "{...object, spec: {values: object.spec.values.map(n => n + 1)}}"), nil)
	require.NoError(t, err)
	for i := range int64(8) {
		t.Run("run", func(t *testing.T) {
			t.Parallel()
			fn := c.lookup("Thing", "v1", "v2")
			out, err := fn(t.Context(), thing(i))
			require.NoError(t, err)
			require.Equal(t, []any{i + 1}, out["spec"].(map[string]any)["values"])
		})
	}
}

func TestPluginDefault(t *testing.T) {
	fallback := app.ObjectConversion{Engine: "plugin"}
	for _, first := range []bool{true, false} {
		g := group(t, "object")
		d := g.Kinds["Thing"]
		d.Conversions = append(d.Conversions, fallback)
		g.Kinds["Thing"] = d
		if first {
			g.Kinds["Thing"].Conversions[0], g.Kinds["Thing"].Conversions[1] = g.Kinds["Thing"].Conversions[1], g.Kinds["Thing"].Conversions[0]
		}
		c, err := New(g, nil)
		require.NoError(t, err)
		require.False(t, c.usesPlugin("Thing", "v1", "v1"))
		require.False(t, c.usesPlugin("Thing", "v1", "v2"))
		require.False(t, c.usesPlugin("Other", "v2", "v1"))
		require.True(t, c.usesPlugin("Thing", "v2", "v1"))
		require.Nil(t, c.lookup("Thing", "v2", "v1"))
		fn := c.lookup("Thing", "v1", "v2")
		require.NotNil(t, fn)
		_, err = fn(t.Context(), thing("invalid"))
		require.Error(t, err)
	}
	g := group(t, "object")
	d := g.Kinds["Thing"]
	d.Conversions = []app.ObjectConversion{{Engine: "plugin", Source: "v2", Target: "v1"}}
	g.Kinds["Thing"] = d
	for _, v := range g.Versions {
		v.Kinds["Thing"] = app.ManifestVersionKind{}
	}
	c, err := New(g, nil)
	require.NoError(t, err)
	require.True(t, c.usesPlugin("Thing", "v2", "v1"))
	require.False(t, c.usesPlugin("Thing", "v1", "v2"))
	require.Nil(t, c.lookup("Thing", "v1", "v2"))
}

func TestInvalidEngineRules(t *testing.T) {
	fallback := app.ObjectConversion{Engine: "plugin"}
	for _, rules := range [][]app.ObjectConversion{
		{fallback, fallback},
		{{Engine: "plugin", Source: "v1"}},
		{{Engine: "plugin", Target: "v2"}},
		{{Engine: "plugin", Script: "object"}},
		{{Engine: "risor", Script: "object"}},
		{{Engine: "risor", Source: "v1", Target: "v2"}},
	} {
		g := group(t, "object")
		d := g.Kinds["Thing"]
		d.Conversions = rules
		g.Kinds["Thing"] = d
		require.Error(t, g.Validate(), "%v", rules)
	}
}

func TestSharedKindIdentity(t *testing.T) {
	g := group(t, "object")
	delete(g.Kinds, "Thing")
	require.ErrorContains(t, g.Validate(), "missing kind definition")
	g = group(t, "object")
	g.Kinds["Other"] = g.Kinds["Thing"]
	require.ErrorContains(t, g.Validate(), "no concrete version")
}

func TestNativeKindIdentity(t *testing.T) {
	wire, err := groupapi.SpecFromGroupDefinition(group(t, "object"))
	require.NoError(t, err)
	d := wire.Kinds["Thing"]
	d.Namespaced = false
	d.Resource = "entries"
	wire.Kinds["Thing"] = d
	loaded, err := wire.ToGroupDefinition()
	require.NoError(t, err)
	for _, v := range loaded.Versions {
		k := loaded.ResolveKinds(v)[0]
		require.False(t, k.Namespaced)
		require.Equal(t, "entries", k.Resource)
	}
}
