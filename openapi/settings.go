// App settings OpenAPI contracts follow grafana/grafana appsettings.
// Copyright Grafana Labs. Licensed under the Apache License, Version 2.0.
package openapi

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"strings"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

const settingsModel = "com.github.grafana.grafana.pkg.apis.appplugin.v0alpha1.Settings"

const dataSourceModel = "com.github.grafana.grafana.pkg.apis.datasource.v0alpha1.DataSource"

func isDataSource(kindName string, kind sdkmanifest.KindDefinition) bool {
	return kind.Resource == "datasources" && kindName == "DataSource"
}

func isPluginSettings(kindName string, kind sdkmanifest.KindDefinition) bool {
	return isAppSettings(kindName, kind) || isDataSource(kindName, kind)
}

func isAppSettings(kindName string, kind sdkmanifest.KindDefinition) bool {
	return kind.Resource == "app" && kindName == "Settings"
}

// App plugins supply the entire settings spec. DataSource plugins supply only
// spec.jsonData. Grafana owns the surrounding schema in each contract.
func addPluginSettings(doc *spec3.OpenAPI, root string, gvk schema.GroupVersionKind, kind sdkmanifest.KindDefinition) error {
	group, version := gvk.Group, gvk.Version
	entry := kind.Versions[version]

	contractFile, templateGroup, model, specName := "app-settings.json", "test-app-with-backend", settingsModel, "SettingsSpec"
	if isDataSource(gvk.Kind, kind) {
		contractFile, templateGroup, model, specName = "datasource-settings.json", "grafana-testdata-datasource.datasource.grafana.app", dataSourceModel, "DataSourceSpec"
	}
	raw, err := servedContracts.ReadFile("contracts/" + contractFile)
	if err != nil {
		return err
	}
	// Substitute only host-owned contract values, before inserting plugin schemas.
	raw = []byte(strings.NewReplacer(
		"/apis/"+templateGroup+"/v0alpha1", root,
		templateGroup+"/v0alpha1", group+"/"+version,
		`"group": "`+templateGroup+`"`, `"group": "`+group+`"`,
		`"version": "v0alpha1"`, `"version": "`+version+`"`,
	).Replace(string(raw)))
	var contract routeContract
	if err := json.Unmarshal(raw, &contract); err != nil {
		return err
	}
	// A nil or empty schema is the default: the contract's settings model stays as it is.
	if entry.Schema != nil && len(*entry.Schema) > 0 {
		name := group + "." + version + "." + gvk.Kind
		defs, err := KubeDefinitions(entry.Schema, gvk, func(name string) spec.Ref {
			return spec.MustCreateRef("#/components/schemas/" + name)
		}, group+"."+version, entry.SecureValues...)
		if err != nil {
			return fmt.Errorf("plugin settings: %w", err)
		}
		settings := defs[name].Schema
		settingsSpec, ok := settings.Properties["spec"]
		if !ok {
			return fmt.Errorf("plugin settings schema requires a spec property")
		}
		if isDataSource(gvk.Kind, kind) {
			// Generated manifests reference a separate spec component. Handwritten
			// manifests can also declare the spec inline.
			if ref := settingsSpec.Ref.String(); ref != "" {
				def, ok := defs[strings.TrimPrefix(ref, "#/components/schemas/")]
				if !ok {
					return fmt.Errorf("DataSource spec references unknown schema %q", ref)
				}
				settingsSpec = def.Schema
			}
			shared := contract.Schemas[specName]
			if jsonData, ok := settingsSpec.Properties["jsonData"]; ok {
				shared.Properties["jsonData"] = jsonData
			}
		} else {
			contract.Schemas[specName] = &settingsSpec
		}
		source := map[string]*spec.Schema{}
		for n, def := range defs {
			s := def.Schema
			source[n] = &s
		}
		source[name] = spec.RefSchema("#/components/schemas/" + model)
		source[name+"List"] = spec.RefSchema("#/components/schemas/" + model + "List")
		if err := addReferencedSchemas(contract.Schemas[specName], source, contract.Schemas); err != nil {
			return err
		}
		// A generic empty example is misleading when spec has required fields.
		contract.Schemas[model].Example = nil
	}
	if len(entry.SecureValues) > 0 {
		contract.Schemas[model].Properties["secure"] = sdkmanifest.SecureValuesOpenAPISchema(entry.SecureValues)
	}
	if isDataSource(gvk.Kind, kind) && (entry.Query == nil || (entry.Query.Endpoint != nil && !*entry.Query.Endpoint)) {
		delete(contract.Paths, root+resourcePath(kind)+"/{name}/query")
	}
	maps.Copy(doc.Paths.Paths, contract.Paths)
	maps.Copy(doc.Components.Schemas, contract.Schemas)
	return nil
}

func withoutNameParameter(params []*spec3.Parameter) []*spec3.Parameter {
	out := params[:0]
	for _, p := range params {
		if p.Name != "name" || p.In != "path" {
			out = append(out, p)
		}
	}
	return out
}

// A legacy route may declare parameters only in its path template.
func addSettingsPathParameters(path string, props *spec3.PathProps) {
	declared := map[string]bool{"namespace": true}
	record := func(params []*spec3.Parameter) {
		for _, p := range params {
			if p != nil && p.In == "path" {
				declared[p.Name] = true
			}
		}
	}
	record(props.Parameters)
	for _, op := range routes.Operations(props) {
		record(op.Parameters)
	}
	for segment := range strings.SplitSeq(path, "/") {
		if !strings.HasPrefix(segment, "{") || !strings.HasSuffix(segment, "}") {
			continue
		}
		name := segment[1 : len(segment)-1]
		if !declared[name] {
			props.Parameters = append(props.Parameters, &spec3.Parameter{Name: name, In: "path", Required: true, Schema: spec.StringProperty()})
			declared[name] = true
		}
	}
}
