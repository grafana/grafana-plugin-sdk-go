package testapp

import (
	"testing"

	"github.com/stretchr/testify/require"

	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1"
)

// The generated route parameter objects copy their parameters.
func TestRouteParamsDeepCopy(t *testing.T) {
	name := "grafana"
	in := testappv1.GetHelloRequestParamsObject{Name: &name}

	out, ok := in.DeepCopyObject().(*testappv1.GetHelloRequestParamsObject)
	require.True(t, ok)
	require.NotNil(t, out.Name)
	require.Equal(t, "grafana", *out.Name)

	name = "changed"
	require.Equal(t, "grafana", *out.Name, "the copy must not share the parameter")
}
