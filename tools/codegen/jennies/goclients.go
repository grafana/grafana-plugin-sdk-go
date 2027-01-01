package jennies

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"path/filepath"
	"slices"

	"github.com/grafana/codejen"
	"golang.org/x/tools/imports"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/templates"
)

type ClientJenny struct {
	SkipImportsProcess bool
}

func (*ClientJenny) JennyName() string {
	return "ClientJenny"
}

func (r *ClientJenny) Generate(appManifest *codegen.GroupDefinition) (codejen.Files, error) {
	files := make(codejen.Files, 0, 1)

	groupVersionFiles, err := r.generateCustomRouteClients(appManifest)
	if err != nil {
		return nil, err
	}
	files = append(files, groupVersionFiles...)

	resourceFiles, err := r.generateResourceClients(appManifest)
	if err != nil {
		return nil, err
	}
	files = append(files, resourceFiles...)

	return files, nil
}

func (r *ClientJenny) generateResourceClients(appManifest *codegen.GroupDefinition) (codejen.Files, error) {
	files := make(codejen.Files, 0, 1)
	for version, kind := range codegen.VersionedKinds(appManifest) {
		if !kind.Codegen.Go.Enabled {
			continue
		}
		prefix := exportField(kind.Kind)
		paths := make(map[string]string)
		subresources := make([]templates.GoResourceClientSubresource, 0)
		it, err := kind.Schema.Fields()
		if err != nil {
			return nil, err
		}
		for it.Next() {
			sr := it.Selector().String()
			if sr == "metadata" || sr == "spec" { //nolint:goconst
				continue
			}
			subresource := templates.GoResourceClientSubresource{
				FieldName:   exportField(sr),
				Subresource: sr,
				TypeName:    prefix + exportField(sr),
			}
			if kind.Go != nil {
				field, _ := kind.Go.Field(sr)
				subresource.FieldName, subresource.TypeName = field.Name, fieldType(field, paths)
			}
			subresources = append(subresources, subresource)
		}
		md := templates.GoResourceClientMetadata{
			PackageName:  ToPackageName(version.Name),
			KindName:     exportField(kind.Kind),
			KindPrefix:   prefix,
			Subresources: subresources,
			Imports:      paths,
			GoTypes:      version.GoTypes != nil,
		}

		md.CustomRoutes, err = getCustomRoutes(kind.Routes, version)
		if err != nil {
			return nil, fmt.Errorf("getting custom routes for kind %s: %w", kind.Kind, err)
		}
		b := bytes.Buffer{}
		err = templates.WriteGoResourceClient(md, &b)
		if err != nil {
			return nil, err
		}
		formatted, err := format.Source(b.Bytes())
		if err != nil {
			return nil, err
		}
		if !r.SkipImportsProcess {
			formatted, err = imports.Process("", formatted, &imports.Options{
				Comments: true,
			})
			if err != nil {
				return nil, err
			}
		}
		files = append(files, codejen.File{
			RelativePath: filepath.Join(GetGeneratedGoTypePath(appManifest.Group, version.Name), fmt.Sprintf("%s_client_gen.go", kind.MachineName)),
			Data:         formatted,
			From:         []codejen.NamedJenny{r},
		})
	}
	return files, nil
}

