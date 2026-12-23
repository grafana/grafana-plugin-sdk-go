package plugincompat

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/pluginjson"
	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

// ValidatePluginJSON checks that the manifest retains the app or data source plugin identity,
// IAM grants and routes declared in plugin.json. Additional APIs and routes are
// allowed, provided they do not change how legacy requests are forwarded.
// It does not modify the manifest or derive a replacement.
func ValidatePluginJSON(m sdkmanifest.PluginManifest, r io.Reader) error {
	legacy, err := pluginjson.Read(r)
	if err != nil {
		return err
	}
	object, err := objectFor(legacy.Type)
	if err != nil {
		return err
	}
	if err := m.Validate(); err != nil {
		return err
	}
	var errs []error
	if legacy.Backend && !m.Server {
		errs = append(errs, errors.New("plugin.json backend requires manifest.server to be true"))
	}
	for _, field := range []struct{ name, want, got string }{
		{"id", legacy.ID, m.ID}, {"name", legacy.Name, m.Title}, {"info.description", legacy.Info.Description, m.Description}, {"info.version", legacy.Info.Version, m.Version},
	} {
		if field.want != "" && field.want != field.got {
			errs = append(errs, fmt.Errorf("plugin.json %s: want %q, got %q", field.name, field.want, field.got))
		}
	}
	if legacy.IAM != nil {
		for _, p := range legacy.IAM.Permissions {
			if !slices.Contains(m.Access.Permissions, sdkmanifest.Permission{Action: p.Action, Scope: p.Scope}) {
				errs = append(errs, fmt.Errorf("plugin.json iam: missing action %q scope %q", p.Action, p.Scope))
			}
		}
	}
	var group sdkmanifest.GroupDefinition
	var version *sdkmanifest.VersionDefinition
	for _, api := range m.APIs {
		if api.Group != object.group(legacy.ID) {
			continue
		}
		for _, v := range api.Versions {
			if v.Name == "v0alpha1" && v.Served {
				copy := v
				version = &copy
				group = api
				break
			}
		}
	}
	if version == nil {
		return errors.Join(append(errs, fmt.Errorf("plugin.json settings API requires a served v0alpha1 version in group %s", object.group(legacy.ID)))...)
	}
	if object.kind == dataSourceObject.kind {
		kind := group.Kinds["DataSource"]
		if _, ok := kind.Versions[version.Name]; !ok || kind.Resource != "datasources" || kind.ClusterScoped != nil {
			errs = append(errs, errors.New("plugin.json data source API requires namespaced datasources/DataSource"))
		}
	} else {
		kind := group.Kinds["Settings"]
		if _, ok := kind.Versions[version.Name]; !ok || kind.Resource != "app" || kind.ClusterScoped != nil || !kind.HasFixedName("instance") {
			errs = append(errs, errors.New("plugin.json settings API requires namespaced app/Settings with fixed name instance"))
		}
	}
	expectedPaths, err := legacyRoutes(legacy, object, nil)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	expected := *version
	expected.OpenAPI.Paths = expectedPaths
	want, problems := object.parse(expected)
	for _, p := range problems {
		errs = append(errs, p)
	}
	got, problems := routes.Parse(group, version.Name, routes.Options{})
	for _, p := range problems {
		errs = append(errs, p)
	}
	if len(problems) > 0 {
		return errors.Join(errs...)
	}
	return errors.Join(append(errs, validatePluginJSONRoutes(want, got))...)
}

func validatePluginJSONRoutes(want, got []routes.Route) error {
	var errs []error
	for _, required := range want {
		requiredOps := routes.Operations(&required.Operations)
		if requiredOps[http.MethodHead] == nil && requiredOps[http.MethodGet] != nil {
			requiredOps[http.MethodHead] = requiredOps[http.MethodGet]
		}
		for method, op := range requiredOps {
			covered := false
			for _, actual := range got {
				actualOps := routes.Operations(&actual.Operations)
				candidate := actualOps[method]
				actualMethod := method
				if candidate == nil && method == http.MethodHead {
					candidate = actualOps[http.MethodGet]
					actualMethod = http.MethodGet
				}
				if candidate == nil {
					continue
				}
				sameShape := routeShape(required.Pattern) == routeShape(actual.Pattern)
				if sameShape {
					covered = true
				}
				// Any added route intersecting a legacy route must preserve its target,
				// access checks and whether it forwards a wildcard suffix.
				known := slices.ContainsFunc(want, func(baseline routes.Route) bool {
					ops := routes.Operations(&baseline.Operations)
					return routeShape(baseline.Pattern) == routeShape(actual.Pattern) && (ops[method] != nil || method == http.MethodHead && ops[http.MethodGet] != nil)
				})
				if !sameShape && (known || !routePatternsOverlap(required.Pattern, actual.Pattern)) {
					continue
				}
				wantTarget, _, wantErr := routes.ProxyTargetFromOperation(op)
				gotTarget, _, gotErr := routes.ProxyTargetFromOperation(candidate)
				a, _ := json.Marshal(wantTarget, json.Deterministic(true))
				b, _ := json.Marshal(gotTarget, json.Deterministic(true))
				sameSuffix := wantTarget == nil || routeShape(required.Pattern) == routeShape(actual.Pattern) ||
					(!strings.HasSuffix(required.Pattern, "...}") && !strings.HasSuffix(actual.Pattern, "...}"))
				if wantErr != nil || gotErr != nil || !bytes.Equal(a, b) || !sameSuffix ||
					!reflect.DeepEqual(required.Authz[method], actual.Authz[actualMethod]) {
					errs = append(errs, fmt.Errorf("plugin.json route %s %s conflicts with manifest route %s", method, required.Declared, actual.Declared))
				}
			}
			if !covered {
				errs = append(errs, fmt.Errorf("plugin.json route %s %s is missing from manifest", method, required.Declared))
			}
		}
	}
	return errors.Join(errs...)
}

func routeShape(pattern string) string {
	parts := strings.Split(pattern, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "{") && part != "{$}" {
			if strings.HasSuffix(part, "...}") || strings.HasSuffix(part, ":*}") {
				parts[i] = "{...}"
			} else {
				parts[i] = "{}"
			}
		} else if part != "{$}" {
			// ServeMux compares decoded literal segments. Re-escape each
			// segment so encoded slashes remain a single segment.
			if literal, err := url.PathUnescape(part); err == nil {
				parts[i] = url.PathEscape(literal)
			}
		}
	}
	return strings.Join(parts, "/")
}

func routePatternsOverlap(a, b string) bool {
	left, right := strings.Split(routeShape(a), "/"), strings.Split(routeShape(b), "/")
	for i := 0; i < max(len(left), len(right)); i++ {
		if (i < len(left) && left[i] == "{...}") || (i < len(right) && right[i] == "{...}") {
			return true
		}
		if i >= len(left) || i >= len(right) {
			return false
		}
		if left[i] != right[i] && left[i] != "{}" && right[i] != "{}" {
			return false
		}
	}
	return true
}
