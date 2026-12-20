# Legacy AppManifest fixtures

`app-sdk-generated.json` is copied without edits from grafana-app-sdk commit
`d8c2f895`, `codegen/testing/golden_generated/manifest/custom-app-manifest.json.txt`.
It exercises importing actual app-sdk output through the migration command.

`testapp.json` preserves the SDK's legacy OpenAPI fixture from commit `1b574549`.

`app-sdk-role-routes.json` comes from the adjacent `test-app-manifest.json.txt`.
Its legacy role route grants need manual migration; the command must explain that
and leave the output absent.
