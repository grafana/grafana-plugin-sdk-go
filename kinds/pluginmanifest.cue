package kinds

import "strings"

pluginManifestDefinitionAPI: {
	appName:       "plugin-manifest"
	groupOverride: "app.grafana.app"
	versions: v1alpha1: {
		codegen: ts: enabled: false
		kinds: [pluginManifest, groupDefinition]
	}
}

pluginManifest: {
	kind:       "PluginManifest"
	namespaced: false
	codegen: ts: enabled: false
	schema: {
		spec: {
			// ID identifies the plugin and its settings API group.
			id:           string & =~"^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$" & =~"-(app|datasource)$" & strings.MaxRunes(253)
			title?:       string
			description?: string
			version?:     string

			// APIs declares the plugin ID group, its .datasource.grafana.app group, and groups ending in .ext.grafana.app.
			apis: [...#API]

			// Server declares that this plugin serves handlers over gRPC.
			server: bool

			// Named background tasks available for target selection.
			runnable?: [...#Runnable]

			// Roles and requested permissions apply across every API version.
			roles?:  #Roles
			access?: #Access
		}

		#Roles: {
			declare?: {[string]: #Role}
			bindings?: {
				viewer?: [...string]
				editor?: [...string]
				admin?: [...string]
				// TODO: Consider additional binding groups when host support is defined.
			}
		}

		#Access: {
			// Granted to the plugin itself and delegated on caller tokens.
			kinds?: [...#KindPermission]
			// Delegated on caller tokens only.
			delegated?: [...#KindPermission]
			// Temporary legacy IAM action/scope grants.
			permissions?: [...#Permission]
		}
		#Permission: {action: string, scope: string}
		#KindPermission: {group: string, resource: string, actions?: [...string]}
		#Role: {
			title:       string
			description: string
			kinds?: [...#RoleKind]
		}

		// Generation resolves optional groups in source CUE. Output groups are explicit.
		// These grants apply across all versions; version is not part of access policy.
		#RoleKind: {group: string, kind: string, verbs?: [...string], permissionSet?: string}

		// Each group is an independently versioned GroupDefinition document.
		#API: {
			apiVersion: string
			kind:       "GroupDefinition"
			metadata?: {[string]: _}
			spec: {[string]: _}
			status?: {[string]: _}
		}

		#Runnable: {
			// The runnables target identifier
			target: string & =~"^[a-z0-9]([-a-z0-9]{0,13}[a-z0-9])?$" & !="all" & !="none"

			// Explain what the target does (if non obvious from the target name)
			description?: string

			// TODO, this could have permissions declared that are different than the server required permissions
		}
	}
}

pluginManifestDefinition: {
	id:     "grafana-sdk-app"
	server: false
	apis: {"app.grafana.app": pluginManifestDefinitionAPI}
}
