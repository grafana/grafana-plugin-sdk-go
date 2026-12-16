# Generate the served OpenAPI document

`grafana-plugin-sdk write-openapi` renders a plugin's complete OpenAPI v3 document
from its generated AppManifest. It needs neither a running Grafana server nor a
plugin backend. Run it after `grafana-plugin-sdk generate`.

```sh
grafana-plugin-sdk write-openapi ./dist/app-manifest.json \
  --api-version v1 -o ./openapi/app-v1.json
```

Without `--api-version`, `-o` names a directory. The command writes one
`<group>-<version>.json` file for each served version. With `--api-version`, omit
`-o` to write JSON to stdout. Diagnostics go to stderr.

The command accepts AppManifest v1alpha2 JSON. A `plugin.json` beside it supplies
the plugin ID, description, version and build timestamp. Without it, the plugin
ID defaults to the manifest's `appName`. `--plugin-id` overrides that ID.
`--grafana-version` fills `info.version`; it is a label, not a selector for a
different API contract.

The document includes:

- Resource CRUD, list and status operations, with their query parameters, media
  types, responses, Kubernetes metadata and list schemas.
- Discovery and manifest-defined custom routes, including shared schemas,
  responses and examples.
- Eligible search, trash, hybrid search and list-keys routes. Like Grafana's
  offline exporter, this includes the routes a deployment could enable, subject
  to each kind's opt-outs. A deployed server may disable them with feature flags.

This describes one plugin API group/version. It does not include unrelated
Grafana API groups, legacy HTTP endpoints, or the separate app-settings API.

## Generate RTK Query clients

Use the output as `schemaFile` for
[`@rtk-query/codegen-openapi`](https://redux-toolkit.js.org/rtk-query/usage/code-generation).
An example configuration:

```json
{
  "schemaFile": "./openapi/app-v1.json",
  "apiFile": "./src/api/emptyApi.ts",
  "apiImport": "emptySplitApi",
  "outputFile": "./src/api/generated.ts",
  "exportName": "pluginApi",
  "hooks": true
}
```

`emptyApi.ts` exports the plugin's existing RTK `createApi` instance, with no
endpoints. Keep its base URL compatible with the document's absolute
`/apis/<group>/<version>/...` paths. Run the generator after exporting the spec:

```sh
npx @rtk-query/codegen-openapi openapi-config.json
```

The test app has a [working configuration](../testapp/openapi/rtk-config.json).
The SDK does not add RTK or Node dependencies to Go plugin binaries.

## Use from Go build tooling

`openapi.Build(manifest, version, openapi.BuildOptions{...})` returns a
`*spec3.OpenAPI`. An empty version selects the preferred served version.
`openapi.ServedVersions` lists the available versions. The builder does not
modify its input. Keep this import in build tooling; `openapi` is deliberately
outside the plugin runtime dependency graph.

## Grafana parity and follow-up

The reference is Grafana's
[`write-openapi` exporter](https://github.com/grafana/grafana/blob/63cebe9f95a44fd2c18ef103a20c12a5cec7974f/pkg/cmd/grafana-cli/commands/write_openapi_command.go).
The SDK retains generated contracts for built-in routes and their common
schemas in `openapi/contracts`. It combines them with the SDK's kind-schema
conversion, manifest route parsing, and example construction moved from Grafana
under Apache-2.0. This keeps Kubernetes API-server and Grafana server dependencies
out of the SDK.

Three full-document fixtures exported by Grafana 13.4.0-local cover the test app,
cluster-scoped kinds, and dashboard trash and hybrid search. Focused tests cover
endpoint opt-outs, missing status schemas, route-only manifests, legacy route
declarations and schema-less resources. One intentional correction:
schema-less component **keys** are not JSON-pointer escaped. Their `$ref` values
remain escaped; escaping both makes them unresolvable by client generators.

Changes in Grafana still require refreshing these contracts and fixtures; the
SDK does not claim compatibility with an arbitrary Grafana release. See the
[regeneration instructions](../openapi/contracts/README.md).

The companion Grafana change should:

1. Call `openapi.Build` for manifest-backed API documents and the offline exporter,
   passing plugin metadata and the Grafana build version.
2. Share endpoint eligibility and document processing with this package, retaining
   Grafana's handlers for executing requests. Apply deployment feature flags when
   serving a live document; the offline command describes all eligible routes.
3. Compare the shared renderer against Grafana's installed handlers in integration
   tests, and refresh the SDK's built-in contracts when those handlers change.
4. Remove the duplicated manifest post-processing and fix schema-less component
   key escaping in the server output.

No Grafana repository changes are included here.
