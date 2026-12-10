package optionaldeps

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

const module = "github.com/grafana/grafana-plugin-sdk-go/v3"

// optIn maps each opt-in package to the module path prefixes that only it may link.
var optIn = map[string][]string{
	module + "/data/arrow":       {"github.com/apache/arrow-go/"},
	module + "/resourcebus/nats": {"github.com/nats-io/"},
}

func TestOptInDependencies(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go command not found")
	}

	// Deps lists the transitive imports of the non-test build of each package.
	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}}{{range .Deps}} {{.}}{{end}}`, module+"/...").Output()
	if err != nil {
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			t.Fatalf("go list: %v\n%s", err, ee.Stderr)
		}
		t.Fatalf("go list: %v", err)
	}

	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		pkg, deps := fields[0], fields[1:]
		for owner, prefixes := range optIn {
			if pkg == owner || strings.HasPrefix(pkg, owner+"/") {
				continue
			}
			for _, dep := range deps {
				if dep == owner || strings.HasPrefix(dep, owner+"/") || hasAnyPrefix(dep, prefixes) {
					t.Errorf("%s links %s; only plugins that import %s should link it", pkg, dep, owner)
					break
				}
			}
		}
	}
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
