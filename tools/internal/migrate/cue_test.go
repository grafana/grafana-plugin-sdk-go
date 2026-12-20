package migrate

import "testing"

// TestCUEChangesNotCanonical checks the edits on a CUE file that is not formatted, which
// rewriteCUE writes without formatting: removed fields take their doc comments with them, and
// leave no blank line after an opening brace.
func TestCUEChangesNotCanonical(t *testing.T) {
	in := `package kinds

config: {
	definitions: {
		manifestVersion:  "v1alpha2"

		// Keep this comment.
		path:             "src"
		manifestFileName: "app-sdk-manifest.json"
		// Do not generate separate files per-CRD, they are not used.
		genCRDs: false
	}
	codegen: {
		goEnabled: true
	}
}

widget: {
	kind:  "Widget"
	scope: "Cluster"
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
		goEnabled: true
	}
}

widget: {
	kind:  "Widget"
	namespaced: false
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
