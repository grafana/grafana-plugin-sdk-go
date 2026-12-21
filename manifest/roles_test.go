package manifest

import (
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

func TestRoleRejectsEmptyVerbs(t *testing.T) {
	group := GroupDefinition{Kinds: map[string]KindDefinition{"Widget": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Resource: "widgets"}}, Group: "sample", Versions: []VersionDefinition{{Name: "v1"}}}
	for _, verb := range []string{"", " "} {
		roles := PluginRoles{Declare: map[string]Role{"reader": {Kinds: []RoleKind{{Group: group.Group, Kind: "Widget", Verbs: []string{verb}}}}}}
		require.ErrorContains(t, roles.Validate([]GroupDefinition{group}), "verb must not be empty")
	}
}

func TestAccessRoleKindSubresources(t *testing.T) {
	group := GroupDefinition{Kinds: map[string]KindDefinition{"Foo": {Versions: map[string]VersionedKindDefinition{"v1": {Routes: map[string]spec3.PathProps{
		"/render": {Get: &spec3.Operation{}},
		"/approve-request": {Post: &spec3.Operation{Extensions: spec.Extensions{
			OpenAPIExtensionAuthzResource:    "foos",
			OpenAPIExtensionAuthzSubresource: "approve",
		}}},
	}}}, Plural: "Foos", Resource: "foos"}, "Bar": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "Bars", Resource: "bars", ClusterScoped: &ClusterScopedKind{}}},
		Versions: []VersionDefinition{{
			Name: "v1",
			OpenAPI: VersionOpenAPI{
				Paths: map[string]spec3.PathProps{
					"/namespaces/{namespace}/foos/bulk": {Post: &spec3.Operation{Extensions: spec.Extensions{
						OpenAPIExtensionAuthzResource:    "foos",
						OpenAPIExtensionAuthzSubresource: "bulk",
					}}},
					"/namespaces/{namespace}/foos/{name}/preview/{id}": {Get: &spec3.Operation{}},
					"bars/{name}/count": {Get: &spec3.Operation{}},
				}},
		}},
	}
	group.Group = "example.ext.grafana.app"
	for _, kind := range []string{"Foo", "foo", "Foo/render", "Foo/preview", "Foo/approve", "Foo/bulk", "Bar/count"} {
		access := PluginRoles{Declare: map[string]Role{"reader": {Kinds: []RoleKind{{Group: group.Group, Kind: kind, Verbs: []string{"get"}}}}}}
		require.NoError(t, access.Validate([]GroupDefinition{group}), kind)
	}
	for _, kind := range []string{"Foo/status", "Foo/Scale", "Foo/missing", "Foo/render/x", "Foo/Render", "Baz"} {
		access := PluginRoles{Declare: map[string]Role{"reader": {Kinds: []RoleKind{{Group: group.Group, Kind: kind, Verbs: []string{"get"}}}}}}
		require.ErrorContains(t, access.Validate([]GroupDefinition{group}), kind)
	}
}
func TestAccessBindingsAndCopy(t *testing.T) {
	access := PluginRoles{Declare: map[string]Role{"reader": {}}, Bindings: &ManifestRoleBindings{Viewer: []string{"reader"}, Editor: []string{"reader"}}}
	require.NoError(t, access.Validate(nil))
	copy := access.DeepCopy()
	copy.Bindings.Editor[0] = "unknown"
	require.ErrorContains(t, copy.Validate(nil), "unknown")
	require.Equal(t, "reader", access.Bindings.Editor[0])
	copy.Declare["reader"] = Role{Title: "changed"}
	require.Empty(t, access.Declare["reader"].Title)
	for _, bindings := range []*ManifestRoleBindings{{Viewer: []string{"missing"}}, {Editor: []string{"missing"}}, {Admin: []string{"missing"}}} {
		require.ErrorContains(t, (PluginRoles{Bindings: bindings}).Validate(nil), "missing")
	}
}

func TestMergeRoles(t *testing.T) {
	a := PluginRoles{Declare: map[string]Role{"reader": {Title: "Read", Kinds: []RoleKind{{Group: "one", Kind: "Widget", PermissionSet: new("viewer")}}}}, Bindings: &ManifestRoleBindings{Viewer: []string{"reader"}}}
	b := PluginRoles{Declare: map[string]Role{"reader": {Title: "Read", Kinds: []RoleKind{{Group: "two", Kind: "Widget", Verbs: []string{"get"}}}}}, Bindings: &ManifestRoleBindings{Viewer: []string{"reader"}, Editor: []string{"reader"}}}
	out, err := MergeRoles(a, b)
	require.NoError(t, err)
	require.Len(t, out.Declare["reader"].Kinds, 2)
	require.Equal(t, []string{"reader"}, out.Bindings.Viewer)
	*out.Declare["reader"].Kinds[0].PermissionSet = "admin"
	out.Declare["reader"].Kinds[1].Verbs[0] = "delete"
	out.Bindings.Editor[0] = "other"
	require.Equal(t, "viewer", *a.Declare["reader"].Kinds[0].PermissionSet)
	require.Equal(t, "get", b.Declare["reader"].Kinds[0].Verbs[0])
	require.Equal(t, "reader", b.Bindings.Editor[0])
	b.Declare["reader"] = Role{Title: "Different"}
	failed, err := MergeRoles(a, b)
	require.ErrorContains(t, err, "conflicting metadata")
	require.Equal(t, PluginRoles{}, failed)
}
