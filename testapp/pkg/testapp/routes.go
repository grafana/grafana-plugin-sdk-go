package testapp

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"

	"github.com/emicklei/go-restful/v3"
	"github.com/grafana/authlib/types"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
	routev1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1alpha1"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
	testappv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1alpha1"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/greeting"
)

type routeServer struct {
	widget *testappv1.Widget
}

func newRoutes(widget *testappv1.Widget) http.Handler {
	mux := http.NewServeMux()
	server := &routeServer{widget: widget}
	routev1alpha1.RegisterRoutes(mux, server)
	testappv1alpha1.RegisterRoutes(mux, server)
	testappv1.RegisterSettingsRoutes(mux, server)
	if widget != nil {
		testappv1.RegisterWidgetRoutes(mux, server)
	}

	container := restful.NewContainer()
	handlers := greeting.Handlers{
		Greet: func(name string) string { return "Hello, " + name + "!" },
	}
	for _, ws := range greeting.WebServices(handlers) {
		container.Add(ws)
	}
	mux.Handle("/", container)
	return http.MaxBytesHandler(mux, 1<<20)
}

func (*routeServer) GetHello(ctx context.Context, namespace string, req routev1alpha1.GetHelloRequest) (*routev1alpha1.GetHelloResponse, error) {
	user := ""
	if info, ok := types.AuthInfoFrom(ctx); ok {
		user = info.GetUsername()
	}
	name := ""
	if req.Params.Name != nil {
		name = *req.Params.Name
	}
	if name == "" {
		name = user
	}
	if name == "" {
		name = "world"
	}
	routeCalls.WithLabelValues("hello").Inc()

	return &routev1alpha1.GetHelloResponse{
		Message:   "Hello, " + name + "!",
		Namespace: namespace,
		User:      user,
	}, nil
}

func (*routeServer) Echo(_ context.Context, req routev1alpha1.EchoRequest) (*routev1alpha1.EchoResponse, error) {
	routeCalls.WithLabelValues("echo").Inc()

	return &routev1alpha1.EchoResponse{
		Message: req.Body.Message,
		Length:  int64(len(req.Body.Message)),
	}, nil
}

// SummarizeNotes takes and returns types that the author wrote in Go.
func (*routeServer) SummarizeNotes(_ context.Context, _ string, req testappv1alpha1.SummarizeNotesRequest) (*testappv1alpha1.SummarizeNotesResponse, error) {
	routeCalls.WithLabelValues("summarizenotes").Inc()

	out := &testappv1alpha1.SummarizeNotesResponse{Count: len(req.Body.Notes)}
	for _, note := range req.Body.Notes {
		if note.Severity != "" && note.Severity == req.Params.Severity {
			out.Notes = append(out.Notes, note)
		}
	}
	return out, nil
}

// The managed instance owns the decoded parent revision.
func (s *routeServer) DescribeWidget(context.Context, resource.Identifier, testappv1.DescribeWidgetRequest) (*testappv1.DescribeWidgetResponse, error) {
	widget := s.widget
	routeCalls.WithLabelValues("describe").Inc()

	description := fmt.Sprintf("%s is a %s widget titled %q", widget.GetName(), widget.Spec.Size, widget.Spec.Title)
	if len(widget.Spec.Tags) > 0 {
		description += ", tagged " + strings.Join(widget.Spec.Tags, ", ")
	}
	return &testappv1.DescribeWidgetResponse{Description: description + "."}, nil
}

func (*routeServer) GetSettingsResourceTest(ctx context.Context, _ resource.Identifier, _ testappv1.GetSettingsResourceTestRequest) (*testappv1.GetSettingsResourceTestResponse, error) {
	parent := routes.RequestFromContext(ctx).GetResource()
	var settings testappv1.Settings
	if err := json.Unmarshal(parent.GetRaw(), &settings); err != nil {
		return nil, fmt.Errorf("read settings: %w", err)
	}
	return &testappv1.GetSettingsResourceTestResponse{Url: settings.Spec.Endpoint}, nil
}

func (*routeServer) GetSettingsResourceTestWithPath(_ context.Context, _ resource.Identifier, req testappv1.GetSettingsResourceTestWithPathRequest) (*testappv1.GetSettingsResourceTestWithPathResponse, error) {
	return &testappv1.GetSettingsResourceTestWithPathResponse{
		"path":     req.Path.Path,
		"segments": strings.Split(req.Path.Path, "/"),
	}, nil
}
