package cuekind

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/ast"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

const DefaultManifestSelector = "plugin"

type Parser struct {
	root              cue.Value
	manifestDef       cue.Value
	pluginManifestDef cue.Value
	files             fs.FS
}

type parser[T any] struct {
	parseFunc func(selectors ...string) ([]T, error)
}

// NewParser creates a new parser instance for the provided CUE value and config.
func NewParser(c *Cue, enableOperatorStatusGeneration bool) (*Parser, error) {
	manifestDef, err := getManifestDefinition(c.Defs, enableOperatorStatusGeneration)
	if err != nil {
		return nil, fmt.Errorf("could not load manifest definition: %w", err)
	}

	return &Parser{
		root:              c.Root,
		manifestDef:       manifestDef,
		pluginManifestDef: c.Defs.LookupPath(cue.MakePath(cue.Str("PluginManifest"))),
		files:             c.files,
	}, nil
}

func (p *parser[T]) Parse(selectors ...string) ([]T, error) {
	return p.parseFunc(selectors...)
}

func (p *Parser) ManifestParser() codegen.Parser[codegen.GroupDefinition] {
	return &parser[codegen.GroupDefinition]{
		parseFunc: func(s ...string) ([]codegen.GroupDefinition, error) {
			if len(s) == 0 {
				s = []string{DefaultManifestSelector}
			}
			manifests := make([]codegen.GroupDefinition, 0, len(s))
			for _, selector := range s {
				m, err := p.ParseManifest(selector)
				if err != nil {
					return nil, err
				}
				manifests = append(manifests, m)
			}
			return manifests, nil
		},
	}
}

// ParseManifest parses an individual CUE API declaration for low-level generators.
// The generate command accepts only PluginManifest roots through PluginManifestParser.
func (p *Parser) ParseManifest(manifestSelector string) (codegen.GroupDefinition, error) {
	val := p.root
	if manifestSelector != "" {
		val = val.LookupPath(cue.MakePath(cue.Str(manifestSelector)))
	}

	return p.parseAPI(val)
}

func (p *Parser) parseAPI(val cue.Value) (codegen.GroupDefinition, error) {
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

	val, err := applyPreferredVersion(val)
	if err != nil {
		return nil, err
	}
	val = val.Unify(p.manifestDef)
	if val.Err() != nil {
		return nil, val.Err()
	}
	manifest := &codegen.SimpleManifest{}
	if err := val.Decode(&manifest); err != nil {
		return nil, err
	}
	if err := attachHooks(val.LookupPath(cue.MakePath(cue.Str("kinds"))), manifest); err != nil {
		return nil, err
	}
	for _, version := range manifest.AllVersions {
		for i := range version.AllKinds {
			kind := version.AllKinds[i]
			if kind.Kind == "DataSource" {
				if kind.PluralName != "DataSources" {
					return nil, fmt.Errorf("DataSource pluralName must be %q, got %q", "DataSources", kind.PluralName)
				}
				if kind.Resource != "datasources" {
					return nil, fmt.Errorf("DataSource resource must be %q, got %q", "datasources", kind.Resource)
				}
				if !kind.Namespaced {
					return nil, fmt.Errorf("DataSource namespaced must be true")
				}
			}
			if kind.Kind == "Settings" && kind.Resource == "app" && !kind.Namespaced {
				return nil, fmt.Errorf("kind Settings with resource app namespaced must be true")
			}
			version.AllKinds[i].Scope = "Cluster"
			if version.AllKinds[i].Namespaced {
				version.AllKinds[i].Scope = "Namespaced"
			}
		}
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
	checkRoutes := func(routes cue.Value) error {
		paths, _ := routes.Fields()
		for paths != nil && paths.Next() {
			methods, _ := paths.Value().Fields()
			for methods != nil && methods.Next() {
				name := methods.Value().LookupPath(cue.MakePath(cue.Str("name")))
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
		for _, scope := range []string{"namespaced", "cluster"} {
			if err := checkRoutes(version.LookupPath(cue.MakePath(cue.Str("routes"), cue.Str(scope)))); err != nil {
				return err
			}
		}
		kinds, _ := version.LookupPath(cue.MakePath(cue.Str("kinds"))).List()
		for kinds.Next() {
			kind := kinds.Value()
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

// applyPreferredVersion resolves version markers before applying the fallback preference.
func applyPreferredVersion(value cue.Value) (cue.Value, error) {
	versions := value.LookupPath(cue.MakePath(cue.Str("versions")))
	if !versions.Exists() {
		return value, nil
	}
	fields, err := versions.Fields()
	if err != nil {
		return cue.Value{}, err
	}
	var preferred []string
	for fields.Next() {
		flag := fields.Value().LookupPath(cue.MakePath(cue.Str("preferred")))
		if !flag.Exists() {
			continue
		}
		marked, err := flag.Bool()
		if err != nil {
			return cue.Value{}, fmt.Errorf("version %q preferred marker must be a concrete boolean: %w", fields.Selector().Unquoted(), err)
		}
		if marked {
			preferred = append(preferred, fields.Selector().Unquoted())
		}
	}
	if len(preferred) > 1 {
		slices.Sort(preferred)
		return cue.Value{}, fmt.Errorf("multiple versions marked preferred: %s", strings.Join(preferred, ", "))
	}
	if len(preferred) == 1 {
		value = value.FillPath(cue.MakePath(cue.Str("preferredVersion")), preferred[0])
		if err := value.Err(); err != nil {
			return cue.Value{}, fmt.Errorf("preferred version marker conflicts with preferredVersion: %w", err)
		}
	}
	return value, nil
}

// getManifestDefinition loads the manifest CUE definition
// revive complains about the usage of control flag, but it's not a problem here.
// nolint:revive
func getManifestDefinition(defs cue.Value, genOperatorState bool) (cue.Value, error) {
	var schemaDef cue.Value
	if genOperatorState {
		schemaDef = defs.LookupPath(cue.MakePath(cue.Str("SchemaWithOperatorState")))
	} else {
		schemaDef = defs.LookupPath(cue.MakePath(cue.Str("Schema")))
	}

	// Bake the schema constraint into Kind within defs so that
	// Manifest (which references it) inherits the correct schema.
	defs = defs.FillPath(cue.MakePath(cue.Str("Kind"), cue.Str("schema")), schemaDef)

	manifestDef := defs.LookupPath(cue.MakePath(cue.Str("Manifest")))

	return manifestDef,
		errors.Join(
			schemaDef.Err(),
			manifestDef.Err(),
		)
}
