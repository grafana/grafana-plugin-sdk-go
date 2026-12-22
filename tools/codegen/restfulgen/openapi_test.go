package restfulgen

import (
	"encoding/json/v2"
	"testing"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/tools/v3/codegen/restfulgen/testdata/provider"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

func TestLoader(t *testing.T) {
	t.Setenv("GOWORK", "off")
	load := Loader(t.Context())
	raw, err := load("./testdata/provider", "sample.ext.grafana.app", "v1")
	require.NoError(t, err)
	var doc struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]struct {
			ID   string `json:"operationId"`
			Body struct {
				Content map[string]any `json:"content"`
			} `json:"requestBody"`
		} `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(raw, &doc))
	require.Contains(t, doc.OpenAPI, "3.0.")
	require.Equal(t, "getInfo", doc.Paths["/apis/sample.ext.grafana.app/v1/namespaces/{namespace}/info"]["get"].ID)
	require.Contains(t, string(raw), "#/components/schemas/provider.Reply")
	require.Contains(t, string(raw), `"detail"`)
	require.Contains(t, doc.Paths["/apis/sample.ext.grafana.app/v1/watching"]["post"].Body.Content, "application/x-www-form-urlencoded")
	for _, path := range []string{"example.com/remote", "./../other", "./...", "-exec"} {
		_, err := load(path, "sample.ext.grafana.app", "v1")
		require.ErrorContains(t, err, "local Go package")
	}
}

func TestLoaderBuildError(t *testing.T) {
	t.Setenv("GOWORK", "off")
	_, err := Loader(t.Context())("./testdata/broken", "sample.ext.grafana.app", "v1")
	require.True(t, IsBuildError(err), "%v", err)
	require.ErrorContains(t, err, "build ./testdata/broken")
	require.ErrorContains(t, err, "notGeneratedYet")
	_, err = Loader(t.Context())("./testdata/missing", "sample.ext.grafana.app", "v1")
	require.True(t, IsBuildError(err), "%v", err)
}

func TestInvalidServices(t *testing.T) {
	ws := provider.WebServices()[0]
	_, err := OpenAPI("other.ext.grafana.app", "v1", ws)
	require.ErrorContains(t, err, "must start with")
	for _, tc := range []struct {
		services []*restful.WebService
		want     string
	}{
		{nil, "no routes"},
		{[]*restful.WebService{nil}, "nil WebService"},
		{[]*restful.WebService{ws, ws}, "duplicate route"},
	} {
		_, err := OpenAPI("sample.ext.grafana.app", "v1", tc.services...)
		require.ErrorContains(t, err, tc.want)
	}
}

func TestConflictingMetadata(t *testing.T) {
	ws := new(restful.WebService).Path("/apis/sample.ext.grafana.app/v1")
	ws.Route(ws.GET("/history").To(func(*restful.Request, *restful.Response) {}).
		Operation("getHistory").
		Metadata(routes.ExtensionLongRunning, true).
		AddExtension(routes.ExtensionLongRunning, false))
	_, err := OpenAPI("sample.ext.grafana.app", "v1", ws)
	require.ErrorContains(t, err, "both Metadata and AddExtension")
}

func TestFromFactory(t *testing.T) {
	const group = "sample.ext.grafana.app"
	type handlers struct{ greet func(string) string }
	want, err := FromFactory(group, "v1", provider.WebServices)
	require.NoError(t, err)
	got, err := FromFactory(group, "v1", func(h handlers) []*restful.WebService {
		require.Nil(t, h.greet)
		return provider.WebServices()
	})
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(got))
	for _, invalid := range []any{nil, (func() []*restful.WebService)(nil), func(*handlers) []*restful.WebService { return nil }, func(handlers) error { return nil }, func(string, int) {}} {
		_, err := FromFactory(group, "v1", invalid)
		require.ErrorContains(t, err, "WebServices must take")
	}
}
