package backend

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

func TestSettingsJSONData(t *testing.T) {
	obj := func(resource, raw string) *pluginproto.ResourceObject {
		return pluginproto.ResourceObject_builder{Resource: new(resource), Raw: []byte(raw)}.Build()
	}
	for _, tc := range []struct {
		name string
		obj  *pluginproto.ResourceObject
		want string
	}{
		{"app spec", obj("app", `{"kind":"Settings","spec":{"apiUrl":"http://api"}}`), `{"apiUrl":"http://api"}`},
		{"data source jsonData", obj("datasources", `{"spec":{"title":"A","jsonData":{"region":"eu"}}}`), `{"region":"eu"}`},
		{"no jsonData", obj("datasources", `{"spec":{"title":"A"}}`), ""},
		{"null spec", obj("app", `{"spec":null}`), ""},
		{"no object", obj("app", ""), ""},
		{"nil", nil, ""},
		{"not JSON", obj("app", `{`), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := SettingsJSONData(tc.obj)
			if tc.want == "" {
				require.Nil(t, got)
				return
			}
			require.JSONEq(t, tc.want, string(got))
		})
	}
}
