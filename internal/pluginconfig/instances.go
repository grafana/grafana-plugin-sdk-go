package pluginconfig

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/env"
)

const instancesSection = "plugin.instances"

// A section names an optional plugin ID and an optional resource.group.
// The group may itself contain dots.
func instanceSection(section string) bool {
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

func (l *loader) instances() map[string]env.InstanceSettings {
	sections := map[string]bool{instancesSection: true}
	for key := range l.values {
		if section, _, ok := strings.CutLast(key, "."); ok && instanceSection(section) {
			sections[section] = true
		}
	}
	settings := make(map[string]env.InstanceSettings, len(sections))
	for _, path := range slices.Sorted(maps.Keys(sections)) {
		settings[path] = l.instanceSettings(path)
	}
	return settings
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

func (l *loader) instanceSettings(path string) env.InstanceSettings {
	var settings env.InstanceSettings
	l.section(path, reflect.ValueOf(&settings).Elem())
	if settings.Capacity != nil && *settings.Capacity < 0 {
		l.errs = append(l.errs, fmt.Errorf("%s.capacity must not be negative", path))
	}
	if settings.TTL != nil && *settings.TTL < 0 {
		l.errs = append(l.errs, fmt.Errorf("%s.ttl must not be negative", path))
	}
	if settings.IdleTimeout != nil && *settings.IdleTimeout < 0 {
		l.errs = append(l.errs, fmt.Errorf("%s.idle_timeout must not be negative", path))
	}
	return settings
}

// Instances also handles resources first named by ManageInstances. In that
// case only the environment can supply overrides, since the loader already
// collected every scope in the file and properties.
func Instances(scope string) (env.InstanceSettings, error) {
	if settings, ok := env.Instances(scope); ok {
		return settings, nil
	}
	l := loader{lookup: env.Lookup, names: map[string]string{}}
	settings := l.instanceSettings(scope)
	return settings, errors.Join(l.errs...)
}
