package cuekind

import (
	"fmt"

	"cuelang.org/go/cue"
)

// splitVersionRewrites keeps aliases out of the kind and client generators.
func splitVersionRewrites(versions cue.Value, expanded bool) (cue.Value, map[string]string, error) {
	fields, err := versions.Fields()
	if err != nil {
		return cue.Value{}, nil, err
	}
	concrete := versions.Context().CompileString("{}")
	rewrites := make(map[string]string)
	names := make(map[string]bool)
	for fields.Next() {
		name := fields.Selector().Unquoted()
		if !expanded && name == "kinds" {
			continue // Shared kind definitions sit alongside the shorthand versions.
		}
		names[name] = true
		version := fields.Value()
		rewrite := version.LookupPath(cue.MakePath(cue.Str("rewrite")))
		if !rewrite.Exists() {
			concrete = concrete.FillPath(cue.MakePath(cue.Str(name)), version)
			continue
		}
		properties, err := version.Fields()
		if err != nil {
			return cue.Value{}, nil, err
		}
		for properties.Next() {
			if properties.Selector().Unquoted() != "rewrite" {
				return cue.Value{}, nil, fmt.Errorf("rewrite version %q may only declare rewrite", name)
			}
		}
		target, err := rewrite.String()
		if err != nil {
			_, path := rewrite.ReferencePath()
			selectors := path.Selectors()
			parent := versions.Path().Selectors()
			if len(selectors) != len(parent)+1 {
				return cue.Value{}, nil, fmt.Errorf("rewrite version %q must reference a sibling version", name)
			}
			for i := range parent {
				if parent[i].String() != selectors[i].String() {
					return cue.Value{}, nil, fmt.Errorf("rewrite version %q must reference a sibling version", name)
				}
			}
			target = selectors[len(selectors)-1].Unquoted()
		}
		rewrites[name] = target
	}
	for name, target := range rewrites {
		if !names[target] || name == target {
			return cue.Value{}, nil, fmt.Errorf("rewrite version %q targets missing or identical version %q", name, target)
		}
		if _, alias := rewrites[target]; alias {
			return cue.Value{}, nil, fmt.Errorf("rewrite version %q must target a concrete version, got rewrite %q", name, target)
		}
	}
	return concrete, rewrites, nil
}

// replaceField rebuilds the declaration so removed alias fields are not unified back in.
func replaceField(value cue.Value, name string, replacement cue.Value) (cue.Value, error) {
	fields, err := value.Fields()
	if err != nil {
		return cue.Value{}, err
	}
	result := value.Context().CompileString("{}")
	for fields.Next() {
		key := fields.Selector().Unquoted()
		if key != name {
			result = result.FillPath(cue.MakePath(cue.Str(key)), fields.Value())
		}
	}
	return result.FillPath(cue.MakePath(cue.Str(name)), replacement), nil
}
