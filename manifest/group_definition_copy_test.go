package manifest

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

func TestManifestDataDeepCopy(t *testing.T) {
	schema := &RawSchema{raw: map[string]any{"nested": map[string]any{"values": []any{"original", nil}}}}
	original := GroupDefinition{Kinds: map[string]KindDefinition{"Thing": {Versions: map[string]VersionedKindDefinition{"v1": {Schema: schema, Health: &ManifestVersionKindHealth{Details: schema}}}}},
		Versions: []VersionDefinition{{
			Name: "v1",
			OpenAPI: VersionOpenAPI{Components: ManifestVersionOpenAPIComponents{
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
	copied.Kinds["Thing"].Versions["v1"].Schema.raw["nested"].(map[string]any)["values"].([]any)[0] = "changed"
	copied.Kinds["Thing"].Versions["v1"].Health.Details.raw["new"] = true
	copied.Versions[0].OpenAPI.Components.Responses["shared"].Ref.GetURL().Fragment = "changed"
	after, err := json.Marshal(original)
	require.NoError(t, err)
	require.JSONEq(t, string(before), string(after))
	require.Nil(t, (GroupDefinition{}).DeepCopy().Versions)
}

func TestConcurrentKindReads(t *testing.T) {
	group := GroupDefinition{
		Kinds: map[string]KindDefinition{
			"Widget": {Versions: map[string]VersionedKindDefinition{"v1": {}}, Plural: "Widgets", Resource: "widgets", FixedNames: []string{"current"}},
		},
		Versions: []VersionDefinition{{Name: "v1"}},
	}
	for range 8 {
		t.Run("read", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, group.Validate())
			kinds := group.KindNamesForVersion(group.Versions[0].Name)
			require.Equal(t, []string{"Widget"}, kinds)
			require.True(t, group.Kinds["Widget"].HasFixedName("current"))
		})
	}
}
