import { useCallback, useEffect, useState } from 'react';
import { Files, RequestFile, RequestKind, getFiles } from './api';

const kinds: RequestKind[] = ['token', 'http', 'admission', 'conversion'];

// useFiles reads the request files, again whenever the page gets focus, so edits on disk show.
export function useFiles() {
  const [files, setFiles] = useState<Files>();
  const [error, setError] = useState<string>();
  const refresh = useCallback(() => {
    getFiles()
      .then((f) => {
        setFiles(f);
        setError(undefined);
      })
      .catch((e) => setError(String(e)));
  }, []);
  useEffect(() => {
    refresh();
    window.addEventListener('focus', refresh);
    return () => window.removeEventListener('focus', refresh);
  }, [refresh]);
  return { files, error, refresh };
}

// defaultFile is the content of the file named default, which an editor starts with.
export function defaultFile(files?: RequestFile[]): string | undefined {
  return files?.find((f) => f.name === 'default' && !f.error)?.content;
}

// FilePicker loads a request file of one kind into an editor. It shows the file the editor
// holds: the one whose content is the editor's value, or the last one, marked edited.
export function FilePicker({
  files,
  value,
  onLoad,
  holds = (f, v) => f.content === v,
}: {
  files?: RequestFile[];
  value?: string;
  onLoad: (f: RequestFile) => void;
  // holds reports whether the editor's value is the file. By default the text must be the same.
  holds?: (f: RequestFile, value: string) => boolean;
}) {
  const current = value === undefined ? undefined : files?.find((f) => !f.error && holds(f, value));
  const [last, setLast] = useState<string>();
  useEffect(() => {
    if (current) {
      setLast(current.path);
    }
  }, [current]);
  if (!files || files.length === 0) {
    return null;
  }
  const label = current ? current.path : last ? `${last} (edited)` : 'Load a file…';
  return (
    <span className="picker">
      {/* The select is transparent over the label, so the label shows whatever its options. */}
      <span className="picker-select" title="Load a request file">
        {label}
        <select
          aria-label="Load a request file"
          value=""
          onChange={(e) => {
            const f = files.find((f) => f.path === e.target.value);
            if (f && !f.error) {
              onLoad(f);
            }
          }}
        >
          <option value="">Load a file…</option>
          {files.map((f) => (
            <option key={f.path} value={f.path} disabled={!!f.error} title={f.error ?? f.path}>
              {f.name}
              {f.error ? ' (invalid)' : ''}
            </option>
          ))}
        </select>
      </span>
    </span>
  );
}

// RequestFiles shows the requests directory, its files, and the ones that do not load.
export function RequestFiles({ files, error, onRefresh }: { files?: Files; error?: string; onRefresh: () => void }) {
  const all = files ? kinds.flatMap((k) => files.files[k] ?? []) : [];
  const invalid = all.filter((f) => f.error);
  return (
    <section>
      <div className="result-head">
        <h2>Request files</h2>
        <span className="spacer" />
        <button className="link" onClick={onRefresh}>
          Reload
        </button>
      </div>
      {error && <p className="error">{error}</p>}
      {files && !files.dir && <p className="muted">No requests directory is configured.</p>}
      {files?.dir && (
        <>
          <p className="muted">
            <code>{files.dir}</code>
            {files.exists ? ` — ${all.length} ${all.length === 1 ? 'file' : 'files'}` : ' does not exist yet.'}
          </p>
          <p className="muted small">
            Put a JSON file for each request in its kind's folder:{' '}
            {kinds.map((k, i) => (
              <span key={k}>
                {i > 0 && ', '}
                <code>{k}/</code> ({files.files[k]?.length ?? 0})
              </span>
            ))}
            . Each holds what that section's editor holds; an <code>http/</code> file is an HTTP request, on the
            saved resources. In JSON strings, <code>{'${{ .Env.NAME }}'}</code> or{' '}
            <code>{'${{ env `NAME` `default` }}'}</code> takes a value from the dev server's environment when the
            request is sent, so secrets stay out of the files and the browser.
          </p>
          {invalid.length > 0 && (
            <ul className="error">
              {invalid.map((f) => (
                <li key={f.path}>
                  <code>{f.path}</code>: {f.error}
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  );
}
