package cuekind

const settingsVersionCue = `{schema: spec: {}, health: endpoint: true}`
const settingsKindCue = `{resource: "app", versions: v1: ` + settingsVersionCue + `}`

func settingsAPICue(id string) string {
	return `"` + id + `": {versions: v0alpha1: {}, kinds: Settings: {resource:"app", versions: v0alpha1: ` + settingsVersionCue + `}}`
}
