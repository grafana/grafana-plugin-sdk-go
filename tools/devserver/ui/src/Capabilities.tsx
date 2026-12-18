import { useCallback, useEffect, useState } from 'react';
import { getManifest, ManifestEndpoint, ManifestView } from './api';
import { pretty } from './shared';

export function Capabilities({ onTest }: { onTest: (endpoint: ManifestEndpoint) => void }) {
  const [manifest, setManifest] = useState<ManifestView>();
  const [error, setError] = useState<string>();
  const [loading, setLoading] = useState(false);
  const [filter, setFilter] = useState('');
  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      setManifest(await getManifest());
      setError(undefined);
    } catch (e) {
      setManifest(undefined);
      setError(String(e));
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => { void refresh(); }, [refresh]);

  return (
    <section>
      <div className="actions">
        <h2>Plugin capabilities</h2>
        <button onClick={refresh} disabled={loading}>{loading ? 'Loading…' : 'Refresh manifest'}</button>
      </div>
      {error && <p className="error">{error}</p>}
      {manifest && !manifest.exists && <p className="muted">
        No manifest found at <code>{manifest.file || '(no file selected)'}</code>.
        Select a plugin.api.json with <code>dev --manifest path/to/plugin.api.json</code>.
      </p>}
      {manifest?.exists && <>
        <p><strong>{manifest.name || manifest.id}</strong> <code>{manifest.id}</code> {manifest.version}</p>
        <p><span className="badge">Server: {manifest.server ? 'enabled' : 'disabled'}</span></p>
        {manifest.runnable.length > 0 && <>
          <h3>Background tasks</h3>
          <dl>{manifest.runnable.map((task) => <div key={task.target}>
            <dt><code>{task.target}</code></dt><dd>{task.description}</dd>
          </div>)}</dl>
        </>}
        <p className="muted">
          Test opens a request editor with sample values; edit the resource and request before sending.
          CRUD and other API server operations are informational. Proxy routes run in Grafana.
        </p>
        <input type="search" aria-label="Filter capabilities" placeholder="Filter endpoints, kinds or API groups"
          value={filter} onChange={(e) => setFilter(e.target.value)} />
        {manifest.problems.length > 0 && <div className="capability-api">
          <h3>Skipped routes ({manifest.problems.length})</h3>
          <p className="muted">These declarations are invalid. The valid routes remain available.</p>
          <ul>{manifest.problems.map((problem, index) => <li key={index}>
            <code>{problem.group}/{problem.version} {problem.method} {problem.path}</code>: {problem.reason}
          </li>)}</ul>
        </div>}
        {manifest.apis.length === 0 && <p className="muted">No APIs declared.</p>}
        {manifest.apis.map((api) => {
          const match = filter.trim().toLowerCase();
          const groupMatches = `${api.group} ${api.version} ${api.kinds.join(' ')}`.toLowerCase().includes(match);
          const endpoints = api.endpoints.filter((e) => groupMatches ||
            `${e.method} ${e.path} ${e.category} ${e.summary ?? ''}`.toLowerCase().includes(match));
          if (!groupMatches && endpoints.length === 0) return null;
          return <div key={`${api.group}/${api.version}`} className="capability-api">
            <h3><code>{api.group}/{api.version}</code> {!api.served && <span className="badge">Not served</span>}</h3>
            <p className="muted">{api.kinds.join(' · ') || 'No kinds'}</p>
            {api.served && endpoints.length === 0 && <p className="muted">No endpoints declared.</p>}
            {endpoints.length > 0 && <div className="capability-table"><table>
              <thead><tr><th>Method</th><th>Endpoint</th><th>Capability</th><th>Test</th></tr></thead>
              <tbody>{endpoints.map((endpoint) => <tr key={`${endpoint.method} ${endpoint.path}`}>
                <td><code>{endpoint.method}</code></td>
                <td><code>{endpoint.path}</code>{endpoint.summary && <div className="muted">{endpoint.summary}</div>}</td>
                <td>{endpoint.category}</td>
                <td>{endpoint.tester ? <button onClick={() => onTest(endpoint)} aria-label={`Test ${endpoint.method} ${endpoint.path}`}>Test</button>
                  : <span className="muted" title={endpoint.reason}>{endpoint.reason}</span>}</td>
              </tr>)}</tbody>
            </table></div>}
          </div>;
        })}
        <details><summary>plugin.api.json · {manifest.file}</summary><pre>{pretty(manifest.document)}</pre></details>
      </>}
    </section>
  );
}
