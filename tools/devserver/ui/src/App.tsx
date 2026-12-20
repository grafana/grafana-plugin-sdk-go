import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Traces } from './Trace';
import { setURLParam, urlParam } from './url';
import { Capabilities } from './Capabilities';
import { Admission } from './Admission';
import { Defaults, Status, checkHealth, collectMetrics, getDefaults, getStatus } from './api';
import { Conversion } from './Conversion';
import { FilePicker, RequestFiles, defaultFile, useFiles } from './Files';
import { JSONEditor, parseJSON } from './JSONEditor';
import { HealthResult } from './HTTPResult';
import { ResultHead, Token, TokenHint, TokenSent, pretty, useCall, useStoredFlag, useStoredText } from './shared';

const statusPollInterval = 2000;
const metricsRefreshInterval = 5000;

const tabs = ['api', 'handlers', 'traces', 'token'] as const;
type Tab = (typeof tabs)[number];
const tabNames: Record<Tab, string> = { api: 'API', handlers: 'Handlers', traces: 'Traces', token: 'Access token' };

export function App() {
  const status = useStatus();
  const [tab, setTabState] = useState<Tab>(() => {
    const t = urlParam('tab');
    return tabs.find((name) => name === t) ?? 'api';
  });
  const setTab = (name: Tab) => {
    setTabState(name);
    setURLParam('tab', name === 'api' ? undefined : name);
  };

  const [defaults, setDefaults] = useState<{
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
      {status?.notReady && <NotReadyHint reason={status.notReady} />}
      <div className="tabs" role="tablist" aria-label="Dev server views">
        {tabs.map((name, i) => (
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
              const next =
                event.key === 'Home'
                  ? tabs[0]
                  : event.key === 'End'
                    ? tabs[tabs.length - 1]
                    : tabs[(i + (event.key === 'ArrowRight' ? 1 : tabs.length - 1)) % tabs.length];
              setTab(next);
              document.getElementById(`tab-${next}`)?.focus();
            }}
          >
            {tabNames[name]}
            {name === 'token' && !token.ok && <span className="error"> !</span>}
          </button>
        ))}
      </div>
      {defaultsError && <p className="error">{defaultsError}</p>}
      <div id="panel-api" role="tabpanel" aria-labelledby="tab-api" hidden={tab !== 'api'}>
        <Capabilities token={token} />
      </div>
      <div id="panel-handlers" role="tabpanel" aria-labelledby="tab-handlers" hidden={tab !== 'handlers'}>
        <Admission token={token} defaultRequest={start?.admission} files={files.files?.files.admission} />
        <Conversion token={token} defaultRequest={start?.conversion} files={files.files?.files.conversion} />
        <Metrics token={token} />
        <RequestFiles files={files.files} error={files.error} onRefresh={files.refresh} />
      </div>
      <div id="panel-traces" role="tabpanel" aria-labelledby="tab-traces" hidden={tab !== 'traces'}>
        <Traces active={tab === 'traces'} />
      </div>
      <div id="panel-token" role="tabpanel" aria-labelledby="tab-token" hidden={tab !== 'token'}>
        <section>
          <h2>Access token</h2>
          <p className="muted">
            Sent with every call, from every tab. The plugin runs with authentication skipped, so it gets the identity
            these claims describe. Strings can take values from the environment, as <code>{'${{ .Env.NAME }}'}</code>.
            Opening a path on the dev server in the browser sends <code>token/default.json</code> instead.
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
          <PluginHealth token={token} />
        </section>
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
  const tone = status.state === 'SERVING' ? 'ok' : status.state === 'NOT_SERVING' || status.state === 'NOT_READY' ? 'warn' : 'error';
  return (
    <span className={`badge ${tone}`} title={status.notReady ?? status.error}>
      {status.pluginAddress && <code>{status.pluginAddress}</code>} {status.state.replace('_', ' ')}
    </span>
  );
}

// NotReadyHint says why the plugin reports that it is not ready. Grafana would not send it
// requests, but it serves the dev server's calls.
function NotReadyHint({ reason }: { reason: string }) {
  return (
    <section className="hint">
      <p>
        The plugin is running but not ready: <code>{reason}</code>
      </p>
      <p className="muted small">Calls from this page still work. Grafana waits for the plugin to be ready.</p>
    </section>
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

// PluginHealth checks the plugin as a whole with the token: CheckHealth with no resource, which
// Grafana calls without an HTTP request. It shows the identity the plugin got.
function PluginHealth({ token }: { token: Token }) {
  const { result, error, busy, run } = useCall();
  const send = useCallback(() => {
    if (token.ok) {
      run(() => checkHealth(token.claims));
    }
  }, [token, run]);
  return (
    <>
      <div className="actions">
        <button onClick={send} disabled={busy || !token.ok}>
          {busy ? 'Waiting for the plugin…' : 'Check health'}
        </button>
        <span className="muted small">
          Sends the token with <code>HealthService.CheckHealth</code>, with no resource, as Grafana checks the plugin as
          a whole.
        </span>
        <TokenHint token={token} />
      </div>
      {error && <p className="error">{error}</p>}
      {result && (
        <div className="result">
          <HealthResult result={result} />
          <TokenSent result={result} />
        </div>
      )}
    </>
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
