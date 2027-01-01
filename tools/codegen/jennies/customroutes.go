package jennies

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"cuelang.org/go/cue"
	"golang.org/x/tools/imports"

	"github.com/grafana/codejen"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/templates"
)

type CustomRouteGoTypesJenny struct {
	// AnyAsInterface determines whether to use `interface{}` instead of `any` in generated go code.
	// If true, `interface{}` will be used instead of `any`.
	AnyAsInterface bool

	// OpenAPINamer names health details and responses with explicit metadata.
	OpenAPINamer       func(OpenAPINamerInfo) string
	SkipImportsProcess bool
	// PackagePath returns the import path of a version's generated package. A version whose Go types
	// are in another package gets aliases of its routes' types.
	PackagePath func(shortGroup, version string) string
}

// RouteTypeNames returns the Go types of a route's query parameters, request body and response.
func RouteTypeNames(operationID string) (params, body, response string) {
	name := toExportedFieldName(operationID)
	return name + "RequestParams", name + "RequestBody", name + "Response"
}

func (*CustomRouteGoTypesJenny) JennyName() string {
	return "CustomRouteTypes"
}

func (c *CustomRouteGoTypesJenny) Generate(group *codegen.GroupDefinition) (codejen.Files, error) {
	var files codejen.Files
	for _, version := range group.SortedVersions() {
		pkg := ToPackageName(version.Name)
		dir := GetGeneratedGoTypePath(group.Group, version.Name)
		var parts [][]byte
		namer := func(kind string) func(string) string {
			if c.OpenAPINamer == nil {
				return nil
			}
			return func(name string) string {
				return c.OpenAPINamer(OpenAPINamerInfo{TypeName: name, FullGroup: group.FullGroup, ShortGroup: group.Group, Version: version.Name, Kind: kind})
			}
		}
		aliases := ""
		if version.GoPackage != nil && (c.PackagePath == nil || version.GoPackageAt(c.PackagePath(group.Group, version.Name)) == nil) {
			aliases = version.GoPackage.Path
		}
		add := func(routes map[string]map[string]codegen.CustomRoute, kind string) error {
			for _, path := range slices.Sorted(maps.Keys(routes)) {
				for _, method := range slices.Sorted(maps.Keys(routes[path])) {
					route := routes[path][method]
					if route.OperationID == "" {
						return fmt.Errorf("missing operationId for %s %s", method, path)
					}
					generated, err := c.generateCustomRouteKinds(pkg, route, namer(kind))
					if err != nil {
						return fmt.Errorf("route %s in %s: %w", route.OperationID, version.Name, err)
					}
					parts = append(parts, generated...)
					if aliases != "" {
						parts = append(parts, routeAliases(pkg, aliases, route)...)
					}
				}
			}
			return nil
		}
		for _, kind := range version.Kinds {
			if kind.Health != nil && kind.Health.Details.Exists() && kind.Health.Details.IncompleteKind() != cue.TopKind && kind.Codegen.Go.Enabled {
				generated, err := GoTypesFromCUE(kind.Health.Details, CUEGoConfig{PackageName: ToPackageName(version.Name), Name: "HealthCheckDetails", NamePrefix: exportField(kind.Kind)}, 0, namer(kind.Kind))
				if err != nil {
					return nil, fmt.Errorf("health.details for %s: %w", kind.Kind, err)
				}
				files = append(files, codejen.File{Data: generated, RelativePath: filepath.Join(dir, strings.ToLower(kind.MachineName)+"_healthcheck_details_gen.go"), From: []codejen.NamedJenny{c}})
			}
			if err := add(kind.Routes, kind.Kind); err != nil {
				return nil, err
			}
		}
		if err := add(version.Routes.Namespaced, ""); err != nil {
			return nil, err
		}
		if err := add(version.Routes.Cluster, ""); err != nil {
			return nil, err
		}
		if len(parts) > 0 {
			src, err := c.routeFile(pkg, parts)
			if err != nil {
				return nil, fmt.Errorf("route types for %s: %w", version.Name, err)
			}
			files = append(files, codejen.File{Data: src, RelativePath: filepath.Join(dir, "routes_gen.go"), From: []codejen.NamedJenny{c}})
		}
	}
	return files, nil
}

// routeAliases declares the route's types that are in another package.
func routeAliases(pkg, typesPackage string, route codegen.CustomRoute) [][]byte {
	params, body, response := RouteTypeNames(route.OperationID)
	var out [][]byte
	for _, t := range []struct {
		name string
		t    *codegen.GoPayload
	}{{params, route.Go.Params}, {body, route.Go.Body}, {response, route.Go.Response}} {
		if t.t != nil {
			out = append(out, fmt.Appendf(nil, "package %s\n\nimport types %q\n\ntype %[3]s = types.%[3]s\n", pkg, typesPackage, t.name))
		}
	}
	return out
}

