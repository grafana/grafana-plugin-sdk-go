package app

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

func TestManifestDataDeepCopy(t *testing.T) {
	schema := &VersionSchema{raw: map[string]any{"nested": map[string]any{"values": []any{"original", nil}}}}
	original := GroupDefinition{
		RoleBindings: &ManifestRoleBindings{Viewer: []string{"viewer"}},
		Versions: []ManifestVersion{{
			Name:  "v1",
			Kinds: []ManifestVersionKind{{Schema: schema, Health: &ManifestVersionKindHealth{Details: schema}}},
			OpenAPI: ManifestVersionOpenAPI{Components: ManifestVersionOpenAPIComponents{
				Responses: map[string]*spec3.Response{
					"shared": {Ref: spec.MustCreateRef("#/components/responses/Original")},
				},
			}},
		}},
	}
	before, err := json.Marshal(original)
	require.NoError(t, err)
	copied := original.DeepCopy()
	encoded, err := json.Marshal(copied)
	require.NoError(t, err)
	require.JSONEq(t, string(before), string(encoded))
	copied.RoleBindings.Viewer[0] = "changed"
	copied.Versions[0].Kinds[0].Schema.raw["nested"].(map[string]any)["values"].([]any)[0] = "changed"
	copied.Versions[0].Kinds[0].Health.Details.raw["new"] = true
	copied.Versions[0].OpenAPI.Components.Responses["shared"].Ref.GetURL().Fragment = "changed"
	after, err := json.Marshal(original)
	require.NoError(t, err)
	require.JSONEq(t, string(before), string(after))
	require.Nil(t, (GroupDefinition{}).DeepCopy().Versions)
}
