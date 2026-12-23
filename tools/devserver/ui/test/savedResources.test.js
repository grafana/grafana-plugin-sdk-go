import assert from 'node:assert/strict';
import test from 'node:test';
import { pathChoices, savedInstances } from '../src/savedResources.ts';

const api = {
  group: 'testapp-app',
  version: 'v1',
  kinds: [
    { resource: 'widgetlayouts', namespaced: true },
    { resource: 'widgetpresets', namespaced: false },
  ],
};
const path = '/apis/testapp-app/v1/namespaces/{namespace}/widgetlayouts/{name}';
const main = { group: api.group, namespace: 'default', resource: 'widgetlayouts', name: 'main' };
const resources = [
  { ...main, namespace: 'alpha', name: 'other' },
  { ...main, variant: 'invalid' },
  main,
  { ...main, name: 'broken', error: 'invalid JSON' },
  { ...main, group: 'another-app', name: 'unrelated' },
  { group: api.group, resource: 'widgetpresets', name: 'compact' },
];

test('prefer a default namespace object and scope the names to the selected namespace', () => {
  assert.deepEqual(pathChoices(api, resources, path, 'namespace'), ['default', 'alpha']);
  assert.deepEqual(pathChoices(api, resources, path, 'name'), ['main', 'main~invalid']);
  assert.deepEqual(pathChoices(api, resources, path, 'name', 'alpha'), ['other']);
  assert.deepEqual(pathChoices(api, resources.slice(0, 1), path, 'name'), ['other']);
});

test('cluster-scoped objects have names only', () => {
  const preset = '/apis/testapp-app/v1/widgetpresets/{name}';
  assert.deepEqual(pathChoices(api, resources, preset, 'name'), ['compact']);
  assert.deepEqual(pathChoices(api, resources, preset, 'namespace'), []);
});

test('leave unrelated parameters and resources without files alone', () => {
  assert.deepEqual(pathChoices(api, [], path, 'namespace'), []);
  assert.deepEqual(pathChoices(api, [], path, 'name'), []);
  assert.deepEqual(pathChoices(api, resources, path.replace('widgetlayouts', 'custom'), 'name'), []);
  assert.deepEqual(pathChoices(api, resources, path.replace('{name}', 'custom/{name}'), 'name'), []);
});

test('saved instances belong to one namespace and only appear on fixed app settings paths', () => {
  const settings = {
    ...api,
    kinds: [{ kind: 'Settings', resource: 'app', namespaced: true, fixedNames: ['instance'] }],
  };
  const instance = { ...main, resource: 'app', name: 'instance' };
  const files = [
    { ...instance, variant: 'invalid' },
    instance,
    { ...instance, namespace: 'alpha', variant: 'only' },
    { ...instance, name: 'other' },
    { ...instance, variant: 'broken', error: 'invalid JSON' },
  ];
  const base = '/apis/testapp-app/v1/namespaces/{namespace}/app/instance';
  const choices = (path, ns = 'default') => savedInstances(settings, files, path, ns);
  assert.deepEqual(choices(base), ['instance', 'instance~invalid']);
  assert.deepEqual(choices(base + '/health'), ['instance', 'instance~invalid']);
  assert.deepEqual(choices(base + '/resources/test', 'alpha'), ['instance~only']);
  assert.deepEqual(choices(base, 'missing'), []);
  assert.deepEqual(choices(base + 's'), []);
  assert.deepEqual(choices(path), []);
});
