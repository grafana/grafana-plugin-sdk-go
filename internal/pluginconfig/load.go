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

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/settings"
)

type property struct {
	value, source string
	override      bool
}

// Sources describes the inputs to a single plugin launch.
type Sources struct {
	File   string
	Args   []string
	Lookup func(string) (string, bool)
}

// properties keeps CLI defaults and final overrides separate so an environment
// override also works for a key introduced by the INI file.
func (s Sources) properties() (map[string]property, error) {
	values := map[string]property{}
	overrides := map[string]property{}
	for _, arg := range s.Args {
		key, ok := strings.CutPrefix(arg, "cfg:")
		if !ok {
			continue
		}
		key, value, ok := strings.Cut(key, "=")
		key, low := strings.CutPrefix(key, "default.")
		if !ok || !strings.Contains(key, ".") || strings.HasSuffix(key, ".") {
			return nil, errors.New("expected cfg:section.key=value")
		}
		if low {
			values[key] = property{value: value, source: "command-line default"}
		} else {
			overrides[key] = property{value: value, source: "command line", override: true}
		}
	}
	if s.File != "" {
		raw, err := os.ReadFile(s.File)
		if err != nil {
			return nil, err
		}
		file, err := ini.Load(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid INI in %s", s.File)
		}
		for _, sec := range file.Sections() {
			for _, key := range sec.Keys() {
				values[sec.Name()+"."+key.Name()] = property{value: key.Value(), source: s.File}
			}
		}
	}
	maps.Copy(values, overrides)
	return values, nil
}

type loader struct {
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
	if !p.override {
		if value, present := l.lookup(name); present && value != "" {
			return property{value: value, source: name}, true
		}
	}
	return p, ok
}

// Load decodes T and resolves SDK settings separately. No input values are
// included in parse errors, since any application field may carry a secret.
func Load[T any](s Sources) (T, *settings.Snapshot, error) {
	var app T
	values, err := s.properties()
	if err != nil {
		return app, nil, err
	}
	if s.Lookup == nil {
		s.Lookup = settings.Lookup
	}
	l := loader{values: values, lookup: s.Lookup, names: map[string]string{}}
	common := &settings.Snapshot{Values: l.common(), Instances: l.instances()}
	l.decode(&app)
	for _, key := range slices.Sorted(maps.Keys(values)) {
		p := values[key]
		l.errs = append(l.errs, fmt.Errorf("unknown setting %s (%s)", key, p.source))
	}
	if err := errors.Join(l.errs...); err != nil {
		return app, nil, err
	}
	if v, ok := any(&app).(interface{ Validate() error }); ok {
		if err := v.Validate(); err != nil {
			return app, nil, fmt.Errorf("app configuration: %w", err)
		}
	}
	return app, common, nil
}
