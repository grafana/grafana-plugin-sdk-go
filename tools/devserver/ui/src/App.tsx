import { ReactNode, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { CallResult, Defaults, Status, checkHealth, collectMetrics, getDefaults, getStatus } from './api';
import { JSONEditor, parseJSON } from './JSONEditor';

const statusPollInterval = 2000;
const metricsRefreshInterval = 5000;

// Token is the access token to send with each call: its claims, or null to send
// none. ok is false while the claims do not parse.
type Token = { ok: true; claims: unknown | null } | { ok: false };

export function App() {
  const status = useStatus();
  const [defaults, setDefaults] = useState<{ request: string; accessToken: string }>();
  const [defaultsError, setDefaultsError] = useState<string>();
  const [tokenText, setTokenText] = useStoredText('accessToken');
  const [sendToken, setSendToken] = useStoredFlag('accessToken.send', true);

  useEffect(() => {
    getDefaults()
      .then((d: Defaults) => setDefaults({ request: pretty(d.request), accessToken: pretty(d.accessToken) }))
      .catch((e) => setDefaultsError(String(e)));
  }, []);
  useEffect(() => {
    if (defaults) {
      setTokenText((v) => v ?? defaults.accessToken);
    }
  }, [defaults, setTokenText]);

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
      {defaultsError && <p className="error">{defaultsError}</p>}
      <section>
        <h2>Access token</h2>
        <p className="muted">
          Sent with every call. The plugin runs with authentication skipped, so it gets the identity these claims
          describe.
        </p>
        <JSONEditor
          label="Claims"
          value={tokenText ?? ''}
          onChange={setTokenText}
          onReset={defaults && (() => setTokenText(defaults.accessToken))}
          disabled={!sendToken}
          extra={
            <label className="check">
              <input type="checkbox" checked={sendToken} onChange={(e) => setSendToken(e.target.checked)} />
              Send a token
            </label>
          }
        />
      </section>
      <HealthCheck token={token} defaultRequest={defaults?.request} />
      <Metrics token={token} />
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

// useCall runs calls to the plugin one at a time, and keeps the last result.
function useCall() {
  const [result, setResult] = useState<CallResult>();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const run = useCallback(async (call: () => Promise<CallResult>) => {
    setBusy(true);
    setError(undefined);
    try {
      setResult(await call());
    } catch (e) {
      setResult(undefined);
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }, []);
  return { result, error, busy, run };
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

function HealthCheck({ token, defaultRequest }: { token: Token; defaultRequest?: string }) {
  const [request, setRequest] = useStoredText('health.request');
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
        Calls <code>DiagnosticsService.CheckHealth</code>. Press ⌘/Ctrl+Enter in the editor to send.
      </p>
      <JSONEditor
        label="CheckHealthRequest"
        className="short"
        value={request ?? ''}
        onChange={setRequest}
        onSubmit={send}
        onReset={defaultRequest ? () => setRequest(defaultRequest) : undefined}
      />
      <div className="actions">
        <button onClick={send} disabled={!canSend}>
          {busy ? 'Waiting for the plugin…' : 'Check health'}
        </button>
        {!token.ok && <span className="error">Fix the access token claims first.</span>}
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
        Calls <code>DiagnosticsService.CollectMetrics</code>: the plugin process's Prometheus metrics.
      </p>
      <div className="actions">
        <button onClick={send} disabled={busy || !token.ok}>
          {busy && !autoRefresh ? 'Waiting for the plugin…' : 'Collect metrics'}
        </button>
        <label className="check">
          <input type="checkbox" checked={autoRefresh} onChange={(e) => setAutoRefresh(e.target.checked)} />
          Refresh every {metricsRefreshInterval / 1000}s
        </label>
        {!token.ok && <span className="error">Fix the access token claims first.</span>}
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

function ResultHead({ result, children }: { result: CallResult; children?: ReactNode }) {
  return (
    <>
      <div className="result-head">
        <span className={`badge ${result.code === 'OK' ? 'ok' : 'error'}`}>gRPC {result.code}</span>
        {children}
        <span className="muted">{result.durationMs.toFixed(1)} ms</span>
      </div>
      {result.code !== 'OK' && <p className="error">{result.message}</p>}
    </>
  );
}

function TokenSent({ result }: { result: CallResult }) {
  if (!result.accessToken) {
    return <p className="muted small">No access token was sent.</p>;
  }
  return (
    <details>
      <summary>Access token sent</summary>
      <pre className="wrap">{result.accessToken}</pre>
    </details>
  );
}

function pretty(v: unknown): string {
  return JSON.stringify(v, null, 2);
}

const storagePrefix = 'grafana-plugin-sdk-dev.';

// useStoredText keeps a text value in localStorage, so edits survive a reload.
// It is undefined until set.
function useStoredText(key: string) {
  const [value, setValue] = useState<string | undefined>(() => localStorage.getItem(storagePrefix + key) ?? undefined);
  useEffect(() => {
    if (value !== undefined) {
      localStorage.setItem(storagePrefix + key, value);
    }
  }, [key, value]);
  return [value, setValue] as const;
}

function useStoredFlag(key: string, initial: boolean) {
  const [value, setValue] = useState<boolean>(() => {
    const stored = localStorage.getItem(storagePrefix + key);
    return stored === null ? initial : stored === 'true';
  });
  useEffect(() => {
    localStorage.setItem(storagePrefix + key, String(value));
  }, [key, value]);
  return [value, setValue] as const;
}
