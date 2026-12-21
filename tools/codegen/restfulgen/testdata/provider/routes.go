package provider

import "github.com/emicklei/go-restful/v3"

type Reply struct {
	Message string `json:"message"`
}

func WebServices() []*restful.WebService {
	ws := new(restful.WebService).Path("/apis/sample.ext.grafana.app/v1").Produces(restful.MIME_JSON)
	ws.Route(ws.GET("/namespaces/{namespace}/info").To(func(*restful.Request, *restful.Response) {}).
		Operation("getInfo").
		Param(ws.QueryParameter("detail", "Detail level").DataType("integer")).
		Returns(200, "Info", Reply{}))
	ws.Route(ws.POST("/watching").To(func(*restful.Request, *restful.Response) {}).
		Operation("postWatching").
		Consumes("application/x-www-form-urlencoded").
		Param(ws.FormParameter("action", "Watching command").DataType("string").Required(true)).
		Returns(200, "Stats", Reply{}))
	return []*restful.WebService{ws}
}
