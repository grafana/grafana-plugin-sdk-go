package templates

import (
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClientRouteConflicts(t *testing.T) {
	for _, name := range []string{"TypedClient", "Get", "ListAll", "SubresourceRequest", "UpdateStatus"} {
		t.Run(name, func(t *testing.T) {
			err := WriteGoResourceClient(GoResourceClientMetadata{
				KindName:     "Widget",
				Subresources: []GoResourceClientSubresource{{FieldName: "Status", Subresource: "status"}},
				CustomRoutes: []GoClientCustomRoute{{TypeName: name, Method: "GET", Path: "/describe"}},
			}, io.Discard)
			require.ErrorContains(t, err, "WidgetClient: route GET /describe conflicts with client member "+name)
		})
	}

	route := GoClientCustomRoute{TypeName: "Hello", Method: "GET", Path: "/hello"}
	err := WriteGoCustomRouteClient(GoCustomRouteClientMetadata{
		NamespacedRoutes: []GoClientCustomRoute{route},
		ClusterRoutes:    []GoClientCustomRoute{route},
	}, io.Discard)
	require.ErrorContains(t, err, "CustomRouteClient: route GET /hello conflicts with client member Hello")
}
