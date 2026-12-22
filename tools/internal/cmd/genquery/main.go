// Command genquery generates the shared query schemas for the OpenAPI renderer.
package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log"
	"os"

	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/encoding/openapi"
)

func main() {
	data, err := os.ReadFile("codegen/cuekind/query.cue")
	if err != nil {
		log.Fatal(err)
	}
	schemas, err := generate(data)
	if err != nil {
		log.Fatal(err)
	}
	output, err := os.OpenRoot("../openapi")
	if err != nil {
		log.Fatal(err)
	}
	err = output.WriteFile("query_gen.json", schemas, 0o600)
	if err := errors.Join(err, output.Close()); err != nil {
		log.Fatal(err)
	}
}

func generate(data []byte) ([]byte, error) {
	defs := cuecontext.New().CompileBytes(data)
	if err := defs.Err(); err != nil {
		return nil, err
	}
	raw, err := openapi.Gen(defs, &openapi.Config{Version: "3.0.0"})
	if err != nil {
		return nil, err
	}
	var doc struct {
		Components struct {
			Schemas jsontext.Value `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	schemas := doc.Components.Schemas
	if err := schemas.Indent(); err != nil {
		return nil, err
	}
	return append(schemas, '\n'), nil
}
