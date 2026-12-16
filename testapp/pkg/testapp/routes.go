package testapp

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/grafana/authlib/types"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1"
)

// hello serves GET /apis/testapp.grafana.app/v1/namespaces/{namespace}/hello, a namespaced route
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

	res := testappv1.NewGetHelloResponse()
	res.Message = "Hello, " + name + "!"
	res.Namespace = req.PathValue("namespace")
	res.User = user
	return writeJSON(w, http.StatusOK, res)
}

// echo serves POST /apis/testapp.grafana.app/v1/echo, a cluster-scoped route on the version. It
// returns the message in the request body.
func echo(w http.ResponseWriter, req *http.Request) error {
	defer req.Body.Close() //nolint:errcheck
	var body testappv1.EchoRequestBody
	if err := json.UnmarshalRead(io.LimitReader(req.Body, 1<<20), &body); err != nil {
		return writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body must be {\"message\": \"...\"}: " + err.Error()})
	}
	routeCalls.WithLabelValues("echo").Inc()

	res := testappv1.NewEchoResponse()
	res.Message = body.Message
	res.Length = int64(len(body.Message))
	return writeJSON(w, http.StatusOK, res)
}

// describeWidget serves GET .../namespaces/{namespace}/widgets/{name}/describe, a route on a v1
// widget. The host reads the widget and passes it as the request's parent.
func describeWidget(w http.ResponseWriter, req *http.Request) error {
	info := resource.RouteRequestInfoFrom(req.Context())
	if info == nil || len(info.Parent) == 0 {
		return writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the request has no widget"})
	}
	var widget testappv1.Widget
	if err := json.Unmarshal(info.Parent, &widget); err != nil {
		return writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the widget cannot be read: " + err.Error()})
	}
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

func newRoutes() http.Handler {
	mux := http.NewServeMux()
	handle := func(f func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if err := f(w, r); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
		}
	}
	mux.HandleFunc("GET /apis/testapp.grafana.app/v1/namespaces/{namespace}/hello", handle(hello))
	mux.HandleFunc("POST /apis/testapp.grafana.app/v1/echo", handle(echo))
	mux.HandleFunc("GET /apis/testapp.grafana.app/v1/namespaces/{namespace}/widgets/{name}/describe", handle(describeWidget))
	return mux
}