func (c *CustomRouteGoTypesJenny) generateCustomRouteKinds(packageName string, customRoute codegen.CustomRoute, openAPINamer func(string) string) ([][]byte, error) {
	var files [][]byte
	if customRoute.ResponseKind == "" && customRoute.Go.Response == nil && !customRoute.Response.Exists() {
		return nil, errors.New("custom route response is required")
	}
	if !customRoute.ResponseMetadata.TypeMeta && (customRoute.ResponseMetadata.ListMeta || customRoute.ResponseMetadata.ObjectMeta) {
		return nil, errors.New("custom route response metadata must have TypeMeta if ListMeta or ObjectMeta are present")
	}
	// Response. A route that returns the resource of a kind uses the kind's type, and the author declares the types in Go.
	typeName := exportField(customRoute.OperationID)
	if customRoute.ResponseKind == "" && customRoute.Go.Response == nil {
		responseFiles, err := c.generateResponseTypes(customRoute, typeName, packageName, openAPINamer)
		if err != nil {
			return nil, err
		}
		files = append(files, responseFiles...)
	}

	// Request
	requestTypeName := fmt.Sprintf("%sRequest", typeName)
	requestParamsTypeName := fmt.Sprintf("%sParams", requestTypeName)

	// Request Params
	if customRoute.Go.Params == nil && customRoute.Request.QuerySchema().Exists() {
		requestQueryType, err := GoTypesFromCUE(customRoute.Request.QuerySchema(), CUEGoConfig{
			PackageName: packageName,
			Name:        "Params",
			NamePrefix:  requestTypeName,
		}, 0, nil)
		if err != nil {
			return nil, err
		}
		requestQueryType, err = addQueryValues(requestQueryType, requestParamsTypeName)
		if err != nil {
			return nil, err
		}
		files = append(files, requestQueryType)
	}

	// Request Body
	if customRoute.Request.Body.Exists() {
		requestBodyType, err := GoTypesFromCUE(customRoute.Request.Body, CUEGoConfig{
			PackageName: packageName,
			Name:        "Body",
			NamePrefix:  requestTypeName,
		}, 0, nil)
		if err != nil {
			return nil, err
		}
		files = append(files, requestBodyType)
	}
	return files, nil
}

func (c *CustomRouteGoTypesJenny) generateResponseTypes(customRoute codegen.CustomRoute, typeName, packageName string, openAPINamer func(string) string) ([][]byte, error) {
	var files [][]byte
	bodyName := typeName + "Body"
	goGenTypeName := "Response"
	if customRoute.ResponseMetadata.TypeMeta {
		goGenTypeName = "Body"
	} else {
		openAPINamer = nil
	}
	responseTypes, err := GoTypesFromCUE(customRoute.Response, CUEGoConfig{
		PackageName:    packageName,
		Name:           goGenTypeName,
		NamePrefix:     toExportedFieldName(typeName),
		AnyAsInterface: c.AnyAsInterface,
	}, 0, openAPINamer)
	if err != nil {
		return nil, err
	}
	typeName += "Response"
	files = append(files, responseTypes)
	if customRoute.ResponseMetadata.TypeMeta {
		wrapperOpenAPIName := ""
		if openAPINamer != nil {
			wrapperOpenAPIName = openAPINamer(typeName)
		}
		buf := bytes.Buffer{}
		err = templates.WriteRuntimeObjectWrapper(templates.RuntimeObjectWrapperMetadata{
			PackageName:            packageName,
			TypeName:               toExportedFieldName(bodyName),
			WrapperTypeName:        typeName,
			HasObjectMeta:          customRoute.ResponseMetadata.ObjectMeta,
			HasListMeta:            customRoute.ResponseMetadata.ListMeta,
			OpenAPIModelName:       wrapperOpenAPIName,
			AddDeepCopyForTypeName: true,
		}, &buf)
		if err != nil {
			return nil, fmt.Errorf("failed to write runtime.Object for custom route types: %w", err)
		}
		files = append(files, buf.Bytes())
	}
	return files, nil
}

func toExportedFieldName(name string) string {
	sanitized := regexp.MustCompile("[^A-Za-z0-9_]").ReplaceAllString(name, "")
	if len(sanitized) > 1 {
		return strings.ToUpper(sanitized[:1]) + sanitized[1:]
	}
	return strings.ToUpper(sanitized)
}

func (c *CustomRouteGoTypesJenny) formatGoBytes(b []byte) ([]byte, error) {
	formatted, err := format.Source(b)
	if err != nil {
		return nil, err
	}

	if !c.SkipImportsProcess {
		formatted, err = imports.Process("", formatted, &imports.Options{
			Comments: true,
		})
		if err != nil {
			return nil, err
		}
	}
	return formatted, nil
}
