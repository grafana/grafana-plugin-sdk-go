// Types and calls for the dev server's JSON API (tools/devserver).

export interface Status {
  pluginAddress: string;
  // The plugin's gRPC health status, NOT_READY when its /readyz says why it is not serving, or
  // UNREACHABLE.
  state: string;
  error?: string;
  // Why the plugin is not ready, from its /readyz. It still serves calls.
  notReady?: string;
}

export interface Defaults {
  http: unknown;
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

// checkHealth checks the plugin as a whole: CheckHealth with no resource, as Grafana calls it
// without an HTTP request. accessToken is the claims of the token to send; null sends none.
export async function checkHealth(accessToken: unknown | null): Promise<CallResult> {
  return readJSON(
    await fetch('/api/health', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ accessToken }),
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

// StreamEvent is one line of POST /api/http: what the request called, which comes first, a
// chunk the plugin sent, or the result, which comes last.
export interface StreamEvent<C> {
  // The time since the call started, in milliseconds.
  elapsedMs: number;
  call?: CallInfo;
  chunk?: C;
  result?: CallResult;
}

// HTTPRequest is an HTTP request as Grafana receives it, which the dev server turns into the
// call Grafana would make. The path is /apis/{group}/{version}/…, with its query string.
export interface HTTPRequest {
  method?: string;
  path: string;
  headers?: Record<string, string[]>;
  // A string is sent as it is; any other JSON value is sent encoded, as application/json.
  body?: unknown;
  // The object the path names, in place of its saved file: an edit that is not saved.
  resource?: unknown;
}

// SavedRef is a saved object a request used.
export interface SavedRef {
  file: string;
  name: string;
  variant?: string;
  resourceVersion: string;
  // The version the object is saved at, when it was converted for the request.
  convertedFrom?: string;
}

// CallInfo says what an HTTP request called.
export interface CallInfo {
  // health, query or route call the plugin; discovery reads the manifest, get and list read saved objects.
  call: 'health' | 'query' | 'route' | 'discovery' | 'get' | 'list';
  method: string;
  path: string;
  group: string;
  version: string;
  // The version in the path, when it is a rewrite of version.
  rewrittenFrom?: string;
  namespace?: string;
  resource?: string;
  kind?: string;
  // The route, as the manifest declares it.
  route?: string;
  objects?: SavedRef[];
  // The request's trace (see getTrace).
  traceId?: string;
}

// TraceSpan is a span of a trace, from the dev server or the plugin. Times are Unix microseconds.
export interface TraceSpan {
  traceId: string;
  spanId: string;
  parentSpanId?: string;
  name: string;
  service: string;
  kind?: string;
  startUs: number;
  endUs: number;
  status?: 'ok' | 'error';
  statusMessage?: string;
  attributes?: Record<string, unknown>;
  events?: { name: string; timeUs: number; attributes?: Record<string, unknown> }[];
}

export interface TraceSummary {
  traceId: string;
  name: string;
  startUs: number;
  durationUs: number;
  spans: number;
  services: string[];
  error?: boolean;
  // The request's CPU profile, without its flame graph.
  profile?: TraceProfile;
}

// getTraces lists the traces of recent requests, newest first. receiving is where the dev server
// receives the plugin's spans, if it does.
export async function getTraces(): Promise<{ traces: TraceSummary[]; receiving?: string }> {
  return readJSON(await fetch('/api/traces'));
}

// FlameNode is a function in a CPU profile's call tree, with the CPU time of the stacks through
// it (total) and ending in it (self), in nanoseconds.
export interface FlameNode {
  name: string;
  total: number;
  self?: number;
  children?: FlameNode[];
}

// TraceProfile is the plugin's CPU profile for a request. filtered is set when its samples are
// those labeled with the request's trace.
export interface TraceProfile {
  state: 'pending' | 'ready' | 'unavailable';
  message?: string;
  filtered?: boolean;
  cpuNs: number;
  samples: number;
  profiledMs: number;
  root?: FlameNode;
}

export async function getTraceProfile(id: string): Promise<TraceProfile> {
  return readJSON(await fetch(`/api/traces/${encodeURIComponent(id)}/profile`));
}

export async function getTrace(id: string): Promise<{ traceId: string; spans: TraceSpan[] }> {
  return readJSON(await fetch(`/api/traces/${encodeURIComponent(id)}`));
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
export type RequestKind = 'token' | 'http' | 'admission' | 'conversion';

// RequestFile is a request file, with its templates as written.
export interface RequestFile {
  name: string;
  // The path in the requests directory, such as http/slow.json.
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

export type ManifestTester = 'http' | 'admission' | 'conversion';
export interface RequestPreset { text: string; revision: number }
export interface ManifestEndpoint {
  method: string; path: string; summary?: string; category: string;
  tester?: ManifestTester; reason?: string; request?: unknown;
  // The resource of the kind the endpoint is on, and its path with {namespace} and {name} to fill in.
  resource?: string; template?: string;
}
export interface ManifestKind {
  kind: string; resource: string; namespaced: boolean;
  // The only names its objects can have, such as an app's settings instance.
  fixedNames?: string[];
}
export interface ManifestView {
  scriptWarnings?: string[];
  problems: { group: string; version: string; path: string; method?: string; reason: string }[];
  server: boolean; runnable: { target: string; description: string }[];
  file: string; exists: boolean; id?: string; name?: string; version?: string; document?: unknown;
  apis: { group: string; version: string; served: boolean; kinds: ManifestKind[]; endpoints: ManifestEndpoint[] }[];
}
export async function getManifest(): Promise<ManifestView> {
  return readJSON(await fetch('/api/manifest'));
}

// SavedRequest is a request the manifest declares on a saved object.
export interface SavedRequest {
  method: string;
  path: string;
  // What the request does, such as health or describe.
  label: string;
  body?: unknown;
}

// SavedResource is a file in the resources directory: an object as Grafana would read it from
// storage, at <group>/namespaces/<namespace>/<resource>/<name>[~variant].json.
export interface SavedResource {
  file: string;
  group: string;
  namespace?: string;
  resource: string;
  name: string;
  variant?: string;
  apiVersion?: string;
  kind?: string;
  resourceVersion?: string;
  // Why the file cannot be read as an object.
  error?: string;
  requests?: SavedRequest[];
  // The file as written, when it is valid JSON.
  content?: unknown;
}

// Resources is the body of GET /api/resources.
export interface Resources {
  dir: string;
  exists: boolean;
  resources: SavedResource[];
}

export async function getResources(): Promise<Resources> {
  return readJSON(await fetch('/api/resources'));
}
