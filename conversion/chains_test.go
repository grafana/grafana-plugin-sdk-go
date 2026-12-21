package conversion

import (
	"context"
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

func chainGroup(t *testing.T, rules ...manifest.ObjectConversion) manifest.GroupDefinition {
	t.Helper()
	g := group(t, "object")
	d := g.Kinds["Thing"]
	d.Hooks.Conversions = rules
	g.Kinds["Thing"] = d
	for _, version := range []string{"v0", "v1alpha1", "v1beta1", "v1beta2", "v1beta10", "v2alpha1", "v3", "v10", "v11"} {
		v := g.Versions[0]
		v.Name = version
		d.Versions[version] = manifest.VersionedKindDefinition{}
		g.Versions = append(g.Versions, v)
	}
	return g
}

func script(from, to, expr string) manifest.ObjectConversion {
	return manifest.ObjectConversion{Engine: "risor", Source: from, Target: to, Script: expr}
}

func TestChainResolution(t *testing.T) {
	const increment = `{...object, spec: {values: [object.spec.values[0] + 1]}}`
	const marker = `{...object, spec: {values: [99]}}`
	rules := []manifest.ObjectConversion{
		{Engine: "plugin"},
		script("v0", "v1", "object"), script("v1", "v2", increment),
		script("v1", "v0", "object"), script("v2", "v3", increment),
		script("v0", "v10", marker), script("v10", "v11", "object"), script("v2", "v11", "object"),
		script("v0", "v1beta10", marker), script("v1beta10", "v1", "object"),
		script("v0", "v1beta2", "object"), script("v1beta2", "v1", "object"),
	}
	c, err := New(chainGroup(t, rules...), nil)
	require.NoError(t, err)
	require.False(t, c.usesPlugin("Thing", "v0", "v2"))
	require.True(t, c.usesPlugin("Thing", "v2", "v0"))
	require.True(t, c.usesPlugin("Thing", "v2", "v1"))
	require.True(t, c.usesPlugin("Thing", "v1", "v1beta1"))
	input := &unstructured.Unstructured{Object: thing(int64(4))}
	input.SetAPIVersion("example.test/v0")
	for version, want := range map[string]int64{"v1": 4, "v2": 5, "v3": 6, "v11": 99} {
		got, _, err := c.Convert(t.Context(), input.Object, version)
		require.NoError(t, err)
		require.Equal(t, "example.test/"+version, got["apiVersion"])
		require.Equal(t, []any{want}, got["spec"].(map[string]any)["values"])
	}
	// An explicit plugin edge overrides a longer local path.
	c, err = New(chainGroup(t, append(rules, manifest.ObjectConversion{Engine: "plugin", Source: "v0", Target: "v2"})...), nil)
	require.NoError(t, err)
	require.True(t, c.usesPlugin("Thing", "v0", "v2"))
}

func TestVersionOrder(t *testing.T) {
	versions := []string{"v0", "v1alpha1", "v1beta1", "v1beta2", "v1beta10", "v1", "v2alpha1", "v2", "v10"}
	for i := 1; i < len(versions); i++ {
		require.Negative(t, compareVersions(versions[i-1], versions[i]))
	}
	const marker = `{...object, spec: {values: [99]}}`
	c, err := New(chainGroup(t, script("v0", "v10", marker), script("v10", "v11", "object"), script("v0", "v2", "object"), script("v2", "v11", "object")), nil)
	require.NoError(t, err)
	in := &unstructured.Unstructured{Object: thing(int64(4))}
	in.SetAPIVersion("example.test/v0")
	out, _, err := c.Convert(t.Context(), in.Object, "v11")
	require.NoError(t, err)
	require.Equal(t, in.Object["spec"], out["spec"])
}

func TestMixedChain(t *testing.T) {
	g := chainGroup(t, manifest.ObjectConversion{Engine: "plugin", Source: "v0", Target: "v1"}, script("v1", "v2", `{...object, spec: {values: [9]}}`))
	calls := 0
	c, err := New(g, backendFunc(func(_ context.Context, req *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
		calls++
		require.Equal(t, "v1", req.GetTarget().GetVersion())
		require.Equal(t, "tenant", req.GetNamespace())
		var out []*pluginproto.ConvertObjectsResponse_Object
		for _, raw := range req.GetObjects() {
			var obj unstructured.Unstructured
			require.NoError(t, json.Unmarshal(raw, &obj))
			obj.SetAPIVersion("example.test/v1")
			data, err := json.Marshal(obj.Object)
			require.NoError(t, err)
			out = append(out, pluginproto.ConvertObjectsResponse_Object_builder{Raw: data, Warnings: []string{"from v0"}}.Build())
		}
		return pluginproto.ConvertObjectsResponse_builder{Converted: out}.Build(), nil
	}))
	require.NoError(t, err)
	const old = `{"apiVersion":"example.test/v0","kind":"Thing","metadata":{"namespace":"tenant"},"spec":{"values":[1]}}`
	const current = `{"apiVersion":"example.test/v2","kind":"Thing"}`
	rsp, err := c.ConvertObjects(t.Context(), request(old, current, old))
	require.NoError(t, err)
	require.Equal(t, 1, calls)
	require.Equal(t, current, string(rsp.GetConverted()[1].GetRaw()))
	for _, i := range []int{0, 2} {
		item := rsp.GetConverted()[i]
		require.Equal(t, []string{"from v0"}, item.GetWarnings())
		require.JSONEq(t, `{"apiVersion":"example.test/v2","kind":"Thing","metadata":{"namespace":"tenant"},"spec":{"values":[9]}}`, string(item.GetRaw()))
	}
	var in unstructured.Unstructured
	require.NoError(t, json.Unmarshal([]byte(old), &in))
	out, warnings, err := c.Convert(t.Context(), in.Object, "v2")
	require.NoError(t, err)
	require.Equal(t, []string{"from v0"}, warnings)
	require.Equal(t, []any{int64(9)}, out["spec"].(map[string]any)["values"])
}

func TestValidateCoverage(t *testing.T) {
	g := group(t, "object")
	g.Versions[0].Served = false
	g.Versions = append(g.Versions, manifest.VersionDefinition{Name: "v3", Served: true})
	g.Kinds["Thing"].Versions["v3"] = manifest.VersionedKindDefinition{}
	d := g.Kinds["Thing"]
	d.Hooks.Conversions = append(d.Hooks.Conversions, manifest.ObjectConversion{Engine: "plugin", Source: "v2", Target: "v3"}, script("v3", "v2", "object"))
	g.Kinds["Thing"] = d
	c, err := New(g, nil)
	require.NoError(t, err)
	require.EqualError(t, c.ValidateCoverage(), "missing conversion paths: Thing v2 to v1, Thing v3 to v1")
	d.Hooks.Conversions = append(d.Hooks.Conversions, script("v2", "v1", "object"))
	g.Kinds["Thing"] = d
	c, err = New(g, nil)
	require.NoError(t, err)
	require.NoError(t, c.ValidateCoverage())
}

func TestNoop(t *testing.T) {
	noop := func(from, to string) manifest.ObjectConversion {
		return manifest.ObjectConversion{Source: from, Target: to, Engine: "noop"}
	}
	c, err := New(chainGroup(t, manifest.ObjectConversion{Engine: "plugin"}, noop("v0", "v1"), noop("v1", "v2")), nil)
	require.NoError(t, err)
	for _, version := range []string{"v0", "v1"} {
		in := thing(int64(9007199254740993))
		in["apiVersion"] = "example.test/" + version
		want := thing(int64(9007199254740993))
		want["apiVersion"] = "example.test/v2"
		got, warnings, err := c.Convert(t.Context(), in, "v2")
		require.NoError(t, err)
		require.Empty(t, warnings)
		require.Equal(t, want, got)
		got["metadata"].(map[string]any)["name"] = "changed"
		require.Equal(t, "test", in["metadata"].(map[string]any)["name"])
		raw, err := json.Marshal(in)
		require.NoError(t, err)
		rsp, err := c.ConvertObjects(t.Context(), request(string(raw)))
		require.NoError(t, err)
		var decoded unstructured.Unstructured
		require.NoError(t, json.Unmarshal(rsp.GetConverted()[0].GetRaw(), &decoded))
		require.Equal(t, want, decoded.Object)
	}
}

func TestNoopAroundScript(t *testing.T) {
	c, err := New(chainGroup(t,
		manifest.ObjectConversion{Source: "v0", Target: "v1", Engine: "noop"},
		script("v1", "v2", `{...object, spec: {previous: object.apiVersion}}`),
		manifest.ObjectConversion{Source: "v2", Target: "v3", Engine: "noop"},
	), nil)
	require.NoError(t, err)
	in := thing(int64(4))
	in["apiVersion"] = "example.test/v0"
	got, _, err := c.Convert(t.Context(), in, "v3")
	require.NoError(t, err)
	require.Equal(t, "example.test/v3", got["apiVersion"])
	require.Equal(t, map[string]any{"previous": "example.test/v1"}, got["spec"])
	require.Equal(t, "example.test/v0", in["apiVersion"])
}
