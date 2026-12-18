import { useCallback, useEffect, useMemo, useState } from 'react';
import { AdmissionResult, call, RequestPreset, RequestFile } from './api';
import { Diff } from './Diff';
import { FilePicker } from './Files';
import { JSONEditor, parseJSON } from './JSONEditor';
import { ResultHead, Token, TokenHint, TokenSent, pretty, useCall, useStoredText } from './shared';
import { StatusView } from './Status';

export function Admission({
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
  const [request, setRequest] = useStoredText('admission.request');
  useEffect(() => {
    if (preset) setRequest(preset.text);
  }, [preset, setRequest]);
  const { result, error, busy, run } = useCall();
  // sent is the object of the request that was sent, to diff the mutated object against.
  const [sent, setSent] = useState<unknown>();

  useEffect(() => {
    if (defaultRequest) {
      setRequest((v) => v ?? defaultRequest);
    }
  }, [defaultRequest, setRequest]);

  const parsed = useMemo(() => parseJSON(request ?? ''), [request]);
  const canSend = !busy && parsed.ok && token.ok;
  const send = useCallback(() => {
    if (parsed.ok && token.ok) {
      setSent((parsed.value as { object?: unknown } | null)?.object);
      run(() => call('/api/admission', parsed.value, token.claims));
    }
  }, [parsed, token, run]);

  const review = result?.code === 'OK' ? (result.response as AdmissionResult) : undefined;
  // putMutated puts the mutated object into the request, to send it again or as an update.
  const putMutated = () => {
    if (parsed.ok && review?.object !== undefined) {
      setRequest(pretty({ ...(parsed.value as object), object: review.object }));
    }
  };

  return (
    <section>
      <h2>Admission</h2>
      <p className="muted">
        Calls <code>AdmissionService.AdmissionReview</code>, which mutates and then validates an object, as the API
        server asks before it stores one. <code>operation</code> is CREATE, UPDATE or DELETE; UPDATE and DELETE also
        take the stored object as <code>oldObject</code>. The kind comes from the object's <code>apiVersion</code> and{' '}
        <code>kind</code>, unless you set <code>kind</code>.
      </p>
      <JSONEditor
        label="Admission request"
        value={request ?? ''}
        onChange={setRequest}
        onSubmit={send}
        onReset={defaultRequest ? () => setRequest(defaultRequest) : undefined}
        extra={<FilePicker files={files} value={request} onLoad={(f) => setRequest(f.content)} />}
      />
      <div className="actions">
        <button onClick={send} disabled={!canSend}>
          {busy ? 'Waiting for the plugin…' : 'Review'}
        </button>
        <TokenHint token={token} />
      </div>
      {error && <p className="error">{error}</p>}
      {result && (
        <div className="result">
          <ResultHead result={result}>
            {review && (
              <>
                <span className={`badge ${review.allowed ? 'ok' : 'error'}`}>
                  {review.allowed ? 'allowed' : 'denied'}
                </span>
                <code className="muted">
                  {review.kind.group}/{review.kind.version} {review.kind.kind}
                </code>
              </>
            )}
          </ResultHead>
          {review?.error && <StatusView status={review.error} />}
          {review?.warnings && review.warnings.length > 0 && (
            <ul className="warnings">
              {review.warnings.map((w, i) => (
                <li key={i}>{w}</li>
              ))}
            </ul>
          )}
          {review &&
            (review.object !== undefined ? (
              <>
                <div className="result-head">
                  <h3>Mutated object</h3>
                  <span className="spacer" />
                  <button className="link" onClick={putMutated}>
                    Put it in the request
                  </button>
                </div>
                {sent !== undefined ? <Diff before={sent} after={review.object} /> : <pre>{pretty(review.object)}</pre>}
              </>
            ) : (
              review.allowed && <p className="muted">The plugin did not change the object.</p>
            ))}
          <TokenSent result={result} />
        </div>
      )}
    </section>
  );
}
