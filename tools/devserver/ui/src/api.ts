// Types and calls for the dev server's JSON API (tools/devserver).

export interface Status {
  pluginAddress: string;
  // The plugin's gRPC health status, or UNREACHABLE.
  state: string;
  error?: string;
}

export interface Defaults {
  request: unknown;
  query: unknown;
  admission: unknown;
  conversion: unknown;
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
  // The number of chunks a streaming call received.
  chunks?: number;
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

// StreamEvent is one line of a streaming call (POST /api/query and /api/route): a chunk the
// plugin sent, or the result, which comes last.
export interface StreamEvent<C> {
  // The time since the call started, in milliseconds.
  elapsedMs: number;
  chunk?: C;
  result?: CallResult;
}

// FrameJSON is a data frame in its JSON encoding. A later chunk of a frame has only data.
export interface FrameJSON {
  schema?: {
    name?: string;
    refId?: string;
    meta?: { type?: string; continues?: { frameId?: string } } & Record<string, unknown>;
    fields?: { name?: string; type?: string; labels?: Record<string, string> }[];
  };
  data?: { values?: unknown[][] };
}

// QueryChunk is a QueryChunkedDataResponse.
export interface QueryChunk {
  refId: string;
  frameId?: string;
  status?: number;
  error?: string;
  errorSource?: string;
  // JSON or ARROW.
  format?: string;
  // The frame, for JSON frames.
  frame?: FrameJSON;
  frameBytes?: number;
}

// RouteRequest is what POST /api/route builds a CallRouteRequest from.
// The path is /apis/{group}/{version}[/namespaces/{namespace}][/{resource}/{name}]/{route}[?{query}];
// with a parent, the path names the resource after the namespace.
export interface RouteRequest {
  method?: string;
  path: string;
  headers?: Record<string, string[]>;
  parent?: unknown;
  body?: string;
}

// RouteChunk is a CallRouteResponse. Only the first chunk has a code and headers.
export interface RouteChunk {
  code?: number;
  headers?: Record<string, string[]>;
  // The body, if it is UTF-8 text, and bodyBase64 otherwise.
  body?: string;
  bodyBase64?: string;
}

// streamCall posts request and the access token claims to path, and calls onEvent with each
// event as it arrives. null sends no token.
export async function streamCall<C>(
  path: string,
  request: unknown,
  accessToken: unknown | null,
  onEvent: (e: StreamEvent<C>) => void,
  signal?: AbortSignal
): Promise<void> {
  const res = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ request, accessToken }),
    signal,
  });
  if (!res.ok || !res.body) {
    await readJSON(res);
    throw new Error(`${res.status} ${res.statusText}`);
  }
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
  let buffered = '';
  for (;;) {
    const { value, done } = await reader.read();
    if (done) {
      break;
    }
    buffered += value;
    let end: number;
    while ((end = buffered.indexOf('\n')) >= 0) {
      const line = buffered.slice(0, end);
      buffered = buffered.slice(end + 1);
      if (line.trim() !== '') {
        onEvent(JSON.parse(line));
      }
    }
  }
  if (buffered.trim() !== '') {
    onEvent(JSON.parse(buffered));
  }
}

// GVK is a group, version and kind.
export interface GVK {
  group?: string;
  version?: string;
  kind?: string;
}

// StatusResult is a failure the plugin reports, shaped like a Kubernetes Status.
export interface StatusResult {
  status?: string;
  message?: string;
  reason?: string;
  code?: number;
  details?: { name?: string; group?: string; kind?: string; causes?: { reason?: string; message?: string; field?: string }[] };
}

// AdmissionResult is the response of POST /api/admission.
export interface AdmissionResult {
  // The kind that was sent.
  kind: GVK;
  allowed: boolean;
  warnings?: string[];
  error?: StatusResult;
  // The mutated object, when the plugin changed it.
  object?: unknown;
}

// ConversionResult is the response of POST /api/conversion.
export interface ConversionResult {
  // The target and namespace that were sent.
  target: GVK;
  namespace?: string;
  uid?: string;
  error?: StatusResult;
  converted?: { object: unknown; warnings?: string[] }[];
}

// call posts request and the access token claims to path, for the calls that answer once
// (admission and conversion). null sends no token.
export async function call(path: string, request: unknown, accessToken: unknown | null): Promise<CallResult> {
  return readJSON(
    await fetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ request, accessToken }),
    })
  );
}

// RequestKind is a subdirectory of the requests directory.
export type RequestKind = 'token' | 'health' | 'query' | 'route' | 'admission' | 'conversion';

// RequestFile is a request file, with its templates as written.
export interface RequestFile {
  name: string;
  // The path in the requests directory, such as query/slow.json.
  path: string;
  content: string;
  // Why the file is not a request of its kind.
  error?: string;
}

// Files is the body of GET /api/files.
export interface Files {
  // The requests directory, or "" if there is none.
  dir: string;
  exists: boolean;
  files: Record<RequestKind, RequestFile[]>;
}

export async function getFiles(): Promise<Files> {
  return readJSON(await fetch('/api/files'));
}

export type ManifestTester = 'health' | 'query' | 'route' | 'admission' | 'conversion';
export interface RequestPreset { text: string; revision: number }
export interface ManifestEndpoint {
  method: string; path: string; summary?: string; category: string;
  tester?: ManifestTester; reason?: string; request?: unknown;
}
export interface ManifestView {
  problems: { group: string; version: string; path: string; method?: string; reason: string }[];
  server: boolean; runnable: { target: string; description: string }[];
  file: string; exists: boolean; id?: string; name?: string; version?: string; document?: unknown;
  apis: { group: string; version: string; served: boolean; kinds: string[]; endpoints: ManifestEndpoint[] }[];
}
export async function getManifest(): Promise<ManifestView> {
  return readJSON(await fetch('/api/manifest'));
}
