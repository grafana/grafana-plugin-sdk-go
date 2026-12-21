// Package manifestcheck provides optional script checks for plugin manifest loaders.
package manifestcheck

import (
	"fmt"
	"maps"
	"slices"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/hookscript"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// Scripts compiles every Risor script without executing it. Use with
// manifestio.WithScriptWarnings or manifestio.WithStrictScripts.
func Scripts(hooks sdkmanifest.KindHooks) []error {
	var problems []error
	check := func(phase hookscript.Phase, path, engine, source string) {
		switch engine {
		case "noop":
			if phase != hookscript.Conversion {
				problems = append(problems, fmt.Errorf("hooks.%s: unsupported engine %q", path, engine))
				return
			}
			fallthrough
		case "plugin":
			if source != "" {
				problems = append(problems, fmt.Errorf("hooks.%s: %s forbids script", path, engine))
			}
			return
		case "risor":
		default:
			problems = append(problems, fmt.Errorf("hooks.%s: unsupported engine %q", path, engine))
			return
		}
		if _, err := hookscript.Compile(source, phase); err != nil {
			problems = append(problems, fmt.Errorf("hooks.%s.script: %w", path, err))
		}
	}
	admission := func(phase hookscript.Phase, path string, h sdkmanifest.AdmissionHook) {
		if d := h.Default; d != nil {
			check(phase, path+".default", d.Engine, d.Script)
		}
		for _, v := range slices.Sorted(maps.Keys(h.Versions)) {
			handler := h.Versions[v]
			check(phase, path+".versions."+v, handler.Engine, handler.Script)
		}
	}
	if hooks.Mutation != nil {
		admission(hookscript.Mutation, "mutation", *hooks.Mutation)
	}
	for i, h := range hooks.Validation {
		admission(hookscript.Validation, fmt.Sprintf("validation[%d]", i), h)
	}
	for i, c := range hooks.Conversions {
		check(hookscript.Conversion, fmt.Sprintf("conversions[%d]", i), c.Engine, c.Script)
	}
	return problems
}
