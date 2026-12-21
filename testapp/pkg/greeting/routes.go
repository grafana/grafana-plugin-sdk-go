// Package greeting declares Go-first routes for the test app.
package greeting

import (
	"net/http"

	"github.com/emicklei/go-restful/v3"

	"github.com/grafana/grafana-plugin-sdk-go/v3/routes"
)

type Greeting struct {
	Message string `json:"message"`
}

// Handlers receives its dependencies from the plugin at runtime.
type Handlers struct {
	Greet func(string) string
}

// WebServices binds methods without using dependencies during generation.
func WebServices(h Handlers) []*restful.WebService {
	ws := new(restful.WebService).Path("/apis/testapp.ext.grafana.app/v1alpha1").Produces(restful.MIME_JSON)
	ws.Route(ws.GET("/greet/{person}").To(h.greet).
		Operation("greetPerson").
		Metadata(routes.ExtensionAuthzResource, "greetings").
		Metadata(routes.ExtensionAuthzVerb, "get").
		Doc("Greet a person by name").
		Param(ws.PathParameter("person", "Who to greet").DataType("string")).
		Returns(http.StatusOK, "Greeting", Greeting{}))
	return []*restful.WebService{ws}
}

func (h Handlers) greet(req *restful.Request, res *restful.Response) {
	_ = res.WriteEntity(Greeting{Message: h.Greet(req.PathParameter("person"))})
}
