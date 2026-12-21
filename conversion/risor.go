package conversion

import (
	"context"
	"errors"
	"fmt"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/hookscript"
)

func compileRisor(source, group string, key pair) (transform, error) {
	run, err := hookscript.Compile(source, hookscript.Conversion)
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
		value, err := run(ctx, map[string]any{"object": object})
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
