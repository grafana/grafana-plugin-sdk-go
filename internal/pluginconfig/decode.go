package pluginconfig

import (
	"encoding"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/ini.v1"

	"github.com/grafana/grafana-plugin-sdk-go/v3/env"
)

var (
	textType     = reflect.TypeFor[encoding.TextUnmarshaler]()
	durationType = reflect.TypeFor[time.Duration]()
	stringsType  = reflect.TypeFor[[]string]()
	sectionType  = reflect.TypeFor[map[string]string]()
)

func snake(name string) string {
	var b strings.Builder
	chars := []rune(name)
	for i, c := range chars {
		if i > 0 && unicode.IsUpper(c) && (unicode.IsLower(chars[i-1]) || unicode.IsDigit(chars[i-1]) || i+1 < len(chars) && unicode.IsLower(chars[i+1])) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(c))
	}
	return b.String()
}

var configName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

var envKeyReplacer = strings.NewReplacer(".", "_", "-", "_")

func variable(key string) string {
	prefix := env.AppConfigPrefix
	if setting, ok := strings.CutPrefix(key, "plugin."); ok {
		prefix = env.PluginPrefix
		key = setting
	} else {
		key = strings.TrimPrefix(key, "app.")
	}
	return prefix + strings.ToUpper(envKeyReplacer.Replace(key))
}

func (l *loader) decode(dst any) {
	v := reflect.ValueOf(dst).Elem()
	if v.Kind() != reflect.Struct {
		l.errs = append(l.errs, errors.New("application config must be a struct"))
		return
	}
	l.section("app", v)
}

// Defaults writes the application and instance template without looking at process inputs.
func Defaults[T any](w io.Writer) error {
	var app T
	l := loader{template: ini.Empty()}
	l.decode(&app)
	l.instanceSettings(instancesSection)
	if err := errors.Join(l.errs...); err != nil {
		return err
	}
	_, err := l.template.WriteTo(w)
	return err
}

func (l *loader) section(path string, v reflect.Value) {
	if l.template != nil {
		_, _ = l.template.NewSection(path)
	}
	for i := range v.NumField() {
		field := v.Type().Field(i)
		name, opts, _ := strings.Cut(field.Tag.Get("config"), ",")
		dest := v.Field(i)
		if name == "" && field.Anonymous && dest.Kind() == reflect.Struct && !dest.Addr().Type().Implements(textType) {
			// Promote the fields of an embedded struct, as encoding/json does.
			l.section(path, dest)
			continue
		}
		if !field.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = snake(field.Name)
		}
		key := path + "." + name
		if !configName.MatchString(name) {
			// INI keys and variable names must agree, as in max_days and GF_PLUGIN_APP_MAX_DAYS.
			l.errs = append(l.errs, fmt.Errorf("%s: a config name uses only lowercase letters, digits and underscores", key))
			continue
		}
		switch {
		case dest.Type() == sectionType:
			if l.template != nil {
				_, _ = l.template.NewSection(key)
			} else {
				l.dynamic(key, dest)
			}
		case dest.Kind() == reflect.Struct && !dest.Addr().Type().Implements(textType):
			l.section(key, dest)
		default:
			required := opts == "required" || field.Tag.Get("required") == "true"
			if l.template != nil {
				value, hasDefault := field.Tag.Lookup("default")
				// Keep optional fields absent when the template is loaded again.
				if !hasDefault && !required {
					name = "; " + name
				}
				k, err := l.template.Section(path).NewKey(name, value)
				if err != nil {
					l.errs = append(l.errs, err)
					continue
				}
				var notes []string
				if required {
					notes = append(notes, "Required")
				}
				if names := field.Tag.Get("legacyEnvVar"); names != "" {
					notes = append(notes, "Also read from "+names)
				}
				k.Comment = strings.Join(notes, ". ")
				continue
			}
			l.scalar(key, dest, field.Tag, required)
		}
	}
}

