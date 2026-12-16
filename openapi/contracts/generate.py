#!/usr/bin/env python3
"""Refresh Grafana's built-in OpenAPI route contracts using its offline exporter.
Usage: python3 openapi/contracts/generate.py /path/to/grafana
No Grafana server or plugin backend is started.
"""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

out = Path(__file__).resolve().parent
contracts = {}
with tempfile.TemporaryDirectory() as tmp:
    for variant in ('namespaced', 'cluster', 'dashboard'):
        group = 'dashboard.grafana.app' if variant == 'dashboard' else 'contract.grafana.app'
        kind = 'Dashboard' if variant == 'dashboard' else 'Contract'
        resource = 'dashboards' if variant == 'dashboard' else 'contracts'
        manifest = {'apiVersion': 'apps.grafana.app/v1alpha2', 'kind': 'AppManifest',
                    'metadata': {'name': 'contract'}, 'spec': {
                        'appName': 'contract', 'group': group, 'preferredVersion': 'v1',
                        'versions': [{'name': 'v1', 'served': True, 'kinds': [{
                            'kind': kind, 'plural': kind + 's', 'resource': resource,
                            'scope': 'Cluster' if variant == 'cluster' else 'Namespaced',
                            'schemas': {kind: {'type': 'object', 'properties': {
                                'spec': {'type': 'object'}, 'status': {'type': 'object'}}}},
                            'search': {'hybrid': True},
                        }]}]}}
        source, dest = Path(tmp) / 'manifest.json', Path(tmp) / 'openapi.json'
        source.write_text(json.dumps(manifest))
        subprocess.run([sys.argv[1], 'cli', 'write-openapi', str(source), '--api-version', 'v1', '-o', str(dest)], check=True)
        doc = json.loads(dest.read_text())
        # Keep the server's parameters, media types, status codes, extensions and
        # transitive schema definitions. Plugin schemas are generated from the manifest.
        contracts[variant] = {
            'paths': {p.removeprefix('/apis/' + group + '/v1'): v for p, v in doc['paths'].items()},
            'schemas': {k: v for k, v in doc['components']['schemas'].items() if not k.startswith(group + '.')},
            'list': doc['components']['schemas'][group + '.v1.' + kind + 'List'],
        }
(out / 'contracts.json').write_text(json.dumps(contracts, indent=2, sort_keys=True) + '\n')
