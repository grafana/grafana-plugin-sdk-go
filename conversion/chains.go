package conversion

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	kversion "k8s.io/apimachinery/pkg/version"

	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// Kubernetes discovery ranks all stable releases ahead of prereleases.
// Conversion follows major versions first, then alpha, beta and stable.
func compareVersions(a, b string) int {
	major := func(v string) int {
		n := strings.TrimPrefix(v, "v")
		if end := strings.IndexAny(n, "ab"); end >= 0 {
			n = n[:end]
		}
		i, _ := strconv.Atoi(n)
		return i
	}
	if d := major(a) - major(b); d != 0 {
		return d
	}
	return kversion.CompareKubeAwareVersionStrings(a, b)
}

// ValidateCoverage reports missing conversion paths between concrete versions
// of the same kind. Code generators call this after New. The runtime fallback
// that changes only apiVersion does not count as a declared conversion.
func (c *Converter) ValidateCoverage() error {
	versions := make(map[string][]string)
	for version, kinds := range c.targets {
		for kind := range kinds {
			versions[kind] = append(versions[kind], version)
		}
	}
	var missing []string
	for _, kind := range slices.Sorted(maps.Keys(versions)) {
		names := versions[kind]
		slices.SortFunc(names, compareVersions)
		for _, source := range names {
			for _, target := range names {
				if _, declared := c.rules[pair{kind, source, target}]; source != target && !declared && !c.usesPlugin(kind, source, target) {
					missing = append(missing, fmt.Sprintf("%s %s to %s", kind, source, target))
				}
			}
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing conversion paths: %s", strings.Join(missing, ", "))
	}
	return nil
}

// Each search traverses only declared edges. A default callback is a fallback,
// never a shortcut. Sorted neighbors break ties independently of manifest order.
func (c *Converter) buildChains() {
	edges := map[string]map[string][]string{}
	for key := range c.rules {
		if key.source == "" {
			continue
		}
		if edges[key.kind] == nil {
			edges[key.kind] = map[string][]string{}
		}
		graph := edges[key.kind]
		graph[key.source] = append(graph[key.source], key.target)
	}
	for kind, graph := range edges {
		for _, targets := range graph {
			slices.SortFunc(targets, compareVersions)
		}
		for source := range graph {
			c.search(kind, source, graph)
		}
	}
}

func (c *Converter) search(kind, source string, graph map[string][]string) {
	seen := map[string]bool{source: true}
	queue := []string{source}
	for len(queue) > 0 {
		via := queue[0]
		queue = queue[1:]
		for _, target := range graph[via] {
			if seen[target] {
				continue
			}
			if via != source && (compareVersions(source, via) < 0) != (compareVersions(via, target) < 0) {
				continue
			}
			seen[target] = true
			queue = append(queue, target)
			if via == source {
				continue
			}
			key := pair{kind, source, target}
			prefix := pair{kind, source, via}
			first, last := c.rules[prefix], c.rules[pair{kind, via, target}]
			if first.plugin || last.plugin || c.via[prefix] != "" {
				// Store the predecessor for mixed paths. Each plugin edge needs
				// a separate batch with its own target version.
				c.via[key] = via
				continue
			}
			// Compose local transformations without re-encoding intermediate objects.
			c.rules[key] = compiledRule{run: c.compose(first.run, last.run, via, target)}
		}
	}
}

func (c *Converter) compose(first, last transform, via, target string) transform {
	// Keep all-noop paths on the precision-preserving version-only path.
	if first == nil && last == nil {
		return nil
	}
	if first == nil {
		first = c.versionOnly(via)
	}
	if last == nil {
		last = c.versionOnly(target)
	}
	return func(ctx context.Context, object map[string]any) (map[string]any, error) {
		intermediate, err := first(ctx, object)
		if err != nil {
			return nil, fmt.Errorf("convert to %s: %w", via, err)
		}
		result, err := last(ctx, intermediate)
		if err != nil {
			return nil, fmt.Errorf("convert %s to %s: %w", via, target, err)
		}
		return result, nil
	}
}

// Within a script chain, only the top-level map needs a new version.
// The script step already copies the nested values before returning.
func (c *Converter) versionOnly(version string) transform {
	return func(_ context.Context, object map[string]any) (map[string]any, error) {
		out := maps.Clone(object)
		out["apiVersion"] = c.group + "/" + version
		return out, nil
	}
}

// mixedBatch runs a path that contains at least one explicit plugin edge.
// A local prefix may already be composed. Later steps consume the actual
// output of the previous step and keep warnings in traversal order.
func (c *Converter) mixedBatch(ctx context.Context, req *pluginproto.ConvertObjectsRequest, source string, indices []int, result []*pluginproto.ConvertObjectsResponse_Object) (*pluginproto.ConvertObjectsResponse, error) {
	kind := req.GetTarget().GetKind()
	key := pair{kind, source, req.GetTarget().GetVersion()}
	var targets []string
	for {
		targets = append(targets, key.target)
		via, ok := c.via[key]
		if !ok {
			break
		}
		key.target = via
	}
	slices.Reverse(targets)
	objects := make([][]byte, len(indices))
	warnings := make([][]string, len(indices))
	for j, i := range indices {
		objects[j] = req.GetObjects()[i]
	}
	for _, version := range targets {
		target := pluginproto.GroupVersionKind_builder{Group: &c.group, Kind: &kind, Version: &version}.Build()
		step := pluginproto.ConvertObjectsRequest_builder{Target: target, Namespace: new(req.GetNamespace()), Uid: new(req.GetUid()), Objects: objects}.Build()
		rsp, err := c.ConvertObjects(ctx, step)
		if err != nil || rsp.GetError() != nil {
			return rsp, err
		}
		for j, item := range rsp.GetConverted() {
			objects[j] = item.GetRaw()
			warnings[j] = append(warnings[j], item.GetWarnings()...)
			if err := checkTarget(objects[j], target); err != nil {
				return nil, fmt.Errorf("objects[%d]: %w", indices[j], err)
			}
		}
	}
	for j, i := range indices {
		result[i] = pluginproto.ConvertObjectsResponse_Object_builder{Raw: objects[j], Warnings: warnings[j]}.Build()
	}
	return nil, nil
}

func checkTarget(raw []byte, target *pluginproto.GroupVersionKind) error {
	var header struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return err
	}
	if header.Kind != target.GetKind() || header.APIVersion != target.GetGroup()+"/"+target.GetVersion() {
		return fmt.Errorf("expected %s/%s %s, got %s %s", target.GetGroup(), target.GetVersion(), target.GetKind(), header.APIVersion, header.Kind)
	}
	return nil
}
