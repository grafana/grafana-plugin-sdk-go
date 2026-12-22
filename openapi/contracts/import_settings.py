#!/usr/bin/env python3
"""Import Grafana's app and datasource settings OpenAPI fixtures without starting a server.
Usage: python3 openapi/contracts/import_settings.py /path/to/grafana
"""
import json
from pathlib import Path
import sys

source = Path(sys.argv[1]) / 'pkg/tests/apis/appplugin/testdata/test-app-with-backend-v0alpha1.json'
doc = json.loads(source.read_text())
# Keep Grafana's complete singleton paths and schemas, but no plugin metadata.
contract = {'paths': doc['paths'], 'schemas': doc['components']['schemas']}
(Path(__file__).parent / 'app-settings.json').write_text(
    json.dumps(contract, indent=2, sort_keys=True) + '\n')

# Datasources retain named instances. Import only host-owned paths; testdata's
# custom resource endpoints and examples are plugin-specific.
source = Path(sys.argv[1]) / 'pkg/tests/apis/openapi_snapshots/grafana-testdata-datasource.datasource.grafana.app-v0alpha1.json'
doc = json.loads(source.read_text())
paths = {p: v for p, v in doc['paths'].items()
         if '/resources/' not in p and not p.endswith('/datasources/{name}/query')}
schemas = doc['components']['schemas']
# v3 supplies the query operation and its models in openapi/query.go.
for key in ('QueryRequestSchema',
            'com.github.grafana.grafana-plugin-sdk-go.backend.DataResponse',
            'com.github.grafana.grafana.pkg.apis.datasource.v0alpha1.QueryDataResponse'):
    del schemas[key]
schemas['DataSourceSpec'] = schemas['com.github.grafana.grafana.pkg.apis.datasource.v0alpha1.UnstructuredSpec']
def without_examples(value):
    if isinstance(value, dict):
        return {k: without_examples(v) for k, v in value.items() if k not in ('example', 'examples')}
    if isinstance(value, list):
        return [without_examples(v) for v in value]
    return value
contract = without_examples({'paths': paths, 'schemas': schemas})
(Path(__file__).parent / 'datasource-settings.json').write_text(
    json.dumps(contract, indent=2, sort_keys=True) + '\n')
