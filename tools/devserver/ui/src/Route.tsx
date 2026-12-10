import { KeyboardEvent, useCallback, useMemo, useState } from 'react';
import { CallResult, RouteChunk, RouteRequest } from './api';
import { JSONEditor, parseJSON } from './JSONEditor';
import { StreamHead, Token, TokenHint, TokenSent, pretty, useStoredObject, useStream } from './shared';

const methods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'];

// RouteForm is the form's state. The dev server builds the CallRouteRequest from it.
interface RouteForm {
  method: string;
  group: string;
  version: string;
  namespace: string;
  path: string;
  query: string;
  onResource: boolean;
  resource: string;
  name: string;
  // object is the parent resource, as JSON text.
  object: string;
  // headers is a JSON object of header names to lists of values.
  headers: string;
  body: string;
}

const initialForm: RouteForm = {
  method: 'GET',
  group: '',
  version: 'v1',
  namespace: 'default',
  path: '',
  query: '',
  onResource: false,
  resource: '',
  name: '',
  object: '{}',
  headers: '{}',
  body: '',
};

export function Route({ token }: { token: Token }) {
  const [form, setForm] = useStoredObject<RouteForm>('route.form', initialForm);
  const { chunks, result, error, busy, startedAt, run, cancel } = useStream<RouteChunk>('/api/route');
  const set = useCallback(
    <K extends keyof RouteForm>(key: K, value: RouteForm[K]) => setForm((f) => ({ ...f, [key]: value })),
    [setForm]
  );

  const headers = useMemo(() => parseJSON(form.headers.trim() || '{}'), [form.headers]);
  const object = useMemo(() => parseJSON(form.object.trim() || 'null'), [form.object]);
  const hasBody = form.method !== 'GET' && form.method !== 'DELETE';
  const problem = !form.group.trim()
    ? 'Enter the API group.'
    : !form.version.trim()
      ? 'Enter the API version.'
      : !headers.ok
        ? 'Fix the headers.'
        : form.onResource && (!form.resource.trim() || !form.name.trim())
          ? 'Enter the resource and its name.'
          : form.onResource && !object.ok
            ? 'Fix the resource object.'
            : undefined;

  const send = useCallback(() => {
    if (problem || !token.ok || !headers.ok || !object.ok) {
      return;
    }
    const request: RouteRequest = {
      group: form.group.trim(),
      version: form.version.trim(),
      namespace: form.namespace.trim() || undefined,
      method: form.method,
      path: form.path.trim(),
      query: form.query.trim() || undefined,
      headers: headers.value as Record<string, string[]>,
      body: hasBody && form.body ? form.body : undefined,
    };
    if (form.onResource) {
      request.parent = { resource: form.resource.trim(), name: form.name.trim(), object: object.value ?? undefined };
    }
    run(request, token.claims);
  }, [form, headers, object, hasBody, problem, token, run]);

  const submitOnEnter = (e: KeyboardEvent) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      send();
    }
  };

  return (
    <section>
      <h2>Route</h2>
      <p className="muted">
        Calls <code>RouteService.CallRoute</code>, and shows the response as the plugin streams it. Leave the namespace
        empty for a cluster-scoped route.
      </p>
      <div className="form">
        <label>
          Method
          <select value={form.method} onChange={(e) => set('method', e.target.value)}>
            {methods.map((m) => (
              <option key={m}>{m}</option>
            ))}
          </select>
        </label>
        <label className="grow">
          Group
          <input
            value={form.group}
            placeholder="testapp.grafana.app"
            onChange={(e) => set('group', e.target.value)}
            onKeyDown={submitOnEnter}
          />
        </label>
        <label>
          Version
          <input value={form.version} onChange={(e) => set('version', e.target.value)} onKeyDown={submitOnEnter} />
        </label>
        <label>
          Namespace
          <input
            value={form.namespace}
            placeholder="cluster-scoped"
            onChange={(e) => set('namespace', e.target.value)}
            onKeyDown={submitOnEnter}
          />
        </label>
      </div>
      <div className="form">
        <label className="grow">
          Path
          <input
            value={form.path}
            placeholder="hello"
            onChange={(e) => set('path', e.target.value)}
            onKeyDown={submitOnEnter}
          />
        </label>
        <label className="grow">
          Query string
          <input
            value={form.query}
            placeholder="name=Bob"
            onChange={(e) => set('query', e.target.value)}
            onKeyDown={submitOnEnter}
          />
        </label>
      </div>
      <div className="form">
        <label className="check">
          <input type="checkbox" checked={form.onResource} onChange={(e) => set('onResource', e.target.checked)} />
          On a resource
        </label>
        {form.onResource && (
          <>
            <label>
              Resource
              <input
                value={form.resource}
                placeholder="widgets"
                onChange={(e) => set('resource', e.target.value)}
                onKeyDown={submitOnEnter}
              />
            </label>
            <label>
              Name
              <input
                value={form.name}
                placeholder="w1"
                onChange={(e) => set('name', e.target.value)}
                onKeyDown={submitOnEnter}
              />
            </label>
          </>
        )}
      </div>
      <p className="muted small">
        <code>
          {form.method} {routeURL(form)}
        </code>
      </p>
      {form.onResource && (
        <JSONEditor
          label="Resource object (sent as the parent, as Grafana would send it)"
          className="short"
          value={form.object}
          onChange={(v) => set('object', v)}
          onSubmit={send}
        />
      )}
      <JSONEditor
        label="Headers"
        className="tiny"
        value={form.headers}
        onChange={(v) => set('headers', v)}
        onSubmit={send}
      />
      {hasBody && (
        <div className="editor">
          <div className="editor-head">
            <strong>Body</strong>
          </div>
          <textarea
            className="body"
            spellCheck={false}
            value={form.body}
            onChange={(e) => set('body', e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
                e.preventDefault();
                send();
              }
            }}
          />
        </div>
      )}
      <div className="actions">
        <button onClick={send} disabled={!!problem || !token.ok}>
          {busy ? 'Call again' : 'Call route'}
        </button>
        <button className="link" onClick={() => setForm(initialForm)}>
          Reset
        </button>
        {problem && <span className="muted">{problem}</span>}
        <TokenHint token={token} />
      </div>
      {error && <p className="error">{error}</p>}
      {(busy || result || chunks.length > 0) && (
        <RouteResult
          chunks={chunks}
          busy={busy}
          startedAt={startedAt}
          result={result}
          onCancel={cancel}
        />
      )}
    </section>
  );
}

