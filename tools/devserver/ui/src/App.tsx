import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Capabilities } from './Capabilities';
import { Admission } from './Admission';
import { CallResult, Defaults, ManifestEndpoint, ManifestTester, RequestPreset, RequestFile, Status, checkHealth, collectMetrics, getDefaults, getStatus } from './api';
import { Conversion } from './Conversion';
import { FilePicker, RequestFiles, defaultFile, useFiles } from './Files';
import { JSONEditor, parseJSON } from './JSONEditor';
import { Query } from './Query';
import { Route } from './Route';
import { ResultHead, Token, TokenHint, TokenSent, pretty, useCall, useStoredFlag, useStoredText } from './shared';

const statusPollInterval = 2000;
const metricsRefreshInterval = 5000;

export function App() {
  const status = useStatus();
  const [tab, setTab] = useState<'api' | 'handlers'>('api');
  const [selection, setSelection] = useState<{ tester: ManifestTester; preset: RequestPreset }>();
  const selectCapability = (endpoint: ManifestEndpoint) => {
    const tester = endpoint.tester;
    if (!tester) return;
    setTab('handlers');
    setSelection((previous) => ({
      tester,
      preset: { text: pretty(endpoint.request), revision: (previous?.preset.revision ?? 0) + 1 },
    }));
  };
  useEffect(() => {
    if (!selection) return;
    const editor = document.getElementById(`tester-${selection.tester}`);
    editor?.focus({ preventScroll: true });
    editor?.scrollIntoView({ behavior: 'smooth' });
  }, [selection]);

  const [defaults, setDefaults] = useState<{
    request: string;
    query: string;
    admission: string;
    conversion: string;
    accessToken: string;
  }>();
  const [defaultsError, setDefaultsError] = useState<string>();
  const [tokenText, setTokenText] = useStoredText('accessToken');
  const [sendToken, setSendToken] = useStoredFlag('accessToken.send', true);
  const files = useFiles();

  useEffect(() => {
    getDefaults()
      .then((d: Defaults) =>
        setDefaults({
          request: pretty(d.request),
          query: pretty(d.query),
          admission: pretty(d.admission),
          conversion: pretty(d.conversion),
          accessToken: pretty(d.accessToken),
        })
      )
      .catch((e) => setDefaultsError(String(e)));
  }, []);

  // start is what each editor starts with and resets to: the request file named default, or
  // else the dev server's own default. It waits for both, so an editor starts only once.
  const start = useMemo(() => {
    if (!defaults || (!files.files && !files.error)) {
      return undefined;
    }
    const f = files.files?.files;
    return {
      accessToken: defaultFile(f?.token) ?? defaults.accessToken,
      request: defaultFile(f?.health) ?? defaults.request,
      query: defaultFile(f?.query) ?? defaults.query,
      route: defaultFile(f?.route) ?? null,
      admission: defaultFile(f?.admission) ?? defaults.admission,
      conversion: defaultFile(f?.conversion) ?? defaults.conversion,
    };
  }, [defaults, files.files, files.error]);
  useEffect(() => {
    if (start) {
      setTokenText((v) => v ?? start.accessToken);
    }
  }, [start, setTokenText]);

  const parsed = useMemo(() => parseJSON(tokenText ?? ''), [tokenText]);
  const token: Token = useMemo(
    () => (!sendToken ? { ok: true, claims: null } : parsed.ok ? { ok: true, claims: parsed.value } : { ok: false }),
    [sendToken, parsed]
  );

  return (
    <div className="app">
      <header>
        <h1>Plugin dev server</h1>
        <StatusBadge status={status} />
      </header>
      {status?.state === 'UNREACHABLE' && <StartHint status={status} />}
      <div className="tabs" role="tablist" aria-label="Dev server views">
        {(['api', 'handlers'] as const).map((name) => (
          <button
            key={name}
            id={`tab-${name}`}
            role="tab"
            aria-selected={tab === name}
            aria-controls={`panel-${name}`}
            tabIndex={tab === name ? 0 : -1}
            onClick={() => setTab(name)}
            onKeyDown={(event) => {
              if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
              event.preventDefault();
              const next = event.key === 'Home' ? 'api' : event.key === 'End' ? 'handlers'
                : name === 'api' ? 'handlers' : 'api';
              setTab(next);
              document.getElementById(`tab-${next}`)?.focus();
            }}
          >
            {name === 'api' ? 'API' : 'Handlers'}
          </button>
        ))}
      </div>
      <div id="panel-api" role="tabpanel" aria-labelledby="tab-api" hidden={tab !== 'api'}>
        <Capabilities onTest={selectCapability} />
      </div>
      <div id="panel-handlers" role="tabpanel" aria-labelledby="tab-handlers" hidden={tab !== 'handlers'}>
        {defaultsError && <p className="error">{defaultsError}</p>}
        <section>
          <h2>Access token</h2>
          <p className="muted">
            Sent with every call. The plugin runs with authentication skipped, so it gets the identity these claims
            describe. Strings can take values from the environment, as <code>{'${{ .Env.NAME }}'}</code>.
          </p>
          <JSONEditor
            label="Claims"
            value={tokenText ?? ''}
            onChange={setTokenText}
            onReset={start && (() => setTokenText(start.accessToken))}
            disabled={!sendToken}
            extra={
              <>
                <FilePicker files={files.files?.files.token} value={tokenText} onLoad={(f) => setTokenText(f.content)} />
                <label className="check">
                  <input type="checkbox" checked={sendToken} onChange={(e) => setSendToken(e.target.checked)} />
                  Send a token
                </label>
              </>
            }
          />
        </section>
        <div id="tester-health" tabIndex={-1}>
          <HealthCheck
            preset={selection?.tester === 'health' ? selection.preset : undefined}
            token={token}
            defaultRequest={start?.request}
            files={files.files?.files.health}
          />
        </div>
        <div id="tester-query" tabIndex={-1}>
          <Query
            preset={selection?.tester === 'query' ? selection.preset : undefined}
            token={token}
            defaultRequest={start?.query}
            files={files.files?.files.query}
          />
        </div>
        <div id="tester-route" tabIndex={-1}>
          <Route
            preset={selection?.tester === 'route' ? selection.preset : undefined}
            token={token}
            defaultRequest={start?.route}
            files={files.files?.files.route}
          />
        </div>
        <div id="tester-admission" tabIndex={-1}>
          <Admission
            preset={selection?.tester === 'admission' ? selection.preset : undefined}
            token={token}
            defaultRequest={start?.admission}
            files={files.files?.files.admission}
          />
        </div>
        <div id="tester-conversion" tabIndex={-1}>
          <Conversion
            preset={selection?.tester === 'conversion' ? selection.preset : undefined}
            token={token}
            defaultRequest={start?.conversion}
            files={files.files?.files.conversion}
          />
        </div>
        <Metrics token={token} />
        <RequestFiles files={files.files} error={files.error} onRefresh={files.refresh} />
      </div>
    </div>
  );
}

