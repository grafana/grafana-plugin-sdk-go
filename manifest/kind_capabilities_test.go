package manifest

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKindCapabilities(t *testing.T) {
	kind := KindDefinition{
		Capabilities: KindCapabilities{
			Search:       &Search{Endpoint: new(false), Global: new(true)},
			Storage:      &Storage{ListKeys: new(false)},
			Embed:        &ResourceEmbed{ReembedVersion: 2},
			Provisioning: &Provisioning{Enabled: new(false)},
			UI:           &UI{Icon: "apps"},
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
		search         *Search
		expectedSearch bool
		expectedTrash  bool
		expectedHybrid bool
		expectedGlobal bool
	}{
		// search and trash are served unless the kind opts out. hybrid and global
		// are the reverse: off unless the kind opts in.
		{name: "unset", search: nil, expectedSearch: true, expectedTrash: true, expectedHybrid: false},
		{name: "empty block", search: &Search{}, expectedSearch: true, expectedTrash: true, expectedHybrid: false},
		{name: "search opt-out", search: &Search{Endpoint: new(false)}, expectedSearch: false, expectedTrash: true, expectedHybrid: false},
		{name: "trash opt-out", search: &Search{Trash: new(false)}, expectedSearch: true, expectedTrash: false, expectedHybrid: false},
		{name: "both opt-out", search: &Search{Endpoint: new(false), Trash: new(false)}, expectedSearch: false, expectedTrash: false, expectedHybrid: false},
		{name: "hybrid opt-in", search: &Search{Hybrid: new(true)}, expectedSearch: true, expectedTrash: true, expectedHybrid: true},
		{name: "hybrid explicit false", search: &Search{Hybrid: new(false)}, expectedSearch: true, expectedTrash: true, expectedHybrid: false},
		{name: "hybrid opt-in with search opt-out", search: &Search{Endpoint: new(false), Hybrid: new(true)}, expectedSearch: false, expectedTrash: true, expectedHybrid: true},
		{name: "global opt-in", search: &Search{Global: new(true)}, expectedSearch: true, expectedTrash: true, expectedGlobal: true},
		{name: "global explicit false", search: &Search{Global: new(false)}, expectedSearch: true, expectedTrash: true, expectedGlobal: false},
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
		{name: "empty block", extensions: KindCapabilities{Provisioning: &Provisioning{}}, want: true},
		{name: "disabled", extensions: KindCapabilities{Provisioning: &Provisioning{Enabled: new(false)}}},
		{name: "enabled", extensions: KindCapabilities{Provisioning: &Provisioning{Enabled: new(true)}}, want: true},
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
		storage *Storage
		want    bool
	}{
		{name: "omitted", want: true},
		{name: "empty storage", storage: &Storage{}, want: true},
		{name: "enabled", storage: &Storage{ListKeys: new(true)}, want: true},
		{name: "disabled", storage: &Storage{ListKeys: new(false)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := KindCapabilities{Storage: tc.storage}
			assert.Equal(t, tc.want, kind.HasListKeysEndpoint())
		})
	}
}
