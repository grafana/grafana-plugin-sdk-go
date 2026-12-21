package testapp

import (
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
	"github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/manifestdata"
	testappv1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1"
	testappv1alpha1 "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/apis/testappapp/v1alpha1"
)

func TestGeneratedGroupResource(t *testing.T) {
	// Settings uses a resource name that cannot be inferred from its kind.
	expected := schema.GroupResource{Group: "testapp-app", Resource: "app"}
	require.Equal(t, expected, testappv1.SettingsKind().GroupResource())
	require.Equal(t, testappv1.WidgetKind().GroupResource(), testappv1alpha1.WidgetKind().GroupResource())
	require.Equal(t, schema.GroupResource{}, resource.Kind{}.GroupResource())
}

func TestWidgetPresetScope(t *testing.T) {
	preset := testappv1.WidgetPresetKind()
	require.Equal(t, schema.GroupResource{Group: "testapp-app", Resource: "widgetpresets"}, preset.GroupResource())
	require.True(t, preset.ClusterScoped)
	require.False(t, testappv1.WidgetKind().ClusterScoped)

	for _, group := range manifestdata.PluginManifest().APIs {
		if group.Group == preset.Group {
			kind := group.Kinds["WidgetPreset"]
			require.NotNil(t, kind.ClusterScoped)
			require.True(t, kind.ClusterScoped.UserReadable)
			return
		}
	}
	t.Fatal("missing testapp-app group")
}

func TestGeneratedKindFactories(t *testing.T) {
	k := testappv1.WidgetKind()
	obj := k.NewObject()
	require.IsType(t, &testappv1.Widget{}, obj)
	require.NotSame(t, obj, k.NewObject())
	require.Equal(t, testappv1.NewWidget(), obj)
	list := k.NewList()
	require.IsType(t, &testappv1.WidgetList{}, list)
	require.NotSame(t, list, k.NewList())
}
