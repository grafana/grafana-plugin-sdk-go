package api

import (
	"encoding/json/v2"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestKindCapabilitiesProjection(t *testing.T) {
	kind := ManifestVersionKind{
		Kind: "Widget", Resource: "widgets", Scope: "Namespaced",
		FixedNames:       []string{"instance"},
		Search:           &ManifestVersionKindSearch{Endpoint: new(false), Global: new(true)},
		SelectableFields: []string{"spec.title"},
		SearchFields:     []ManifestVersionKindSearchField{{Name: "title", Path: "spec.title", Type: "string", Capabilities: []string{"text", "retrieve"}}},
		Storage:          &ManifestVersionKindStorage{ListKeys: new(false)},
		Embed:            &ManifestVersionKindEmbed{Fields: []ManifestVersionKindEmbedField{{Name: "title", Path: "spec.title"}}},
		Extensions:       &ManifestVersionKindExtensions{Provisioning: &ManifestVersionKindProvisioning{Enabled: new(false)}, UI: &ManifestVersionKindUI{Icon: "apps"}},
	}
	before, err := json.Marshal(kind)
	require.NoError(t, err)
	view := kind.Capabilities()
	raw, err := json.Marshal(view)
	require.NoError(t, err)
	require.JSONEq(t, `{"search":{"endpoint":false,"global":true},"selectableFields":["spec.title"],"searchFields":[{"name":"title","path":"spec.title","type":"string","array":false,"emitZeroIfAbsent":false,"capabilities":["text","retrieve"]}],"storage":{"listKeys":false},"embed":{"fields":[{"name":"title","path":"spec.title"}]},"extensions":{"provisioning":{"enabled":false},"ui":{"icon":"apps"}}}`, string(raw))
	*view.Search.Endpoint = true
	view.SelectableFields[0] = "changed"
	view.SearchFields[0].Capabilities[0] = "facet"
	*view.Storage.ListKeys = true
	view.Embed.Fields[0].Path = "changed"
	*view.Extensions.Provisioning.Enabled = true
	view.Extensions.UI.Icon = "changed"
	after, err := json.Marshal(kind)
	require.NoError(t, err)
	require.Equal(t, string(before), string(after), "view mutations must not change the manifest")
}

func TestKindCapabilitiesOmittedSettings(t *testing.T) {
	view := (ManifestVersionKind{}).Capabilities()
	require.Equal(t, KindCapabilities{}, view)
	raw, err := json.Marshal(view)
	require.NoError(t, err)
	require.Equal(t, "{}", string(raw))
	view = (ManifestVersionKind{Search: &ManifestVersionKindSearch{}, Storage: &ManifestVersionKindStorage{}}).Capabilities()
	raw, err = json.Marshal(view)
	require.NoError(t, err)
	require.JSONEq(t, `{"search":{},"storage":{}}`, string(raw))
}
