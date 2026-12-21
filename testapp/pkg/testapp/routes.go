package testapp

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/emicklei/go-restful/v3"
	"github.com/grafana/authlib/types"

	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	routev1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1alpha1"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/greeting"
)

// hello serves GET /apis/testapp.ext.grafana.app/v1alpha1/namespaces/{namespace}/hello, a namespaced route
// on the version. It greets the name in the query, or the caller.
func hello(w http.ResponseWriter, req *http.Request) error {
	ctx := req.Context()
	user := ""
	if info, ok := types.AuthInfoFrom(ctx); ok {
		user = info.GetUsername()
	}
	name := req.URL.Query().Get("name")
	if name == "" {
		name = user
	}
	if name == "" {
		name = "world"
	}
	routeCalls.WithLabelValues("hello").Inc()

	res := routev1alpha1.NewGetHelloResponse()
	res.Message = "Hello, " + name + "!"
	res.Namespace = routes.RequestFromContext(ctx).GetNamespace()
	res.User = user
	return writeJSON(w, http.StatusOK, res)
}

// echo serves POST /apis/testapp.ext.grafana.app/v1alpha1/echo, a cluster-scoped route on the version. It
// returns the message in the request body.
func echo(w http.ResponseWriter, req *http.Request) error {
	defer req.Body.Close() //nolint:errcheck
	var body routev1alpha1.EchoRequestBody
	if err := json.UnmarshalRead(io.LimitReader(req.Body, 1<<20), &body); err != nil {
		return writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body must be {\"message\": \"...\"}: " + err.Error()})
	}
	routeCalls.WithLabelValues("echo").Inc()

	res := routev1alpha1.NewEchoResponse()
	res.Message = body.Message
	res.Length = int64(len(body.Message))
	return writeJSON(w, http.StatusOK, res)
}

// describeWidget serves GET .../namespaces/{namespace}/widgets/{name}/describe, a route on a v1
// widget. The host reads the widget and passes it as the request's parent.
func describeWidget(w http.ResponseWriter, _ *http.Request, widget *testappv1.Widget) error {
	routeCalls.WithLabelValues("describe").Inc()

	description := fmt.Sprintf("%s is a %s widget titled %q", widget.GetName(), widget.Spec.Size, widget.Spec.Title)
	if len(widget.Spec.Tags) > 0 {
		description += ", tagged " + strings.Join(widget.Spec.Tags, ", ")
	}
	res := testappv1.NewDescribeWidgetResponse()
	res.Description = description + "."
	return writeJSON(w, http.StatusOK, res)
}

func writeJSON(w http.ResponseWriter, code int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	return json.MarshalWrite(w, v)
}

func newRoutes(widget *testappv1.Widget) http.Handler {
	mux := http.NewServeMux()
	container := restful.NewContainer()
	for _, ws := range greeting.WebServices() {
		container.Add(ws)
	}
	mux.Handle("/", container)

	handle := func(f func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if err := f(w, r); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
		}
	}
	mux.HandleFunc("GET /apis/testapp.ext.grafana.app/v1alpha1/namespaces/{namespace}/hello", handle(hello))
	mux.HandleFunc("POST /apis/testapp.ext.grafana.app/v1alpha1/echo", handle(echo))
	mux.HandleFunc("GET /apis/testapp-app/v1/namespaces/{namespace}/app/instance/resources/test", handle(settingsConfig))
	mux.HandleFunc("GET /apis/testapp-app/v1/namespaces/{namespace}/app/instance/resources/test/{path...}", handle(func(w http.ResponseWriter, r *http.Request) error {
		return writeJSON(w, http.StatusOK, map[string]any{
			"path":     r.PathValue("path"),
			"segments": strings.Split(r.PathValue("path"), "/"),
		})
	}))
	if widget != nil {
		mux.HandleFunc("GET /apis/testapp-app/v1/namespaces/{namespace}/widgets/{name}/describe", handle(func(w http.ResponseWriter, r *http.Request) error { return describeWidget(w, r, widget) }))
	}
	return mux
}

// settingsConfig reads the settings parent of a resource route.
func settingsConfig(w http.ResponseWriter, req *http.Request) error {
	parent := routes.RequestFromContext(req.Context()).GetResource()
	var settings testappv1.Settings
	if err := json.Unmarshal(parent.GetRaw(), &settings); err != nil {
		return fmt.Errorf("read settings: %w", err)
	}
	return writeJSON(w, http.StatusOK, map[string]string{"url": settings.Spec.Endpoint})
}
