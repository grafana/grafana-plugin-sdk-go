import { ReactNode, useCallback, useEffect, useRef, useState } from 'react';
import { CallInfo, CallResult, streamCall } from './api';

// Token is the access token to send with each call: its claims, or null to send
// none. ok is false while the claims do not parse.
export type Token = { ok: true; claims: unknown | null } | { ok: false };

// useCall runs calls to the plugin one at a time, and keeps the last result.
export function useCall() {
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

// useStream runs one streaming call at a time. It keeps the chunks as they arrive, and the
// result once the call ends. A new call, or cancel, stops the one before.
export function useStream<C>(path: string) {
  const [chunks, setChunks] = useState<{ elapsedMs: number; chunk: C }[]>([]);
  const [call, setCall] = useState<CallInfo>();
  const [result, setResult] = useState<CallResult>();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [startedAt, setStartedAt] = useState<number>();
  const current = useRef<AbortController>(undefined);

  const run = useCallback(
    async (request: unknown, accessToken: unknown | null) => {
      current.current?.abort();
      const ctl = new AbortController();
      current.current = ctl;
      setChunks([]);
      setCall(undefined);
      setResult(undefined);
      setError(undefined);
      setBusy(true);
      setStartedAt(performance.now());
      try {
        await streamCall<C>(
          path,
          request,
          accessToken,
          (e) => {
            if (ctl.signal.aborted) {
              return;
            }
            if (e.call) {
              setCall(e.call);
            } else if (e.result) {
              setResult(e.result);
            } else if (e.chunk !== undefined) {
              const chunk = e.chunk;
              setChunks((cs) => [...cs, { elapsedMs: e.elapsedMs, chunk }]);
            }
          },
          ctl.signal
        );
      } catch (e) {
        if (current.current === ctl) {
          setError(ctl.signal.aborted ? 'Canceled.' : String(e));
        }
      } finally {
        if (current.current === ctl) {
          setBusy(false);
        }
      }
    },
    [path]
  );
  const cancel = useCallback(() => current.current?.abort(), []);
  useEffect(() => () => current.current?.abort(), []);
  return { chunks, call, result, error, busy, startedAt, run, cancel };
}

// Elapsed shows the time since start, updated while it runs.
export function Elapsed({ start }: { start: number }) {
  const [now, setNow] = useState(() => performance.now());
  useEffect(() => {
    const id = setInterval(() => setNow(performance.now()), 100);
    return () => clearInterval(id);
  }, []);
  return <span className="muted">{((now - start) / 1000).toFixed(1)} s</span>;
}

// StreamHead is the head of a streaming call's result: its status once it ends, and the
// number of chunks so far.
export function StreamHead({
  busy,
  startedAt,
  chunks,
  result,
  onCancel,
  children,
}: {
  busy: boolean;
  startedAt?: number;
  chunks: number;
  result?: CallResult;
  onCancel: () => void;
  children?: ReactNode;
}) {
  if (result) {
    return (
      <ResultHead result={result}>
        <span className="muted">{chunks === 1 ? '1 chunk' : `${chunks} chunks`}</span>
        {children}
      </ResultHead>
    );
  }
  return (
    <div className="result-head">
      {busy && <span className="badge live">streaming</span>}
      <span className="muted">{chunks === 1 ? '1 chunk' : `${chunks} chunks`}</span>
      {children}
      {busy && startedAt !== undefined && <Elapsed start={startedAt} />}
      {busy && (
        <button className="link" onClick={onCancel}>
          Cancel
        </button>
      )}
    </div>
  );
}

export function ResultHead({ result, children }: { result: CallResult; children?: ReactNode }) {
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

export function TokenSent({ result }: { result: CallResult }) {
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

export function TokenHint({ token }: { token: Token }) {
  return token.ok ? null : <span className="error">Fix the access token claims first.</span>;
}

export function pretty(v: unknown): string {
  return JSON.stringify(v, null, 2);
}

const storagePrefix = 'grafana-plugin-sdk-dev.';

// useStoredText keeps a text value in localStorage, so edits survive a reload.
// It is undefined until set.
export function useStoredText(key: string) {
  const [value, setValue] = useState<string | undefined>(() => localStorage.getItem(storagePrefix + key) ?? undefined);
  useEffect(() => {
    if (value !== undefined) {
      localStorage.setItem(storagePrefix + key, value);
    }
  }, [key, value]);
  return [value, setValue] as const;
}

export function useStoredFlag(key: string, initial: boolean) {
  const [value, setValue] = useState<boolean>(() => {
    const stored = localStorage.getItem(storagePrefix + key);
    return stored === null ? initial : stored === 'true';
  });
  useEffect(() => {
    localStorage.setItem(storagePrefix + key, String(value));
  }, [key, value]);
  return [value, setValue] as const;
}

// useStoredObject keeps an object in localStorage as JSON. Stored values are merged over
// initial, so new fields get their initial values. The third value is whether there was one.
export function useStoredObject<T extends object>(key: string, initial: T) {
  const [stored] = useState(() => localStorage.getItem(storagePrefix + key) !== null);
  const [value, setValue] = useState<T>(() => {
    try {
      const stored = localStorage.getItem(storagePrefix + key);
      return stored ? { ...initial, ...JSON.parse(stored) } : initial;
    } catch {
      return initial;
    }
  });
  useEffect(() => {
    localStorage.setItem(storagePrefix + key, JSON.stringify(value));
  }, [key, value]);
  return [value, setValue, stored] as const;
}
