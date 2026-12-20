import { useCallback, useEffect, useState } from 'react';
import { Resources, getResources } from './api';

// useResources reads the saved resources, again whenever the page gets focus, so edits on disk show.
export function useResources() {
  const [resources, setResources] = useState<Resources>();
  const [error, setError] = useState<string>();
  const refresh = useCallback(() => {
    getResources()
      .then((r) => {
        setResources(r);
        setError(undefined);
      })
      .catch((e) => setError(String(e)));
  }, []);
  useEffect(() => {
    refresh();
    window.addEventListener('focus', refresh);
    return () => window.removeEventListener('focus', refresh);
  }, [refresh]);
  return { resources, error, refresh };
}

// SavedResources lists the files in the resources directory, and the ones that do not load.
export function SavedResources({ resources, error }: { resources?: Resources; error?: string }) {
  return (
    <div className="capability-api">
      <h3>Saved resources</h3>
      <p className="muted">
        The objects requests run on, as Grafana would read them from storage: one JSON file each, at{' '}
        <code>{'<group>/namespaces/<namespace>/<resource>/<name>.json'}</code>. A file named{' '}
        <code>{'<name>~<variant>.json'}</code> is another version of the same object, so an app can have more than one{' '}
        <code>instance</code>: the plugin still sees the name without the variant. The dev server never writes them;
        edits in a test are sent, not saved.
      </p>
      {error && <p className="error">{error}</p>}
      {resources && !resources.dir && <p className="muted">No resources directory is configured.</p>}
      {resources?.dir && (
        <p className="muted">
          <code>{resources.dir}</code>
          {resources.exists
            ? ` — ${resources.resources.length} ${resources.resources.length === 1 ? 'file' : 'files'}`
            : ' does not exist yet.'}
        </p>
      )}
      {resources && resources.resources.length > 0 && (
        <div className="capability-table">
          <table>
            <thead>
              <tr>
                <th>File</th>
                <th>Kind</th>
                <th>rv</th>
              </tr>
            </thead>
            <tbody>
              {resources.resources.map((r) => (
                <tr key={r.file}>
                  <td>
                    <code>{r.file}</code>
                  </td>
                  <td>
                    {r.error ? (
                      <span className="error">{r.error}</span>
                    ) : (
                      <>
                        {r.kind} <span className="muted">{r.apiVersion}</span>
                      </>
                    )}
                  </td>
                  <td className="muted">{r.resourceVersion}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
