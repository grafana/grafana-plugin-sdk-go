package cuekind

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/ast"
	kversion "k8s.io/apimachinery/pkg/version"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

const DefaultManifestSelector = "plugin"

type Parser struct {
	// GoRestful supplies OpenAPI for a local Go package. Parsing alone never runs Go code.
	GoRestful func(pkg, group, version string) ([]byte, error)
	// GoTypes reads kinds from a local Go package.
	GoTypes func(pkg string, kinds []string) (map[string]*codegen.GoType, error)
	// GoGenPath is the local directory generate writes Go packages to, which goTypes: true refers to.
	GoGenPath         string
	root              cue.Value
	groupDef          cue.Value
	pluginManifestDef cue.Value
	files             fs.FS
}

// NewParser creates a parser for the provided CUE source.
func NewParser(c *Cue) (*Parser, error) {
	groupDef := c.Defs.LookupPath(cue.ParsePath("GroupDefinition"))
	if err := groupDef.Err(); err != nil {
		return nil, fmt.Errorf("could not load GroupDefinition: %w", err)
	}

	return &Parser{
		root:              c.Root,
		groupDef:          groupDef,
		pluginManifestDef: c.Defs.LookupPath(cue.MakePath(cue.Str("PluginManifest"))),
		files:             c.files,
	}, nil
}

func (p *Parser) parseAPI(val cue.Value) (*codegen.GroupDefinition, error) {
	if err := validateCUEFields(val); err != nil {
		return nil, err
	}
	for _, field := range []string{"operator", "operatorURL", "dryRunKinds"} {
		if val.LookupPath(cue.MakePath(cue.Str(field))).Exists() {
			return nil, fmt.Errorf("%s is not supported; plugins use gRPC handlers", field)
		}
	}
	for _, field := range []string{"roles", "roleBindings", "extraPermissions"} {
		if val.LookupPath(cue.MakePath(cue.Str(field))).Exists() {
			return nil, fmt.Errorf("move %s to the plugin root", field)
		}
	}

	inCUE := kindsWithSchema(val)
	val = val.Unify(p.groupDef)
	if val.Err() != nil {
		return nil, val.Err()
	}
	manifest := &codegen.GroupDefinition{}
	if err := val.Decode(manifest); err != nil {
		return nil, err
	}
	// CUE uses the API group throughout. Only Go package paths need a short name.
	manifest.FullGroup = manifest.Group
	name := strings.TrimSuffix(strings.TrimSuffix(manifest.Group, ".ext.grafana.app"), ".ext.grafana.com")
	manifest.Group = strings.NewReplacer(".", "", "-", "").Replace(strings.TrimSuffix(name, ".grafana.app"))
	if len(manifest.Versions) == 0 {
		return nil, errors.New("API requires at least one concrete version")
	}
	if manifest.PreferredVersion == "" {
		for name, version := range manifest.Versions {
			if version.Served && (manifest.PreferredVersion == "" || kversion.CompareKubeAwareVersionStrings(name, manifest.PreferredVersion) > 0) {
				manifest.PreferredVersion = name
			}
		}
	}
	if err := attachKindSettings(val.LookupPath(cue.MakePath(cue.Str("kinds"))), manifest); err != nil {
		return nil, err
	}
	for _, version := range manifest.Versions {
		for _, kind := range version.Kinds {
			if kind.Kind == "DataSource" {
				if kind.Resource != "datasources" {
					return nil, fmt.Errorf("DataSource resource must be %q, got %q", "datasources", kind.Resource)
				}
				if kind.ClusterScoped != nil {
					return nil, fmt.Errorf("DataSource must be namespaced")
				}
			}
			if kind.Kind == "Settings" && kind.Resource == "app" && kind.ClusterScoped != nil {
				return nil, fmt.Errorf("kind Settings with resource app must be namespaced")
			}
		}
	}
	if err := p.loadGoTypes(manifest, inCUE); err != nil {
		return nil, err
	}
	if err := manifest.ResolveAnyMethodRoutes(); err != nil {
		return nil, err
	}
	if err := manifest.ResolveRouteIDs(); err != nil {
		return nil, err
	}
	if err := manifest.ValidateRouteParams(); err != nil {
		return nil, err
	}
	if err := manifest.ValidateRouteResponseKinds(); err != nil {
		return nil, err
	}
	if err := p.loadManifestOpenAPI(manifest); err != nil {
		return nil, err
	}

	return manifest, nil
}

