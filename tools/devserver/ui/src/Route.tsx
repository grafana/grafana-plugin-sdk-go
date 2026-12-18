import { KeyboardEvent, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { CallResult, RequestPreset, RequestFile, RouteChunk, RouteRequest } from './api';
import { FilePicker } from './Files';
import { JSONEditor, parseJSON } from './JSONEditor';
import { StreamHead, Token, TokenHint, TokenSent, pretty, useStoredObject, useStream } from './shared';

const methods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'];

// RouteForm is the form's state. The dev server builds the CallRouteRequest from it.
interface RouteForm {
  method: string;
  // path is the URL's path and query string.
  path: string;
  onResource: boolean;
  // parent is the resource the route is on, as JSON text.
  parent: string;
  // headers is a JSON object of header names to lists of values.
  headers: string;
  body: string;
}

const initialForm: RouteForm = {
  method: 'GET',
  path: '/apis/',
  onResource: false,
  parent: '{}',
  headers: '{}',
  body: '',
};

// pathPattern is what the dev server reads a route's path as.
const pathPattern = /^\/?apis\/[^/?]+\/[^/?]+/;

export function Route({
  token,
  defaultRequest,
  files,
  preset,
}: {
  token: Token;
  // defaultRequest is the route file named default: null if there is none, undefined until known.
  defaultRequest?: string | null;
  files?: RequestFile[];
  preset?: RequestPreset;
}) {
  const [form, setForm, stored] = useStoredObject<RouteForm>('route.request', initialForm);
  // formText compares the form with the route files, which FilePicker shows.
  const formText = useMemo(() => JSON.stringify(form), [form]);
  const started = useRef(stored);
  useEffect(() => {
    if (preset) {
      started.current = true;
      setForm(formFromFile(preset.text));
    }
  }, [preset, setForm]);
  useEffect(() => {
    if (!started.current && defaultRequest !== undefined) {
      started.current = true;
      if (defaultRequest) {
        setForm(formFromFile(defaultRequest));
      }
    }
  }, [defaultRequest, setForm]);
  const { chunks, result, error, busy, startedAt, run, cancel } = useStream<RouteChunk>('/api/route');
  const set = useCallback(
    <K extends keyof RouteForm>(key: K, value: RouteForm[K]) => setForm((f) => ({ ...f, [key]: value })),
    [setForm]
  );

  const headers = useMemo(() => parseJSON(form.headers.trim() || '{}'), [form.headers]);
  const parent = useMemo(() => parseJSON(form.parent.trim() || '{}'), [form.parent]);
  const hasBody = form.method !== 'GET' && form.method !== 'DELETE';
  const problem = !pathPattern.test(form.path.trim())
    ? 'Start the path with /apis/{group}/{version}.'
    : !headers.ok
      ? 'Fix the headers.'
      : form.onResource && !(parent.ok && isObject(parent.value))
        ? 'Make the parent a JSON object.'
        : undefined;

  // request is the request the form describes, as a route file holds it.
  const request = useMemo((): RouteRequest | undefined => {
    if (!headers.ok || !parent.ok) {
      return undefined;
    }
    return {
      method: form.method,
      path: form.path.trim(),
      headers: isEmpty(headers.value) ? undefined : (headers.value as Record<string, string[]>),
      parent: form.onResource ? parent.value : undefined,
      body: hasBody && form.body ? form.body : undefined,
    };
  }, [form, headers, parent, hasBody]);

  const send = useCallback(() => {
    if (!problem && token.ok && request) {
      run(request, token.claims);
    }
  }, [request, problem, token, run]);

  const [copied, setCopied] = useState(false);
  const copy = () => {
    if (request) {
      navigator.clipboard.writeText(pretty(request)).then(() => {
        setCopied(true);
        setTimeout(() => setCopied(false), 1500);
      });
    }
  };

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
        Calls <code>RouteService.CallRoute</code>, and shows the response as the plugin streams it. The path is the URL
        Grafana would pass, <code>{'/apis/{group}/{version}[/namespaces/{namespace}]/{route}'}</code>.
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
          Path
          <input
            value={form.path}
            placeholder="/apis/testapp.grafana.app/v1/namespaces/default/hello?name=Bob"
            spellCheck={false}
            onChange={(e) => set('path', e.target.value)}
            onKeyDown={submitOnEnter}
          />
        </label>
      </div>
      <div className="form">
        <label className="check">
          <input type="checkbox" checked={form.onResource} onChange={(e) => set('onResource', e.target.checked)} />
          Parent
        </label>
        <span className="muted small">
          A route on a resource. The path names it after the namespace, as <code>{'…/{resource}/{name}/{route}'}</code>.
        </span>
      </div>
      {form.onResource && (
        <JSONEditor
          label="Parent resource (as Grafana would send it)"
          className="short"
          value={form.parent}
          onChange={(v) => set('parent', v)}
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
        <button className="link" onClick={() => setForm(defaultRequest ? formFromFile(defaultRequest) : initialForm)}>
          Reset
        </button>
        <button className="link" onClick={copy} disabled={!request} title="Copy the request, as a route file holds it">
          {copied ? 'Copied' : 'Copy as JSON'}
        </button>
        <span className="spacer" />
        <FilePicker
          files={files}
          value={formText}
          holds={(f, v) => JSON.stringify(formFromFile(f.content)) === v}
          onLoad={(f) => setForm(formFromFile(f.content))}
        />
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
        <details open>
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

function chunkSize(c: RouteChunk): number {
  if (c.bodyBase64) {
    return Math.floor((c.bodyBase64.length * 3) / 4) - (c.bodyBase64.match(/=+$/)?.[0].length ?? 0);
  }
  return new TextEncoder().encode(c.body ?? '').length;
}

// formFromFile fills the form from a route file. The file was checked by the dev server.
function formFromFile(content: string): RouteForm {
  const r = JSON.parse(content) as Partial<RouteRequest>;
  return {
    method: (r.method ?? 'GET').toUpperCase(),
    path: r.path ?? '',
    onResource: r.parent !== undefined && r.parent !== null,
    parent: r.parent !== undefined && r.parent !== null ? pretty(r.parent) : '{}',
    headers: r.headers ? pretty(r.headers) : '{}',
    body: r.body ?? '',
  };
}

function isObject(v: unknown): boolean {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}

function isEmpty(v: unknown): boolean {
  return !v || (typeof v === 'object' && Object.keys(v).length === 0);
}
