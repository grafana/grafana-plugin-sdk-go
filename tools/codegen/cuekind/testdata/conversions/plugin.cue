package kinds

plugin: {
	id: "example-app"
	server: false
	apis: "example-app": {
		v1alpha1: kinds: [{
			kind: "Connection"
			schema: spec: {title: string, retries?: int}
			secure: [{key: "token"}, {key: "certificate"}]
		}]
		v1beta1: kinds: [{
			kind: "Connection"
			schema: spec: {displayName: string, retries?: int, enabled: bool}
			secure: [{key: "token"}, {key: "certificate"}]
		}]
		v1: kinds: [{
			kind: "Settings", resource: "app", schema: spec: {}, health: endpoint: true
		}, {
			kind: "Connection"
			schema: spec: {displayName: string, retries?: int, enabled: bool}
			secure: [{key: "apiToken"}, {key: "certificate"}]
		}]
		v2: kinds: [{
			kind: "Connection"
			schema: spec: {displayName: string, retries: int, enabled: bool}
			secure: [{key: "certificate"}]
		}]
	}
	conversions: "example-app": Connection: {
		source: v1alpha1: target: v1beta1: {
			engine: "risor"
			script: """
				const {title, ...rest} = object.spec;
				{...object, spec: {...rest, displayName: title, enabled: true}}
				"""
		}
		source: v1beta1: target: v1alpha1: {
			engine: "risor"
			script: """
				const {displayName, enabled, ...rest} = object.spec;
				{...object, spec: {...rest, title: displayName}}
				"""
		}
		source: v1beta1: target: v1: {
			engine: "risor"
			script: """
				const {secure = null, ...resource} = object;
				const {token = null, ...rest} = secure ?? {};
				if (secure == null) {resource}
				else {{...resource, secure: if (token == null) {rest} else {{...rest, apiToken: token}}}}
				"""
		}
		source: v1: target: v1beta1: {
			engine: "risor"
			script: """
				const {secure = null, ...resource} = object;
				const {apiToken = null, ...rest} = secure ?? {};
				if (secure == null) {resource}
				else {{...resource, secure: if (apiToken == null) {rest} else {{...rest, token: apiToken}}}}
				"""
		}
		source: v1: target: v2: {
			engine: "risor"
			script: """
				const {apiToken = null, ...rest} = object.secure ?? {};
				const meta = object.metadata ?? {};
				{
				    ...object,
				    metadata: {...meta, labels: {...(meta.labels ?? {}), migrated: "true"}},
				    spec: {...object.spec, retries: object.spec.retries ?? 3},
				    secure: rest
				}
				"""
		}
		// The discarded token cannot be recovered on downgrade.
		source: v2: target: v1: {
			engine: "risor"
			script: "object"
		}
	}
}
