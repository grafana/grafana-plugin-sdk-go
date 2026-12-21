package cuekind

import (
	"fmt"
	"maps"
	"slices"

	"cuelang.org/go/cue"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
)

type rulesForKind struct {
	Default *manifest.ObjectConversion `json:"default"`
	Source  map[string]struct {
		Target map[string]manifest.ObjectConversion `json:"target"`
	} `json:"source"`
}

func attachKindSettings(value cue.Value, api *codegen.GroupDefinition) error {
	if !value.Exists() {
		return nil
	}
	if err := value.Validate(cue.Concrete(true)); err != nil {
		return err
	}
	var kinds map[string]struct {
		Capabilities *manifest.KindCapabilities `json:"capabilities"`
		Hooks        struct {
			Mutation    *manifest.AdmissionHook  `json:"mutation"`
			Validation  []manifest.AdmissionHook `json:"validation"`
			Conversions *rulesForKind            `json:"conversions"`
		} `json:"hooks"`
	}
	if err := value.Decode(&kinds); err != nil {
		return err
	}
	api.Capabilities = make(map[string]manifest.KindCapabilities)
	api.Hooks = make(map[string]manifest.KindHooks)
	for _, name := range slices.Sorted(maps.Keys(kinds)) {
		if c := kinds[name].Capabilities; c != nil {
			api.Capabilities[name] = *c
		}
		h := kinds[name].Hooks
		hooks := manifest.KindHooks{Mutation: h.Mutation, Validation: h.Validation}
		if r := h.Conversions; r != nil {
			if r.Default != nil {
				hooks.Conversions = append(hooks.Conversions, *r.Default)
			}
			for _, source := range slices.Sorted(maps.Keys(r.Source)) {
				targets := r.Source[source].Target
				for _, target := range slices.Sorted(maps.Keys(targets)) {
					if source == "" || target == "" {
						return fmt.Errorf("conversion for %s/%s has an empty version", api.FullGroup, name)
					}
					rule := targets[target]
					rule.Source, rule.Target = source, target
					hooks.Conversions = append(hooks.Conversions, rule)
				}
			}
		}
		api.Hooks[name] = hooks
	}
	return nil
}
