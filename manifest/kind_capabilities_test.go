package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
	copy := (&GroupDefinition{Kinds: map[string]KindDefinition{"Widget": kind}}).DeepCopy()
	c := copy.Kinds["Widget"].Capabilities
	*c.Search.Endpoint = true
	c.Embed.ReembedVersion++
	c.UI.Icon = "changed"
	require.False(t, kind.Capabilities.HasSearchEndpoint())
	require.Equal(t, 2, kind.Capabilities.Embed.ReembedVersion)
	require.Equal(t, "apps", kind.Capabilities.UI.Icon)
}

func TestKindCapabilities_SearchEndpoints(t *testing.T) {
	for _, tc := range []struct {
		name           string
		search         *ManifestVersionKindSearch
		expectedSearch bool
		expectedTrash  bool
		expectedHybrid bool
		expectedGlobal bool
	}{
		// search and trash are served unless the kind opts out. hybrid and global
		// are the reverse: off unless the kind opts in.
		{name: "unset", search: nil, expectedSearch: true, expectedTrash: true, expectedHybrid: false},
		{name: "empty block", search: &ManifestVersionKindSearch{}, expectedSearch: true, expectedTrash: true, expectedHybrid: false},
		{name: "search opt-out", search: &ManifestVersionKindSearch{Endpoint: new(false)}, expectedSearch: false, expectedTrash: true, expectedHybrid: false},
		{name: "trash opt-out", search: &ManifestVersionKindSearch{Trash: new(false)}, expectedSearch: true, expectedTrash: false, expectedHybrid: false},
		{name: "both opt-out", search: &ManifestVersionKindSearch{Endpoint: new(false), Trash: new(false)}, expectedSearch: false, expectedTrash: false, expectedHybrid: false},
		{name: "hybrid opt-in", search: &ManifestVersionKindSearch{Hybrid: new(true)}, expectedSearch: true, expectedTrash: true, expectedHybrid: true},
		{name: "hybrid explicit false", search: &ManifestVersionKindSearch{Hybrid: new(false)}, expectedSearch: true, expectedTrash: true, expectedHybrid: false},
		{name: "hybrid opt-in with search opt-out", search: &ManifestVersionKindSearch{Endpoint: new(false), Hybrid: new(true)}, expectedSearch: false, expectedTrash: true, expectedHybrid: true},
		{name: "global opt-in", search: &ManifestVersionKindSearch{Global: new(true)}, expectedSearch: true, expectedTrash: true, expectedGlobal: true},
		{name: "global explicit false", search: &ManifestVersionKindSearch{Global: new(false)}, expectedSearch: true, expectedTrash: true, expectedGlobal: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := KindCapabilities{Search: tc.search}
			assert.Equal(t, tc.expectedSearch, kind.HasSearchEndpoint())
			assert.Equal(t, tc.expectedTrash, kind.HasTrashEndpoint())
			assert.Equal(t, tc.expectedHybrid, kind.HasHybridEndpoint())
			assert.Equal(t, tc.expectedGlobal, kind.InGlobalSearchIndex())
		})
	}
}

func TestKindCapabilities_IsProvisionable(t *testing.T) {
	for _, tc := range []struct {
		name       string
		extensions KindCapabilities
		want       bool
	}{
		{name: "omitted", want: true},
		{name: "no provisioning", extensions: KindCapabilities{}, want: true},
		{name: "empty block", extensions: KindCapabilities{Provisioning: &ManifestVersionKindProvisioning{}}, want: true},
		{name: "disabled", extensions: KindCapabilities{Provisioning: &ManifestVersionKindProvisioning{Enabled: new(false)}}},
		{name: "enabled", extensions: KindCapabilities{Provisioning: &ManifestVersionKindProvisioning{Enabled: new(true)}}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := tc.extensions
			assert.Equal(t, tc.want, kind.IsProvisionable())
		})
	}
}

func TestKindCapabilities_ListKeysEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name    string
		storage *ManifestVersionKindStorage
		want    bool
	}{
		{name: "omitted", want: true},
		{name: "empty storage", storage: &ManifestVersionKindStorage{}, want: true},
		{name: "enabled", storage: &ManifestVersionKindStorage{ListKeys: new(true)}, want: true},
		{name: "disabled", storage: &ManifestVersionKindStorage{ListKeys: new(false)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := KindCapabilities{Storage: tc.storage}
			assert.Equal(t, tc.want, kind.HasListKeysEndpoint())
		})
	}
}
