package v1alpha2

import "github.com/grafana/grafana-plugin-sdk-go/v3/app"

// ManifestData is the temporary group-scoped AppManifest compatibility model.
type ManifestData struct {
	AppName          string                               `json:"appName"`
	AppDisplayName   string                               `json:"appDisplayName"`
	Group            string                               `json:"group"`
	Embed            map[string]app.ManifestResourceEmbed `json:"embed,omitempty"`
	Versions         []app.ManifestVersion                `json:"versions"`
	Kinds            map[string]app.KindDefinition        `json:"kinds,omitempty"`
	PreferredVersion string                               `json:"preferredVersion"`
	ExtraPermissions *Permissions                         `json:"extraPermissions,omitempty"`
	Roles            map[string]ManifestRole              `json:"roles,omitempty"`
	RoleBindings     *RoleBindings                        `json:"roleBindings,omitempty"`
}

// GroupDefinition returns only the API declaration, excluding plugin access.
func (m ManifestData) GroupDefinition() app.GroupDefinition {
	return app.GroupDefinition{Group: m.Group, Embed: m.Embed, Versions: m.Versions, Kinds: m.Kinds, PreferredVersion: m.PreferredVersion}
}

// Validate checks the API declaration. ImportAppManifests validates promoted access.
func (m ManifestData) Validate() error {
	g := m.GroupDefinition()
	return g.Validate()
}

// RoleBindings preserves the legacy AppManifest binding format for compatibility.
type RoleBindings struct {
	Viewer     []string            `json:"viewer"`
	Editor     []string            `json:"editor"`
	Admin      []string            `json:"admin"`
	Additional map[string][]string `json:"additional,omitempty"`
}
