package cuekind

import (
	"cuelang.org/go/cue"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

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

func (p *Parser) ParseManifest(manifestSelector string) (codegen.GroupDefinition, error) {
	val := p.root
	if manifestSelector != "" {
		val = val.LookupPath(cue.MakePath(cue.Str(manifestSelector)))
		if err := val.Err(); err != nil {
			return nil, err
		}
	}

	// Low-level generator tests supply the projected group directly.
	short, err := val.LookupPath(cue.ParsePath("group")).String()
	if err != nil {
		return nil, err
	}
	val = val.FillPath(cue.ParsePath("fullGroup"), short+".ext.grafana.app")
	return p.parseAPI(val)
}
