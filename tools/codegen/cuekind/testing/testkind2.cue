package testing

testKind2: {
	kind: "TestKind2"
	plural: "testkind2s"
	codegen: ts: enabled: false
	fixedNames: ["current"]
	namingStrategy: {
		mode: "owner"
		owner: {
			owners: ["namespace", "user"]
			allowOrgAdmin: true
		}
	}
	versions: {
		"v1": {
			schema: {
				spec: {
					testField: string
				}
			}
		}
	}
}

testManifest: kinds: TestKind2: capabilities: {
	storage: listKeys: false
	search: trash: false
	provisioning: enabled: false
	ui: {
		icon:        "apps"
		route:       "/a/test-app/testkind2s/{name}"
		createRoute: "/a/test-app/testkind2s/new"
		label:       "test kind"
		labelPlural: "test kinds"
	}
}
