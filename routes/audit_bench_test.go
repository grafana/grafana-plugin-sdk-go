package routes

import (
	"context"
	"fmt"
	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"net/http"
	"testing"
)

type auditStream struct{ fakeStream }

func (*auditStream) Send(*pluginproto.CallRouteResponse) error { return nil }
func BenchmarkAuditRoute(b *testing.B) {
	for _, size := range []int{0, 1024, 1048576} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			body := make([]byte, size)
			h := NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
			req := pluginproto.CallRouteRequest_builder{Method: new("GET"), Url: new("/apis/example.ext.grafana.app/v1/namespaces/default/things/x")}.Build()
			s := &auditStream{fakeStream: fakeStream{ctx: context.Background()}}
			b.ReportAllocs()
			b.SetBytes(int64(size))
			for b.Loop() {
				if err := h.CallRoute(req, s); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
