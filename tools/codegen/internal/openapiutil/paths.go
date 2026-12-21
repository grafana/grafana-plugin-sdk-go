// Package openapiutil contains OpenAPI helpers shared by codegen packages.
package openapiutil

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"

	"k8s.io/kube-openapi/pkg/spec3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// MergePaths combines distinct operations on each path and rejects duplicate methods.
func MergePaths(target, source map[string]spec3.PathProps) (map[string]spec3.PathProps, error) {
	if len(source) == 0 {
		return target, nil
	}
	if target == nil {
		target = make(map[string]spec3.PathProps, len(source))
	}
	for _, path := range slices.Sorted(maps.Keys(source)) {
		props := source[path]
		existing, ok := target[path]
		if !ok {
			target[path] = props
			continue
		}
		ops := routes.Operations(&existing)
		for _, method := range slices.Sorted(maps.Keys(routes.Operations(&props))) {
			if ops[method] != nil {
				return nil, fmt.Errorf("conflicting route declarations for %s %s", method, path)
			}
		}
		base, err := json.Marshal(target[path], jsonv1.DefaultOptionsV1())
		if err != nil {
			return nil, err
		}
		override, err := json.Marshal(props, jsonv1.DefaultOptionsV1())
		if err != nil {
			return nil, err
		}
		var fields map[string]jsonv1.RawMessage
		if err := json.Unmarshal(base, &fields, jsonv1.DefaultOptionsV1()); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(override, &fields, jsonv1.DefaultOptionsV1()); err != nil {
			return nil, err
		}
		merged, err := json.Marshal(fields, jsonv1.DefaultOptionsV1())
		if err != nil {
			return nil, err
		}
		var result spec3.PathProps
		if err := json.Unmarshal(merged, &result, jsonv1.DefaultOptionsV1()); err != nil {
			return nil, err
		}
		target[path] = result
	}
	return target, nil
}