func (l *loader) dynamic(path string, dest reflect.Value) {
	values := map[string]string{}
	for _, key := range slices.Sorted(maps.Keys(l.values)) {
		if name, ok := strings.CutPrefix(key, path+"."); ok {
			p, _ := l.resolve(key, variable(key))
			values[name] = p.value
		}
	}
	dest.Set(reflect.ValueOf(values))
}

func (l *loader) scalar(key string, dest reflect.Value, tag reflect.StructTag, required bool) {
	p, ok := l.resolve(key, variable(key))
	if names, found := tag.Lookup("legacyEnvVar"); found {
		p, ok = l.legacyEnvVar(key, names, p, ok)
	}
	if !ok {
		p.value, ok = tag.Lookup("default")
		p.source = "default"
	}
	if required && (!ok || p.value == "") {
		l.errs = append(l.errs, fmt.Errorf("%s is required", key))
		return
	}
	if dest.Kind() == reflect.Pointer {
		if !ok {
			return
		}
		dest.Set(reflect.New(dest.Type().Elem()))
		dest = dest.Elem()
	}
	if !supported(dest) {
		l.errs = append(l.errs, fmt.Errorf("%s: unsupported config type %s", key, dest.Type()))
	} else if ok && !assign(dest, p.value) {
		l.errs = append(l.errs, fmt.Errorf("%s (%s): expected %s", key, p.source, dest.Type()))
	}
}

var legacyEnvVarName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// legacyEnvVar reads the legacy variables a field lists in its legacyEnvVar tag, such as
// legacyEnvVar:"AI_GATEWAY_URL", for a plugin that read the field from them before.
// They rank as environment variables below the field's own names: they override
// the file and command-line defaults, but not GF_PLUGIN_APP_ names or cfg: properties.
func (l *loader) legacyEnvVar(key, names string, p property, ok bool) (property, bool) {
	var legacy *property
	for name := range strings.SplitSeq(names, ",") {
		name = strings.TrimSpace(name)
		if !legacyEnvVarName.MatchString(name) || strings.HasPrefix(name, env.PluginPrefix) {
			l.errs = append(l.errs, fmt.Errorf("%s: invalid legacy variable %q", key, name))
			continue
		}
		if other, taken := l.names[name]; taken {
			l.errs = append(l.errs, fmt.Errorf("%s and %s both map to %s", other, key, name))
			continue
		}
		l.names[name] = key
		if legacy != nil || ok && (p.env || p.priority == commandOverride) {
			continue
		}
		if value, present := l.lookup(name); present && value != "" {
			legacy = &property{value: value, source: name, env: true}
			l.legacy = append(l.legacy, [2]string{name, key})
		}
	}
	if legacy != nil {
		return *legacy, true
	}
	return p, ok
}

func supported(v reflect.Value) bool {
	k := v.Kind()
	return k == reflect.String || k == reflect.Bool || k >= reflect.Int && k <= reflect.Float64 ||
		v.Type() == stringsType || v.Addr().Type().Implements(textType)
}

func assign(v reflect.Value, s string) bool {
	if u, ok := reflect.TypeAssert[encoding.TextUnmarshaler](v.Addr()); ok {
		return u.UnmarshalText([]byte(s)) == nil
	}
	switch v.Type() {
	case durationType:
		d, err := time.ParseDuration(s)
		v.SetInt(int64(d))
		return err == nil
	case stringsType:
		var list []string
		if s != "" {
			for item := range strings.SplitSeq(s, ",") {
				list = append(list, strings.TrimSpace(item))
			}
		}
		v.Set(reflect.ValueOf(list))
		return true
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Bool:
		x, err := strconv.ParseBool(s)
		v.SetBool(x)
		return err == nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		x, err := strconv.ParseInt(s, 10, v.Type().Bits())
		v.SetInt(x)
		return err == nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		x, err := strconv.ParseUint(s, 10, v.Type().Bits())
		v.SetUint(x)
		return err == nil
	case reflect.Float32, reflect.Float64:
		x, err := strconv.ParseFloat(s, v.Type().Bits())
		v.SetFloat(x)
		return err == nil
	}
	return true
}
