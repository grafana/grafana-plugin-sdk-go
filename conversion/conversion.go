// Package conversion compiles declarative object conversions for Grafana and plugin tests.
// Import it in tests to exercise the same rules without a running plugin.
package conversion

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

type pair struct{ kind, source, target string }
type transform = func(context.Context, map[string]any) (map[string]any, error)

// A declared rule with neither a callback nor a script changes only apiVersion.
type compiledRule struct {
	plugin bool
	run    transform
}

// Converter holds the compiled rules for one group revision. It is safe for concurrent use.
type Converter struct {
	group   string
	targets map[string]map[string]bool
	rules   map[pair]compiledRule
	via     map[pair]string
	backend pluginproto.ConversionServiceServer
}

var _ pluginproto.ConversionServiceServer = (*Converter)(nil)

// New compiles a group revision. The backend may be nil for local conversions.
// A shared backend must support concurrent calls.
func New(group app.GroupDefinition, backend pluginproto.ConversionServiceServer) (*Converter, error) {
	if err := group.Validate(); err != nil {
		return nil, err
	}
	c := &Converter{
		group: group.Group, backend: backend,
		rules:   make(map[pair]compiledRule),
		targets: make(map[string]map[string]bool),
		via:     make(map[pair]string),
	}
	for _, v := range group.Versions {
		if v.Rewrite != "" {
			continue
		}
		c.targets[v.Name] = map[string]bool{}
		for name := range v.Kinds {
			c.targets[v.Name][name] = true
		}
	}
	for name, k := range group.Kinds {
		for _, rule := range k.Conversions {
			key := pair{name, rule.Source, rule.Target}
			compiled := compiledRule{plugin: rule.Engine == "plugin"}
			if rule.Engine == "risor" {
				fn, err := compileRisor(rule.Script, group.Group, key)
				if err != nil {
					return nil, fmt.Errorf("conversion %s %s to %s: %w", name, rule.Source, rule.Target, err)
				}
				compiled.run = fn
			}
			c.rules[key] = compiled
		}
	}
	c.buildChains()
	return c, nil
}

// lookup returns a script transform, or nil when no script needs to run.
func (c *Converter) lookup(kind, source, target string) transform {
	return c.rules[pair{kind, source, target}].run
}

// usesPlugin reports whether a pair selects a plugin callback. An exact rule
// takes precedence over a kind default. Identical versions require no work.
func (c *Converter) usesPlugin(kind, source, target string) bool {
	if source == target || source == "" || target == "" {
		return false
	}
	if _, ok := c.via[pair{kind, source, target}]; ok {
		return true
	}
	if rule, ok := c.rules[pair{kind, source, target}]; ok {
		return rule.plugin
	}
	_, ok := c.rules[pair{kind: kind}]
	return ok
}