function useStatus(): Status | undefined {
  const [status, setStatus] = useState<Status>();
  useEffect(() => {
    let stopped = false;
    const poll = async () => {
      try {
        const s = await getStatus();
        if (!stopped) {
          setStatus(s);
        }
      } catch (e) {
        if (!stopped) {
          setStatus({ pluginAddress: '', state: 'DEV SERVER DOWN', error: String(e) });
        }
      }
    };
    poll();
    const id = setInterval(poll, statusPollInterval);
    return () => {
      stopped = true;
      clearInterval(id);
    };
  }, []);
  return status;
}

function StatusBadge({ status }: { status?: Status }) {
  if (!status) {
    return <span className="badge">connecting…</span>;
  }
  const tone = status.state === 'SERVING' ? 'ok' : status.state === 'NOT_SERVING' ? 'warn' : 'error';
  return (
    <span className={`badge ${tone}`} title={status.error}>
      {status.pluginAddress && <code>{status.pluginAddress}</code>} {status.state}
    </span>
  );
}

function StartHint({ status }: { status: Status }) {
  return (
    <section className="hint">
      <p>
        Waiting for the plugin at <code>{status.pluginAddress}</code>. Start it, for example from your debugger, with:
      </p>
      <pre>
        GF_PLUGIN_SERVER_ADDRESS={status.pluginAddress}
        {'\n'}GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION=true
      </pre>
    </section>
  );
}

