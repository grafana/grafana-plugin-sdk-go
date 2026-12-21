// Package greeting declares Go-first routes for the test app.
package greeting

import (
	"net/http"

	"github.com/emicklei/go-restful/v3"
)

type Greeting struct {
	Message string `json:"message"`
}

// WebServices is used both by the generator and the running plugin.
func WebServices() []*restful.WebService {
	ws := new(restful.WebService).Path("/apis/testapp.ext.grafana.app/v1alpha1").Produces(restful.MIME_JSON)
	ws.Route(ws.GET("/greet/{person}").To(greet).
		Operation("greetPerson").
		Doc("Greet a person by name").
		Param(ws.PathParameter("person", "Who to greet").DataType("string")).
		Returns(http.StatusOK, "Greeting", Greeting{}))
	return []*restful.WebService{ws}
}

func greet(req *restful.Request, res *restful.Response) {
	_ = res.WriteEntity(Greeting{Message: "Hello, " + req.PathParameter("person") + "!"})
}
