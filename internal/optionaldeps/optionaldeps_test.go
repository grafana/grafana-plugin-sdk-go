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
	module + "/conversion":           nil,
	module + "/plugin/manifestcheck": nil,
	module + "/admission":            nil,
	module + "/internal/hookscript":  {"github.com/deepnoodle-ai/risor/"},
	module + "/data/arrow":           {"github.com/apache/arrow-go/"},
	module + "/featureflags":         {"github.com/open-feature/"},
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
	for pkg, deps := range listDeps(t, module+"/backend") {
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
			if owner == module+"/internal/hookscript" && (pkg == module+"/plugin/manifestcheck" || pkg == module+"/admission" || pkg == module+"/conversion" || strings.HasPrefix(pkg, module+"/conversion/")) {
				continue
			}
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

// openapiPackage holds the kin-openapi converters, for build tools and the Grafana server. It is
// the only package in the module that may link kin-openapi, and no other package may link it.
const openapiPackage = module + "/openapi"

// TestOpenAPIToolingStaysOutOfRuntime keeps kin-openapi and package openapi out of every package
// a plugin links at run time.
func TestOpenAPIToolingStaysOutOfRuntime(t *testing.T) {
	for pkg, deps := range listDeps(t, module+"/...") {
		if pkg == openapiPackage || strings.HasPrefix(pkg, openapiPackage+"/") {
			continue
		}
		for _, dep := range deps {
			if dep == openapiPackage || strings.HasPrefix(dep, openapiPackage+"/") || strings.HasPrefix(dep, "github.com/getkin/kin-openapi/") {
				t.Errorf("%s links %s; OpenAPI tooling is for build tools and the Grafana server", pkg, dep)
				break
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

// TestEnvLinksOnlyTheStandardLibrary keeps package env importable from every package, logging
// included, without cycles or extra weight.
func TestEnvLinksOnlyTheStandardLibrary(t *testing.T) {
	for pkg, deps := range listDeps(t, module+"/env") {
		for _, dep := range deps {
			if first, _, _ := strings.Cut(dep, "/"); strings.Contains(first, ".") {
				t.Errorf("%s links %s", pkg, dep)
			}
		}
	}
}

// Native declarations and loading must not depend on temporary AppManifest compatibility.
func TestNativeAPIsDoNotLinkAppManifestCompatibility(t *testing.T) {
	for pkg, deps := range listDeps(t, module+"/manifest", module+"/manifest/manifestio", module+"/plugin", module+"/apis/app/...") {
		for _, dep := range deps {
			if strings.HasPrefix(dep, "github.com/grafana/grafana-app-sdk/") ||
				strings.HasPrefix(dep, "github.com/grafana/grafana-plugin-sdk-go/tools/") {
				t.Errorf("%s links temporary compatibility package %s", pkg, dep)
			}
		}
	}
}
