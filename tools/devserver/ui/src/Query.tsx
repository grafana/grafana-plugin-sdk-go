import { useCallback, useEffect, useMemo, useState } from 'react';
import { QueryChunk, RequestPreset, RequestFile } from './api';
import { FilePicker } from './Files';
import { JSONEditor, parseJSON } from './JSONEditor';
import { StreamHead, Token, TokenHint, TokenSent, pretty, useStoredText, useStream } from './shared';

// maxRowsShown limits each frame's table. The row count is still the frame's whole length.
const maxRowsShown = 500;

export function Query({
  token,
  defaultRequest,
  files,
  preset,
}: {
  token: Token;
  defaultRequest?: string;
  files?: RequestFile[];
  preset?: RequestPreset;
}) {
  const [request, setRequest] = useStoredText('query.request');
  useEffect(() => {
    if (preset) setRequest(preset.text);
  }, [preset, setRequest]);
  const { chunks, result, error, busy, startedAt, run, cancel } = useStream<QueryChunk>('/api/query');
  const [selected, setSelected] = useState<number>();

  useEffect(() => {
    if (defaultRequest) {
      setRequest((v) => v ?? defaultRequest);
    }
  }, [defaultRequest, setRequest]);

  const parsed = useMemo(() => parseJSON(request ?? ''), [request]);
  const canSend = parsed.ok && token.ok;
  const send = useCallback(() => {
    if (parsed.ok && token.ok) {
      setSelected(undefined);
      run(parsed.value, token.claims);
    }
  }, [parsed, token, run]);

  const refs = useMemo(() => assemble(chunks.map((c) => c.chunk)), [chunks]);
  const started = busy || result !== undefined || chunks.length > 0;

  return (
    <section>
      <h2>Query</h2>
      <p className="muted">
        Calls <code>DataService.QueryChunkedData</code>, and shows each chunk as the plugin sends it. Each query's{' '}
        <code>json</code> is the query model. A time is epoch milliseconds, RFC 3339, or relative, such as{' '}
        <code>now-1h</code>.
      </p>
      <JSONEditor
        label="QueryChunkedDataRequest"
        value={request ?? ''}
        onChange={setRequest}
        onSubmit={send}
        onReset={defaultRequest ? () => setRequest(defaultRequest) : undefined}
        extra={<FilePicker files={files} value={request} onLoad={(f) => setRequest(f.content)} />}
      />
      <div className="actions">
        <button onClick={send} disabled={!canSend}>
          {busy ? 'Run again' : 'Run query'}
        </button>
        <TokenHint token={token} />
      </div>
      {error && <p className="error">{error}</p>}
      {started && (
        <div className="result">
          <StreamHead busy={busy} startedAt={startedAt} chunks={chunks.length} result={result} onCancel={cancel}>
            {refs.length > 0 && (
              <span className="muted">
                {refs.length === 1 ? '1 query' : `${refs.length} queries`},{' '}
                {refs.reduce((n, r) => n + r.frames.length, 0)} frames
              </span>
            )}
          </StreamHead>

          <h3>Chunks</h3>
          <div className="scroll">
            <table className="chunks">
              <thead>
                <tr>
                  <th>#</th>
                  <th>at</th>
                  <th>refId</th>
                  <th>frameId</th>
                  <th>rows</th>
                  <th>status</th>
                  <th>size</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {chunks.map(({ elapsedMs, chunk }, i) => (
                  <tr
                    key={i}
                    className={['fresh', selected === i && 'selected'].filter(Boolean).join(' ')}
                    onClick={() => setSelected(selected === i ? undefined : i)}
                  >
                    <td>{i + 1}</td>
                    <td>{elapsedMs.toFixed(0)} ms</td>
                    <td>{chunk.refId}</td>
                    <td>{chunk.frameId}</td>
                    <td>{chunkRows(chunk)}</td>
                    <td className={chunk.error || (chunk.status ?? 200) >= 300 ? 'error' : undefined}>
                      {chunk.status ?? ''} {chunk.error}
                    </td>
                    <td>{chunk.frameBytes ? `${chunk.frameBytes} B ${chunk.format ?? ''}` : ''}</td>
                    <td>
                      <button className="link">{selected === i ? 'hide' : 'show'}</button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {selected !== undefined && chunks[selected] && (
            <pre className="chunk-json">{pretty(chunks[selected].chunk)}</pre>
          )}

          {refs.map((ref) => (
            <RefView key={ref.refId} result={ref} />
          ))}
          {result && <TokenSent result={result} />}
        </div>
      )}
    </section>
  );
}

function RefView({ result }: { result: RefResult }) {
  return (
    <div className="ref">
      <h3>
        {result.refId}
        {result.error && (
          <span className="error">
            {' '}
            — {result.status} {result.error}
            {result.errorSource && ` (${result.errorSource})`}
          </span>
        )}
      </h3>
      {result.frames.map((f) => (
        <FrameView key={f.key} frame={f} />
      ))}
      {result.frames.length === 0 && !result.error && <p className="muted">No frames.</p>}
    </div>
  );
}

function FrameView({ frame }: { frame: AssembledFrame }) {
  const rows = frame.values[0]?.length ?? 0;
  const first = Math.max(0, rows - maxRowsShown);
  return (
    <div className="frame">
      <div className="result-head">
        <strong>{frame.name || frame.frameId || '(unnamed frame)'}</strong>
        {frame.frameId && <span className="muted">frame {frame.frameId}</span>}
        <span className="muted">
          {rows} rows in {frame.chunks} {frame.chunks === 1 ? 'chunk' : 'chunks'}
        </span>
        {frame.type && <span className="muted">{frame.type}</span>}
        {frame.continues && <span className="muted">continues {frame.continues}</span>}
      </div>
      {frame.undecoded ? (
        <p className="muted">Arrow frames are not shown: send "format": "JSON".</p>
      ) : (
        <div className="scroll">
          <table className="frame-table">
            <thead>
              <tr>
                {frame.fields.map((f, i) => (
                  <th key={i} title={f.labels ? JSON.stringify(f.labels) : undefined}>
                    {f.name || `field ${i + 1}`} <span className="muted">{f.type}</span>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {Array.from({ length: rows - first }, (_, r) => (
                <tr key={first + r} className="fresh">
                  {frame.fields.map((f, c) => (
                    <td key={c}>{formatValue(frame.values[c]?.[first + r], f.type)}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {first > 0 && <p className="muted small">Showing the last {maxRowsShown} rows.</p>}
    </div>
  );
}

interface AssembledFrame {
  key: string;
  frameId?: string;
  name?: string;
  type?: string;
  continues?: string;
  fields: { name?: string; type?: string; labels?: Record<string, string> }[];
  values: unknown[][];
  chunks: number;
  // undecoded is set for Arrow frames, which the UI cannot read.
  undecoded?: boolean;
}

interface RefResult {
  refId: string;
  frames: AssembledFrame[];
  status?: number;
  error?: string;
  errorSource?: string;
}

// assemble joins the chunks into frames, as a receiver of the whole response would: the first
// chunk of a (refId, frameId) starts a frame with its schema, and later ones append their rows.
function assemble(chunks: QueryChunk[]): RefResult[] {
  const refs = new Map<string, RefResult>();
  const frames = new Map<string, AssembledFrame>();
  chunks.forEach((chunk, i) => {
    let ref = refs.get(chunk.refId);
    if (!ref) {
      ref = { refId: chunk.refId, frames: [] };
      refs.set(chunk.refId, ref);
    }
    if (!chunk.frameBytes && !chunk.frame) {
      ref.status = chunk.status;
      ref.error = chunk.error;
      ref.errorSource = chunk.errorSource;
      return;
    }
    // A chunk without a frame ID is a frame of its own.
    const key = chunk.frameId ? `${chunk.refId}\u0000${chunk.frameId}` : `#${i}`;
    let frame = frames.get(key);
    if (!frame) {
      const schema = chunk.frame?.schema;
      frame = {
        key,
        frameId: chunk.frameId,
        name: schema?.name,
        type: schema?.meta?.type,
        continues: schema?.meta?.continues?.frameId,
        fields: schema?.fields ?? [],
        values: [],
        chunks: 0,
        undecoded: !chunk.frame,
      };
      frames.set(key, frame);
      ref.frames.push(frame);
    }
    const f = frame;
    f.chunks++;
    const values = chunk.frame?.data?.values ?? [];
    values.forEach((column, c) => {
      f.values[c] = (f.values[c] ?? []).concat(column);
    });
  });
  return [...refs.values()];
}

function chunkRows(chunk: QueryChunk): string {
  const values = chunk.frame?.data?.values;
  return values ? String(values[0]?.length ?? 0) : '';
}

function formatValue(v: unknown, type?: string): string {
  if (v === null || v === undefined) {
    return '';
  }
  if (type === 'time' && typeof v === 'number') {
    return new Date(v).toISOString();
  }
  if (typeof v === 'number' && !Number.isInteger(v)) {
    return String(Number(v.toPrecision(6)));
  }
  return typeof v === 'object' ? JSON.stringify(v) : String(v);
}
