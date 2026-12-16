# Built-in OpenAPI contracts

`contracts.json` is generated from Grafana's offline `write-openapi` command.
It holds the complete standard resource operations and common schema definitions,
plus search, hybrid, trash and list-keys contracts. The renderer substitutes only
this generated input; plugin schemas and custom routes are never interpolated.

The source exporter is
[grafana/grafana at 63cebe9f](https://github.com/grafana/grafana/blob/63cebe9f95a44fd2c18ef103a20c12a5cec7974f/pkg/services/pluginsintegration/pluginroute/openapi_offline.go).
The checked-in documents were captured with the local Grafana 13.4.0-local
exporter. Grafana's OpenAPI processing and these contracts are included under
Apache-2.0 with the repository owner's permission.

Regenerate after building a Grafana binary that has `cli write-openapi`:

```sh
python3 openapi/contracts/generate.py /path/to/grafana
```

Refresh the parity fixtures from their manifest inputs with the same binary:

```sh
/path/to/grafana cli write-openapi openapi/testdata/served/testapp-manifest.json \
  --api-version v1 -o openapi/testdata/served/testapp-v1.json
```

The other two full-document fixtures are `cluster-manifest.json` (version
`v2alpha1`, output `cluster.json`) and `dashboard-manifest.json` (version `v1`,
output `dashboard.json`). Other variations use focused tests with small in-memory
inputs in `served_test.go`.
Run `go test ./openapi` and `go -C tools test ./cmd/grafana-plugin-sdk -run TestOpenAPI`.
Review the full-document differences before updating fixtures. Do not hand-edit
`contracts.json` or exporter output.

## App settings

`app-settings.json` imports the paths and schemas from Grafana's app-settings
OpenAPI fixture at `pkg/tests/apis/appplugin/testdata/test-app-with-backend-v0alpha1.json`
(local Grafana revision `1e4218b6b35ca52945bae17eee4c72bde1545b01`). It is included
under Apache-2.0 with the same authorization as the other contracts. Unlike the
manifest exporter, this fixture is produced by Grafana's settings API tests.

```sh
python3 openapi/contracts/import_settings.py /path/to/grafana
```

The SDK substitutes the manifest group/version and inserts the declared `spec`
and secure-value schemas. Tests compare the untyped output to the complete
imported contract and check typed settings and singleton custom routes. There is
no second copy of the full settings document in testdata.

`import_settings.py` also imports `datasource-settings.json` from Grafana's
`pkg/tests/apis/openapi_snapshots/grafana-testdata-datasource.datasource.grafana.app-v0alpha1.json`.
It keeps datasource CRUD and host-owned subresources, omits the testdata plugin's
custom resource routes and examples, and substitutes Grafana's generic datasource
spec for testdata's spec. A manifest replaces that generic spec when it declares
one. Query requests retain the host's generic query shape; plugin-specific query
schema generation is separate from health details.
