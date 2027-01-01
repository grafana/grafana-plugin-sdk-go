package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"

	"cuelang.org/go/cue"
	"cuelang.org/go/encoding/openapi"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/cuekind"
)

const (
	manifestFile = "apis/apps/v1alpha1/openapi_gen.json"
	manifestKind = "PluginManifest"
)

// manifestSchemas returns the schemas of the plugin manifest's spec and the definitions it uses,
// by the name of their Go type. They come from CUE, not from the Go types generated from it, which
// have no defaults, allowed values or patterns. The working directory is the root of the runtime
// module.
func manifestSchemas() ([]byte, error) {
	source, err := cuekind.LoadCue(os.DirFS("kinds"))
	if err != nil {
		return nil, err
	}
	manifest := source.Root.LookupPath(cue.ParsePath("pluginManifest.schema"))
	if err := manifest.Err(); err != nil {
		return nil, err
	}
	root := cue.MakePath(cue.Def(manifestKind))
	defs := manifest.Context().CompileString("#"+manifestKind+": _").FillPath(root, manifest)
	raw, err := openapi.Gen(defs, &openapi.Config{
		Version: "3.0.0",
		NameFunc: func(_ cue.Value, path cue.Path) string {
			// A definition is found by more than one path, which all end in its name.
			selectors := path.Selectors()
			name := strings.TrimPrefix(selectors[len(selectors)-1].String(), "#")
			if name == manifestKind {
				return name
			}
			return manifestKind + name
		},
	})
	if err != nil {
		return nil, err
	}
	var doc struct {
		Components struct {
			Schemas map[string]jsontext.Value `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	schemas := doc.Components.Schemas
	var object struct {
		Properties struct {
			Spec jsontext.Value `json:"spec"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schemas[manifestKind], &object); err != nil {
		return nil, err
	}
	if len(object.Properties.Spec) == 0 {
		return nil, fmt.Errorf("%s has no spec", manifestKind)
	}
	// The object itself also has metadata, which is not in CUE.
	delete(schemas, manifestKind)
	schemas[manifestKind+"Spec"] = object.Properties.Spec
	out, err := json.Marshal(schemas, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}