// ConvertObjects converts one kind to a single target version. It calls the
// backend in batches for each required step and preserves request order.
// The host is responsible for restoring stored metadata.
func (c *Converter) ConvertObjects(ctx context.Context, req *pluginproto.ConvertObjectsRequest) (*pluginproto.ConvertObjectsResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	target := req.GetTarget()
	kind, version := target.GetKind(), target.GetVersion()
	if target.GetGroup() != c.group || !c.targets[version][kind] {
		return nil, fmt.Errorf("unknown conversion target %s/%s %s", target.GetGroup(), version, kind)
	}
	objects := req.GetObjects()
	result := make([]*pluginproto.ConvertObjectsResponse_Object, len(objects))
	var indices []int
	var pending [][]byte
	var mixed map[string][]int
	for i, raw := range objects {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var header struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
		}
		if err := json.Unmarshal(raw, &header); err != nil {
			return nil, fmt.Errorf("objects[%d]: %w", i, err)
		}
		group, source, ok := strings.Cut(header.APIVersion, "/")
		if !ok || source == "" || strings.Contains(source, "/") || group != c.group || header.Kind != kind {
			return nil, fmt.Errorf("objects[%d]: expected a version of %s/%s, got %q %q", i, c.group, kind, header.APIVersion, header.Kind)
		}
		if _, ok := c.via[pair{kind, source, version}]; ok {
			if mixed == nil {
				mixed = make(map[string][]int)
			}
			mixed[source] = append(mixed[source], i)
			continue
		}
		if c.usesPlugin(kind, source, version) {
			indices = append(indices, i)
			pending = append(pending, raw)
			continue
		}
		if source != version {
			data, err := c.convertLocal(ctx, raw, pair{kind, source, version})
			if err != nil {
				return nil, fmt.Errorf("objects[%d]: convert %s from %s to %s: %w", i, kind, source, version, err)
			}
			raw = data
		}
		result[i] = pluginproto.ConvertObjectsResponse_Object_builder{Raw: raw}.Build()
	}
	for source, indices := range mixed {
		if failure, err := c.mixedBatch(ctx, req, source, indices, result); err != nil || failure != nil {
			return failure, err
		}
	}
	response := pluginproto.ConvertObjectsResponse_builder{Uid: new(req.GetUid())}
	if len(pending) == 0 {
		response.Converted = result
		return response.Build(), nil
	}
	return c.finishBatch(ctx, req, pending, indices, result)
}

func (c *Converter) finishBatch(ctx context.Context, req *pluginproto.ConvertObjectsRequest, pending [][]byte, indices []int, result []*pluginproto.ConvertObjectsResponse_Object) (*pluginproto.ConvertObjectsResponse, error) {
	target := req.GetTarget()
	response := pluginproto.ConvertObjectsResponse_builder{Uid: new(req.GetUid())}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if c.backend == nil {
		return nil, fmt.Errorf("conversion of %s to %s requires a plugin backend", target.GetKind(), target.GetVersion())
	}
	batch := pluginproto.ConvertObjectsRequest_builder{Target: target, Namespace: new(req.GetNamespace()), Uid: new(req.GetUid()), Objects: pending}.Build()
	rsp, err := c.backend.ConvertObjects(ctx, batch)
	if err != nil {
		return nil, err
	}
	if rsp == nil {
		return nil, fmt.Errorf("plugin returned no conversion response")
	}
	if status := rsp.GetError(); status != nil {
		response.Error = status
		return response.Build(), nil
	}
	converted := rsp.GetConverted()
	if len(converted) != len(indices) {
		return nil, fmt.Errorf("plugin returned %d converted objects for %d inputs", len(converted), len(indices))
	}
	for j, i := range indices {
		if len(converted[j].GetRaw()) == 0 {
			return nil, fmt.Errorf("objects[%d]: plugin returned an empty converted object", i)
		}
		result[i] = converted[j]
	}
	response.Converted = result
	return response.Build(), nil
}

// Reject numbers Risor cannot represent exactly, including in metadata.
var scriptNumbers = json.WithUnmarshalers(json.UnmarshalFromFunc(func(d *jsontext.Decoder, dst *any) error {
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
	*dst = n
	return nil
}))

// Convert skips this JSON round trip for decoded objects.
func (c *Converter) convertLocal(ctx context.Context, raw []byte, key pair) ([]byte, error) {
	if fn := c.lookup(key.kind, key.source, key.target); fn != nil {
		var object map[string]any
		if err := json.Unmarshal(raw, &object, scriptNumbers); err != nil {
			return nil, err
		}
		out, err := fn(ctx, object)
		if err != nil {
			return nil, err
		}
		return json.Marshal(out)
	}
	// Preserve numeric precision when only the version changes.
	var object map[string]jsontext.Value
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, err
	}
	version, err := json.Marshal(c.group + "/" + key.target)
	if err != nil {
		return nil, err
	}
	object["apiVersion"] = version
	return json.Marshal(object)
}
