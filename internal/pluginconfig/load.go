// Package pluginconfig loads process settings before a plugin is constructed.
package pluginconfig

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"gopkg.in/ini.v1"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginconfig/settings"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

type priority int

const (
	commandDefault priority = iota
	fileValue
	commandOverride
)

type property struct {
	value, source string
	priority      priority
	scoped        bool
	// env marks a value read from an environment variable.
	env bool
	// written is the key as the file or command line wrote it, for a flat key.
	written string
}

func (p property) label(key string) string {
	if p.written != "" {
		return p.written
	}
	return key
}

// Sources describes the inputs to a single plugin launch.
type Sources struct {
	PluginID string
	File     string
	Args     []string
	Lookup   func(string) (string, bool)
}

// Read only SDK-owned settings from a Grafana file. Other sections can
// contain arbitrary host or plugin settings, including credentials.
func (l *loader) properties(s Sources) error {
	if s.File != "" {
		raw, err := os.ReadFile(s.File)
		if err != nil {
			return err
		}
		file, err := ini.Load(raw)
		if err != nil {
			return fmt.Errorf("invalid INI in %s", s.File)
		}
		for _, sec := range file.Sections() {
			for _, k := range sec.Keys() {
				l.add(sec.Name(), k.Name(), property{value: k.Value(), source: s.File, priority: fileValue})
			}
		}
	}
	for _, arg := range s.Args {
		key, ok := strings.CutPrefix(arg, "cfg:")
		if !ok {
			continue
		}
		key, value, ok := strings.Cut(key, "=")
		key, low := strings.CutPrefix(key, "default.")
		section, name, split := strings.CutLast(key, ".")
		if !ok || !split || name == "" {
			return errors.New("expected cfg:section.key=value")
		}
		p := property{value: value, source: "command line", priority: commandOverride}
		if low {
			p.priority, p.source = commandDefault, "command-line default"
		}
		l.add(section, name, p)
	}
	return nil
}

// Source priority comes first. Within a source, nested plugin sections
// take precedence over flat plugin keys, then shared settings.
func (l *loader) add(section, name string, p property) {
	scope := "plugin." + l.pluginID
	key := section + "." + name
	switch {
	case l.pluginID != "" && section == scope:
		p.scoped = true
		flat, ok := flatKey(name)
		if !ok && p.priority == fileValue {
			return
		}
		if ok {
			key, p.written = flat, key
		}
	case l.pluginID != "" && strings.HasPrefix(section, scope+"."):
		p.scoped = true
		sub := strings.TrimPrefix(section, scope+".")
		if sub != "instances" && !strings.HasPrefix(sub, "instances.") {
			key = sub + "." + name
			if p.priority == fileValue && !appSection(sub) && bindings[key] == "" {
				return
			}
		}
	case strings.HasPrefix(section, "plugin."):
		// Without an ID, retain legacy instance scopes until ManageInstances
		// supplies the manifest ID.
		shared := section == instancesSection || strings.HasPrefix(section, instancesSection+".")
		if !shared && p.priority == fileValue && (l.pluginID != "" || !instanceSection(section, "")) {
			return
		}
	case section == "secure_socks_datasource_proxy" && name == "enabled":
		key = "secure_socks_datasource_proxy.server_enabled"
	case p.priority == fileValue && !appSection(section) && section != "plugin" && bindings[key] == "":
		return
	}
	old, exists := l.values[key]
	if !exists || p.priority > old.priority || (p.priority == old.priority && (p.scoped || !old.scoped)) {
		l.values[key] = p
	}
}

// flatKey returns the key of a flat setting under [plugin.<id>]. Grafana forwards such keys
// as GF_PLUGIN_<KEY>, so they are matched against declared fields and bound settings without
// guessing word boundaries.
func flatKey(name string) (string, bool) {
	forwarded := env.PluginPrefix + strings.ToUpper(name)
	switch {
	case strings.HasPrefix(name, "app_"), strings.HasPrefix(name, "instances_"):
		return forwarded, true
	case bindings["plugin."+name] != "":
		return "plugin." + name, true
	case boundNames[forwarded]:
		// Such as GF_PLUGIN_PROFILING_ENABLED for profiling_enabled.
		return forwarded, true
	}
	return "", false
}

func appSection(section string) bool {
	return section == "app" || strings.HasPrefix(section, "app.")
}

type loader struct {
	// legacy holds the legacy variables that set a field, with the field's key.
	legacy   [][2]string
	pluginID string
	template *ini.File
	values   map[string]property
	lookup   func(string) (string, bool)
	names    map[string]string
	errs     []error
}

func (l *loader) resolve(key, name string) (property, bool) {
	if other, ok := l.names[name]; ok {
		l.errs = append(l.errs, fmt.Errorf("%s and %s both map to %s", other, key, name))
	}
	l.names[name] = key
	p, ok := l.values[key]
	delete(l.values, key)
	if flat, found := l.values[name]; found && strings.HasPrefix(name, env.PluginPrefix) {
		delete(l.values, name)
		if !ok || flat.priority > p.priority || flat.priority == p.priority && !p.scoped {
			p, ok = flat, true
		}
	}
	if p.priority != commandOverride {
		if l.pluginID != "" && (strings.HasPrefix(key, "app.") || bindings[key] != "") {
			path := strings.TrimPrefix(key, "plugin.")
			scoped := variable("plugin." + l.pluginID + "." + path)
			if value, present := l.lookup(scoped); present && value != "" {
				return property{value: value, source: scoped, env: true}, true
			}
		}
		if value, present := l.lookup(name); present && value != "" {
			return property{value: value, source: name, env: true}, true
		}
		if alias := forwarded[name]; alias != "" {
			if value, present := l.lookup(alias); present && value != "" {
				return property{value: value, source: alias, env: true}, true
			}
		}
	}
	return p, ok
}

// Load decodes T and resolves SDK settings separately. No input values are
// included in parse errors, since any application field may carry a secret.
func Load[T any](s Sources) (T, *settings.Snapshot, error) {
	var app T
	if s.Lookup == nil {
		s.Lookup = settings.Lookup
	}
	l := loader{pluginID: s.PluginID, values: map[string]property{}, lookup: s.Lookup, names: map[string]string{}}
	if scoped, ok := any(&app).(interface{ ConfigPluginID() string }); ok {
		l.pluginID = scoped.ConfigPluginID()
	}
	if err := l.properties(s); err != nil {
		return app, nil, err
	}
	common := &settings.Snapshot{Values: l.common(), Instances: l.instances()}
	l.decode(&app)
	for _, key := range slices.Sorted(maps.Keys(l.values)) {
		p := l.values[key]
		if p.scoped && strings.HasPrefix(key, env.PluginPrefix+"INSTANCES_") {
			// A resource's flattened name is only known at registration.
			if v, ok := l.lookup(key); ok && v != "" && p.priority != commandOverride {
				p.value, p.source = v, key
			}
			l.instanceKey(key, p)
			common.Values[key] = &p.value
			continue
		}
		l.errs = append(l.errs, fmt.Errorf("unknown setting %s (%s)", p.label(key), p.source))
	}
	if err := errors.Join(l.errs...); err != nil {
		return app, nil, err
	}
	for _, use := range l.legacy {
		logging.DefaultLogger.Warn("Deprecated variable sets an application setting", "variable", use[0], "setting", use[1], "use", variable(use[1]))
	}
	if v, ok := any(&app).(interface{ Validate() error }); ok {
		if err := v.Validate(); err != nil {
			return app, nil, fmt.Errorf("app configuration: %w", err)
		}
	}
	return app, common, nil
}
