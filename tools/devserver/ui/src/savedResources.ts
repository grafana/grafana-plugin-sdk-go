import type { ManifestKind, ManifestView, SavedResource } from './api';

// pathName is the name of a saved object in a request's path: the name, with its variant.
export function pathName(o: SavedResource): string {
  return o.variant ? `${o.name}~${o.variant}` : o.name;
}

// savedOf returns the saved objects of a kind in group: those of its resource, at any version, with
// one of its fixed names if it has them.
export function savedOf(resources: SavedResource[], group: string, kind: ManifestKind): SavedResource[] {
  return resources.filter(
    (o) =>
      !o.error &&
      o.group === group &&
      o.resource === kind.resource &&
      (!kind.fixedNames || kind.fixedNames.includes(o.name))
  );
}

// firstChoice is the object a kind's list starts with: one without a variant in the default
// namespace, if there is one.
export function firstChoice(objects: SavedResource[]): SavedResource | undefined {
  return (
    objects.find((o) => !o.variant && (o.namespace ?? 'default') === 'default') ??
    objects.find((o) => !o.variant) ??
    objects[0]
  );
}

// Match the resource segment only. A custom route may also have a parameter called name.
export function pathChoices(
  api: ManifestView['apis'][number],
  resources: SavedResource[],
  path: string,
  field: string,
  namespace?: string
): string[] {
  const root = `/apis/${api.group}/${api.version}/`;
  if (!path.startsWith(root) || (field !== 'namespace' && field !== 'name')) return [];
  const parts = path.slice(root.length).split('/');
  const namespaced = parts[0] === 'namespaces' && parts[1] === '{namespace}';
  const offset = namespaced ? 2 : 0;
  const kind = api.kinds.find((k) => k.namespaced === namespaced && k.resource === parts[offset]);
  if (!kind) return [];
  const objects = savedOf(resources, api.group, kind).filter((o) => !!o.namespace === namespaced);
  const preferred = firstChoice(objects);
  if (!preferred) return [];
  if (field === 'namespace' && namespaced) {
    return [...new Set([preferred, ...objects].map((o) => o.namespace!))];
  }
  if (field !== 'name' || parts[offset + 1] !== '{name}') return [];
  const matches = namespaced ? objects.filter((o) => o.namespace === (namespace || preferred.namespace)) : objects;
  const first = firstChoice(matches);
  return first ? [...new Set([first, ...matches].map(pathName))] : [];
}

// Settings paths have a literal "instance" segment, not a name parameter.
export function savedInstances(
  api: ManifestView['apis'][number],
  resources: SavedResource[],
  path: string,
  namespace: string
): string[] {
  const base = `/apis/${api.group}/${api.version}/namespaces/{namespace}/app/instance`;
  if (path !== base && !path.startsWith(base + '/')) return [];
  const kind = api.kinds.find((k) => k.kind === 'Settings' && k.resource === 'app');
  if (!kind) return [];
  const objects = savedOf(resources, api.group, kind).filter((o) => o.namespace === namespace && o.name === 'instance');
  return objects.map(pathName).sort();
}