function HealthCheck({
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
  const [request, setRequest] = useStoredText('health.request');
  useEffect(() => {
    if (preset) setRequest(preset.text);
  }, [preset, setRequest]);
  const { result, error, busy, run } = useCall();

  useEffect(() => {
    if (defaultRequest) {
      setRequest((v) => v ?? defaultRequest);
    }
  }, [defaultRequest, setRequest]);

  const requestParsed = useMemo(() => parseJSON(request ?? ''), [request]);
  const canSend = !busy && requestParsed.ok && token.ok;

  const send = useCallback(() => {
    if (requestParsed.ok && token.ok) {
      run(() => checkHealth(requestParsed.value, token.claims));
    }
  }, [requestParsed, token, run]);

  return (
    <section>
      <h2>Health check</h2>
      <p className="muted">
        Calls <code>HealthService.CheckHealth</code>. Press ⌘/Ctrl+Enter in the editor to send.
      </p>
      <JSONEditor
        label="CheckHealthRequest"
        className="short"
        value={request ?? ''}
        onChange={setRequest}
        onSubmit={send}
        onReset={defaultRequest ? () => setRequest(defaultRequest) : undefined}
        extra={<FilePicker files={files} value={request} onLoad={(f) => setRequest(f.content)} />}
      />
      <div className="actions">
        <button onClick={send} disabled={!canSend}>
          {busy ? 'Waiting for the plugin…' : 'Check health'}
        </button>
        <TokenHint token={token} />
      </div>
      {error && <p className="error">{error}</p>}
      {result && <HealthResult result={result} />}
    </section>
  );
}

function HealthResult({ result }: { result: CallResult }) {
  const response = result.response as { status?: string; message?: string; errorSource?: string } | undefined;
  const health = response?.status?.replace('HEALTH_STATUS_', '');
  return (
    <div className="result">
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
      <TokenSent result={result} />
    </div>
  );
}

function Metrics({ token }: { token: Token }) {
  const { result, error, busy, run } = useCall();
  const [filter, setFilter] = useStoredText('metrics.filter');
  const [autoRefresh, setAutoRefresh] = useState(false);

  const send = useCallback(() => {
    if (token.ok) {
      run(() => collectMetrics(token.claims));
    }
  }, [token, run]);

  // The interval calls the latest send, so editing the token does not restart it.
  const latestSend = useRef(send);
  latestSend.current = send;
  const busyRef = useRef(busy);
  busyRef.current = busy;
  useEffect(() => {
    if (!autoRefresh) {
      return;
    }
    latestSend.current();
    const id = setInterval(() => {
      if (!busyRef.current) {
        latestSend.current();
      }
    }, metricsRefreshInterval);
    return () => clearInterval(id);
  }, [autoRefresh]);

  const lines = useMemo(() => (result?.text ?? '').split('\n').filter((l) => l !== ''), [result]);
  const families = useMemo(() => lines.filter((l) => l.startsWith('# TYPE ')).length, [lines]);
  const shown = useMemo(() => {
    const f = (filter ?? '').trim().toLowerCase();
    return f ? lines.filter((l) => l.toLowerCase().includes(f)) : lines;
  }, [lines, filter]);

  return (
    <section>
      <h2>Metrics</h2>
      <p className="muted">
        Calls <code>MetricsService.CollectMetrics</code>: the plugin process's Prometheus metrics.
      </p>
      <div className="actions">
        <button onClick={send} disabled={busy || !token.ok}>
          {busy && !autoRefresh ? 'Waiting for the plugin…' : 'Collect metrics'}
        </button>
        <label className="check">
          <input type="checkbox" checked={autoRefresh} onChange={(e) => setAutoRefresh(e.target.checked)} />
          Refresh every {metricsRefreshInterval / 1000}s
        </label>
        <TokenHint token={token} />
      </div>
      {error && <p className="error">{error}</p>}
      {result && (
        <div className="result">
          <ResultHead result={result}>
            {result.code === 'OK' && (
              <span className="muted">
                {families} metrics, {lines.length} lines
              </span>
            )}
          </ResultHead>
          {result.code === 'OK' && (
            <>
              <div className="filter">
                <input
                  type="search"
                  placeholder="Filter lines, for example grpc_server"
                  value={filter ?? ''}
                  onChange={(e) => setFilter(e.target.value)}
                />
                {filter && (
                  <span className="muted">
                    {shown.length} of {lines.length} lines
                  </span>
                )}
              </div>
              <pre className="metrics">{shown.join('\n')}</pre>
            </>
          )}
          <TokenSent result={result} />
        </div>
      )}
    </section>
  );
}
