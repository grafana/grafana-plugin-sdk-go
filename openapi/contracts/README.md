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
