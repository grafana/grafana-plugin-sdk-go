const fs = require('node:fs');
const path = require('node:path');
const { json } = require('node:stream/consumers');
const [dir, group, apiVersion, outputRoot] = process.argv.slice(1);
const { generateEndpoints } = require(require.resolve('@rtk-query/codegen-openapi', {
  paths: [path.resolve(outputRoot), process.cwd()],
}));
const root = `/apis/${group}/${apiVersion}`;
const schemaFile = path.join(dir, 'schema.json');

// Match grafana/grafana packages/grafana-openapi/src/scripts/schema-name.ts.
// The published @grafana/openapi package only exports the processed documents.
const version = /^v\d+[a-zA-Z0-9]*$/;
const unescapePointer = (value) => value.replace(/~1/g, '/').replace(/~0/g, '~');
const escapePointer = (value) => value.replace(/~/g, '~0').replace(/\//g, '~1');

function pascalCase(value) {
  return value.split(/[^a-zA-Z0-9]+/).filter(Boolean).map((word) => word[0].toUpperCase() + word.slice(1)).join('');
}

function schemaName(key, groupLabel) {
  const name = unescapePointer(key);
  const parts = name.split('.');
  const index = parts.findIndex((part) => version.test(part));
  const base = index >= 0 && index + 1 < parts.length ? parts.slice(index + 1).join('.') : name;

  const segments = name.split(/[./]/);
  const packageEnd = segments.findIndex((part) => version.test(part));
  if (packageEnd <= 0) {
    return { key, base, qualified: pascalCase(groupLabel) + base, priority: 1 };
  }
  const local = segments.slice(0, packageEnd).some((part) => part.toLowerCase() === groupLabel);
  const grafana = name.startsWith('com.github.grafana.') || name.startsWith('github.com/grafana/');
  const qualified = grafana ? pascalCase(segments[packageEnd - 1]) + base : pascalCase(name);
  return { key, base, qualified, priority: local ? 1 : 0 };
}

function renameSchemas(schema, group) {
  const schemas = schema.components?.schemas;
  if (!schemas) {
    return;
  }
  // Imported types keep their short names across groups. Break ties by key
  // so a change in document order cannot rename the generated types.
  const label = group.split('.')[0].toLowerCase();
  const ordered = Object.keys(schemas).sort().map((key) => schemaName(key, label));
  ordered.sort((a, b) => a.priority - b.priority);
  const names = new Map();
  const taken = new Set();
  for (const { key, base, qualified } of ordered) {
    let name = taken.has(base) ? qualified : base;
    for (let suffix = 2; taken.has(name); suffix++) {
      name = qualified + suffix;
    }
    names.set(key, name);
    taken.add(name);
  }

  const prefix = '#/components/schemas/';
  function updateRefs(value) {
    if (!value || typeof value !== 'object') {
      return;
    }
    if (typeof value.$ref === 'string' && value.$ref.startsWith(prefix)) {
      const [key, ...tail] = value.$ref.slice(prefix.length).split('/');
      const name = names.get(key) ?? names.get(unescapePointer(key));
      if (name) {
        value.$ref = prefix + [escapePointer(name), ...tail].join('/');
      }
    }
    Object.values(value).forEach(updateRefs);
  }
  updateRefs(schema);
  schema.components.schemas = Object.fromEntries(Object.entries(schemas).map(([key, value]) => [names.get(key), value]));
}

async function generate(schema) {
  renameSchemas(schema, group);
  const paths = {};

  // A single API can serve both cluster and namespaced resources. Only the
  // latter need the current Grafana namespace supplied by the base query.
  for (const [absolute, item] of Object.entries(schema.paths)) {
    const relative = absolute.slice(root.length);
    if (relative.startsWith('/namespaces/{namespace}/')) {
      for (const operation of [item, ...Object.values(item)]) {
        if (operation?.parameters) {
          operation.parameters = operation.parameters.filter((p) => p.in !== 'path' || p.name !== 'namespace');
        }
      }
    }
    paths[relative.replace(/^\/namespaces\/\{namespace\}\//, '/namespaces/-/')] = item;
  }

  fs.writeFileSync(schemaFile, JSON.stringify({ ...schema, paths }));
  const endpoints = await generateEndpoints({
    schemaFile,
    apiFile: './baseAPI.gen.ts',
    exportName: 'generatedAPI',
    tag: true,
    hooks: { queries: true, lazyQueries: true, mutations: true },
    filterEndpoints: (_, { path }) => !/^\/(?:namespaces\/-\/)?[^/]+\/(search(?:\/hybrid)?|trash)$/.test(path),
  });
  fs.writeFileSync(path.join(dir, 'endpoints.gen.ts'), endpoints);
}

json(process.stdin).then(generate).catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
