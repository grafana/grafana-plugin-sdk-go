// Package devserver serves a local page and JSON API that send requests to a plugin running in
// server mode, so the plugin can run under a debugger without a Grafana.
//
// It is for local development only. It listens only on loopback addresses, and the plugin must
// skip authentication (GF_PLUGIN_INSECURE_SKIP_AUTHENTICATION=true): the dev server signs the
// access token claims it is given with a key it creates at startup, which the plugin never sees.
package devserver

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

const (
	// DefaultAddress is where the dev server listens.
	DefaultAddress = "localhost:7700"
	// DefaultPluginAddress is the plugin's gRPC address (GF_PLUGIN_SERVER_ADDRESS).
	DefaultPluginAddress = "localhost:7701"
	// DefaultPluginAdminAddress is the plugin's admin address (GF_PLUGIN_ADMIN_ADDRESS).
	DefaultPluginAdminAddress = "localhost:7702"

	// healthService is the gRPC health service name that server mode reports as
	// serving: go-plugin's plugin.GRPCServiceName.
	healthService = "plugin"

	// accessTokenType is the JWT "typ" header of an access token
	// (authn.TokenTypeAccess). The plugin rejects tokens of other types.
	accessTokenType = "at+jwt"

	// callTimeout bounds each call to the plugin. It is long, so a call can
	// wait at a breakpoint.
	callTimeout = 10 * time.Minute
)

//go:embed all:ui/dist
var uiFiles embed.FS

// Server sends requests to one plugin.
type Server struct {
	pluginAddress  string
	adminAddress   string
	adminClient    *http.Client
	conn           *grpc.ClientConn
	health         healthpb.HealthClient
	resourceHealth pluginproto.HealthServiceClient
	metrics        pluginproto.MetricsServiceClient
	admission      pluginproto.AdmissionServiceClient
	conversion     pluginproto.ConversionServiceClient
	data           pluginproto.DataServiceClient
	route          pluginproto.RouteServiceClient
	signer         jose.Signer
	requestsDir    string
	resourcesDir   string
	manifestFile   string
	manifest       manifestCache
	renderer       renderer
	traces         *traceStore
	tracerProvider *sdktrace.TracerProvider
	traceAddress   string
	profiler       *cpuProfiler
	stop           context.CancelFunc
}

// Option configures a Server.
type Option func(*Server)

// WithRequestsDir serves the request files in dir, an absolute path, to the UI (see
// DefaultRequestsDir). The directory need not exist.
func WithRequestsDir(dir string) Option {
	return func(s *Server) { s.requestsDir = dir }
}

// WithPluginAdminAddress reads the plugin's readiness from /readyz at address, its
// GF_PLUGIN_ADMIN_ADDRESS, to say why the plugin is not ready. address must be a loopback address.
func WithPluginAdminAddress(address string) Option {
	return func(s *Server) { s.adminAddress = address }
}

// New returns a Server for the plugin at pluginAddress, which must be a loopback address. It
// does not connect until the first request, so the plugin can start later and restart.
func New(pluginAddress string, opts ...Option) (*Server, error) {
	if err := CheckLoopback(pluginAddress); err != nil {
		return nil, fmt.Errorf("plugin address: %w", err)
	}
	traces := newTraceStore()
	tp := newTracerProvider(traces)
	conn, err := grpc.NewClient(pluginAddress, grpc.WithTransportCredentials(insecure.NewCredentials()), grpcTracing(tp))
	if err != nil {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key},
		(&jose.SignerOptions{}).WithType(accessTokenType).WithHeader("kid", "devserver"))
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	s := &Server{
		pluginAddress:  pluginAddress,
		conn:           conn,
		health:         healthpb.NewHealthClient(conn),
		resourceHealth: pluginproto.NewHealthServiceClient(conn),
		metrics:        pluginproto.NewMetricsServiceClient(conn),
		admission:      pluginproto.NewAdmissionServiceClient(conn),
		conversion:     pluginproto.NewConversionServiceClient(conn),
		data:           pluginproto.NewDataServiceClient(conn),
		route:          pluginproto.NewRouteServiceClient(conn),
		signer:         signer,
		renderer:       renderer{environ: os.Environ},
		traces:         traces,
		tracerProvider: tp,
	}
	for _, o := range opts {
		o(s)
	}
	if s.adminAddress != "" {
		if err := CheckLoopback(s.adminAddress); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("plugin admin address: %w", err)
		}
		s.adminClient = &http.Client{Timeout: 2 * time.Second}
		ctx, stop := context.WithCancel(context.Background())
		s.profiler, s.stop = newCPUProfiler(ctx, s.adminAddress), stop
	}
	return s, nil
}

