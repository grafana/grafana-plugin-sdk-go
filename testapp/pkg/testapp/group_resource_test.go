package testapp

import (
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1"
	testappv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testapp/v1alpha1"
)

func TestGeneratedGroupResource(t *testing.T) {
	// Settings uses a resource name that cannot be inferred from its kind.
	expected := schema.GroupResource{Group: "testapp.ext.grafana.app", Resource: "app"}
	require.Equal(t, expected, testappv1.SettingsKind().GroupResource())
	require.Equal(t, testappv1.WidgetKind().GroupResource(), testappv1alpha1.WidgetKind().GroupResource())
	require.Equal(t, schema.GroupResource{}, resource.Kind{}.GroupResource())
}
