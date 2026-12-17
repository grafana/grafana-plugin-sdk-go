module example.com/stay

go 1.27.5

require (
	example.com/sharedlib v0.0.0
	github.com/grafana/grafana-app-sdk v0.0.0
	k8s.io/client-go v0.0.0
)

replace (
	example.com/sharedlib => ../stubs/sharedlib
	github.com/grafana/grafana-app-sdk => ../stubs/appsdk
	k8s.io/client-go => ../stubs/clientgo
)
