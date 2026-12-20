package pluginconfig

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
)

const instancesSection = "plugin.instances"

// A section names an optional plugin ID and an optional resource.group.
// The group may itself contain dots.
func instanceSection(section, pluginID string) bool {
	if pluginID != "" {
		if rest, ok := strings.CutPrefix(section, "plugin."+pluginID+"."); ok {
			section = "plugin." + rest
		}
	}
	path, ok := strings.CutPrefix(section, "plugin.")
	if !ok || strings.HasSuffix(section, ".") || strings.Contains(section, "..") {
		return false
	}
	first, rest, _ := strings.Cut(path, ".")
	if first != "instances" {
		kind, scope, _ := strings.Cut(rest, ".")
		if kind != "instances" {
			return false
		}
		rest = scope
	}
	return rest == "" || strings.Contains(rest, ".")
}

func (l *loader) instances() map[string]settings.InstanceSettings {
	sections := map[string]bool{instancesSection: true}
	for key := range l.values {
		if section, _, ok := strings.CutLast(key, "."); ok && instanceSection(section, l.pluginID) {
			sections[section] = true
		}
	}
	limits := make(map[string]settings.InstanceSettings, len(sections))
	for _, path := range slices.Sorted(maps.Keys(sections)) {
		limits[path] = l.instanceSettings(path)
	}
	return limits
}

// InstanceSections returns sections from least to most specific.
func InstanceSections(pluginID, resource string) []string {
	paths := []string{instancesSection, instancesSection + "." + resource}
	if pluginID != "" {
		base := "plugin." + pluginID + ".instances"
		paths = append(paths, base, base+"."+resource)
	}
	return paths
}

func (l *loader) instanceSettings(path string) settings.InstanceSettings {
	var limits settings.InstanceSettings
	l.section(path, reflect.ValueOf(&limits).Elem())
	if limits.Capacity != nil && *limits.Capacity < 0 {
		l.errs = append(l.errs, fmt.Errorf("%s.capacity must not be negative", path))
	}
	if limits.TTL != nil && *limits.TTL < 0 {
		l.errs = append(l.errs, fmt.Errorf("%s.ttl must not be negative", path))
	}
	if limits.IdleTimeout != nil && *limits.IdleTimeout < 0 {
		l.errs = append(l.errs, fmt.Errorf("%s.idle_timeout must not be negative", path))
	}
	return limits
}

// Instances also handles resources first named by ManageInstances. In that
// case Lookup also checks flat instance keys forwarded by Grafana or read
// from the matching plugin section.
func Instances(scope string) (settings.InstanceSettings, error) {
	if limits, ok := settings.Instances(scope); ok {
		return limits, nil
	}
	l := loader{lookup: settings.Lookup, names: map[string]string{}}
	limits := l.instanceSettings(scope)
	return limits, errors.Join(l.errs...)
}