// Close closes the connection to the plugin.
func (s *Server) Close() error {
	if s.stop != nil {
		s.stop()
	}
	_ = s.tracerProvider.Shutdown(context.Background())
	return s.conn.Close()
}

// Handler serves the UI, the JSON API and the plugin's HTTP API:
//
//	GET  /api/status      whether the plugin is reachable and serving
//	GET  /api/defaults    sample requests, and access token claims
//	GET  /api/openapi/{group}/{version}    OpenAPI document for a served version
//	GET  /api/manifest    the plugin manifest and capabilities (see WithManifestFile)
//	GET  /api/files       the request files (see WithRequestsDir)
//	GET  /api/resources   the saved resources (see WithResourcesDir)
//	POST /api/http        resolves an HTTP request as /apis does, and streams what it called
//	POST /api/health      calls HealthService.CheckHealth for the plugin as a whole
//	POST /api/metrics     calls MetricsService.CollectMetrics
//	POST /api/admission   calls AdmissionService.AdmissionReview
//	POST /api/conversion  runs conversion hooks and plugin callbacks
//	GET  /api/traces      the traces of recent requests (see DefaultTraceAddress), and each
//	                      one's CPU profile of the plugin (see cpuProfiler)
//	     /apis/…          the request Grafana would get, answered as Grafana would
//
// An HTTP request on a kind's object reads the object from the saved resources, and calls the
// plugin's health check, query or route with it (see resolve).
//
// The JSON string values of each request and of the access token claims are rendered as
// templates before the call (see templateStart).
//
// POST /api/http answers with newline-delimited JSON, one line per chunk as it arrives and a last
// line with the result (see streamEvent).
//
// No response is cached, so the browser loads a rebuilt UI and edited request files on reload.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/defaults", handleDefaults)
	mux.HandleFunc("GET /api/files", s.handleFiles)
	mux.HandleFunc("GET /api/openapi/{group}/{version}", s.handleOpenAPI)
	mux.HandleFunc("GET /api/manifest", s.handleManifest)
	mux.HandleFunc("GET /api/resources", s.handleResources)
	mux.HandleFunc("POST /api/http", s.traced(s.handleHTTP))
	mux.HandleFunc("POST /api/health", s.traced(s.handleHealth))
	mux.HandleFunc("POST /api/metrics", s.traced(s.handleMetrics))
	mux.HandleFunc("POST /api/admission", s.traced(s.handleAdmission))
	mux.HandleFunc("POST /api/conversion", s.traced(s.handleConversion))
	mux.HandleFunc("GET /api/traces", s.handleTraces)
	mux.HandleFunc("GET /api/traces/{id}", s.handleTrace)
	mux.HandleFunc("GET /api/traces/{id}/profile", s.handleProfile)
	mux.HandleFunc("GET /api/traces/{id}/pprof", s.handlePprof)
	apis := s.traced(s.handleAPIs)
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		mux.HandleFunc(method+" /apis/", apis)
	}
	ui, err := fs.Sub(uiFiles, "ui/dist")
	if err != nil {
		panic(err) // the embedded directory always exists
	}
	mux.Handle("GET /", http.FileServerFS(ui))
	return noCache(localBrowserRequests(mux))
}

