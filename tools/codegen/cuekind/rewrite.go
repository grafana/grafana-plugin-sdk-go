package cuekind

import (
	"fmt"
	"regexp"
	"slices"

	"cuelang.org/go/cue"
)

// splitVersionRewrites keeps aliases out of the kind and client generators.
func splitVersionRewrites(versions cue.Value) (cue.Value, map[string]string, error) {
	fields, err := versions.Fields()
	if err != nil {
		return cue.Value{}, nil, err
	}
	concrete := versions.Context().CompileString("{}")
	rewrites := make(map[string]string)
	names := make(map[string]bool)
	for fields.Next() {
		name := fields.Selector().Unquoted()
		if !versionKey.MatchString(name) {
			return cue.Value{}, nil, fmt.Errorf("invalid API version %q", name)
		}
		names[name] = true
		version := fields.Value()
		rewrite := version.LookupPath(cue.MakePath(cue.Str("rewrite")))
		if !rewrite.Exists() {
			if err := checkFields(version, "codegen", "openapi", "routes", "served", "importOpenAPIFile", "goRestful", "goTypes", "kinds", "preferred"); err != nil {
				return cue.Value{}, nil, err
			}
			if version.LookupPath(cue.MakePath(cue.Str("kinds"))).Exists() {
				return cue.Value{}, nil, fmt.Errorf("move versions.%s.kinds to kinds.<Kind>.versions.%s", name, name)
			}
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

var versionKey = regexp.MustCompile(`^v(0|[1-9][0-9]*)((alpha|beta)(0|[1-9][0-9]*))?$`)

// replaceVersions rebuilds the declaration so removed alias fields are not unified back in.
func replaceVersions(value, replacement cue.Value) (cue.Value, error) {
	fields, err := value.Fields()
	if err != nil {
		return cue.Value{}, err
	}
	result := value.Context().CompileString("{}")
	for fields.Next() {
		key := fields.Selector().Unquoted()
		if versionKey.MatchString(key) {
			return cue.Value{}, fmt.Errorf("%s: move %s under versions", value.Path(), key)
		}
		switch key {
		case "kinds":
			shared, versions, err := projectKinds(fields.Value(), replacement)
			if err != nil {
				return cue.Value{}, err
			}
			replacement = versions
			result = result.FillPath(cue.MakePath(cue.Str("kinds")), shared)
		case "preferredVersion":
			result = result.FillPath(cue.MakePath(cue.Str(key)), fields.Value())
		case "versions":
			continue
		default:
			return cue.Value{}, fmt.Errorf("%s: unknown API group field %q", value.Path(), key)
		}
	}
	return result.FillPath(cue.MakePath(cue.Str("versions")), replacement), nil
}

// projectKinds groups schemas by version for the shared code generators.
// Keep CUE values intact so constraints and references survive the projection.
func projectKinds(kinds, versions cue.Value) (cue.Value, cue.Value, error) {
	ctx := kinds.Context()
	shared := ctx.CompileString("{}")
	byVersion := make(map[string][]cue.Value)
	it, err := kinds.Fields()
	if err != nil {
		return cue.Value{}, cue.Value{}, err
	}
	for it.Next() {
		name := it.Selector()
		fields, err := it.Value().Fields()
		if err != nil {
			return cue.Value{}, cue.Value{}, err
		}
		shared = shared.FillPath(cue.MakePath(name), ctx.CompileString("{}"))
		for fields.Next() {
			if fields.Selector().Unquoted() != "versions" {
				shared = shared.FillPath(cue.MakePath(name, fields.Selector()), fields.Value())
				continue
			}
			entries, err := fields.Value().Fields()
			if err != nil {
				return cue.Value{}, cue.Value{}, err
			}
			for entries.Next() {
				version := entries.Selector().Unquoted()
				if !versions.LookupPath(cue.MakePath(entries.Selector())).Exists() {
					return cue.Value{}, cue.Value{}, fmt.Errorf("kind %q references unknown or rewrite version %q", name.Unquoted(), version)
				}
				if err := checkFields(entries.Value(), "codegen", "secure", "schema", "selectableFields", "additionalPrinterColumns", "searchFields", "health", "query", "embed", "routes"); err != nil {
					return cue.Value{}, cue.Value{}, err
				}
				entry := entries.Value().FillPath(cue.MakePath(cue.Str("kind")), name.Unquoted())
				byVersion[version] = append(byVersion[version], entry)
			}
		}
	}
	for version, entries := range byVersion {
		versions = versions.FillPath(cue.MakePath(cue.Str(version), cue.Str("kinds")), ctx.NewList(entries...))
	}
	return shared, versions, nil
}

// Check author input before inserting shared properties for the generators.
func checkFields(value cue.Value, allowed ...string) error {
	fields, err := value.Fields()
	if err != nil {
		return err
	}
	for fields.Next() {
		key := fields.Selector().Unquoted()
		if !slices.Contains(allowed, key) {
			return fmt.Errorf("%s: unexpected field %q", value.Path(), key)
		}
	}
	return nil
}
