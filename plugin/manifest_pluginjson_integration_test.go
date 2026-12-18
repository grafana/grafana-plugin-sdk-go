package plugin

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestLegacyManifestPublishesOPTIONS(t *testing.T) {
	for _, legacy := range []string{
		`{"id":"example-app","type":"app","backend":true}`,
		`{"id":"example-app","type":"app","routes":[{"path":"all","url":"https://example.com"}]}`,
		`{"id":"example-app","type":"app","routes":[{"path":"all","method":"OPTIONS","url":"https://example.com"}]}`,
	} {
		manifest, err := DeriveManifestFromPluginJSON(strings.NewReader(legacy))
		require.NoError(t, err)
		doc, err := openapi.Build(&manifest.APIs[0], "", openapi.BuildOptions{})
		require.NoError(t, err)
		found := false
		for _, path := range doc.Paths.Paths {
			found = found || path.Options != nil
		}
		require.True(t, found, "declared OPTIONS must survive publication")
	}
}

func TestProxyOverlapCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, routes string
		valid        bool
	}{
		{"specific first", `[{"path":"foo/special","url":"https://special.example.com"},{"path":"foo/*","url":"https://fallback.example.com"}]`, true},
		{"fallback first", `[{"path":"foo/*","url":"https://fallback.example.com"},{"path":"foo/special","url":"https://special.example.com"}]`, false},
		{"same literal target", `[{"path":"foo/:id","url":"https://same.example.com"},{"path":"foo/special","url":"https://same.example.com"}]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := DeriveManifestFromPluginJSON(strings.NewReader(`{"id":"example-app","type":"app","routes":` + tc.routes + `}`))
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "changes legacy matching")
			}
		})
	}
}
