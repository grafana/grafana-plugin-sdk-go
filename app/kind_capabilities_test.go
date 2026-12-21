package app

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKindCapabilities(t *testing.T) {
	kind := KindDefinition{
		Capabilities: KindCapabilities{
			Search:       &ManifestVersionKindSearch{Endpoint: new(false), Global: new(true)},
			Storage:      &ManifestVersionKindStorage{ListKeys: new(false)},
			Embed:        &ManifestResourceEmbed{ReembedVersion: 2},
			Provisioning: &ManifestVersionKindProvisioning{Enabled: new(false)},
			UI:           &ManifestVersionKindUI{Icon: "apps"},
		},
		Versions: map[string]VersionedKindDefinition{"v1": {}, "v2": {}},
	}
	raw, err := json.Marshal(kind.Capabilities)
	require.NoError(t, err)
	require.JSONEq(t, `{"search":{"endpoint":false,"global":true},"storage":{"listKeys":false},"embed":{"reembedVersion":2},"provisioning":{"enabled":false},"ui":{"icon":"apps"}}`, string(raw))
	copy := (&GroupDefinition{Kinds: map[string]KindDefinition{"Widget": kind}}).DeepCopy()
	c := copy.Kinds["Widget"].Capabilities
	*c.Search.Endpoint = true
	c.Embed.ReembedVersion++
	c.UI.Icon = "changed"
	require.False(t, kind.Capabilities.HasSearchEndpoint())
	require.Equal(t, 2, kind.Capabilities.Embed.ReembedVersion)
	require.Equal(t, "apps", kind.Capabilities.UI.Icon)
}

func TestKindCapabilitiesOmittedSettings(t *testing.T) {
	raw, err := json.Marshal(KindDefinition{})
	require.NoError(t, err)
	require.NotContains(t, string(raw), "capabilities")
	raw, err = json.Marshal(KindCapabilities{Search: &ManifestVersionKindSearch{}, Storage: &ManifestVersionKindStorage{}})
	require.NoError(t, err)
	require.JSONEq(t, `{"search":{},"storage":{}}`, string(raw))
}
