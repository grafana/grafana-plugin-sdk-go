// Package hookscript shares the bounded Risor environment for router hooks.
package hookscript

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/deepnoodle-ai/risor/go/v3"
)

const (
	maxSource       = 16 << 10
	maxSteps        = 10_000
	maxResultValues = 100_000
	maxUnits        = 16_384
)

type Program func(context.Context, map[string]any) (any, error)

// Phase selects the available variables and the required result type.
type Phase string

const (
	Mutation   Phase = "mutation"
	Validation Phase = "validation"
	Conversion Phase = "conversion"
)

// Compile checks a script without evaluating it.
func Compile(source string, phase Phase) (Program, error) {
	var expect string
	switch phase {
	case Mutation:
		expect = "bool | map<any>"
	case Validation:
		expect = "bool"
	case Conversion:
		expect = "map<any>"
	default:
		return nil, fmt.Errorf("unknown hook phase %q", phase)
	}
	if len(source) > maxSource {
		return nil, fmt.Errorf("expression exceeds %d bytes", maxSource)
	}
	decls := []risor.Decl{
		risor.Var("object", "map<any>"),
		risor.Groups("json", "time", "math", "base64"),
		risor.Limits{Steps: maxSteps, Allocation: maxUnits, Deadline: time.Second},
	}
	if phase != Conversion {
		decls = append(decls, risor.Var("oldObject", "map<any>"), risor.Var("operation", "string"), risor.Var("version", "string"))
	}
	env, err := risor.NewEnv(decls...)
	if err != nil {
		return nil, err
	}
	expr, err := risor.Parse(source)
	if err != nil {
		return nil, err
	}
	prog, err := env.Compile(expr, risor.Expect(expect))
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, vars map[string]any) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		out, err := prog.Run(ctx, risor.Map(vars))
		if err != nil {
			return nil, err
		}
		remaining := maxResultValues
		return copyValue(out, &remaining, 0)
	}, nil
}

// Reject numbers Risor cannot represent exactly, including in metadata.
var Numbers = json.WithUnmarshalers(json.UnmarshalFromFunc(func(d *jsontext.Decoder, dst *any) error {
	if d.PeekKind() != '0' {
		return errors.ErrUnsupported
	}
	tok, err := d.ReadToken()
	if err != nil {
		return err
	}
	n, err := tok.Float()
	if err != nil {
		return err
	}
	if n >= 1<<53 || n <= -(1<<53) {
		return fmt.Errorf("number %s is outside the safe integer range for Risor", tok)
	}
	if float64(int64(n)) == n {
		*dst = int64(n)
	} else {
		*dst = n
	}
	return nil
}))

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
