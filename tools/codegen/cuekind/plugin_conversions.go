package cuekind

import (
	"fmt"
	"maps"
	"slices"

	"cuelang.org/go/cue"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

// attachConversions collects rules on each group in a stable order.
// The SDK checks each version pair after schema generation.
func attachConversions(document cue.Value, apis []codegen.GroupDefinition) error {
	value := document.LookupPath(cue.MakePath(cue.Str("conversions")))
	if !value.Exists() {
		return nil
	}
	if err := value.Validate(cue.Concrete(true)); err != nil {
		return err
	}
	type rulesForKind struct {
		Default *app.ObjectConversion `json:"default"`
		Source  map[string]struct {
			Target map[string]app.ObjectConversion `json:"target"`
		} `json:"source"`
	}
	var rules map[string]map[string]rulesForKind
	if err := value.Decode(&rules); err != nil {
		return err
	}

	groups := make(map[string]*codegen.SimpleManifest, len(apis))
	for _, api := range apis {
		groups[api.Properties().FullGroup] = api.(*codegen.SimpleManifest)
	}
	for _, group := range slices.Sorted(maps.Keys(rules)) {
		api := groups[group]
		if api == nil {
			return fmt.Errorf("unknown source group %q", group)
		}
		api.Conversions = make(map[string][]app.ObjectConversion)
		for _, kind := range slices.Sorted(maps.Keys(rules[group])) {
			entries := rules[group][kind]
			if d := entries.Default; d != nil {
				api.Conversions[kind] = append(api.Conversions[kind], *d)
			}
			for _, source := range slices.Sorted(maps.Keys(entries.Source)) {
				targets := entries.Source[source].Target
				for _, target := range slices.Sorted(maps.Keys(targets)) {
					if source == "" || target == "" {
						return fmt.Errorf("conversion for %s/%s has an empty version", group, kind)
					}
					rule := targets[target]
					rule.Source, rule.Target = source, target
					api.Conversions[kind] = append(api.Conversions[kind], rule)
				}
			}
		}
	}
	return nil
}

func attachHooks(document cue.Value, apis []codegen.GroupDefinition) error {
	value := document.LookupPath(cue.MakePath(cue.Str("hooks")))
	if !value.Exists() {
		return nil
	}
	if err := value.Validate(cue.Concrete(true)); err != nil {
		return err
	}
	var hooks map[string]map[string]app.KindHooks
	if err := value.Decode(&hooks); err != nil {
		return err
	}
	for _, api := range apis {
		group := api.Properties().FullGroup
		api.(*codegen.SimpleManifest).Hooks = hooks[group]
		delete(hooks, group)
	}
	for group := range hooks {
		return fmt.Errorf("unknown group %q", group)
	}
	return nil
}
