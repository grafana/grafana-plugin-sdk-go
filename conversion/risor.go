package conversion

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/deepnoodle-ai/risor/go/v3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
)

const (
	maxSource = 16 << 10
	maxSteps  = 100_000
	maxUnits  = 16_384
)

// Generated kind schemas omit the standard resource fields and reference
// sibling components for spec, status and other subresources.
func objectType(kind string, schema *app.VersionSchema) (risor.Type, error) {
	if schema == nil {
		return risor.Type{}, errors.New("missing schema")
	}
	schemas := schema.AsOpenAPI3SchemasMap()
	root, ok := schemas[kind].(map[string]any)
	if !ok || root == nil {
		return risor.Type{}, fmt.Errorf("missing schema for %s", kind)
	}
	doc := maps.Clone(root)
	props := map[string]any{
		"apiVersion": map[string]any{"type": "string"},
		"kind":       map[string]any{"type": "string"},
		"metadata":   map[string]any{"type": "object", "additionalProperties": true},
	}
	if fields, ok := root["properties"].(map[string]any); ok {
		maps.Copy(props, fields)
	}
	doc["properties"] = props
	doc["type"] = "object"
	doc["components"] = map[string]any{"schemas": schemas}
	return risor.TypeFromSchema(doc)
}

func compileRisor(source, group string, key pair, from, to *app.VersionSchema) (transform, error) {
	if len(source) > maxSource {
		return nil, fmt.Errorf("expression exceeds %d bytes", maxSource)
	}
	src, err := objectType(key.kind, from)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	dst, err := objectType(key.kind, to)
	if err != nil {
		return nil, fmt.Errorf("target: %w", err)
	}
	env, err := risor.NewEnv(risor.VarType("object", src), risor.Budget(maxSteps, maxUnits))
	if err != nil {
		return nil, err
	}
	expr, err := risor.Parse(source)
	if err != nil {
		return nil, err
	}
	prog, err := env.Compile(expr, risor.ExpectType(dst))
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, object map[string]any) (map[string]any, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if object["apiVersion"] != group+"/"+key.source || object["kind"] != key.kind {
			return nil, fmt.Errorf("expected %s/%s %s", group, key.source, key.kind)
		}
		if err := risor.Conform(object, src, risor.ConformSteps(maxSteps)); err != nil {
			return nil, fmt.Errorf("source object: %w", err)
		}
		out, err := prog.Run(ctx, risor.Map(map[string]any{"object": object}))
		if err != nil {
			return nil, err
		}
		if err := risor.Conform(out, dst, risor.ConformSteps(maxSteps)); err != nil {
			return nil, fmt.Errorf("target object: %w", err)
		}
		remaining := maxSteps
		value, err := copyValue(out, dst, &remaining, 0)
		if err != nil {
			return nil, err
		}
		result, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("target object must be an object")
		}
		result["apiVersion"] = group + "/" + key.target
		result["kind"] = key.kind
		return result, nil
	}, nil
}

// Risor may return an input subtree by reference and represents integer literals
// as float64. Give the caller independent JSON values with the target integer types.
func copyValue(value any, t risor.Type, remaining *int, depth int) (any, error) {
	if depth > 128 {
		return nil, errors.New("target object exceeds nesting limit")
	}
	var err error
	t = t.NonNull()
	switch v := value.(type) {
	case map[string]any:
		if len(v) > *remaining {
			return nil, errors.New("target object exceeds value limit")
		}
		*remaining -= len(v)
		result := make(map[string]any, len(v))
		for key, item := range v {
			field, ok := t.Field(key)
			if !ok {
				field.Type, _ = t.Rest()
			}
			result[key], err = copyValue(item, field.Type, remaining, depth+1)
			if err != nil {
				return nil, err
			}
		}
		return result, nil
	case []any:
		if len(v) > *remaining {
			return nil, errors.New("target object exceeds value limit")
		}
		*remaining -= len(v)
		elem, _ := t.Elem()
		result := make([]any, len(v))
		for i, item := range v {
			result[i], err = copyValue(item, elem, remaining, depth+1)
			if err != nil {
				return nil, err
			}
		}
		return result, nil
	case float64:
		if t.Kind() == risor.KindInt {
			if n, ok := risor.AsInt(v); ok {
				return n, nil
			}
		}
	}
	return value, nil
}
