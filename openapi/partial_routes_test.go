package openapi

import (
	"encoding/json/v2"
	"testing"

	sdkmanifest "github.com/grafana/grafana-plugin-sdk-go/v3/manifest"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	"github.com/stretchr/testify/require"
	"k8s.io/kube-openapi/pkg/spec3"
)

func TestPartialOpenAPIRoutes(t *testing.T) {
	var paths map[string]spec3.PathProps
	require.NoError(t, json.Unmarshal([]byte(`{
 "/good":{"get":{"operationId":"good","responses":{"200":{"description":"OK"}}}},
 "/a-forward":{"get":{"operationId":"forward","responses":{"200":{"$ref":"#/paths/~1apis~1example~1v1~1z-target/get/responses/200"}}}},
 "/z-target":{"get":{"operationId":"target","responses":{"200":{"description":"Target"}}}},
 "/broken-ref":{"get":{"operationId":"broken","responses":{"200":{"$ref":"#/components/responses/Missing"}}}},
 "/bad/{":{"get":{"operationId":"bad","responses":{"200":{"description":"OK"}}}},
 "/mixed":{"get":{"operationId":"mixed","responses":{"200":{"description":"OK"}}},"post":{"operationId":"invalid","x-grafana-declared-authz-verb":"invalid"}},
 "/proxy":{"get":{"operationId":"proxy","x-grafana-proxy":{"url":"https://example.com"}}}
 }`), &paths))
	m := sdkmanifest.GroupDefinition{Group: "example", Versions: []sdkmanifest.VersionDefinition{{Name: "v1", Served: true, OpenAPI: sdkmanifest.VersionOpenAPI{Paths: paths}}}}
	before, err := json.Marshal(m, json.Deterministic(true))
	require.NoError(t, err)
	_, err = Build(&m, "v1", BuildOptions{})
	require.Error(t, err)
	var problems []routes.Problem
	doc, err := Build(&m, "v1", BuildOptions{ReportRouteProblem: func(p routes.Problem) { problems = append(problems, p) }})
	require.NoError(t, err)
	require.Contains(t, doc.Paths.Paths, "/apis/example/v1/good")
	require.Contains(t, doc.Paths.Paths, "/apis/example/v1/a-forward")
	require.Contains(t, doc.Paths.Paths, "/apis/example/v1/z-target")
	require.NotContains(t, doc.Paths.Paths, "/apis/example/v1/broken-ref")
	require.NotContains(t, doc.Paths.Paths, "/apis/example/v1/bad/{")
	require.Contains(t, doc.Paths.Paths, "/apis/example/v1/mixed", "%+v", problems)
	require.Nil(t, doc.Paths.Paths["/apis/example/v1/mixed"].Post)
	require.GreaterOrEqual(t, len(problems), 3)
	_, err = resolveDocument(doc)
	require.NoError(t, err)
	after, err := json.Marshal(m, json.Deterministic(true))
	require.NoError(t, err)
	require.Equal(t, string(before), string(after))
}

func TestPartialOpenAPIStructuralErrors(t *testing.T) {
	doc, err := Build(&sdkmanifest.GroupDefinition{Group: "INVALID"}, "", BuildOptions{ReportRouteProblem: func(routes.Problem) { t.Fatal("structural error reported as route error") }})
	require.Error(t, err)
	require.Nil(t, doc)
}

func TestBuildRequiresOperationID(t *testing.T) {
	var paths map[string]spec3.PathProps
	require.NoError(t, json.Unmarshal([]byte(`{
  "/empty":{"get":{}},
  "/mixed":{"post":{"responses":{"200":{"description":"OK"}}},"get":{"operationId":"read"}}
 }`), &paths))
	m := sdkmanifest.GroupDefinition{Group: "example", Versions: []sdkmanifest.VersionDefinition{{Name: "v1", Served: true, OpenAPI: sdkmanifest.VersionOpenAPI{Paths: paths}}}}
	_, err := Build(&m, "v1", BuildOptions{})
	require.ErrorContains(t, err, "v1 GET /empty: custom route must declare an operationId")
	var problems []routes.Problem
	doc, err := Build(&m, "v1", BuildOptions{ReportRouteProblem: func(p routes.Problem) { problems = append(problems, p) }})
	require.NoError(t, err)
	require.Len(t, problems, 2)
	require.Equal(t, "POST", problems[1].Method)
	require.Equal(t, "/mixed", problems[1].Path)
	require.NotContains(t, doc.Paths.Paths, "/apis/example/v1/empty")
	mixed := doc.Paths.Paths["/apis/example/v1/mixed"]
	require.NotNil(t, mixed)
	require.Equal(t, "read", mixed.Get.OperationId)
	require.Nil(t, mixed.Post)
	require.NotNil(t, paths["/empty"].Get)
	require.NotNil(t, paths["/mixed"].Post)
}
