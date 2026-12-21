package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A module with go-restful services is told to generate their routes with goRestful, in place
// of an OpenAPI document saved from them.
func TestRestfulRoutes(t *testing.T) {
	write := func(dir, name, data string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600))
	}
	goMod := "module example.com/app\n\ngo 1.26\n\nrequire github.com/emicklei/go-restful/v3 v3.14.0\n"
	cue := "package kinds\n\nv1: {\n\timportOpenAPIFile: \"v1.openapi.json\"\n}\n"

	find := func(dir string) []Finding {
		p, err := scanProject(dir, "guide")
		require.NoError(t, err)
		var found []Finding
		for _, f := range p.findings {
			if strings.Contains(f.Note, "goRestful") {
				found = append(found, f)
			}
		}
		return found
	}

	dir := t.TempDir()
	write(dir, "go.mod", goMod)
	write(dir, "kinds/manifest.cue", cue)
	found := find(dir)
	require.Len(t, found, 1)
	require.Equal(t, []Pos{{File: "kinds/manifest.cue", Line: 4}}, found[0].Uses)
	require.Contains(t, found[0].Note, "in place of `importOpenAPIFile`")
	require.Equal(t, "guide#routes-from-go-restful", found[0].Guide)

	dir = t.TempDir()
	write(dir, "go.mod", goMod)
	found = find(dir)
	require.Len(t, found, 1)
	require.Equal(t, []Pos{{File: "go.mod", Line: 5}}, found[0].Uses)

	dir = t.TempDir()
	write(dir, "go.mod", "module example.com/app\n\ngo 1.26\n")
	write(dir, "kinds/manifest.cue", cue)
	require.Empty(t, find(dir))
}
