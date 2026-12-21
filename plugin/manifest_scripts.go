package plugin

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

// WithStrictScripts rejects a manifest if any hook script fails to compile.
// Pass manifestcheck.Scripts as check. Route validation is independent.
func WithStrictScripts(check func(sdkmanifest.KindHooks) []error) ManifestLoadOption {
	return func(o *manifestLoadOptions) { o.check = check; o.strictScripts = true }
}

// WithScriptWarnings checks scripts and retains the declared hooks. Pass
// manifestcheck.Scripts as check. A nil report uses the default logger.
func WithScriptWarnings(check func(sdkmanifest.KindHooks) []error, report func(error)) ManifestLoadOption {
	return func(o *manifestLoadOptions) { o.check = check; o.warnScripts = true; o.scriptWarning = report }
}

func (o manifestLoadOptions) checkScripts(m sdkmanifest.PluginManifest) error {
	if o.check == nil {
		return nil
	}
	var problems []error
	report := func(err error) {
		switch {
		case o.strictScripts:
			problems = append(problems, err)
		case o.scriptWarning != nil:
			o.scriptWarning(err)
		default:
			logging.DefaultLogger.Warn("Invalid plugin manifest script", "pluginId", m.ID, "error", err)
		}
	}
	for _, g := range m.APIs {
		for _, kind := range slices.Sorted(maps.Keys(g.Kinds)) {
			hooks := g.Kinds[kind].Hooks
			if hooks.IsZero() {
				continue
			}
			for _, problem := range o.check(hooks) {
				report(fmt.Errorf("group %q kind %q %w", g.Group, kind, problem))
			}
		}
	}
	return errors.Join(problems...)
}
