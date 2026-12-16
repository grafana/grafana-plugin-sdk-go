// App settings OpenAPI contracts follow grafana/grafana appsettings.
// Copyright Grafana Labs. Licensed under the Apache License, Version 2.0.
package openapi

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kube-openapi/pkg/spec3"
	"k8s.io/kube-openapi/pkg/validation/spec"
)

const settingsModel = "com.github.grafana.grafana.pkg.apis.appplugin.v0alpha1.Settings"

func isAppSettings(kind app.ManifestVersionKind) bool {
	return kind.Resource == "app" && kind.Kind == "Settings"
}

// addAppSettings uses Grafana's singleton contract, replacing its open spec with
// the manifest's settings schema. The API version belongs to the manifest; the
// model names remain Grafana's so existing clients see the same built-in types.
func addAppSettings(doc *spec3.OpenAPI, root, group, version string, kind app.ManifestVersionKind) error {
	raw, err := servedContracts.ReadFile("contracts/app-settings.json")
	if err != nil {
		return err
	}
	// Substitute only host-owned contract values, before inserting plugin schemas.
	raw = []byte(strings.NewReplacer(
		"/apis/test-app-with-backend/v0alpha1", root,
		"test-app-with-backend/v0alpha1", group+"/"+version,
		`"group": "test-app-with-backend"`, `"group": "`+group+`"`,
		`"version": "v0alpha1"`, `"version": "`+version+`"`,
	).Replace(string(raw)))
	var contract routeContract
	if err := json.Unmarshal(raw, &contract); err != nil {
		return err
	}
	if kind.Schema != nil {
		name := group + "." + version + ".Settings"
		defs, err := KubeDefinitions(kind.Schema, schema.GroupVersionKind{Group: group, Version: version, Kind: kind.Kind}, func(name string) spec.Ref {
			return spec.MustCreateRef("#/components/schemas/" + name)
		}, group+"."+version, kind.SecureValues...)
		if err != nil {
			return fmt.Errorf("app settings: %w", err)
		}
		settings := defs[name].Schema
		settingsSpec, ok := settings.Properties["spec"]
		if !ok {
			return fmt.Errorf("app settings schema requires a spec property")
		}
		contract.Schemas["SettingsSpec"] = &settingsSpec
		source := map[string]*spec.Schema{}
		for n, def := range defs {
			s := def.Schema
			source[n] = &s
		}
		source[name] = spec.RefSchema("#/components/schemas/" + settingsModel)
		source[name+"List"] = spec.RefSchema("#/components/schemas/" + settingsModel + "List")
		if err := addReferencedSchemas(settingsSpec, source, contract.Schemas); err != nil {
			return err
		}
		// A generic empty example is misleading when spec has required fields.
		contract.Schemas[settingsModel].Example = nil
	}
	if len(kind.SecureValues) > 0 {
		contract.Schemas[settingsModel].Properties["secure"] = app.SecureValuesOpenAPISchema(kind.SecureValues)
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
