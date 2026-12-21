package cuekind

// settingsKindCue is the minimal Settings kind an app plugin declares in the group named by its ID.
const settingsKindCue = `{kind: "Settings", resource: "app", schema: spec: {}, health: endpoint: true}`

// settingsAPICue returns the apis map entry for the group named by the plugin ID, with the
// Settings kind.
func settingsAPICue(id string) string {
	return `"` + id + `": {versions: v0alpha1: {}, kinds: Settings: versions: v0alpha1: ` + settingsKindCue + `}`
}
