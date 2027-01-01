package gotypes

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen"
)

func TestLoader(t *testing.T) {
	t.Setenv("GOWORK", "off")
	loaded, err := Loader(t.Context())(codegen.GoTypesRequest{Package: "./testdata/sample", Kinds: []string{"Gadget", "Note"}})
	require.NoError(t, err, "the package does not compile until generate has run")
	kinds := loaded.Kinds

	gadget := kinds["Gadget"]
	require.Equal(t, []codegen.GoTypeField{
		{JSONName: "spec", Name: "Spec", Type: "GadgetSpec"},
		{JSONName: "secure", Name: "Secure", Type: "GadgetSecure"},
		{JSONName: "status", Name: "Status", Type: "SharedStatus"},
	}, gadget.Fields)
	require.Equal(t, []codegen.GoSecureKey{{Key: "token", Description: "Token signs requests."}}, gadget.SecureKeys)
	require.True(t, gadget.Package.Declared["GadgetList"])
	require.False(t, gadget.Package.Declared["Gadget.DeepCopy"])
	require.Equal(t, []string{"Embedded", "GadgetSecure", "GadgetSpec", "Link", "SharedStatus"}, gadget.Models)

	raw, err := json.Marshal(gadget.Schemas["spec"])
	require.NoError(t, err)
	require.JSONEq(t, `{
		"type": "object",
		"required": ["owner", "title"],
		"properties": {
			"owner": {"type": "string", "description": "Owner is who the gadget belongs to."},
			"title": {"type": "string", "description": "Title is shown in lists.", "minLength": 1},
			"mode": {"type": "string", "description": "Possible enum values:\n - `+"`\\\"fast\\\"`\\n - `\\\"slow\\\"`"+`", "enum": ["fast", "slow"]},
			"url": {"type": "string", "description": "URL is optional in JSON and has a Go name that does not follow from it."},
			"parent": {"$ref": "#/components/schemas/Link"},
			"zero": {"$ref": "#/components/schemas/Link"},
			"labels": {"type": "object", "additionalProperties": {"type": "string"}},
			"retries": {"type": "integer", "format": "int32", "default": 3},
			"default": {"type": "string", "description": "Any property name is allowed, including a schema keyword."}
		}
	}`, string(raw))
	require.Contains(t, gadget.Schemas, "Condition", "types of other packages are described too")
	require.Equal(t, "date-time", gadget.Schemas["Time"].(map[string]any)["format"], "types that describe themselves are asked")
	require.NotContains(t, gadget.Schemas, "secure")

	for path, want := range map[string][]codegen.GoPathField{
		"spec.url":        {{Name: "Spec"}, {Name: "URL", Pointer: true, Kind: "string"}},
		"spec.owner":      {{Name: "Spec"}, {Name: "Embedded"}, {Name: "Owner", Kind: "string"}},
		".spec.parent.id": {{Name: "Spec"}, {Name: "Parent", Pointer: true}, {Name: "ID", Kind: "int"}},
		"status.updated":  {{Name: "Status"}, {Name: "Updated", Kind: "time"}},
	} {
		got, err := gadget.Lookup(path)
		require.NoError(t, err, path)
		require.Equal(t, want, got, path)
	}
	for _, path := range []string{"spec", "spec.missing", "spec.parent", "spec.hidden"} {
		_, err := gadget.Lookup(path)
		require.ErrorContains(t, err, "invalid selectable field path", path)
	}

	require.Equal(t, []codegen.GoTypeField{{JSONName: "spec", Name: "Spec", Type: "NoteSpec"}}, kinds["Note"].Fields)
}

func TestLoaderErrors(t *testing.T) {
	t.Setenv("GOWORK", "off")
	load := Loader(t.Context())
	for _, path := range []string{"example.com/remote", "./../other", "./...", "-exec"} {
		_, err := load(codegen.GoTypesRequest{Package: path, Kinds: []string{"Gadget"}})
		require.ErrorContains(t, err, "local Go package", path)
	}
	for kind, want := range map[string]string{
		"Missing": "declares neither Missing nor MissingSpec",
		"NoMeta":  "must embed metav1.TypeMeta and metav1.ObjectMeta",
		"NoSpec":  "have a spec",
		"Text":    "TextSpec is not a struct",
		"Hook":    "field HookSpec.Calls is a func, which JSON cannot hold",
		"Typo":    "field TypoSpec.Name has a type that does not exist",
	} {
		_, err := load(codegen.GoTypesRequest{Package: "./testdata/partial", Kinds: []string{kind}})
		require.ErrorContains(t, err, want, kind)
	}
}

// TestLoaderMovedKind covers the first run after a kind moved from CUE to Go, when the types that
// generate wrote for it are still there.
func TestLoaderMovedKind(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-mod=readonly")
	loaded, err := Loader(t.Context())(codegen.GoTypesRequest{Package: "./testdata/moved", Kinds: []string{"Note"}})
	require.NoError(t, err)
	properties := loaded.Kinds["Note"].Schemas["spec"].(map[string]any)["properties"]
	require.Contains(t, properties, "fresh")
	require.NotContains(t, properties, "old")
	// Tests of other packages read the other directories at the same time.
	left, err := filepath.Glob("testdata/moved/.gotypes-*")
	require.NoError(t, err)
	require.Empty(t, left)
}

// TestDeclarations checks that generate's own files are not taken for the author's.
func TestDeclarations(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600))
	}
	write("a.go", "package a\n\ntype A struct{}\n\nfunc (*A) DeepCopy() *A { return nil }\n\nconst APIGroup = \"a\"\n")
	write("a_gen.go", "//\n// Code generated by grafana-plugin-sdk. DO NOT EDIT.\n//\n\npackage a\n\nfunc NewA() *A { return nil }\n")
	write("zz_generated.deepcopy.go", "// Code generated by deepcopy-gen. DO NOT EDIT.\n\npackage a\n\nfunc (A) DeepCopyInto(*A) {}\n")
	got, err := declarations(dir)
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"A": true, "A.DeepCopy": true, "APIGroup": true, "A.DeepCopyInto": true}, got.declared)
	require.Empty(t, got.replaced)
	require.True(t, got.present["NewA"])
}
