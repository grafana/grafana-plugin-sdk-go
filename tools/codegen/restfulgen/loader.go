// Package restfulgen exports go-restful services during plugin generation.
package restfulgen

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Loader builds a short-lived Go program in the plugin module. Only the
// generate command runs provider code. The provider need not start a server.
func Loader(ctx context.Context) func(string, string, string) ([]byte, error) {
	return func(pkg, group, version string) ([]byte, error) {
		if !strings.HasPrefix(pkg, "./") || !filepath.IsLocal(pkg) || strings.Contains(pkg, "...") {
			return nil, fmt.Errorf("expected a local Go package such as ./pkg/routes")
		}
		path, err := runGo(ctx, "list", "-f", "{{.ImportPath}}", pkg)
		if err != nil {
			return nil, err
		}
		dir, err := os.MkdirTemp(".", ".restfulgen-")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		file := filepath.Join(dir, "main.go")
		source := fmt.Sprintf(`package main

import (
	"log"
	"os"
	provider %q
	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/restfulgen"
)

func main() {
	data, err := restfulgen.OpenAPI(%q, %q, provider.WebServices()...)
	if err != nil { log.Fatal(err) }
	if _, err := os.Stdout.Write(data); err != nil { log.Fatal(err) }
}
`, strings.TrimSpace(string(path)), group, version)
		if err := os.WriteFile(file, []byte(source), 0600); err != nil {
			return nil, err
		}
		return runGo(ctx, "run", file)
	}
}

func runGo(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", args...) // #nosec G204 -- generate explicitly builds a local Go provider.
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w: %s", args[0], err, stderr.String())
	}
	return data, nil
}