function RouteResult({
  chunks,
  busy,
  startedAt,
  result,
  onCancel,
}: {
  chunks: { elapsedMs: number; chunk: RouteChunk }[];
  busy: boolean;
  startedAt?: number;
  result?: CallResult;
  onCancel: () => void;
}) {
  const [showChunks, setShowChunks] = useState(false);
  const first = chunks[0]?.chunk;
  const code = first?.code;
  const headers = first?.headers;
  const binary = chunks.some((c) => c.chunk.bodyBase64);
  const text = chunks.map((c) => c.chunk.body ?? '').join('');
  const size = chunks.reduce((n, c) => n + chunkSize(c.chunk), 0);
  const body = useMemo(() => {
    if (binary || text === '') {
      return text;
    }
    const parsed = parseJSON(text);
    return parsed.ok ? pretty(parsed.value) : text;
  }, [text, binary]);

  return (
    <div className="result">
      <StreamHead busy={busy} startedAt={startedAt} chunks={chunks.length} result={result} onCancel={onCancel}>
        {code !== undefined && code !== 0 && (
          <span className={`badge ${code < 300 ? 'ok' : code < 500 ? 'warn' : 'error'}`}>HTTP {code}</span>
        )}
        {chunks.length > 0 && <span className="muted">{size} bytes</span>}
      </StreamHead>
      {headers && Object.keys(headers).length > 0 && (
        <details>
          <summary>Headers</summary>
          <pre>
            {Object.entries(headers)
              .map(([name, values]) => `${name}: ${values.join(', ')}`)
              .join('\n')}
          </pre>
        </details>
      )}
      {binary ? <p className="muted">The body is binary.</p> : body !== '' && <pre className="body">{body}</pre>}
      {chunks.length > 1 && (
        <>
          <button className="link" onClick={() => setShowChunks(!showChunks)}>
            {showChunks ? 'Hide chunks' : 'Show chunks'}
          </button>
          {showChunks && (
            <div className="scroll">
              <table className="chunks">
                <thead>
                  <tr>
                    <th>#</th>
                    <th>at</th>
                    <th>size</th>
                    <th>body</th>
                  </tr>
                </thead>
                <tbody>
                  {chunks.map(({ elapsedMs, chunk }, i) => (
                    <tr key={i} className="fresh">
                      <td>{i + 1}</td>
                      <td>{elapsedMs.toFixed(0)} ms</td>
                      <td>{chunkSize(chunk)} B</td>
                      <td className="preview">{chunk.bodyBase64 ? '(binary)' : (chunk.body ?? '').slice(0, 120)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
      {result && <TokenSent result={result} />}
    </div>
  );
}

// routeURL is the URL the dev server sends, as it builds it.
function routeURL(f: RouteForm): string {
  let u = `/apis/${f.group.trim() || '{group}'}/${f.version.trim() || '{version}'}`;
  if (f.namespace.trim()) {
    u += `/namespaces/${f.namespace.trim()}`;
  }
  if (f.onResource) {
    u += `/${f.resource.trim() || '{resource}'}/${f.name.trim() || '{name}'}`;
  }
  const path = f.path.trim().replace(/^\/+|\/+$/g, '');
  if (path) {
    u += `/${path}`;
  }
  const query = f.query.trim().replace(/^\?/, '');
  if (query) {
    u += `?${query}`;
  }
  return u;
}

function chunkSize(c: RouteChunk): number {
  if (c.bodyBase64) {
    return Math.floor((c.bodyBase64.length * 3) / 4) - (c.bodyBase64.match(/=+$/)?.[0].length ?? 0);
  }
  return new TextEncoder().encode(c.body ?? '').length;
}