// validateCUEFields checks plugin declarations before schema unification.
func validateCUEFields(api cue.Value) error {
	if api.LookupPath(cue.MakePath(cue.Str("embed"))).Exists() {
		return fmt.Errorf("move group embed to kinds.<Kind>.capabilities.embed")
	}
	checkRoutes := func(routes cue.Value) error {
		paths, _ := routes.Fields()
		for paths != nil && paths.Next() {
			methods, _ := paths.Value().Fields()
			for methods != nil && methods.Next() {
				name := methods.Value().LookupPath(cue.MakePath(cue.Str("name")))
				if query := methods.Value().LookupPath(cue.ParsePath("request.query")); query.Exists() {
					return fmt.Errorf("%s: use request.parameters with in: \"query\"", query.Path())
				}
				if name.Exists() {
					return fmt.Errorf("%s: route name is not supported; use operationId", name.Path())
				}
			}
		}
		return nil
	}
	versions, _ := api.LookupPath(cue.MakePath(cue.Str("versions"))).Fields()
	for versions != nil && versions.Next() {
		version := versions.Value()
		if old := version.LookupPath(cue.MakePath(cue.Str("preferred"))); old.Exists() {
			return fmt.Errorf("%s: remove preferred and set preferredVersion on the API group", old.Path())
		}
		for _, scope := range []string{"namespaced", "cluster"} {
			if err := checkRoutes(version.LookupPath(cue.MakePath(cue.Str("routes"), cue.Str(scope)))); err != nil {
				return err
			}
		}
		kinds, _ := version.LookupPath(cue.MakePath(cue.Str("kinds"))).List()
		for kinds.Next() {
			kind := kinds.Value()
			for _, key := range []string{"namespaced", "userReadable"} {
				if kind.LookupPath(cue.MakePath(cue.Str(key))).Exists() {
					return fmt.Errorf("%s.%s: omit scope for namespaced kinds or set clusterScoped", kind.Path(), key)
				}
			}
			for _, key := range []string{"search", "storage", "listKeys", "extensions", "ui", "provisioning", "capabilities"} {
				if kind.LookupPath(cue.MakePath(cue.Str(key))).Exists() {
					return fmt.Errorf("%s: move %s to kinds.<Kind>.capabilities", kind.Path(), key)
				}
			}
			if err := validateKindSpec(kind); err != nil {
				return err
			}
			if old := kind.LookupPath(cue.MakePath(cue.Str("conversion"))); old.Exists() {
				return fmt.Errorf("%s: remove conversion and declare kinds.<Kind>.hooks.conversions for plugin callbacks", old.Path())
			}
			webhook := kind.LookupPath(cue.MakePath(cue.Str("conversionWebhookProps")))
			if webhook.Exists() {
				return fmt.Errorf("%s is not supported; conversion uses the plugin gRPC handler", webhook.Path())
			}
			if err := checkRoutes(kind.LookupPath(cue.MakePath(cue.Str("routes")))); err != nil {
				return err
			}
		}
	}
	return nil
}

// Check declarations before unification so even compatible redeclarations
// of shared DataSource fields are rejected.
func validateKindSpec(kind cue.Value) error {
	spec := kind.LookupPath(cue.ParsePath("schema.spec").Optional())
	if !spec.Exists() {
		return nil
	}
	name, _ := kind.LookupPath(cue.MakePath(cue.Str("kind"))).String()
	if name == "DataSource" && hasFieldPattern(spec) {
		return fmt.Errorf("%s: declare DataSource map fields only under schema.spec.jsonData", spec.Path())
	}
	fields, err := spec.Fields(cue.Optional(true))
	if err != nil {
		return err
	}
	for fields.Next() {
		field := fields.Selector().Unquoted()
		if field == "metadata" {
			return fmt.Errorf("%s: spec.metadata is not allowed, resource metadata belongs at the top level", fields.Value().Path())
		}
		if name != "DataSource" {
			continue
		}
		if field != "jsonData" {
			return fmt.Errorf("%s: DataSource only allows custom spec fields under schema.spec.jsonData", fields.Value().Path())
		}
		if fields.Value().IncompleteKind()&cue.StructKind == 0 {
			return fmt.Errorf("%s: DataSource schema.spec.jsonData must be an object", fields.Value().Path())
		}
	}
	return nil
}

// Fields omits patterns such as [=~"^url$"], which can constrain shared
// properties. Inspect just this level so jsonData can contain its own patterns.
func hasFieldPattern(v cue.Value) bool {
	obj, ok := v.Syntax(cue.Optional(true)).(*ast.StructLit)
	if !ok {
		return false
	}
	for _, decl := range obj.Elts {
		field, ok := decl.(*ast.Field)
		if !ok {
			continue
		}
		if _, pattern := field.Label.(*ast.ListLit); pattern {
			return true
		}
	}
	return false
}
