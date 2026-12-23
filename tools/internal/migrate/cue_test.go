package migrate

import (
	"strings"
	"testing"
)

// TestCUEChangesNotCanonical checks the edits on a CUE file that is not formatted, which
// rewriteCUE writes without formatting: removed fields take their doc comments with them, and
// leave no blank line after an opening brace, and renamed fields keep their values aligned
// with the fields around them.
func TestCUEChangesNotCanonical(t *testing.T) {
	in := `package kinds

config: {
	definitions: {
		manifestVersion:  "v1alpha2"
		encoding:         "json"
		// Keep this comment.
		path:             "src"
		manifestFileName: "app-sdk-manifest.json"
		// Do not generate separate files per-CRD, they are not used.
		genCRDs: false
	}
	kinds: {
		// Group generated go packages by kind.
		grouping: "kind"
	}
	codegen: {
		enableK8sPostProcessing: true
		goEnabled: true
		enableOperatorStatusGeneration: true
	}
}

widget: {
	kind:  "Widget"
	scope: "Cluster"
}

gadget: {
	kind:       "Gadget"
	pluralName: "Gadgets"
	scope:      "Namespaced"
	folderScoped: false
	routes: namespaced: "/count": GET: {
		name:        "getCount"
		description: "Counts the gadgets."
	}
}
`
	want := `package kinds

config: {
	definitions: {
		// Keep this comment.
		path:             "src"
		pluginManifestPath: "src/plugin.api.json"
	}
	codegen: {
		goGenPath: "pkg/generated/"
		tsEnabled: true
		goEnabled: true
	}
}

widget: {
	kind:  "Widget"
	clusterScoped: {}
}

gadget: {
	kind:       "Gadget"
	pluralName: "Gadgets"
	folderScoped: false
	routes: namespaced: "/count": GET: {
		operationId: "getCount"
		description: "Counts the gadgets."
	}
}
`
	changes, err := cueChanges("config.cue", []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	var edits []edit
	for _, c := range changes {
		edits = append(edits, c.edits...)
	}
	if got := string(applyEdits([]byte(in), edits, 0)); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestRouteSubresourceMigration checks that each layout of a route's authz.subresource loses the
// field and the comma that went with it.
func TestRouteSubresourceMigration(t *testing.T) {
	in := `package kinds

v1: routes: namespaced: {
	"/a": GET: authz: {resource: "widgets", subresource: "a", verb: "get"}
	"/b": GET: authz: {resource:"widgets",subresource:"b",verb:"get"}
	"/c": GET: authz: {resource: "widgets", subresource: "c"}
	"/d": GET: authz: {
		resource:    "widgets"
		subresource: "d"
		verb:        "get"
	}
	"/e": GET: authz: {
		resource: "widgets",
		subresource: "e",
	}
}
`
	want := `package kinds

v1: routes: namespaced: {
	"/a": GET: authz: {resource: "widgets", verb: "get"}
	"/b": GET: authz: {resource:"widgets",verb:"get"}
	"/c": GET: authz: {resource: "widgets"}
	"/d": GET: authz: {
		resource:    "widgets"
		verb:        "get"
	}
	"/e": GET: authz: {
		resource: "widgets",
	}
}
`
	changes, err := cueChanges("routes.cue", []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	var edits []edit
	for _, c := range changes {
		edits = append(edits, c.edits...)
	}
	if len(changes) != 5 {
		t.Errorf("got %d changes, want 5", len(changes))
	}
	if got := string(applyEdits([]byte(in), edits, 0)); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRouteQueryMigration(t *testing.T) {
	changes, err := cueChanges("routes.cue", []byte(`package kinds
 routes: "/search": get: request: query: q: string
 schema: routes: request: query: string
 datasource: query: endpoint: true
 `))
	if err != nil || len(changes) != 1 || !strings.Contains(changes[0].note, "request.parameters") || len(changes[0].edits) != 0 {
		t.Fatalf("expected guidance for route query only, got %v, %v", changes, err)
	}
}

func TestOperatorStateMigration(t *testing.T) {
	changes, err := cueChanges("config.cue", []byte(`config: codegen: enableOperatorStatusGeneration: true`))
	if err != nil || len(changes) != 1 || !strings.Contains(changes[0].note, "operatorState: true") || len(changes[0].edits) != 1 {
		t.Fatalf("expected the field removed with guidance to select kinds, got %v, %v", changes, err)
	}
}

func TestConversionMigration(t *testing.T) {
	changes, err := cueChanges("widget.cue", []byte(`package kinds
 widget: {kind: "Widget", conversion: true, schema: spec: conversion: false}
 `))
	if err != nil || len(changes) != 1 || changes[0].name != "Kind `conversion`" || len(changes[0].edits) != 0 {
		t.Fatalf("expected one manual conversion declaration, got %v, %v", changes, err)
	}
	// Declarative rules come first: a plugin callback runs for every converted object.
	note := changes[0].note
	if !strings.Contains(note, `engine: "risor"`) || !strings.Contains(note, `engine: "noop"`) || !strings.Contains(note, "each item of a list") {
		t.Fatalf("expected the note to recommend Risor and noop rules over a plugin callback, got %q", note)
	}
}

func TestGroupVersionMigration(t *testing.T) {
	changes, err := cueChanges("config.cue", []byte(`package kinds
 config: {
 kinds: grouping: "kind"
 manifestSelectors: ["foo","bar"]
 }
 widget: versions: v1: additionalPrinterColumns: []
 widget: versions: v1: schema: spec: additionalPrinterColumns: string
 `))
	// Printer columns stay on the kind version.
	if err != nil || len(changes) != 2 {
		t.Fatalf("expected grouping and selector guidance only, got %v, %v", changes, err)
	}
}
