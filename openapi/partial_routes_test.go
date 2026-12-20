package openapi

import (
	"encoding/json/v2"
	"testing"

	sdkapp "github.com/grafana/grafana-plugin-sdk-go/v3/app"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
)

func TestPartialOpenAPIRoutes(t *testing.T) {
	var paths map[string]spec3.PathProps
	require.NoError(t, json.Unmarshal([]byte(`{
 "/empty":{"get":{}},
 "/good":{"get":{"responses":{"200":{"description":"OK"}}}},
 "/a-forward":{"get":{"responses":{"200":{"$ref":"#/paths/~1apis~1example~1v1~1z-target/get/responses/200"}}}},
 "/z-target":{"get":{"responses":{"200":{"description":"Target"}}}},
 "/broken-ref":{"get":{"responses":{"200":{"$ref":"#/components/responses/Missing"}}}},
 "/bad/{":{"get":{"responses":{"200":{"description":"OK"}}}},
 "/mixed":{"get":{"responses":{"200":{"description":"OK"}}},"post":{"x-grafana-declared-authz-verb":"invalid"}},
 "/proxy":{"get":{"x-grafana-proxy":{"url":"https://example.com"}}}
 }`), &paths))
	m := sdkapp.GroupDefinition{Group: "example", Versions: []sdkapp.ManifestVersion{{Name: "v1", Served: true, OpenAPI: sdkapp.ManifestVersionOpenAPI{Paths: paths}}}}
	before, err := json.Marshal(m, json.Deterministic(true))
	require.NoError(t, err)
	_, err = Build(&m, "v1", BuildOptions{})
	require.Error(t, err)
	var problems []routes.Problem
	doc, err := Build(&m, "v1", BuildOptions{ReportRouteProblem: func(p routes.Problem) { problems = append(problems, p) }})
	require.NoError(t, err)
	require.Contains(t, doc.Paths.Paths, "/apis/example/v1/empty")
	require.NotNil(t, doc.Paths.Paths["/apis/example/v1/empty"].Get)
	require.Contains(t, doc.Paths.Paths, "/apis/example/v1/good")
	require.Contains(t, doc.Paths.Paths, "/apis/example/v1/a-forward")
	require.Contains(t, doc.Paths.Paths, "/apis/example/v1/z-target")
	require.NotContains(t, doc.Paths.Paths, "/apis/example/v1/broken-ref")
	require.NotContains(t, doc.Paths.Paths, "/apis/example/v1/bad/{")
	require.Contains(t, doc.Paths.Paths, "/apis/example/v1/mixed", "%+v", problems)
	require.Nil(t, doc.Paths.Paths["/apis/example/v1/mixed"].Post)
	require.GreaterOrEqual(t, len(problems), 3)
	require.NoError(t, resolvePartialDocument(doc))
	after, err := json.Marshal(m, json.Deterministic(true))
	require.NoError(t, err)
	require.Equal(t, string(before), string(after))
}

func TestPartialOpenAPIStructuralErrors(t *testing.T) {
	doc, err := Build(&sdkapp.GroupDefinition{Group: "INVALID"}, "", BuildOptions{ReportRouteProblem: func(routes.Problem) { t.Fatal("structural error reported as route error") }})
	require.Error(t, err)
	require.Nil(t, doc)
}
