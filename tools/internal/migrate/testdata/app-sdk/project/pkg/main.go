// Command project is an app with v0 health checks and Grafana's folder kind.
package main

import (
	"fmt"

	sdkplugin "github.com/grafana/grafana-app-sdk/plugin"
	sdkres "github.com/grafana/grafana-app-sdk/resource"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/auth"
	folderv1 "github.com/grafana/grafana/apps/folder/pkg/apis/folder/v1"

	widgetv1 "example.com/project/pkg/generated/widget/v1"
	otherv1 "example.com/project/pkg/other/v1"
	"example.com/project/pkg/wiring"
)

func main() {
	// Only the plugin ID goes with the provider, so this becomes v3's plugin.Run.
	if err := sdkplugin.Run(wiring.Provider(), sdkplugin.WithPluginID("project-app")); err != nil {
		panic(err)
	}
	_ = backend.CheckHealthResult{Status: backend.HealthStatusOk}
	fmt.Println(auth.GetEnv(auth.EnvVarAPIAccessRouterURL), folderv1.Folder{}, widgetv1.GroupVersion, otherv1.Thing{})
	_ = widgetv1.WidgetClient{}
	_, _ = widgetv1.NewWidgetClientFromGenerator(nil)
	_ = widgetv1.WidgetJSONCodec{}
	_ = []sdkres.SimpleSchemaOption{sdkres.WithScope(sdkres.NamespacedScope), sdkres.WithScope(sdkres.ClusterScope)}
	_ = sdkres.NewSimpleSchema("widget.example.app", "v1", &sdkres.UntypedObject{}, &sdkres.UntypedList{}, sdkres.WithKind("Widget"), sdkres.WithScope(sdkres.ClusterScope))
}
