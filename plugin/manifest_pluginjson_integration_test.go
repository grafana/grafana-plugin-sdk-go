package plugin

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/openapi"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestLegacyManifestPublishesOPTIONS(t *testing.T) {
	for _, legacy := range []string{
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

// A backend's resources answer every method, but the document publishes only GET.
func TestLegacyResourcesPublishGET(t *testing.T) {
	manifest, err := DeriveManifestFromPluginJSON(strings.NewReader(`{"id":"example-app","type":"app","backend":true}`))
	require.NoError(t, err)
	doc, err := openapi.Build(&manifest.APIs[0], "", openapi.BuildOptions{})
	require.NoError(t, err)
	const root = "/apis/example-app/v0alpha1/namespaces/{namespace}/app/instance/"
	for _, path := range []string{root + "resources", root + "resources/{path}"} {
		props := doc.Paths.Paths[path]
		require.NotNil(t, props, path)
		require.NotNil(t, props.Get, path)
		require.Nil(t, props.Post, path)
		require.Nil(t, props.Options, path)
		require.Nil(t, props.Head, path)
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

func TestLegacySettingsOperationIDs(t *testing.T) {
	const foo = `{"path":"set-k8s/*","method":"POST","url":"https://example.com"}`
	const bar = `{"path":"health","method":"GET","url":"https://example.com"}`
	for _, declarations := range []string{foo + "," + bar, bar + "," + foo} {
		manifest, err := DeriveManifestFromPluginJSON(strings.NewReader(`{"id":"example-app","type":"app","backend":true,"routes":[` + declarations + `]}`))
		require.NoError(t, err)
		doc, err := openapi.Build(&manifest.APIs[0], "", openapi.BuildOptions{})
		require.NoError(t, err)
		const root = "/apis/example-app/v0alpha1/namespaces/{namespace}/app/instance/"
		paths := doc.Paths.Paths
		require.Equal(t, "resourcesGet", paths[root+"resources"].Get.OperationId)
		require.Equal(t, "resourcesGetPath", paths[root+"resources/{path}"].Get.OperationId)
		require.Equal(t, "proxyPostSetK8sPath", paths[root+"proxy/set-k8s/{path}"].Post.OperationId)
		require.Equal(t, "proxyGetHealth", paths[root+"proxy/health"].Get.OperationId)
		require.Equal(t, "proxyGetHealthTrailingSlash", paths[root+"proxy/health/"].Get.OperationId)
	}
}
