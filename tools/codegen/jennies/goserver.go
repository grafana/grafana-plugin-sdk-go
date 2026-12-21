package jennies

import (
	"bytes"
	_ "embed"
	"fmt"
	"go/format"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"cuelang.org/go/cue"
	"github.com/grafana/codejen"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/templates"
	"github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

//go:embed server.tmpl
var serverSource string

var serverTemplate = template.Must(template.New("server").Parse(serverSource))

// ServerJenny emits HTTP bindings for CUE operations that also have Go clients.
type ServerJenny struct {
	Enabled bool
}

func (*ServerJenny) JennyName() string { return "GoServer" }

type serverFile struct {
	Package                         string
	Handlers                        map[string][]serverMethod
	HasKind, HasQuery, HasNonString bool
}

type serverMethod struct {
	templates.GoClientCustomRoute
	Pattern, Parameter, Argument     string
	Query                            []queryParam
	RequiredHeaders, RequiredCookies []string
}

type queryParam struct {
	Name                    string
	Required, Array, String bool
}

func (g *ServerJenny) Generate(api *codegen.GroupDefinition) (codejen.Files, error) {
	var files codejen.Files
	var group *manifest.GroupDefinition
	for _, v := range api.SortedVersions() {
		enabled := g.Enabled
		if v.Codegen.GoServer != nil {
			enabled = *v.Codegen.GoServer
		}
		if !enabled || !v.Served {
			continue
		}
		if group == nil {
			var err error
			group, err = BuildGroupDefinition(api, false)
			if err != nil {
				return nil, err
			}
		}
		paths, problems := routes.Parse(*group, v.Name, routes.Options{})
		if len(problems) > 0 {
			return nil, problems[0]
		}
		file := serverFile{Package: ToPackageName(v.Name), Handlers: make(map[string][]serverMethod)}
		for _, path := range paths {
			if err := file.addPath(api.FullGroup, v, path); err != nil {
				return nil, fmt.Errorf("generate server for %s: %w", path.Declared, err)
			}
		}
		if len(file.Handlers) == 0 {
			continue
		}
		var buf bytes.Buffer
		if err := serverTemplate.Execute(&buf, file); err != nil {
			return nil, err
		}
		data, err := format.Source(buf.Bytes())
		if err != nil {
			return nil, fmt.Errorf("format server for %s/%s: %w", api.FullGroup, v.Name, err)
		}
		files = append(files, codejen.File{
			RelativePath: filepath.Join(GetGeneratedGoTypePath(api.Group, v.Name), "server_gen.go"),
			Data:         data, From: []codejen.NamedJenny{g},
		})
	}
	return files, nil
}

func (s *serverFile) addPath(group string, v *codegen.Version, path routes.Route) error {
	declared := v.Routes.Cluster
	prefix, parameter, argument := "", "", ""
	if path.Namespaced {
		declared = v.Routes.Namespaced
		parameter, argument = "string, ", `r.PathValue("namespace"), `
	}
	key := path.Declared
	if path.Namespaced {
		key = strings.TrimPrefix(key, "/"+routes.NamespacedPrefix)
	}
	if path.Kind != nil && declared[key] == nil {
		key = "/" + path.RequestPath()
		i := slices.IndexFunc(v.Kinds, func(k codegen.VersionedKind) bool { return k.Kind == path.KindName })
		if i < 0 || !v.Kinds[i].Codegen.Go.Enabled {
			return nil
		}
		declared = v.Kinds[i].Routes
		prefix = exportField(path.KindName)
		parameter = "resource.Identifier, "
		argument = `resource.Identifier{Name:r.PathValue("name")}, `
		if path.Namespaced {
			argument = `resource.Identifier{Namespace:r.PathValue("namespace"), Name:r.PathValue("name")}, `
		}
	}
	// Imported operations already have their own implementation.
	methods := declared[key]
	for _, verb := range slices.Sorted(maps.Keys(methods)) {
		op := methods[verb]
		if _, proxy := op.Extensions[routes.ExtensionProxy]; proxy {
			continue
		}
		info, err := getCustomRouteInfo(op, v)
		if err != nil {
			return err
		}
		info.PathParams, err = pathParams(key)
		if err != nil {
			return err
		}
		// The host renames wildcards that are not valid ServeMux identifiers.
		names := codegen.PathParameterNames(strings.TrimSuffix(path.Pattern, "{$}"))
		offset := len(names) - len(info.PathParams)
		if offset < 0 {
			return fmt.Errorf("invalid path parameters for %q", path.Pattern)
		}
		for i := range info.PathParams {
			info.PathParams[i].Key = names[offset+i]
		}
		pattern := "/apis/" + group + "/" + v.Name + "/" + path.Pattern
		if !op.AnyMethod {
			pattern = strings.ToUpper(verb) + " " + pattern
		}
		m := serverMethod{GoClientCustomRoute: info, Pattern: pattern, Parameter: parameter, Argument: argument}
		if err := m.parameters(op.Request.Parameters); err != nil {
			return err
		}
		for _, param := range m.Query {
			s.HasNonString = s.HasNonString || !param.String
		}
		s.HasQuery = s.HasQuery || len(m.Query) > 0
		s.HasKind = s.HasKind || prefix != ""
		s.Handlers[prefix] = append(s.Handlers[prefix], m)
	}
	return nil
}

func (m *serverMethod) parameters(params []codegen.CustomRouteParam) error {
	for _, p := range params {
		required := p.Required != nil && *p.Required
		switch p.In {
		case codegen.CustomRouteParamInHeader:
			if required {
				m.RequiredHeaders = append(m.RequiredHeaders, p.Name)
			}
		case codegen.CustomRouteParamInCookie:
			if required {
				m.RequiredCookies = append(m.RequiredCookies, p.Name)
			}
		case codegen.CustomRouteParamInQuery:
			q, err := serverQuery(p)
			if err != nil {
				return err
			}
			m.Query = append(m.Query, q)
		}
	}
	return nil
}

func serverQuery(p codegen.CustomRouteParam) (queryParam, error) {
	q := queryParam{Name: p.Name, Required: p.Required != nil && *p.Required}
	value := p.Schema
	if value.Exists() && value.IncompleteKind() == cue.ListKind {
		q.Array = true
		value = value.LookupPath(cue.MakePath(cue.AnyIndex))
	}
	if !value.Exists() || value.IncompleteKind() == cue.StringKind {
		q.String = true
	} else if value.IncompleteKind() & ^(cue.NumberKind|cue.BoolKind) != 0 {
		return q, fmt.Errorf("unsupported query parameter %q: %s", p.Name, value.IncompleteKind())
	}
	return q, nil
}
