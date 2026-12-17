module example.com/decide

go 1.27.5

require (
	github.com/grafana/grafana-app-sdk v0.0.0
	k8s.io/client-go v0.0.0
)

replace (
	github.com/grafana/grafana-app-sdk => ../stubs/appsdk
	k8s.io/client-go => ../stubs/clientgo
)
