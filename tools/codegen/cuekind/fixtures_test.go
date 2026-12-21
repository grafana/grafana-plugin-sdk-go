package cuekind

import (
	"cuelang.org/go/cue"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

func (p *Parser) ParseManifest(manifestSelector string) (*codegen.GroupDefinition, error) {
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
