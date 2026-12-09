package jennies

import (
	"context"
	"fmt"

	"cuelang.org/go/cue"
	"github.com/grafana/cog"
)

// cueToOpenAPIBytes converts the CUE value v into an OpenAPI document, with v as the schema called name.
func cueToOpenAPIBytes(v cue.Value, name string) ([]byte, error) {
	defpath := cue.MakePath(cue.Def(name))
	val := v.Context().CompileString(fmt.Sprintf("#%s: _", name))
	defsch := val.FillPath(defpath, v)
	codegenPipeline := cog.TypesFromSchema().
		CUEValue(name, defsch, cog.ForceEnvelope(name)).
		GenerateOpenAPI(cog.OpenAPIGenerationConfig{})
	files, err := codegenPipeline.Run(context.Background())
	if err != nil {
		return nil, err
	}
	// should only be one file
	if len(files) != 1 {
		return nil, fmt.Errorf("expected one OpenAPI definition but got %d", len(files))
	}
	return files[0].Data, nil
}
