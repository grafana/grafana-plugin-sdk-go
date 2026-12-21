import { useCallback, useEffect, useMemo, useState } from 'react';
import { ConversionResult, call, RequestPreset, RequestFile } from './api';
import { Diff } from './Diff';
import { FilePicker } from './Files';
import { JSONEditor, parseJSON } from './JSONEditor';
import { ResultHead, Token, TokenHint, TokenSent, pretty, useCall, useStoredText } from './shared';
import { StatusView } from './Status';

export function Conversion({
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
  const [request, setRequest] = useStoredText('conversion.request');
  useEffect(() => {
    if (preset) setRequest(preset.text);
  }, [preset, setRequest]);
  const { result, error, busy, run } = useCall();
  // sent are the objects that were sent, to diff the converted ones against.
  const [sent, setSent] = useState<unknown[]>([]);
  const [showDiff, setShowDiff] = useState(true);

  useEffect(() => {
    if (defaultRequest) {
      setRequest((v) => v ?? defaultRequest);
    }
  }, [defaultRequest, setRequest]);

  const parsed = useMemo(() => parseJSON(request ?? ''), [request]);
  const canSend = !busy && parsed.ok && token.ok;
  const send = useCallback(() => {
    if (parsed.ok && token.ok) {
      const objects = (parsed.value as { objects?: unknown } | null)?.objects;
      setSent(Array.isArray(objects) ? objects : []);
      run(() => call('/api/conversion', parsed.value, token.claims));
    }
  }, [parsed, token, run]);

  const conversion = result?.code === 'OK' ? (result.response as ConversionResult) : undefined;
  // convertBack makes the converted objects the request's, to convert them again, for example
  // back to the version they came from.
  const convertBack = () => {
    if (!parsed.ok || !conversion?.converted) {
      return;
    }
    const first = sent[0] as { apiVersion?: string } | undefined;
    const version = first?.apiVersion?.split('/').pop();
    const req = parsed.value as { target?: object };
    setRequest(
      pretty({
        ...req,
        target: { ...req.target, version },
        objects: conversion.converted.map((c) => c.object),
      })
    );
  };

  return (
    <section>
      <h2>Conversion</h2>
      <p className="muted">
        Converts each object from its own <code>apiVersion</code> using the manifest’s conversion rules.
        Scripts and noop steps run locally. Plugin steps and requests without declared rules call{' '}
        <code>ConversionService.ConvertObjects</code>. The target's group and kind default to the
        first object's, and the namespace to the objects' own.
      </p>
      <JSONEditor
        label="Conversion request"
        value={request ?? ''}
        onChange={setRequest}
        onSubmit={send}
        onReset={defaultRequest ? () => setRequest(defaultRequest) : undefined}
        extra={<FilePicker files={files} value={request} onLoad={(f) => setRequest(f.content)} />}
      />
      <div className="actions">
        <button onClick={send} disabled={!canSend}>
          {busy ? 'Waiting for the plugin…' : 'Convert'}
        </button>
        <TokenHint token={token} />
      </div>
      {error && <p className="error">{error}</p>}
      {result && (
        <div className="result">
          <ResultHead result={result}>
            {conversion && (
              <>
                <span className={`badge ${conversion.error ? 'error' : 'ok'}`}>
                  {conversion.error ? 'failed' : `${conversion.converted?.length ?? 0} converted`}
                </span>
                <code className="muted">
                  to {conversion.target.group}/{conversion.target.version} {conversion.target.kind}
                  {conversion.namespace ? ` in ${conversion.namespace}` : ''}
                </code>
              </>
            )}
          </ResultHead>
          {conversion?.error && <StatusView status={conversion.error} />}
          {conversion?.converted && conversion.converted.length > 0 && (
            <>
              <div className="result-head">
                <label className="check">
                  <input type="checkbox" checked={showDiff} onChange={(e) => setShowDiff(e.target.checked)} />
                  Show changes
                </label>
                <span className="spacer" />
                <button className="link" onClick={convertBack}>
                  Convert these back
                </button>
              </div>
              {conversion.converted.map((c, i) => (
                <div key={i} className="frame">
                  <h3>Object {i + 1}</h3>
                  {c.warnings && c.warnings.length > 0 && (
                    <ul className="warnings">
                      {c.warnings.map((w, j) => (
                        <li key={j}>{w}</li>
                      ))}
                    </ul>
                  )}
                  {showDiff && sent[i] !== undefined ? (
                    <Diff before={sent[i]} after={c.object} />
                  ) : (
                    <pre className="body">{pretty(c.object)}</pre>
                  )}
                </div>
              ))}
            </>
          )}
          <TokenSent result={result} />
        </div>
      )}
    </section>
  );
}
