package jennies

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"path"
	"path/filepath"
	"regexp"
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

	// OpenAPINamer will be called on each generated type's name to create an OpenAPIModelName() function
	// for the type to implement k8s.io/kube-openapi/pkg/util/OpenAPIModelNamer.
	// If nil, types will not implement OpenAPIModelNamer, which will cause problems with
	// apiservers if using the default apiserver.AppInstaller.
	// gvk.Kind may be empty when called if the custom route is a resource route without a kind.
	OpenAPINamer       func(OpenAPINamerInfo) string
	SkipImportsProcess bool
}

func (*CustomRouteGoTypesJenny) JennyName() string {
	return "CustomRouteTypes"
}

//nolint:gocognit
func (c *CustomRouteGoTypesJenny) Generate(appManifest *codegen.GroupDefinition) (codejen.Files, error) {
	files := make(codejen.Files, 0, 1)
	for _, version := range appManifest.SortedVersions() {
		for _, kind := range version.Kinds {
			var openAPINamer func(string) string
			if c.OpenAPINamer != nil {
				openAPINamer = func(name string) string {
					return c.OpenAPINamer(OpenAPINamerInfo{
						TypeName:   name,
						FullGroup:  appManifest.FullGroup,
						ShortGroup: appManifest.Group,
						Version:    version.Name,
						Kind:       kind.Kind,
					})
				}
			}
			if kind.Health != nil && kind.Health.Endpoint && kind.Health.Details.Exists() && kind.Health.Details.IncompleteKind() != cue.TopKind && kind.Codegen.Go.Enabled {
				generated, err := GoTypesFromCUE(kind.Health.Details, CUEGoConfig{PackageName: ToPackageName(version.Name), Name: "HealthCheckDetails", NamePrefix: exportField(kind.Kind)}, 0, openAPINamer)
				if err != nil {
					return nil, fmt.Errorf("health.details for %s: %w", kind.Kind, err)
				}
				files = append(files, codejen.File{Data: generated, RelativePath: filepath.Join(GetGeneratedGoTypePath(appManifest.Group, version.Name), strings.ToLower(kind.MachineName)+"_healthcheck_details_gen.go"), From: []codejen.NamedJenny{c}})
			}
			for cpath, methods := range kind.Routes {
				for method, route := range methods {
					if route.OperationID == "" {
						return nil, fmt.Errorf("missing operationId for %s %s", method, cpath)
					}
					generated, err := c.generateCustomRouteKinds(GetGeneratedGoTypePath(appManifest.Group, version.Name), ToPackageName(version.Name), strings.ToLower(kind.MachineName), route, openAPINamer)
					if err != nil {
						return nil, fmt.Errorf("failed to generate custom route types for route %s, kind %s: %w", route.OperationID, kind.Kind, err)
					}
					files = append(files, generated...)
				}
			}
		}
		var openAPINamer func(string) string
		if c.OpenAPINamer != nil {
			openAPINamer = func(name string) string {
				return c.OpenAPINamer(OpenAPINamerInfo{
					TypeName:   name,
					FullGroup:  appManifest.FullGroup,
					ShortGroup: appManifest.Group,
					Version:    version.Name,
					Kind:       "",
				})
			}
		}
		for cpath, methods := range version.Routes.Namespaced {
			for method, route := range methods {
				if route.OperationID == "" {
					return nil, fmt.Errorf("missing operationId for %s %s", method, cpath)
				}
				generated, err := c.generateCustomRouteKinds(filepath.Join(ToPackageName(appManifest.Group), ToPackageName(version.Name)), ToPackageName(version.Name), "", route, openAPINamer)
				if err != nil {
					return nil, fmt.Errorf("failed to generate custom route types for route %s, version %s: %w", route.OperationID, version.Name, err)
				}
				files = append(files, generated...)
			}
		}
		for cpath, methods := range version.Routes.Cluster {
			for method, route := range methods {
				if route.OperationID == "" {
					return nil, fmt.Errorf("missing operationId for %s %s", method, cpath)
				}
				generated, err := c.generateCustomRouteKinds(filepath.Join(ToPackageName(appManifest.Group), ToPackageName(version.Name)), ToPackageName(version.Name), "", route, openAPINamer)
				if err != nil {
					return nil, fmt.Errorf("failed to generate custom route types for route %s, version %s: %w", route.OperationID, version.Name, err)
				}
				files = append(files, generated...)
			}
		}
	}
	return files, nil
}

