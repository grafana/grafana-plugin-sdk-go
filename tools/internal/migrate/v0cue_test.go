package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPluginJSONRoutes(t *testing.T) {
	// The HEAD route and its trailing-slash variant are each marked.
	routes, marked := pluginJSONRoutes([]byte(`{"type": "datasource", "id": "example-datasource", "routes": [
		{"path": "api", "method": "HEAD", "url": "https://example.com"},
		{"path": "all", "url": "https://example.com/all"}]}`))
	if marked != 2 || !strings.Contains(routes, `plugin.json forwards HEAD /proxy/api`) {
		t.Errorf("HEAD route: marked %d in\n%s", marked, routes)
	}
	if !strings.Contains(routes, `"/proxy/all": "*": {`) {
		t.Errorf("a route with no method should answer every method:\n%s", routes)
	}
	if strings.Contains(routes, "/resources") {
		t.Errorf("a plugin with no backend should have no resources routes:\n%s", routes)
	}

	// A route with no method beside a GET of the same path: each method is declared, and OPTIONS,
	// which only "*" could declare, is marked.
	routes, _ = pluginJSONRoutes([]byte(`{"type": "datasource", "id": "example-datasource", "routes": [
		{"path": "api/*", "method": "GET", "url": "https://example.com/read"},
		{"path": "api/*", "url": "https://example.com/write"}]}`))
	for _, want := range []string{`"/proxy/api/{path:*}": GET: {`, `"/proxy/api/{path:*}": POST: {`, `"/proxy/api/{path:*}": DELETE: {`,
		`plugin.json forwards OPTIONS /proxy/api/{path:*}, which a CUE route cannot declare. The path declares each of its methods`} {
		if !strings.Contains(routes, want) {
			t.Errorf("GET beside a route with no method: no %q in\n%s", want, routes)
		}
	}
	if strings.Contains(routes, `"*": {`) {
		t.Errorf("GET beside a route with no method should not declare \"*\":\n%s", routes)
	}

	// A data source's routes convert as manifestio.FromPluginJSON converts the data source,
	// which needs a v3 data source ID.
	routes, marked = pluginJSONRoutes([]byte(`{"type": "datasource", "id": "example", "routes": [
		{"path": "api", "url": "https://example.com"}]}`))
	if marked != 1 || !strings.Contains(routes, "declare the routes of plugin.json") || !strings.Contains(routes, "-datasource") {
		t.Errorf("data source ID without -datasource: marked %d in\n%s", marked, routes)
	}
}

func TestV0KindsTargets(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dirs := func(p *project) []string {
		var dirs []string
		for _, target := range v0KindsTargets(root, p) {
			dirs = append(dirs, target.dir+" "+target.goGen)
		}
		return dirs
	}
	write("go.mod", "module example.com/app\n")
	write("src/plugin.json", `{"type": "app", "id": "example-app", "includes": [{"type": "datasource", "path": "datasource/plugin.json"}]}`)
	write("src/datasource/plugin.json", `{"type": "datasource", "id": "example-datasource", "backend": true}`)
	p := &project{pluginJSON: "src/plugin.json", pluginJSONs: []string{"src/plugin.json", "src/datasource/plugin.json"}}
	if got, want := dirs(p), []string{"kinds pkg/apis/", "kinds/example-datasource pkg/apis/example-datasource/"}; !slices.Equal(got, want) {
		t.Errorf("app with a data source: got %q, want %q", got, want)
	}

	// The Go code serves the data source: it gets kinds/.
	p.pickPluginJSON(root, "datasource")
	if got, want := dirs(p), []string{"kinds pkg/apis/", "kinds/example-app pkg/apis/example-app/"}; !slices.Equal(got, want) {
		t.Errorf("data source served by Go: got %q, want %q", got, want)
	}

	write("src/datasource/plugin.api.json", "{}")
	if got, want := dirs(p), []string{"kinds/example-app pkg/apis/example-app/"}; !slices.Equal(got, want) {
		t.Errorf("data source with plugin.api.json: got %q, want %q", got, want)
	}

	// Without a Go module, generate writes plugin.api.json alone.
	if err := os.Remove(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
	if got, want := dirs(p), []string{"kinds/example-app "}; !slices.Equal(got, want) {
		t.Errorf("no Go module: got %q, want %q", got, want)
	}

	write("src/plugin.json", `{"type": "panel", "id": "example-panel"}`)
	p = &project{pluginJSON: "src/plugin.json", pluginJSONs: []string{"src/plugin.json"}}
	if got := dirs(p); len(got) != 0 {
		t.Errorf("a panel should get no kinds, got %q", got)
	}
}
