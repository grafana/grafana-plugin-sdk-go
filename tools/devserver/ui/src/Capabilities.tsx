import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  CallResult,
  HTTPRequest,
  ManifestEndpoint,
  ManifestKind,
  ManifestView,
  SavedResource,
  call,
  getManifest,
} from './api';
import { canonical } from './Diff';
import { HTTPResult } from './HTTPResult';
import { JSONEditor, parseJSON } from './JSONEditor';
import { setURLParam, urlParam } from './url';
import { SavedResources, useResources } from './Resources';
import { ResultHead, Token, TokenHint, TokenSent, pretty, useCall, useStream } from './shared';
import { StatusView } from './Status';

type API = ManifestView['apis'][number];

// pathName is the name of a saved object in a request's path: the name, with its variant.
function pathName(o: SavedResource): string {
  return o.variant ? `${o.name}~${o.variant}` : o.name;
}

// savedOf returns the saved objects of a kind in group: those of its resource, at any version, with
// one of its fixed names if it has them.
function savedOf(resources: SavedResource[], group: string, kind: ManifestKind): SavedResource[] {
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
function firstChoice(objects: SavedResource[]): string | undefined {
  const preferred =
    objects.find((o) => !o.variant && (o.namespace ?? 'default') === 'default') ??
    objects.find((o) => !o.variant) ??
    objects[0];
  return preferred?.file;
}

// endpointRow is an endpoint with the API version that declares it.
type EndpointRow = { api: API; endpoint: ManifestEndpoint };

interface GroupView {
  group: string;
  // unserved are the group's versions that are not served.
  unserved: string[];
  // resources are the group's resources with endpoints the plugin answers, in the order the
  // manifest declares their kinds, then the routes on no resource, with resource "".
  resources: { resource: string; kind?: ManifestKind; rows: EndpointRow[] }[];
}

// byGroup arranges the endpoints the plugin answers by group, then resource, across versions,
// keeping those that match filter. Only endpoints the dev server calls are listed: CRUD is the API
// server's, and proxy routes run in Grafana.
function byGroup(apis: API[], filter: string): GroupView[] {
  const match = filter.trim().toLowerCase();
  const groups: GroupView[] = [];
  for (const api of apis) {
    let group = groups.find((g) => g.group === api.group);
    if (!group) {
      group = { group: api.group, unserved: [], resources: [] };
      groups.push(group);
    }
    if (!api.served) group.unserved.push(api.version);
    const sectionFor = (resource: string) => {
      let section = group.resources.find((r) => r.resource === resource);
      if (!section) {
        section = { resource, kind: api.kinds.find((k) => k.resource === resource), rows: [] };
        group.resources.push(section);
      }
      return section;
    };
    for (const kind of api.kinds) {
      sectionFor(kind.resource);
    }
    for (const endpoint of api.endpoints) {
      if (!endpoint.tester) continue;
      const section = sectionFor(endpoint.resource ?? '');
      const text = `${api.group} ${api.version} ${section.kind?.kind ?? ''} ${endpoint.method} ${endpoint.path} ${
        endpoint.category
      } ${endpoint.summary ?? ''}`;
      if (text.toLowerCase().includes(match)) section.rows.push({ api, endpoint });
    }
  }
  for (const group of groups) {
    group.resources = group.resources
      .filter((r) => r.rows.length > 0)
      .sort((a, b) => Number(a.resource === '') - Number(b.resource === ''));
  }
  return match === '' ? groups : groups.filter((g) => g.resources.length > 0);
}

export function Capabilities({ token }: { token: Token }) {
  const [manifest, setManifest] = useState<ManifestView>();
  const [error, setError] = useState<string>();
  const [loading, setLoading] = useState(false);
  const [filter, setFilter] = useState('');
  const saved = useResources();
  // chosen is the file picked for each group and resource.
  const [chosen, setChosen] = useState<Record<string, string>>({});
  // open is the one endpoint shown open, as "METHOD path", kept in the URL.
  const [open, setOpenState] = useState(() => urlParam('endpoint'));
  const setOpen = (key: string | undefined) => {
    setOpenState(key);
    setURLParam('endpoint', key);
  };
  // Scroll to the endpoint the URL opens once it is listed.
  const scrolled = useRef(false);
  useEffect(() => {
    if (manifest && open && !scrolled.current) {
      scrolled.current = true;
      document.getElementById(endpointID(open))?.scrollIntoView({ block: 'start' });
    }
  }, [manifest, open]);
  const refresh = useCallback(async () => {
    setLoading(true);
    saved.refresh();
    try {
      setManifest(await getManifest());
      setError(undefined);
    } catch (e) {
      setManifest(undefined);
      setError(String(e));
    } finally {
      setLoading(false);
    }
  }, [saved.refresh]);
  useEffect(() => {
    void refresh();
  }, [refresh]);

  const resources = saved.resources?.resources ?? [];
  const groups = useMemo(() => (manifest ? byGroup(manifest.apis, filter) : []), [manifest, filter]);
  // selectedFor returns the saved object picked for a kind, or the first, or none.
  const selectedFor = (group: string, kind?: ManifestKind): SavedResource | undefined => {
    if (!kind) return undefined;
    const objects = savedOf(resources, group, kind);
    const file = chosen[`${group}/${kind.resource}`];
    return objects.find((o) => o.file === file) ?? objects.find((o) => o.file === firstChoice(objects));
  };

  return (
    <section>
      <div className="actions">
        <h2>Plugin capabilities</h2>
        <button onClick={refresh} disabled={loading}>
          {loading ? 'Loading…' : 'Refresh'}
        </button>
      </div>
      {error && <p className="error">{error}</p>}
      {manifest && !manifest.exists && (
        <p className="muted">
          No manifest found at <code>{manifest.file || '(no file selected)'}</code>. Select a plugin.api.json with{' '}
          <code>dev --manifest path/to/plugin.api.json</code>.
        </p>
      )}
      {manifest?.exists && (
        <>
          <p>
            <strong>{manifest.name || manifest.id}</strong> <code>{manifest.id}</code> {manifest.version}
          </p>
          <p>
            <span className="badge">Server: {manifest.server ? 'enabled' : 'disabled'}</span>
          </p>
          {manifest.runnable.length > 0 && (
            <>
              <h3>Background tasks</h3>
              <dl>
                {manifest.runnable.map((task) => (
                  <div key={task.target}>
                    <dt>
                      <code>{task.target}</code>
                    </dt>
                    <dd>{task.description}</dd>
                  </div>
                ))}
              </dl>
            </>
          )}
          <p className="muted">
            Open an endpoint to see what it sends: the HTTP request, and the saved object it names, picked for each kind
            below. Edit them before you send; edits are sent, not saved. The access token is the one in the Access token
            tab. Only the endpoints the plugin answers are listed: CRUD, which the API server serves, and proxy routes, which
            Grafana runs, are left out.
          </p>
          <TokenHint token={token} />
          <input
            type="search"
            aria-label="Filter capabilities"
            placeholder="Filter endpoints, kinds or API groups"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
          {manifest.scriptWarnings && manifest.scriptWarnings.length > 0 && (
            <div className="capability-api">
              <h3>Invalid hook scripts ({manifest.scriptWarnings.length})</h3>
              <ul className="warnings">
                {manifest.scriptWarnings.map((warning, index) => (
                  <li key={index}>{warning}</li>
                ))}
              </ul>
            </div>
          )}
          {manifest.problems.length > 0 && (
            <div className="capability-api">
              <h3>Skipped routes ({manifest.problems.length})</h3>
              <p className="muted">These declarations are invalid. The valid routes remain available.</p>
              <ul>
                {manifest.problems.map((problem, index) => (
                  <li key={index}>
                    <code>
                      {problem.group}/{problem.version} {problem.method} {problem.path}
                    </code>
                    : {problem.reason}
                  </li>
                ))}
              </ul>
            </div>
          )}
          {manifest.apis.length === 0 && <p className="muted">No APIs declared.</p>}
          {manifest.apis.length > 0 && groups.length === 0 && (
            <p className="muted">No endpoints match the filter.</p>
          )}
          {groups.map((group) => (
            <div key={group.group} className="capability-api">
              <h3>
                <code>{group.group}</code>{' '}
                {group.unserved.map((version) => (
                  <span key={version} className="badge">
                    {version} not served
                  </span>
                ))}
              </h3>
              {group.resources.length === 0 && <p className="muted">No endpoints the plugin answers.</p>}
              {group.resources.map(({ resource, kind, rows }) => (
                <div key={resource} className="capability-resource">
                  <div className="resource-head">
                    {kind ? (
                      <KindPicker
                        group={group.group}
                        kind={kind}
                        objects={savedOf(resources, group.group, kind)}
                        selected={selectedFor(group.group, kind)}
                        onSelect={(file) => setChosen((c) => ({ ...c, [`${group.group}/${kind.resource}`]: file }))}
                      />
                    ) : (
                      <h4>Routes</h4>
                    )}
                  </div>
                  <EndpointTable
                    rows={rows}
                    object={selectedFor(group.group, kind)}
                    token={token}
                    open={open}
                    onToggle={(key) => setOpen(open === key ? undefined : key)}
                  />
                </div>
              ))}
            </div>
          ))}
          <SavedResources resources={saved.resources} error={saved.error} />
          <details>
            <summary>plugin.api.json · {manifest.file}</summary>
            <pre>{pretty(manifest.document)}</pre>
          </details>
        </>
      )}
    </section>
  );
}

// KindPicker picks the saved object that a kind's endpoints use.
function KindPicker({
  group,
  kind,
  objects,
  selected,
  onSelect,
}: {
  group: string;
  kind: ManifestKind;
  objects: SavedResource[];
  selected?: SavedResource;
  onSelect: (file: string) => void;
}) {
  const folder = `${group}/${kind.namespaced ? 'namespaces/default/' : ''}${kind.resource}/`;
  return (
    <label className="kind-picker">
      <strong className="resource-name">
        {kind.kind} <span className="muted">({kind.resource})</span>
      </strong>
      {objects.length === 0 ? (
        <span className="muted small" title={`Save one as ${folder}<name>.json in the resources directory`}>
          no saved objects in <code>{folder}</code>
        </span>
      ) : (
        <select value={selected?.file ?? ''} onChange={(e) => onSelect(e.target.value)}>
          {objects.map((o) => (
            <option key={o.file} value={o.file} title={o.file}>
              {o.namespace && o.namespace !== 'default' ? `${o.namespace}/` : ''}
              {pathName(o)}
            </option>
          ))}
        </select>
      )}
    </label>
  );
}

// endpointID is the element id of an endpoint's row.
function endpointID(key: string) {
  return `endpoint-${encodeURIComponent(key)}`;
}

function EndpointTable({
  rows,
  object,
  token,
  open,
  onToggle,
}: {
  rows: EndpointRow[];
  // object is the saved object picked for the rows' resource.
  object?: SavedResource;
  token: Token;
  open?: string;
  onToggle: (key: string) => void;
}) {
  return (
    <div className="capability-table">
      <table>
        <thead>
          <tr>
            <th>Method</th>
            <th>Endpoint</th>
            <th>Capability</th>
          </tr>
        </thead>
        <tbody>
          {rows.map(({ api, endpoint }) => {
            const key = `${endpoint.method} ${endpoint.path}`;
            const isOpen = open === key;
            return (
              <Fragment key={key}>
                <tr id={endpointID(key)} className="expandable" onClick={() => onToggle(key)} aria-expanded={isOpen}>
                  <td>
                    <span className="disclosure">{isOpen ? '▾' : '▸'}</span>
                    <code>{endpoint.method}</code>
                  </td>
                  <td>
                    <code>{endpoint.path}</code>
                    {endpoint.summary && <div className="muted">{endpoint.summary}</div>}
                  </td>
                  <td>{endpoint.category}</td>
                </tr>
                {isOpen && (
                  <tr className="tester-row">
                    <td colSpan={3}>
                      {endpoint.tester === 'http' ? (
                        <HTTPTester
                          key={object?.file ?? ''}
                          api={api}
                          endpoint={endpoint}
                          object={object}
                          token={token}
                        />
                      ) : (
                        <RPCTester endpoint={endpoint} token={token} />
                      )}
                    </td>
                  </tr>
                )}
              </Fragment>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

// sampleObject is the object a test starts with when none is saved.
function sampleObject(api: API, kind: ManifestKind | undefined, name: string): unknown {
  const metadata: Record<string, string> = { name };
  if (kind?.namespaced ?? true) metadata.namespace = 'default';
  return { apiVersion: `${api.group}/${api.version}`, kind: kind?.kind ?? '', metadata, spec: {} };
}

// HTTPTester shows the HTTP request an endpoint's test sends and the object its path names, and
// sends them through POST /api/http.
function HTTPTester({
  api,
  endpoint,
  object,
  token,
}: {
  api: API;
  endpoint: ManifestEndpoint;
  object?: SavedResource;
  token: Token;
}) {
  const preset = (endpoint.request ?? {}) as HTTPRequest;
  const kind = api.kinds.find((k) => k.resource === endpoint.resource);
  const onObject = !!endpoint.template?.includes('{name}');
  const name = object ? pathName(object) : (kind?.fixedNames?.[0] ?? 'example');
  const namespace = object?.namespace ?? 'default';
  const path = endpoint.template
    ? endpoint.template.replace('{namespace}', namespace).replace('{name}', name)
    : preset.path;
  const original = useMemo(
    () => pretty(object?.content ?? sampleObject(api, kind, object?.name ?? name)),
    [object, api, kind, name]
  );
  // typed is the resource as edited, or undefined to follow the saved file as it changes.
  const [typed, setTyped] = useState<string>();
  const resource = typed ?? original;
  const [headers, setHeaders] = useState('{}');
  const [body, setBody] = useState(preset.body === undefined ? '' : typeof preset.body === 'string' ? preset.body : pretty(preset.body));
  const hasBody = endpoint.method !== 'GET' && endpoint.method !== 'DELETE';
  const { chunks, call: info, result, error, busy, startedAt, run, cancel } = useStream<unknown>('/api/http');

  const parsedHeaders = useMemo(() => parseJSON(headers.trim() || '{}'), [headers]);
  const parsedResource = useMemo(() => parseJSON(resource), [resource]);
  const edited = typed !== undefined && (!parsedResource.ok || canonical(parsedResource.value) !== canonical(JSON.parse(original)));
  // An object is sent in place of its file when it is edited, or when no file is saved.
  const sendResource = onObject && (edited || !object);
  const problem = !parsedHeaders.ok
    ? 'Fix the headers.'
    : onObject && !parsedResource.ok
      ? 'Fix the resource.'
      : undefined;

  const send = () => {
    if (problem || !token.ok || !parsedHeaders.ok) return;
    let sentBody: unknown;
    if (hasBody && body.trim() !== '') {
      const parsed = parseJSON(body);
      sentBody = parsed.ok ? parsed.value : body;
    }
    const headerValues = parsedHeaders.value as Record<string, string[]>;
    const request: HTTPRequest = {
      method: endpoint.method,
      path,
      headers: Object.keys(headerValues ?? {}).length > 0 ? headerValues : undefined,
      body: sentBody,
      resource: sendResource && parsedResource.ok ? parsedResource.value : undefined,
    };
    run(request, token.claims);
  };
  return (
    <div className="tester">
      {onObject && (
        <JSONEditor
          label={
            object
              ? `Resource: ${object.file}${edited ? ' (edited, not saved)' : ''}`
              : 'Resource: not saved, sent with the request'
          }
          fit
          value={resource}
          onChange={setTyped}
          onSubmit={send}
          onReset={edited ? () => setTyped(undefined) : undefined}
        />
      )}
      <JSONEditor label="Headers" fit value={headers} onChange={setHeaders} onSubmit={send} />
      {hasBody && (
        <JSONEditor label="Body (sent as text if it is not JSON)" fit value={body} onChange={setBody} onSubmit={send} />
      )}
      <div className="actions">
        <button onClick={send} disabled={!!problem || !token.ok}>
          {busy ? 'Send again' : 'Send'}
        </button>
        {endpoint.method === 'GET' && !sendResource && (
          <a href={path} target="_blank" rel="noreferrer" title="Open the path on the dev server, which answers as Grafana would">
            Open
          </a>
        )}
        {problem && <span className="muted">{problem}</span>}
        <TokenHint token={token} />
      </div>
      {error && <p className="error">{error}</p>}
      {(busy || result || info) && (
        <HTTPResult call={info} chunks={chunks} result={result} busy={busy} startedAt={startedAt} onCancel={cancel} />
      )}
    </div>
  );
}

// RPCTester shows the admission or conversion request an endpoint's test sends, and sends it.
function RPCTester({ endpoint, token }: { endpoint: ManifestEndpoint; token: Token }) {
  const [request, setRequest] = useState(() => pretty(endpoint.request));
  const parsed = useMemo(() => parseJSON(request), [request]);
  const { result, error, busy, run } = useCall();
  const path = endpoint.tester === 'admission' ? '/api/admission' : '/api/conversion';
  const send = () => {
    if (parsed.ok && token.ok) {
      run(() => call(path, parsed.value, token.claims));
    }
  };
  return (
    <div className="tester">
      <JSONEditor
        label={endpoint.tester === 'admission' ? 'Admission request' : 'Conversion request'}
        fit
        value={request}
        onChange={setRequest}
        onSubmit={send}
        onReset={() => setRequest(pretty(endpoint.request))}
      />
      <div className="actions">
        <button onClick={send} disabled={!parsed.ok || !token.ok || busy}>
          {busy ? 'Sending…' : 'Send'}
        </button>
        <TokenHint token={token} />
      </div>
      {error && <p className="error">{error}</p>}
      {result && <RPCResult result={result} />}
    </div>
  );
}

function RPCResult({ result }: { result: CallResult }) {
  const response = result.response as
    | { allowed?: boolean; error?: Parameters<typeof StatusView>[0]['status']; warnings?: string[] }
    | undefined;
  return (
    <div className="result">
      <ResultHead result={result}>
        {response?.allowed !== undefined && (
          <span className={`badge ${response.allowed ? 'ok' : 'error'}`}>{response.allowed ? 'allowed' : 'denied'}</span>
        )}
      </ResultHead>
      {response?.error && <StatusView status={response.error} />}
      {response?.warnings && response.warnings.length > 0 && (
        <ul className="warnings">
          {response.warnings.map((w, i) => (
            <li key={i}>{w}</li>
          ))}
        </ul>
      )}
      {result.response !== undefined && <pre className="body">{pretty(result.response)}</pre>}
      <TokenSent result={result} />
    </div>
  );
}
