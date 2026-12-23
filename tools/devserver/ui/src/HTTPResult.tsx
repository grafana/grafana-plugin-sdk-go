import { useMemo, useState } from 'react';
import { TraceView } from './Trace';
import { CallInfo, CallResult, QueryChunk, RouteChunk } from './api';
import { parseJSON } from './JSONEditor';
import { QueryResult } from './Query';
import { ResultHead, StreamHead, TokenSent, pretty } from './shared';

// HTTPResult shows the result of POST /api/http: what the request called, then the result by
// the kind of call.
export function HTTPResult({
  call,
  chunks,
  result,
  busy,
  startedAt,
  onCancel,
}: {
  call?: CallInfo;
  chunks: { elapsedMs: number; chunk: unknown }[];
  result?: CallResult;
  busy: boolean;
  startedAt?: number;
  onCancel: () => void;
}) {
  return (
    <div className="result">
      {call && <CallHead call={call} />}
      {call?.call === 'health' && result && <HealthResult result={result} />}
      {call?.call === 'query' && (
        <QueryResult
          chunks={chunks as { elapsedMs: number; chunk: QueryChunk }[]}
          busy={busy}
          startedAt={startedAt}
          result={result}
          onCancel={onCancel}
        />
      )}
      {call?.call === 'route' && (
        <RouteResult
          chunks={chunks as { elapsedMs: number; chunk: RouteChunk }[]}
          busy={busy}
          startedAt={startedAt}
          result={result}
          onCancel={onCancel}
        />
      )}
      {(call?.call === 'discovery' || call?.call === 'get' || call?.call === 'list') && result && (
        <>
          <ResultHead result={result} />
          {result.response !== undefined && <pre className="body">{pretty(result.response)}</pre>}
        </>
      )}
      {!call && busy && <StreamHead busy={busy} startedAt={startedAt} chunks={0} onCancel={onCancel} />}
      {result && <TokenSent result={result} />}
      {call?.traceId && <TraceView id={call.traceId} running={busy} />}
    </div>
  );
}

const callNames: Record<CallInfo['call'], string> = {
  health: 'HealthService.CheckHealth',
  query: 'DataService.QueryChunkedData',
  route: 'RouteService.CallRoute',
  discovery: 'API resource discovery',
  get: 'read of a saved object',
  list: 'list of saved objects',
};

// CallHead says what the request called, and with which saved objects.
function CallHead({ call }: { call: CallInfo }) {
  return (
    <div className="call-head">
      <p>
        <strong>{callNames[call.call]}</strong>{' '}
        <code>
          {call.group}/{call.version}
        </code>
        {call.rewrittenFrom && <span className="muted"> (rewritten from {call.rewrittenFrom})</span>}
        {call.namespace && <span className="muted"> in {call.namespace}</span>}
        {call.kind && <span className="muted"> · {call.kind}</span>}
        {call.route && (
          <>
            {' '}
            · route <code>{call.route}</code>
          </>
        )}
      </p>
      {call.objects && call.objects.length > 0 && (
        <ul className="small">
          {call.objects.map((o) => (
            <li key={o.file}>
              <code>{o.file}</code> <span className="muted">rv {o.resourceVersion}</span>
              {o.convertedFrom && <span className="muted"> · converted from {o.convertedFrom}</span>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function HealthResult({ result }: { result: CallResult }) {
  const response = result.response as { status?: string; message?: string; errorSource?: string } | undefined;
  const health = response?.status?.replace('HEALTH_STATUS_', '');
  return (
    <>
      <ResultHead result={result}>
        {health && <span className={`badge ${health === 'OK' ? 'ok' : 'error'}`}>health {health}</span>}
      </ResultHead>
      {response?.message && <p>{response.message}</p>}
      {response?.errorSource && <p className="muted">Error source: {response.errorSource}</p>}
      {result.details !== undefined && (
        <>
          <h3>Details</h3>
          <pre>{pretty(result.details)}</pre>
        </>
      )}
      {result.response !== undefined && (
        <details>
          <summary>Response</summary>
          <pre>{pretty(result.response)}</pre>
        </details>
      )}
    </>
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
    <>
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
    </>
  );
}

function chunkSize(c: RouteChunk): number {
  if (c.bodyBase64) {
    return Math.floor((c.bodyBase64.length * 3) / 4) - (c.bodyBase64.match(/=+$/)?.[0].length ?? 0);
  }
  return new TextEncoder().encode(c.body ?? '').length;
}
