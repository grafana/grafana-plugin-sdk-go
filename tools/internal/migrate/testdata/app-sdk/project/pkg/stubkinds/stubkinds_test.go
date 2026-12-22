package stubkinds

import (
	"testing"

	"github.com/grafana/grafana-app-sdk/plugin"
	"github.com/grafana/grafana-app-sdk/resource"
	"k8s.io/client-go/rest"
)

// testClientGenerator returns a generator for a test API server. Escape keeps taking it, so a
// registry helper goes beside it for List.
func testClientGenerator(host string) resource.ClientGenerator {
	return plugin.BuildClientGenerator(rest.Config{Host: host, APIPath: "/apis"})
}

// serverGenerator is only given to List, so a registry helper replaces it.
func serverGenerator(url string) resource.ClientGenerator {
	return plugin.BuildClientGenerator(rest.Config{Host: url})
}

// tokenGenerator sets a token, which the registry helper does not, so it stays a generator.
func tokenGenerator(host string) resource.ClientGenerator {
	return plugin.BuildClientGenerator(rest.Config{Host: host, BearerToken: "token"})
}

func TestList(t *testing.T) {
	if _, err := List(testClientGenerator("http://localhost")); err != nil {
		t.Fatal(err)
	}
	if _, err := List(serverGenerator("http://localhost")); err != nil {
		t.Fatal(err)
	}
	_ = Escape(testClientGenerator("http://localhost"))
	_ = Escape(tokenGenerator("http://localhost"))
}
