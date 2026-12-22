module example.com/project

go 1.27.5

require (
	github.com/grafana/grafana-app-sdk v0.0.0
	github.com/grafana/grafana-plugin-sdk-go v0.0.0
	github.com/grafana/grafana/apps/folder v0.0.0
	k8s.io/client-go v0.0.0
)

replace (
	github.com/grafana/grafana-app-sdk => ../stubs/appsdk
	github.com/grafana/grafana-plugin-sdk-go => ../stubs/v0
	github.com/grafana/grafana/apps/folder => ../stubs/folder
	k8s.io/client-go => ../stubs/clientgo
)
