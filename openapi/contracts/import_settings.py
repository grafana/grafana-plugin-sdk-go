#!/usr/bin/env python3
"""Import Grafana's app-settings OpenAPI fixture without starting a server.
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
