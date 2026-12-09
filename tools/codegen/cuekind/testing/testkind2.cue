package testing

testKind2: {
	kind: "TestKind2"
	plural: "testkind2s"
	codegen: ts: enabled: false
	listKeys: false
	fixedNames: ["current"]
	namingStrategy: {
		mode: "owner"
		owner: {
			owners: ["namespace", "user"]
			allowOrgAdmin: true
		}
	}
	search: trash: false
	extensions: {
		provisioning: enabled: false
		ui: {
			icon:        "apps"
			route:       "/a/test-app/testkind2s/{name}"
			createRoute: "/a/test-app/testkind2s/new"
			label:       "test kind"
			labelPlural: "test kinds"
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