func (r *ClientJenny) generateCustomRouteClients(appManifest *codegen.GroupDefinition) (codejen.Files, error) {
	files := make(codejen.Files, 0, 1)
	for _, version := range appManifest.SortedVersions() {
		md := templates.GoCustomRouteClientMetadata{
			PackageName: ToPackageName(version.Name),
			Group:       appManifest.FullGroup,
			GoTypes:     version.GoTypes != nil,
			Version:     version.Name,
		}

		var err error
		md.NamespacedRoutes, err = getCustomRoutes(version.Routes.Namespaced, version)
		if err != nil {
			return nil, err
		}

		md.ClusterRoutes, err = getCustomRoutes(version.Routes.Cluster, version)
		if err != nil {
			return nil, err
		}

		if len(md.NamespacedRoutes) == 0 && len(md.ClusterRoutes) == 0 {
			continue
		}

		b := bytes.Buffer{}
		err = templates.WriteGoCustomRouteClient(md, &b)
		if err != nil {
			return nil, err
		}
		formatted, err := format.Source(b.Bytes())
		if err != nil {
			return nil, err
		}
		if !r.SkipImportsProcess {
			formatted, err = imports.Process("", formatted, &imports.Options{
				Comments: true,
			})
			if err != nil {
				return nil, err
			}
		}
		files = append(files, codejen.File{
			RelativePath: filepath.Join(ToPackageName(appManifest.Group), ToPackageName(version.Name), "client_gen.go"),
			Data:         formatted,
			From:         []codejen.NamedJenny{r},
		})
	}
	return files, nil
}

// responseType resolves route responses within the version's Go package.
func responseType(version *codegen.Version, route codegen.CustomRoute) (string, error) {
	if route.ResponseKind == "" {
		return toExportedFieldName(route.OperationID) + "Response", nil
	}
	i := slices.IndexFunc(version.Kinds, func(k codegen.VersionedKind) bool { return k.Kind == route.ResponseKind })
	if i < 0 {
		return "", fmt.Errorf("custom route %s returns kind %s, which is not a kind of version %s", route.OperationID, route.ResponseKind, version.Name)
	}
	kind := version.Kinds[i]
	if !kind.Codegen.Go.Enabled {
		return "", fmt.Errorf("custom route %s returns kind %s, which does not generate Go code", route.OperationID, route.ResponseKind)
	}
	return exportField(route.ResponseKind), nil
}

func getCustomRouteInfo(customRoute codegen.CustomRoute, version *codegen.Version) (templates.GoClientCustomRoute, error) {
	respType, err := responseType(version, customRoute)
	if err != nil {
		return templates.GoClientCustomRoute{}, err
	}
	md := templates.GoClientCustomRoute{
		TypeName:     toExportedFieldName(customRoute.OperationID),
		ResponseType: respType,
		HasParams:    customRoute.Request.QuerySchema().Exists(),
		HasBody:      customRoute.Request.Body.Exists() || customRoute.Go.Body != nil,
		GoParams:     customRoute.Go.Params != nil,
	}
	return md, nil
}

// pathParams are the parameters in a route path, each with the field of <Route>RequestPath that
// holds it.
func pathParams(routePath string) ([]templates.GoCustomRouteParamValues, error) {
	var params []templates.GoCustomRouteParamValues
	fields := map[string]string{}
	for _, name := range codegen.PathParameterNames(routePath) {
		field := toExportedFieldName(name)
		if field == "" {
			return nil, fmt.Errorf("path parameter %q of %s has no characters a Go field name can use", name, routePath)
		}
		if other, ok := fields[field]; ok {
			return nil, fmt.Errorf("path parameters %q and %q of %s are both held by the Go field %s", other, name, routePath, field)
		}
		fields[field] = name
		params = append(params, templates.GoCustomRouteParamValues{Key: name, FieldName: field})
	}
	return params, nil
}

func getCustomRoutes(routeMap map[string]map[string]codegen.CustomRoute, version *codegen.Version) ([]templates.GoClientCustomRoute, error) {
	var errs error
	routes := make([]templates.GoClientCustomRoute, 0)
	for cpath, methods := range routeMap {
		for method, route := range methods {
			if route.OperationID == "" {
				return nil, fmt.Errorf("missing operationId for %s %s", method, cpath)
			}
			crmd, err := getCustomRouteInfo(route, version)
			if err != nil {
				errs = errors.Join(errs, err)
				continue
			}
			crmd.Path = cpath
			crmd.Method = method
			if crmd.PathParams, err = pathParams(cpath); err != nil {
				errs = errors.Join(errs, err)
				continue
			}
			routes = append(routes, crmd)
		}
	}
	return routes, errs
}
