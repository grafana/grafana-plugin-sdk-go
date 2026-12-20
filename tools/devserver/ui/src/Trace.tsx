import { Fragment, useEffect, useMemo, useState } from 'react';
import { TraceProfile, TraceSpan, TraceSummary, getTrace, getTraces } from './api';
import { ProfileView } from './Profile';
import { pretty } from './shared';
import { setURLParam, urlParam } from './url';

// devServerService is the service name of the dev server's own spans, which stand in for Grafana's.
const devServerService = 'grafana (dev server)';

// useTrace reads a trace, and reads it again until its spans stop changing: the plugin sends its
// spans shortly after they end. While running is set, it keeps reading.
function useTrace(id: string, running: boolean) {
  const [spans, setSpans] = useState<TraceSpan[]>();
  const [error, setError] = useState<string>();
  useEffect(() => {
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    let last = -1;
    let unchanged = 0;
    let reads = 0;
    const read = async () => {
      try {
        const trace = await getTrace(id);
        if (stopped) return;
        setSpans(trace.spans);
        setError(undefined);
        unchanged = trace.spans.length === last ? unchanged + 1 : 0;
        last = trace.spans.length;
      } catch (e) {
        if (!stopped) setError(String(e));
        return;
      }
      reads++;
      if (!stopped && (running || unchanged < 4) && reads < 240) timer = setTimeout(read, 250);
    };
    timer = setTimeout(read, 0);
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [id, running]);
  return { spans, error };
}

// treeOrder lists spans depth first, each after its parent, children by start time. A span whose
// parent is not in the trace is a root.
function treeOrder(spans: TraceSpan[]): { span: TraceSpan; depth: number }[] {
  const ids = new Set(spans.map((s) => s.spanId));
  const children = new Map<string, TraceSpan[]>();
  const roots: TraceSpan[] = [];
  for (const span of spans) {
    if (span.parentSpanId && ids.has(span.parentSpanId)) {
      children.set(span.parentSpanId, [...(children.get(span.parentSpanId) ?? []), span]);
    } else {
      roots.push(span);
    }
  }
  const out: { span: TraceSpan; depth: number }[] = [];
  const visit = (span: TraceSpan, depth: number) => {
    out.push({ span, depth });
    for (const child of (children.get(span.spanId) ?? []).sort((a, b) => a.startUs - b.startUs)) visit(child, depth + 1);
  };
  for (const root of roots.sort((a, b) => a.startUs - b.startUs)) visit(root, 0);
  return out;
}

function ms(us: number): string {
  const v = us / 1000;
  return v < 10 ? `${v.toFixed(2)} ms` : v < 1000 ? `${v.toFixed(1)} ms` : `${(v / 1000).toFixed(2)} s`;
}

// TraceView draws a trace as a waterfall: a row for each span, under its parent, with a bar for
// its time in the trace. Click a row for its attributes and events.
export function TraceView({ id, running = false, title = 'Trace' }: { id: string; running?: boolean; title?: string }) {
  const { spans, error } = useTrace(id, running);
  const [selected, setSelected] = useState<string>();
  const rows = useMemo(() => (spans ? treeOrder(spans) : []), [spans]);
  if (error) return <p className="error small">Trace {id}: {error}</p>;
  if (!spans || spans.length === 0) return null;
  const start = Math.min(...spans.map((s) => s.startUs));
  const total = Math.max(Math.max(...spans.map((s) => s.endUs)) - start, 1);
  const pct = (us: number) => `${(100 * us) / total}%`;
  const services = [...new Set(spans.map((s) => s.service))];
  return (
    <div className="trace">
      <p className="trace-head">
        <strong>{title}</strong> <code>{id}</code> · {spans.length} spans · {ms(total)} ·{' '}
        <span className="muted">{services.join(', ')}</span>
      </p>
      <div className="waterfall" role="table" aria-label={`Trace ${id}`}>
        {rows.map(({ span, depth }) => {
          const open = selected === span.spanId;
          return (
            <Fragment key={span.spanId}>
              <div
                role="row"
                className={['span-row', span.status === 'error' && 'error', open && 'open'].filter(Boolean).join(' ')}
                onClick={() => setSelected(open ? undefined : span.spanId)}
                aria-expanded={open}
              >
                <div className="span-name" style={{ paddingLeft: `${depth * 14}px` }} title={`${span.service}: ${span.name}`}>
                  <span className={span.service === devServerService ? 'service dev' : 'service plugin'}>
                    {span.service === devServerService ? 'grafana' : span.service}
                  </span>{' '}
                  {span.name}
                </div>
                <div className="span-track">
                  <div
                    className="span-bar"
                    style={{ left: pct(span.startUs - start), width: `max(2px, ${pct(span.endUs - span.startUs)})` }}
                  />
                  {span.events?.map((e, i) => (
                    <div key={i} className="span-event" style={{ left: pct(e.timeUs - start) }} title={e.name} />
                  ))}
                </div>
                <div className="span-duration">{ms(span.endUs - span.startUs)}</div>
              </div>
              {open && <SpanDetails span={span} start={start} />}
            </Fragment>
          );
        })}
      </div>
      <ProfileView id={id} running={running} />
    </div>
  );
}

function SpanDetails({ span, start }: { span: TraceSpan; start: number }) {
  return (
    <div className="span-details">
      <dl>
        <dt>Service</dt>
        <dd>{span.service}</dd>
        {span.kind && (
          <>
            <dt>Kind</dt>
            <dd>{span.kind}</dd>
          </>
        )}
        <dt>Start</dt>
        <dd>+{ms(span.startUs - start)}</dd>
        {span.status && (
          <>
            <dt>Status</dt>
            <dd className={span.status === 'error' ? 'error' : undefined}>
              {span.status}
              {span.statusMessage && `: ${span.statusMessage}`}
            </dd>
          </>
        )}
        {Object.entries(span.attributes ?? {}).map(([key, value]) => (
          <Fragment key={key}>
            <dt>
              <code>{key}</code>
            </dt>
            <dd>
              <code>{typeof value === 'string' ? value : pretty(value)}</code>
            </dd>
          </Fragment>
        ))}
      </dl>
      {span.events && span.events.length > 0 && (
        <>
          <strong>Events</strong>
          <ul>
            {span.events.map((e, i) => (
              <li key={i}>
                +{ms(e.timeUs - start)} {e.name}
                {e.attributes && <code> {pretty(e.attributes)}</code>}
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}

// ProfileCell shows a request's CPU time in the list of traces: the plugin's CPU for the request,
// or all of the plugin's CPU while it ran when the samples are not labeled.
function ProfileCell({ profile }: { profile?: TraceProfile }) {
  if (!profile) return null;
  switch (profile.state) {
    case 'pending':
      return <span className="muted">recording…</span>;
    case 'unavailable':
      return (
        <span className="muted" title={profile.message}>
          —
        </span>
      );
  }
  if (profile.samples === 0) {
    return (
      <span className="muted" title={profile.message}>
        &lt; 10 ms
      </span>
    );
  }
  return (
    <span title={profile.message ?? `${profile.samples} samples`}>
      {ms(profile.cpuNs / 1000)}
      {!profile.filtered && <span className="muted"> (all)</span>}
    </span>
  );
}

// Traces lists the traces of recent requests, newest first, and draws the one picked, which the
// URL keeps (?trace=). It reads the list while active.
export function Traces({ active }: { active: boolean }) {
  const [traces, setTraces] = useState<TraceSummary[]>();
  const [receiving, setReceiving] = useState<string>();
  const [error, setError] = useState<string>();
  const [selected, setSelectedState] = useState(() => urlParam('trace'));
  const setSelected = (id: string | undefined) => {
    setSelectedState(id);
    setURLParam('trace', id);
  };
  useEffect(() => {
    if (!active) return;
    let stopped = false;
    const read = async () => {
      try {
        const list = await getTraces();
        if (stopped) return;
        setTraces(list.traces);
        setReceiving(list.receiving);
        setError(undefined);
      } catch (e) {
        if (!stopped) setError(String(e));
      }
    };
    void read();
    const timer = setInterval(read, 2000);
    return () => {
      stopped = true;
      clearInterval(timer);
    };
  }, [active]);
  return (
    <section>
      <h2>Traces</h2>
      <p className="muted">
        Each request the dev server makes on the plugin is a trace, as Grafana&apos;s would be: the request, the gRPC
        call, and the spans the plugin sends.{' '}
        {receiving ? (
          <>
            The plugin sends its spans when it runs with <code>GF_INSTANCE_OTLP_ADDRESS={receiving}</code>, which{' '}
            <code>dev --run</code> sets.
          </>
        ) : (
          <>The dev server is not receiving the plugin&apos;s spans (--trace-address is empty), so only its own are shown.</>
        )}
      </p>
      {error && <p className="error">{error}</p>}
      {selected && <TraceView key={selected} id={selected} />}
      {traces && traces.length === 0 && <p className="muted">No requests yet. Send one from the API tab, or with curl.</p>}
      {traces && traces.length > 0 && (
        <div className="capability-table trace-list">
          <table>
            <thead>
              <tr>
                <th>Time</th>
                <th>Request</th>
                <th>Duration</th>
                <th>Spans</th>
                <th>CPU</th>
                <th>Services</th>
              </tr>
            </thead>
            <tbody>
              {traces.map((t) => (
                <tr
                  key={t.traceId}
                  className={['expandable', t.traceId === selected && 'selected'].filter(Boolean).join(' ')}
                  onClick={() => setSelected(t.traceId === selected ? undefined : t.traceId)}
                >
                  <td>{new Date(t.startUs / 1000).toLocaleTimeString(undefined, { hour12: false, fractionalSecondDigits: 3 } as Intl.DateTimeFormatOptions)}</td>
                  <td>
                    <code>{t.name}</code> {t.error && <span className="badge error">error</span>}
                  </td>
                  <td>{ms(t.durationUs)}</td>
                  <td>{t.spans}</td>
                  <td>
                    <ProfileCell profile={t.profile} />
                  </td>
                  <td className="muted">{t.services.join(', ')}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
