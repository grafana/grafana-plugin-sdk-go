package plugin

import (
	"context"
	pluginproto "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"testing"
	"time"
)

func BenchmarkAuditInstance(b *testing.B) {
	for _, idle := range []time.Duration{0, time.Minute} {
		for _, parallel := range []bool{false, true} {
			name := "serial"
			if parallel {
				name = "parallel"
			}
			b.Run(idle.String()+"/"+name, func(b *testing.B) {
				m, err := newInstanceManager("", Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (Instance, error) { return Instance{}, nil }, InstanceConfig{IdleTimeout: idle})
				if err != nil {
					b.Fatal(err)
				}
				b.Cleanup(func() {
					if err := m.close(); err != nil {
						b.Error(err)
					}
				})
				parent := runtimeParent("a")
				ctx := context.Background()
				e, err := m.acquire(ctx, parent)
				if err != nil {
					b.Fatal(err)
				}
				m.release(e)
				b.ReportAllocs()
				b.ResetTimer()
				if parallel {
					b.RunParallel(func(pb *testing.PB) {
						for pb.Next() {
							e, err := m.acquire(ctx, parent)
							if err != nil {
								b.Error(err)
								return
							}
							m.release(e)
						}
					})
				} else {
					for b.Loop() {
						e, err := m.acquire(ctx, parent)
						if err != nil {
							b.Fatal(err)
						}
						m.release(e)
					}
				}
			})
		}
	}
}
