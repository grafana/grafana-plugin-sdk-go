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
	module + "/featureflags":     {"github.com/open-feature/"},
}

// outboundHTTP is what a plugin links to make outbound HTTP requests: the HTTP client, the secure
// socks proxy and the Prometheus client they register metrics with.
var outboundHTTP = []string{
	module + "/backend/httpclient",
	module + "/backend/proxy",
	"golang.org/x/net/proxy",
	"github.com/prometheus/",
}

// TestBackendLinksNoHTTPClient keeps the outbound HTTP stack out of a plugin whose handlers make
// no outbound requests. Plugins get it from backend/httpsettings.
func TestBackendLinksNoHTTPClient(t *testing.T) {
	for pkg, deps := range listDeps(t, module+"/backend", module+"/backend/datasource") {
		for _, dep := range deps {
			if hasAnyPrefix(dep, outboundHTTP) {
				t.Errorf("%s links %s", pkg, dep)
			}
		}
	}
}

// listDeps returns the transitive imports of the non-test build of each package that patterns match.
func listDeps(t *testing.T, patterns ...string) map[string][]string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go command not found")
	}

	args := append([]string{"list", "-f", `{{.ImportPath}}{{range .Deps}} {{.}}{{end}}`}, patterns...)
	out, err := exec.Command("go", args...).Output() // #nosec G204 -- the patterns are this test's constants
	if err != nil {
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			t.Fatalf("go list: %v\n%s", err, ee.Stderr)
		}
		t.Fatalf("go list: %v", err)
	}

	deps := map[string][]string{}
	for line := range strings.Lines(string(out)) {
		if fields := strings.Fields(line); len(fields) > 0 {
			deps[fields[0]] = fields[1:]
		}
	}
	return deps
}

func TestOptInDependencies(t *testing.T) {
	for pkg, deps := range listDeps(t, module+"/...") {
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

// openapiTooling is what only build tools and the Grafana server should link: package openapi
// and kin-openapi.
var openapiTooling = []string{module + "/openapi", "github.com/getkin/kin-openapi/"}

// openapiServerSide are the runtime-module packages that Grafana uses to serve manifests, and
// that may therefore link openapiTooling.
var openapiServerSide = []string{
	module + "/openapi",
	module + "/app/appmanifest/v1alpha1",
	module + "/app/manifestdata",
}

// TestOpenAPIToolingStaysOutOfRuntime keeps kin-openapi and package openapi out of every package
// a plugin links at run time.
func TestOpenAPIToolingStaysOutOfRuntime(t *testing.T) {
	for pkg, deps := range listDeps(t, module+"/...") {
		if hasAnyPrefix(pkg+"/", prefixesOf(openapiServerSide)) {
			continue
		}
		for _, dep := range deps {
			if dep == module+"/openapi" || hasAnyPrefix(dep, openapiTooling[1:]) {
				t.Errorf("%s links %s; OpenAPI tooling is for build tools and the Grafana server", pkg, dep)
				break
			}
		}
	}
}

// prefixesOf returns each package path with a trailing slash, so that a package and its
// subpackages match.
func prefixesOf(pkgs []string) []string {
	out := make([]string, len(pkgs))
	for i, p := range pkgs {
		out[i] = p + "/"
	}
	return out
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
