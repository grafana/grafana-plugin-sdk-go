// OpenAPI example construction moved from grafana/grafana pluginroute.
// Copyright Grafana Labs. Licensed under the Apache License, Version 2.0.
package openapi

import (
	"k8s.io/kube-openapi/pkg/common"
	"k8s.io/kube-openapi/pkg/validation/spec"
	"strings"
)

type operationInfo struct {
	defs map[string]common.OpenAPIDefinition
	name string // schema name {group}.{version}.{kind}
}

// specProperty returns the kind's spec property. It is usually a $ref into the
// manifest definitions, so it must be resolved before it can be walked.
func (info *operationInfo) specProperty() *spec.Schema {
	def, ok := info.defs[info.name]
	if !ok {
		return nil
	}
	prop, ok := def.Schema.Properties["spec"]
	if !ok {
		return nil
	}
	return &prop
}

// refName returns the definition key a $ref points at. Manifest refs are
// written as "#/components/schemas/{group}.{version}.{Kind}{Field}".
func refName(ref spec.Ref) string {
	s := ref.String()
	if _, tail, ok := strings.CutLast(s, "/"); ok {
		return tail
	}
	return s
}

// exampleValue builds a placeholder value for a schema, resolving $refs against
// the manifest definitions. visited holds the refs on the current path so a
// self-referencing kind (a tree node containing itself) terminates.
func (info *operationInfo) exampleValue(s *spec.Schema, visited map[string]bool, parent string) any {
	if s == nil {
		return nil
	}
	if name := refName(s.Ref); name != "" {
		def, ok := info.defs[name]
		if !ok || visited[name] {
			// Unknown (eg ObjectMeta) or recursive -- stop expanding here.
			return map[string]any{}
		}
		visited[name] = true
		defer delete(visited, name)
		s = &def.Schema
	}
	switch {
	case s.Example != nil:
		return s.Example
	case s.Default != nil:
		return s.Default
	case len(s.Enum) > 0:
		return s.Enum[0]
	}
	switch {
	case len(s.Properties) > 0:
		obj := map[string]any{}
		for k, prop := range s.Properties {
			if prop.ReadOnly {
				continue
			}
			obj[k] = info.exampleValue(&prop, visited, k)
		}
		return obj
	case s.Type.Contains("array"):
		if s.Items != nil && s.Items.Schema != nil {
			return []any{info.exampleValue(s.Items.Schema, visited, parent)}
		}
		return []any{}
	case s.Type.Contains("object"):
		obj := map[string]any{}
		if s.AdditionalProperties != nil && s.AdditionalProperties.Schema != nil {
			obj["key"] = info.exampleValue(s.AdditionalProperties.Schema, visited, parent)
		}
		return obj
	case s.Type.Contains("string"):
		return exampleString(s.Format, parent)
	case s.Type.Contains("integer"):
		return 0
	case s.Type.Contains("number"):
		return 0.0
	case s.Type.Contains("boolean"):
		return false
	}
	return nil
}

// exampleString returns a value that satisfies the common string formats, since
// a plain "example" is rejected by clients validating format.
func exampleString(format string, key string) string {
	switch format {
	case "date-time":
		return "2020-01-02T15:04:05Z"
	case "date":
		return "2020-01-02"
	case "duration":
		return "5m"
	case "uuid":
		return "00000000-0000-0000-0000-000000000000"
	case "email":
		return key + "@example.com"
	case "uri", "url":
		return "https://" + key + ".com"
	case "byte":
		return "ZXhhbXBsZQ=="
	}
	return key
}