// noCache tells the browser not to store any response.
func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// Run serves s on address, which must be a loopback address, until ctx is done.
func (s *Server) Run(ctx context.Context, address string) error {
	if err := CheckLoopback(address); err != nil {
		return fmt.Errorf("dev server address: %w", err)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	serveErr := make(chan error, 2)
	go func() { serveErr <- server.Serve(listener) }()
	if s.traceAddress != "" {
		traceCtx, stopTraces := context.WithCancel(ctx)
		defer stopTraces()
		go func() {
			if err := s.serveTraces(traceCtx); err != nil {
				serveErr <- err
			}
		}()
	}
	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

// CheckLoopback returns an error unless address is a host:port whose host is localhost or a
// loopback IP.
func CheckLoopback(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("%q is not a loopback address: use localhost", address)
}

// statusResponse is the body of GET /api/status.
type statusResponse struct {
	PluginAddress string `json:"pluginAddress"`
	// State is the plugin's gRPC health status (SERVING, NOT_SERVING, …), NOT_READY when it is
	// NOT_SERVING and its /readyz says why, or UNREACHABLE when it cannot be called.
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// NotReady is why the plugin is not ready, from its /readyz. The plugin still serves calls.
	NotReady string `json:"notReady,omitempty"`
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	resp := statusResponse{PluginAddress: s.pluginAddress}
	res, err := s.health.Check(ctx, &healthpb.HealthCheckRequest{Service: healthService})
	if err != nil {
		resp.State = "UNREACHABLE"
		resp.Error = status.Convert(err).Message()
	} else {
		resp.State = res.GetStatus().String()
		if res.GetStatus() == healthpb.HealthCheckResponse_NOT_SERVING {
			if reason := s.notReady(ctx); reason != "" {
				resp.State, resp.NotReady = "NOT_READY", reason
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// maxReadyzBody bounds the reason read from /readyz.
const maxReadyzBody = 4 << 10

// notReady returns why the plugin is not ready, from GET /readyz on its admin address: the body
// of a 503. It is empty without an admin address, or when /readyz does not answer with one.
func (s *Server) notReady(ctx context.Context) string {
	if s.adminClient == nil {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+s.adminAddress+"/readyz", nil)
	if err != nil {
		return ""
	}
	res, err := s.adminClient.Do(req) // #nosec G704 -- a loopback address, checked in New.
	if err != nil {
		return ""
	}
	defer res.Body.Close() //nolint:errcheck
	if res.StatusCode != http.StatusServiceUnavailable {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxReadyzBody))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(body))
}

// defaultsResponse is the body of GET /api/defaults.
type defaultsResponse struct {
	HTTP        jsontext.Value `json:"http"`
	Admission   jsontext.Value `json:"admission"`
	Conversion  jsontext.Value `json:"conversion"`
	AccessToken jsontext.Value `json:"accessToken"`
}

// defaultHTTP starts the request form, with the path to fill in.
const defaultHTTP = `{"method": "GET", "path": "/apis/"}`

// defaultClaims are access token claims shaped like the ones Grafana's token exchange mints for
// a user's call: Grafana's access policy as the subject, acting for the user in "act".
const defaultClaims = `{
  "iss": "grafana-plugin-sdk-dev",
  "sub": "access-policy:grafana",
  "namespace": "default",
  "permissions": [],
  "delegatedPermissions": [],
  "act": {
    "sub": "user:1",
    "identifier": "1",
    "type": "user",
    "namespace": "default",
    "username": "admin",
    "name": "Admin",
    "role": "Admin"
  }
}`

func handleDefaults(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, defaultsResponse{
		HTTP:        jsontext.Value(defaultHTTP),
		Admission:   jsontext.Value(defaultAdmission),
		Conversion:  jsontext.Value(defaultConversion),
		AccessToken: jsontext.Value(defaultClaims),
	})
}

// callRequest is the body of the POST endpoints that call the plugin.
type callRequest struct {
	// Request is the request message in protobuf JSON. Empty means {}.
	Request jsontext.Value `json:"request,omitempty"`
	// AccessToken holds the access token's claims, which are signed as given. Absent or null
	// sends no token.
	AccessToken jsontext.Value `json:"accessToken,omitempty"`
}

// callResponse is the result of a call to the plugin.
type callResponse struct {
	// Code is the gRPC status code, such as OK or Unavailable.
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
	// Response is the response message, when Code is OK: in protobuf JSON, or for admission and
	// conversion with its objects decoded (admissionResult, conversionResult). It is left out
	// when Text holds the response instead.
	Response jsontext.Value `json:"response,omitempty"`
	// Details is CheckHealthResponse.json_details, when it is valid JSON.
	Details jsontext.Value `json:"details,omitempty"`
	// Text is the metrics from CollectMetrics, in the Prometheus text format.
	Text string `json:"text,omitempty"`
	// Chunks is the number of messages a streaming call received.
	Chunks     int     `json:"chunks,omitzero"`
	DurationMS float64 `json:"durationMs"`
	// AccessToken is the token that was sent, if any.
	AccessToken string `json:"accessToken,omitempty"`
}

// handleHealth checks the plugin as a whole: CheckHealth with no resource, which Grafana calls
// without an HTTP request. A health check of an object is an HTTP request (see handleHTTP).
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	req := &pluginproto.CheckHealthRequest{}
	parse := func(raw jsontext.Value) error {
		if err := protojson.Unmarshal(raw, req); err != nil {
			return err
		}
		if req.HasResource() {
			return errors.New("a health check of an object is an HTTP request: GET /apis/…/{name}/health (requests/http)")
		}
		return nil
	}
	callWith(s, w, r, req, parse, s.resourceHealth.CheckHealth,
		func(res *pluginproto.CheckHealthResponse, out *callResponse) error {
			var err error
			out.Response, err = protojson.Marshal(res)
			if details := jsontext.Value(res.GetJsonDetails()); len(details) > 0 && details.IsValid() {
				out.Details = details
			}
			return err
		})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	call(s, w, r, &pluginproto.CollectMetricsRequest{}, s.metrics.CollectMetrics,
		func(res *pluginproto.CollectMetricsResponse, out *callResponse) error {
			out.Text = string(res.GetMetrics())
			return nil
		})
}

// call reads a callRequest from r into req, sends req to the plugin with the token it
// describes, and writes the result. describe fills in out from a successful response.
func call[Req, Res proto.Message](
	s *Server, w http.ResponseWriter, r *http.Request, req Req,
	send func(context.Context, Req, ...grpc.CallOption) (Res, error),
	describe func(Res, *callResponse) error,
) {
	callWith(s, w, r, req, func(raw jsontext.Value) error { return protojson.Unmarshal(raw, req) }, send, describe)
}

// callWith is call with parse in place of protobuf JSON, for requests in the dev server's own
// shape. parse fills in req.
func callWith[Req, Res proto.Message](
	s *Server, w http.ResponseWriter, r *http.Request, req Req,
	parse func(jsontext.Value) error,
	send func(context.Context, Req, ...grpc.CallOption) (Res, error),
	describe func(Res, *callResponse) error,
) {
	ctx, token, ok := s.readCall(w, r, parse)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	start := time.Now()
	res, err := send(ctx, req)
	markCall(ctx, "", err)
	out := callResponse{DurationMS: since(start), AccessToken: token}
	if err != nil {
		out.setError(err)
		writeJSON(w, http.StatusOK, out)
		return
	}
	out.Code = "OK"
	if err := describe(res, &out); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// readCall reads a callRequest from r, passes its request to parse, unless it is empty, and
// signs its access token. It returns r's context with the token as outgoing metadata. If the
// body is not valid, it writes a 400 and returns false.
func (s *Server) readCall(w http.ResponseWriter, r *http.Request, parse func(jsontext.Value) error) (context.Context, string, bool) {
	var body callRequest
	if err := json.UnmarshalRead(r.Body, &body); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("read body: %w", err))
		return nil, "", false
	}
	if len(body.Request) > 0 {
		request, err := s.renderer.render(body.Request)
		if err == nil {
			err = parse(request)
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("request: %w", err))
			return nil, "", false
		}
	}
	claims, err := s.renderer.render(body.AccessToken)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("access token: %w", err))
		return nil, "", false
	}
	token, err := s.signAccessToken(claims)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("access token: %w", err))
		return nil, "", false
	}
	ctx := r.Context()
	if token != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, auth.AccessTokenMetadataKey, token)
	}
	return ctx, token, true
}

// setError sets the gRPC status of err.
func (out *callResponse) setError(err error) {
	st := status.Convert(err)
	out.Code = st.Code().String()
	out.Message = st.Message()
}

// since returns the time since start in milliseconds.
func since(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000
}

// signAccessToken signs claims, a JSON object, as an access token. It returns "" for no claims
// or JSON null.
func (s *Server) signAccessToken(claims jsontext.Value) (string, error) {
	if len(claims) == 0 || claims.Kind() == 'n' {
		return "", nil
	}
	if claims.Kind() != '{' {
		return "", errors.New("the claims must be a JSON object")
	}
	if !claims.IsValid() {
		return "", errors.New("the claims are not valid JSON")
	}
	compact := claims.Clone()
	if err := compact.Compact(); err != nil {
		return "", err
	}
	signed, err := s.signer.Sign(compact)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.MarshalWrite(w, v)
}

func writeError(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}
