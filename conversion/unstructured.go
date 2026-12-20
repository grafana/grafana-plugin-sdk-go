package conversion

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// Convert returns an independent object of the same group and kind at targetVersion,
// plus any plugin warnings. Pass the Object map of an unstructured.Unstructured.
// Use JSON values with int64 for integer fields. Local rules run directly on the decoded object.
// The caller decides which metadata changes to retain. Use ConvertObjects to
// batch plugin callbacks.
func (c *Converter) Convert(ctx context.Context, data map[string]any, targetVersion string) (map[string]any, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if data == nil {
		return nil, nil, errors.New("missing conversion input")
	}
	object := &unstructured.Unstructured{Object: data}
	gvk := object.GroupVersionKind()
	if gvk.Group != c.group || gvk.Version == "" || !c.targets[targetVersion][gvk.Kind] {
		return nil, nil, fmt.Errorf("cannot convert %q %q to %q in group %q", object.GetAPIVersion(), object.GetKind(), targetVersion, c.group)
	}
	if c.usesPlugin(gvk.Kind, gvk.Version, targetVersion) {
		return c.convertPlugin(ctx, object, targetVersion)
	}
	if fn := c.lookup(gvk.Kind, gvk.Version, targetVersion); fn != nil {
		if err := checkValues(data, 0, true); err != nil {
			return nil, nil, err
		}
		out, err := fn(ctx, data)
		if err != nil {
			return nil, nil, err
		}
		return out, nil, nil
	}
	// DeepCopy requires Kubernetes JSON types. Reject invalid input
	// with an error instead of panicking on a Go-specific value.
	if err := checkValues(data, 0, false); err != nil {
		return nil, nil, err
	}
	out := object.DeepCopy()
	out.SetAPIVersion(c.group + "/" + targetVersion)
	return out.Object, nil, nil
}

// Open fields such as metadata can contain integers that Risor cannot
// represent exactly. Apply the same limit as the JSON decoder.
func checkValues(value any, depth int, script bool) error {
	if depth > 128 {
		return errors.New("source object exceeds nesting limit")
	}
	switch v := value.(type) {
	case map[string]any:
		for _, item := range v {
			if err := checkValues(item, depth+1, script); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range v {
			if err := checkValues(item, depth+1, script); err != nil {
				return err
			}
		}
	case int64:
		if script && (v >= 1<<53 || v <= -(1<<53)) {
			return errors.New("integer outside the safe integer range for Risor")
		}
	case float64:
		if script && (v >= 1<<53 || v <= -(1<<53)) {
			return errors.New("number outside the safe integer range for Risor")
		}
	case string, bool, nil:
	default:
		return fmt.Errorf("unsupported JSON type %T: use int64 for integers and float64 for other numbers", value)
	}
	return nil
}

func (c *Converter) convertPlugin(ctx context.Context, object *unstructured.Unstructured, version string) (map[string]any, []string, error) {
	raw, err := json.Marshal(object.Object)
	if err != nil {
		return nil, nil, err
	}
	target := object.GroupVersionKind()
	target.Version = version
	req := pluginproto.ConvertObjectsRequest_builder{
		Target:    pluginproto.GroupVersionKind_builder{Group: &target.Group, Version: &target.Version, Kind: &target.Kind}.Build(),
		Namespace: new(object.GetNamespace()), Uid: new(rand.Text()), Objects: [][]byte{raw},
	}.Build()
	rsp, err := c.ConvertObjects(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	if status := rsp.GetError(); status != nil {
		return nil, nil, fmt.Errorf("plugin conversion failed: %s", status.GetMessage())
	}
	item := rsp.GetConverted()[0]
	out := &unstructured.Unstructured{}
	if err := json.Unmarshal(item.GetRaw(), out); err != nil {
		return nil, nil, err
	}
	if got := out.GroupVersionKind(); got != target {
		return nil, nil, fmt.Errorf("plugin returned %s, expected %s", got, target)
	}
	return out.Object, item.GetWarnings(), nil
}
