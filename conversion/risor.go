package conversion

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/deepnoodle-ai/risor/go/v3"
)

const (
	maxSource = 16 << 10
	maxSteps  = 100_000
	maxUnits  = 16_384
)

func compileRisor(source, group string, key pair) (transform, error) {
	if len(source) > maxSource {
		return nil, fmt.Errorf("expression exceeds %d bytes", maxSource)
	}
	env, err := risor.NewEnv(risor.Var("object", "map<any>"), risor.Budget(maxSteps, maxUnits))
	if err != nil {
		return nil, err
	}
	expr, err := risor.Parse(source)
	if err != nil {
		return nil, err
	}
	prog, err := env.Compile(expr, risor.Expect("map<any>"))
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
		out, err := prog.Run(ctx, risor.Map(map[string]any{"object": object}))
		if err != nil {
			return nil, err
		}
		remaining := maxSteps
		value, err := copyValue(out, &remaining, 0)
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
// as float64. Give the caller independent JSON values with integral numbers as int64.
func copyValue(value any, remaining *int, depth int) (any, error) {
	if depth > 128 {
		return nil, errors.New("target object exceeds nesting limit")
	}
	var err error
	switch v := value.(type) {
	case map[string]any:
		if len(v) > *remaining {
			return nil, errors.New("target object exceeds value limit")
		}
		*remaining -= len(v)
		result := make(map[string]any, len(v))
		for key, item := range v {
			result[key], err = copyValue(item, remaining, depth+1)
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
		result := make([]any, len(v))
		for i, item := range v {
			result[i], err = copyValue(item, remaining, depth+1)
			if err != nil {
				return nil, err
			}
		}
		return result, nil
	case float64:
		if n, ok := risor.AsInt(v); ok {
			return n, nil
		}
		if v >= 1<<53 || v <= -(1<<53) || math.IsNaN(v) {
			return nil, errors.New("result outside the safe number range for Risor")
		}
	case int:
		return int64(v), nil
	case nil, bool, string, int64:
	default:
		return nil, fmt.Errorf("script returned a non-JSON value of type %T", v)
	}
	return value, nil
}
