package testing

testPlugin: {
	id: "test-app"
	server: true
	apis: {"testapp.ext.grafana.app": testManifest}
}

customPlugin: {
	id: "custom-app"
	server: true
	apis: {"customapp.ext.grafana.app": customManifest}
}

integrationPlugin: {
	id: "integration"
	server: true
	apis: {"integration.ext.grafana.app": integrationManifest}
}
