package app

import (
	"testing"

	"github.com/grafana/grafana-app-sdk/app"
	"github.com/grafana/grafana-app-sdk/resource"
)

func TestStore(t *testing.T) {
	var _ resource.Store
}

// echoRequest fills app-sdk's route request, which stays, so its identifier stays app-sdk's.
func echoRequest(namespace string) *app.CustomRouteRequest {
	return &app.CustomRouteRequest{Path: "/echo", ResourceIdentifier: resource.FullIdentifier{Namespace: namespace}}
}

// requestFor fills it with an identifier made elsewhere, whose type moves to v3.
func requestFor(id resource.FullIdentifier) app.CustomRouteRequest {
	return app.CustomRouteRequest{ResourceIdentifier: id}
}

func TestEcho(t *testing.T) {
	if echoRequest("default").ResourceIdentifier.Namespace != requestFor(resource.FullIdentifier{Namespace: "default"}).ResourceIdentifier.Namespace {
		t.Fatal("namespace differs")
	}
}
