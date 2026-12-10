// Types and calls for the dev server's JSON API (tools/devserver).

export interface Status {
  pluginAddress: string;
  // The plugin's gRPC health status, or UNREACHABLE.
  state: string;
  error?: string;
}

export interface Defaults {
  request: unknown;
  accessToken: unknown;
}

export interface CallResult {
  // The gRPC status code, such as OK or Unavailable.
  code: string;
  message?: string;
  response?: unknown;
  details?: unknown;
  // The metrics from CollectMetrics, in the Prometheus text format.
  text?: string;
  durationMs: number;
  accessToken?: string;
}

async function readJSON<T>(res: Response): Promise<T> {
  const body = await res.json();
  if (!res.ok) {
    throw new Error(body?.error ?? `${res.status} ${res.statusText}`);
  }
  return body as T;
}

export async function getStatus(): Promise<Status> {
  return readJSON(await fetch('/api/status'));
}

export async function getDefaults(): Promise<Defaults> {
  return readJSON(await fetch('/api/defaults'));
}

// checkHealth calls the plugin's CheckHealth with request, a CheckHealthRequest
// in protobuf JSON, and the claims of the access token to send. null sends no token.
export async function checkHealth(request: unknown, accessToken: unknown | null): Promise<CallResult> {
  return readJSON(
    await fetch('/api/health', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ request, accessToken }),
    })
  );
}

// collectMetrics calls the plugin's CollectMetrics with the claims of the access
// token to send. null sends no token.
export async function collectMetrics(accessToken: unknown | null): Promise<CallResult> {
  return readJSON(
    await fetch('/api/metrics', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ accessToken }),
    })
  );
}
