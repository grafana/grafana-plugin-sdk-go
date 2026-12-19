package resourceclient

import (
	"context"
	"testing"
)

func BenchmarkRequestConstruction(b *testing.B) {
	client, err := NewHTTPAPIClient("https://grafana.example/grafana/", nil)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		_, err := client.NewRequest(context.Background(), "GET", "/apis/example.ext.grafana.app/v1/namespaces/stacks-1/things/a%2Fb?limit=10", nil)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkListItemTypeMeta(b *testing.B) {
	for _, item := range []string{
		`{"metadata":{"name":"one"},"spec":{"title":"hello","tags":["a","b"]}}`,
		`{"apiVersion":"example/v1","kind":"Thing","metadata":{"name":"one"},"spec":{"title":"hello","tags":["a","b"]}}`,
	} {
		b.Run(item, func(b *testing.B) {
			raw := []byte(item)
			b.ReportAllocs()
			for b.Loop() {
				_ = withTypeMeta(raw, "example/v1", "Thing")
			}
		})
	}
}