func (c *CustomRouteGoTypesJenny) generateCustomRouteKinds(basePath string, packageName string, filenamePrefix string, customRoute codegen.CustomRoute, openAPINamer func(string) string) (codejen.Files, error) {
	files := make(codejen.Files, 0, 1)
	if customRoute.ResponseKind == "" && !customRoute.Response.Exists() {
		return nil, errors.New("custom route response is required")
	}
	if !customRoute.ResponseMetadata.TypeMeta && (customRoute.ResponseMetadata.ListMeta || customRoute.ResponseMetadata.ObjectMeta) {
		return nil, errors.New("custom route response metadata must have TypeMeta if ListMeta or ObjectMeta are present")
	}
	if filenamePrefix != "" {
		filenamePrefix = fmt.Sprintf("%s_", filenamePrefix)
	}
	// Response. A route that returns the resource of a kind uses the kind's generated type, so it has no response type of its own.
	typeName := exportField(customRoute.OperationID)
	if customRoute.ResponseKind == "" {
		responseFiles, err := c.generateResponseTypes(customRoute, typeName, packageName, filenamePrefix, basePath, openAPINamer)
		if err != nil {
			return nil, err
		}
		files = append(files, responseFiles...)
	}

	// Request
	requestTypeName := fmt.Sprintf("%sRequest", typeName)
	requestParamsTypeName := fmt.Sprintf("%sParams", requestTypeName)

	// Request Params
	if customRoute.Request.QuerySchema().Exists() {
		requestQueryType, err := GoTypesFromCUE(customRoute.Request.QuerySchema(), CUEGoConfig{
			PackageName: packageName,
			Name:        "Params",
			NamePrefix:  requestTypeName,
		}, 0, openAPINamer)
		if err != nil {
			return nil, err
		}
		requestQueryType, err = addQueryValues(requestQueryType, requestParamsTypeName)
		if err != nil {
			return nil, err
		}
		files = append(files, codejen.File{
			Data:         requestQueryType,
			RelativePath: fmt.Sprintf(path.Join(basePath, "%s%s_request_params_types_gen.go"), filenamePrefix, strings.ToLower(customRoute.OperationID)),
			From:         []codejen.NamedJenny{c},
		})

		wrapperTypeName := fmt.Sprintf("%sObject", requestParamsTypeName)
		wrapperOpenAPIName := ""
		if openAPINamer != nil {
			wrapperOpenAPIName = openAPINamer(wrapperTypeName)
		}
		requestQueryObjectType := bytes.Buffer{}
		err = templates.WriteRuntimeObjectWrapper(templates.RuntimeObjectWrapperMetadata{
			PackageName:      packageName,
			WrapperTypeName:  wrapperTypeName,
			TypeName:         requestParamsTypeName,
			OpenAPIModelName: wrapperOpenAPIName,
		}, &requestQueryObjectType)
		if err != nil {
			return nil, err
		}
		formattedQueryObjectType, err := c.formatGoBytes(requestQueryObjectType.Bytes())
		if err != nil {
			return nil, fmt.Errorf("failed to format custom route request params object: %w", err)
		}
		files = append(files, codejen.File{
			Data:         formattedQueryObjectType,
			RelativePath: fmt.Sprintf(path.Join(basePath, "%s%s_request_params_object_gen.go"), filenamePrefix, strings.ToLower(customRoute.OperationID)),
			From:         []codejen.NamedJenny{c},
		})
	}

	// Request Body
	if customRoute.Request.Body.Exists() {
		requestBodyType, err := GoTypesFromCUE(customRoute.Request.Body, CUEGoConfig{
			PackageName: packageName,
			Name:        "Body",
			NamePrefix:  requestTypeName,
		}, 0, openAPINamer)
		if err != nil {
			return nil, err
		}
		files = append(files, codejen.File{
			Data:         requestBodyType,
			RelativePath: fmt.Sprintf(path.Join(basePath, "%s%s_request_body_types_gen.go"), filenamePrefix, strings.ToLower(customRoute.OperationID)),
			From:         []codejen.NamedJenny{c},
		})
	}
	return files, nil
}

func (c *CustomRouteGoTypesJenny) generateResponseTypes(customRoute codegen.CustomRoute, typeName, packageName, filenamePrefix, fileBasePath string, openAPINamer func(string) string) (codejen.Files, error) {
	if !customRoute.ResponseMetadata.TypeMeta && (customRoute.ResponseMetadata.ListMeta || customRoute.ResponseMetadata.ObjectMeta) {
		return nil, errors.New("TypeMeta must be true if ObjectMeta or ListMeta is true")
	}
	files := make(codejen.Files, 0, 1)
	bodyName := typeName + "Body"
	goGenTypeName := "Response"
	if customRoute.ResponseMetadata.ListMeta || customRoute.ResponseMetadata.TypeMeta || customRoute.ResponseMetadata.ObjectMeta {
		goGenTypeName = "Body"
	}
	responseTypes, err := GoTypesFromCUE(customRoute.Response, CUEGoConfig{
		PackageName:    packageName,
		Name:           goGenTypeName,
		NamePrefix:     toExportedFieldName(typeName), // TODO: not sure if we want this set
		AnyAsInterface: c.AnyAsInterface,
	}, 0, openAPINamer)
	if err != nil {
		return nil, err
	}
	typeName += "Response"
	body := ""
	if customRoute.ResponseMetadata.TypeMeta {
		body = "body_"
	}
	formattedResponseTypes, err := c.formatGoBytes(responseTypes)
	if err != nil {
		return nil, fmt.Errorf("failed to format custom route types: %w", err)
	}
	files = append(files, codejen.File{
		Data:         formattedResponseTypes,
		RelativePath: fmt.Sprintf(path.Join(fileBasePath, "%s%s_response_%stypes_gen.go"), filenamePrefix, strings.ToLower(customRoute.OperationID), body),
		From:         []codejen.NamedJenny{c},
	})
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
		formatted, err := c.formatGoBytes(buf.Bytes())
		if err != nil {
			return nil, fmt.Errorf("failed to format custom route types: %w", err)
		}
		files = append(files, codejen.File{
			Data:         formatted,
			RelativePath: fmt.Sprintf(path.Join(fileBasePath, "%s%s_response_object_types_gen.go"), strings.ToLower(filenamePrefix), strings.ToLower(customRoute.OperationID)),
			From:         []codejen.NamedJenny{c},
		})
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
