package migrate

import (
	"os"
	"path/filepath"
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
}

func TestV0KindsPlugin(t *testing.T) {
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
	write("go.mod", "module example.com/app\n")
	write("src/plugin.json", `{"type": "app", "id": "example-app"}`)
	p := &project{pluginJSON: "src/plugin.json"}
	if _, _, ok := v0KindsPlugin(root, p); !ok {
		t.Fatal("an app with no CUE should get kinds")
	}
	write("src/plugin.api.json", "{}")
	if _, _, ok := v0KindsPlugin(root, p); ok {
		t.Error("an app with plugin.api.json should not get kinds")
	}
	if err := os.Remove(filepath.Join(root, "src/plugin.api.json")); err != nil {
		t.Fatal(err)
	}
	write("src/plugin.json", `{"type": "panel", "id": "example-panel"}`)
	if _, _, ok := v0KindsPlugin(root, p); ok {
		t.Error("a panel should not get kinds")
	}
}
