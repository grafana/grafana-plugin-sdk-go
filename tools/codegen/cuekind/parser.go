package cuekind

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"cuelang.org/go/cue"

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
