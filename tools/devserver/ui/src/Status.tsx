import { StatusResult } from './api';

// StatusView shows a failure the plugin reported, with its causes.
export function StatusView({ status }: { status: StatusResult }) {
  const causes = status.details?.causes ?? [];
  return (
    <div className="status-result">
      <p className="error">
        {status.message || status.status || 'Failure'}
        {status.code ? ` (${status.code}${status.reason ? ` ${status.reason}` : ''})` : status.reason ? ` (${status.reason})` : ''}
      </p>
      {causes.length > 0 && (
        <ul>
          {causes.map((c, i) => (
            <li key={i}>
              {c.field && <code>{c.field}</code>} {c.message || c.reason}
              {c.message && c.reason && <span className="muted"> ({c.reason})</span>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
