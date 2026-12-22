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

	// Low-level fixtures use short names for external API groups.
	short, err := val.LookupPath(cue.ParsePath("group")).String()
	if err != nil {
		return nil, err
	}
	fields, err := val.Fields()
	if err != nil {
		return nil, err
	}
	api := val.Context().CompileString("{}").FillPath(cue.ParsePath("group"), short+".ext.grafana.app")
	for fields.Next() {
		if fields.Selector().Unquoted() != "group" {
			api = api.FillPath(cue.MakePath(fields.Selector()), fields.Value())
		}
	}
	return p.parseAPI(api)
}
