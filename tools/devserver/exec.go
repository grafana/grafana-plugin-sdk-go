package devserver

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/grafana/grafana-plugin-sdk-go/v3/auth"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// maxAPIBody bounds the body of a request to /apis. They come from a person or a local frontend.
const maxAPIBody = 16 << 20

// handleHTTP serves POST /api/http: it resolves the request as /apis does, and streams what it
// called, the chunks of a query or a route, and the result.
func (s *Server) handleHTTP(w http.ResponseWriter, r *http.Request) {
	var in incoming
	parsed := false
	ctx, token, ok := s.readCall(w, r, func(raw jsontext.Value) error {
		var req httpRequest
		if err := json.Unmarshal(raw, &req, json.RejectUnknownMembers(true)); err != nil {
			return err
		}
		var err error
		in, err = req.incoming()
		parsed = err == nil
		return err
	})
	if !ok {
		return
	}
	if !parsed {
		writeError(w, http.StatusBadRequest, errors.New("request: send the HTTP request to make"))
		return
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	start := time.Now()
	p, err := s.resolve(ctx, in, start)
	markCall(ctx, in.method+" "+pathOnly(in.path), err)
	if err != nil {
		e := asAPIError(err)
		writeJSON(w, e.Code, map[string]any{"error": e.Message, "status": e.status()})
		return
	}
	p.info.TraceID = trace.SpanFromContext(ctx).SpanContext().TraceID().String()
	events := newEventWriter(w, start)
	if events.write(streamEvent{Call: &p.info}) != nil {
		return
	}
	result := &callResponse{Code: "OK", AccessToken: token}
	switch p.info.Call {
	case "health":
		res, err := s.resourceHealth.CheckHealth(ctx, p.health)
		if err == nil {
			result.Response, err = protojson.Marshal(res)
			if details := jsontext.Value(res.GetJsonDetails()); len(details) > 0 && details.IsValid() {
				result.Details = details
			}
		}
		if err != nil {
			result.setError(err)
		}
	case "query":
		err = receive(ctx, func(ctx context.Context) (grpc.ServerStreamingClient[pluginproto.QueryChunkedDataResponse], error) {
			return s.data.QueryChunkedData(ctx, p.query)
		}, func(res *pluginproto.QueryChunkedDataResponse) error {
			result.Chunks++
			return events.write(streamEvent{Chunk: describeQueryChunk(res)})
		})
		if err != nil {
			result.setError(err)
		}
	case "route":
		err = receive(ctx, func(ctx context.Context) (grpc.ServerStreamingClient[pluginproto.CallRouteResponse], error) {
			return s.route.CallRoute(ctx, p.route)
		}, func(res *pluginproto.CallRouteResponse) error {
			result.Chunks++
			return events.write(streamEvent{Chunk: describeRouteChunk(res)})
		})
		if err != nil {
			result.setError(err)
		}
	case "discovery":
		result.Response, err = json.Marshal(discoveryResources(p))
		if err != nil {
			result.setError(err)
		}
	case "get":
		result.Response = p.objects[0]
	case "list":
		result.Response, err = listJSON(p)
		if err != nil {
			result.setError(err)
		}
	}
	if errors.Is(err, errClientGone) {
		return
	}
	if result.Code != "OK" {
		markCall(ctx, "", fmt.Errorf("%s: %s", result.Code, result.Message))
	}
	result.DurationMS = since(start)
	_ = events.write(streamEvent{Result: result})
}

// handleAPIs serves /apis/… as Grafana would: it resolves the request, calls the plugin, and
// answers with what Grafana answers. It sends the access token in token/default.json, or the
// default claims.
func (s *Server) handleAPIs(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxAPIBody+1))
	if err != nil {
		writeStatus(w, badRequest("read body: %s", err))
		return
	}
	if len(body) > maxAPIBody {
		writeStatus(w, &apiError{Code: http.StatusRequestEntityTooLarge, Reason: "RequestEntityTooLarge", Message: "the body is larger than 16 MiB"})
		return
	}
	token, err := s.defaultAccessToken()
	if err != nil {
		writeStatus(w, &apiError{Code: http.StatusInternalServerError, Reason: "InternalError", Message: "access token: " + err.Error()})
		return
	}
	ctx := r.Context()
	if token != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, auth.AccessTokenMetadataKey, token)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	in := incoming{method: r.Method, path: r.URL.RequestURI(), headers: forwardedHeaders(r.Header), body: body}
	p, err := s.resolve(ctx, in, time.Now())
	if err != nil {
		writeStatus(w, err)
		return
	}
	markCall(ctx, p.info.Method+" "+pathOnly(p.info.Path), nil)
	groupVersion := p.info.Group + "/" + p.info.Version
	switch p.info.Call {
	case "health":
		res, err := s.resourceHealth.CheckHealth(ctx, p.health)
		if err != nil {
			writeStatus(w, err)
			return
		}
		result := healthCheckResult{
			Kind:       "HealthCheckResult",
			APIVersion: groupVersion,
			Status:     strings.TrimPrefix(res.GetStatus().String(), "HEALTH_STATUS_"),
			Message:    res.GetMessage(),
		}
		if details := jsontext.Value(res.GetJsonDetails()); len(details) > 0 && details.IsValid() {
			result.Details = details
		}
		writeJSON(w, http.StatusOK, result)
	case "query":
		results := newQueryResults()
		err := receive(ctx, func(ctx context.Context) (grpc.ServerStreamingClient[pluginproto.QueryChunkedDataResponse], error) {
			return s.data.QueryChunkedData(ctx, p.query)
		}, results.add)
		if err != nil {
			writeStatus(w, err)
			return
		}
		writeJSON(w, http.StatusOK, queryDataResponse{Kind: "QueryDataResponse", APIVersion: groupVersion, Results: results.response()})
	case "route":
		s.writeRoute(ctx, w, p)
	case "discovery":
		writeJSON(w, http.StatusOK, discoveryResources(p))
	case "get":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(p.objects[0])
	case "list":
		list, err := listJSON(p)
		if err != nil {
			writeStatus(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(list)
	}
}

// pathOnly is a request path without its query.
func pathOnly(path string) string {
	p, _, _ := strings.Cut(path, "?")
	return p
}

// writeRoute streams a route's response to w: the plugin's status and headers from the first
// chunk, and the body as it arrives. An error before the first chunk is a Status.
func (s *Server) writeRoute(ctx context.Context, w http.ResponseWriter, p *plan) {
	flusher := http.NewResponseController(w)
	started := false
	err := receive(ctx, func(ctx context.Context) (grpc.ServerStreamingClient[pluginproto.CallRouteResponse], error) {
		return s.route.CallRoute(ctx, p.route)
	}, func(res *pluginproto.CallRouteResponse) error {
		if !started {
			started = true
			for name, values := range res.GetHeaders() {
				w.Header()[http.CanonicalHeaderKey(name)] = values.GetValues()
			}
			code := int(res.GetCode())
			if code == 0 {
				code = http.StatusOK
			}
			w.WriteHeader(code)
		}
		if _, err := w.Write(res.GetBody()); err != nil {
			return errClientGone
		}
		if err := flusher.Flush(); err != nil {
			return errClientGone
		}
		return nil
	})
	if err != nil && !started && !errors.Is(err, errClientGone) {
		writeStatus(w, err)
		return
	}
	if !started {
		w.WriteHeader(http.StatusOK)
	}
}

// forwardedHeaders are the headers of a request to /apis that the dev server passes to the
// plugin. The browser's cookies and the dev server's own origin checks stay out.
func forwardedHeaders(h http.Header) map[string][]string {
	out := make(map[string][]string, len(h))
	for name, values := range h {
		switch http.CanonicalHeaderKey(name) {
		case "Cookie", "Authorization", "Origin", "Referer", "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest":
			continue
		}
		out[name] = values
	}
	return out
}

// defaultAccessToken signs the claims in token/default.json, rendered, or else the default claims.
func (s *Server) defaultAccessToken() (string, error) {
	claims := jsontext.Value(defaultClaims)
	if s.requestsDir != "" {
		content, err := os.ReadFile(filepath.Join(s.requestsDir, "token", "default.json")) //nolint:gosec // the user's own requests directory
		if err == nil {
			claims = content
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	rendered, err := s.renderer.render(claims)
	if err != nil {
		return "", fmt.Errorf("token/default.json: %w", err)
	}
	return s.signAccessToken(rendered)
}

// writeStatus writes an error as a Kubernetes Status.
func writeStatus(w http.ResponseWriter, err error) {
	e := asAPIError(err)
	writeJSON(w, e.Code, e.status())
}

// discoveryResources describes the resources Grafana registers for storage.
// Custom routes are in OpenAPI, not Kubernetes resource discovery.
func discoveryResources(p *plan) metav1.APIResourceList {
	version := p.info.Version
	list := metav1.APIResourceList{
		GroupVersion: p.info.Group + "/" + version,
		APIResources: []metav1.APIResource{},
	}
	list.Kind, list.APIVersion = "APIResourceList", "v1"
	for _, name := range p.api.KindNamesForVersion(version) {
		kind := p.api.Kinds[name]
		resource := metav1.APIResource{
			Name: kind.Resource, SingularName: strings.ToLower(name),
			Namespaced: kind.ClusterScoped == nil, Kind: name,
			Verbs: metav1.Verbs{"create", "delete", "deletecollection", "get", "list", "patch", "update", "watch"},
		}
		list.APIResources = append(list.APIResources, resource)
		if hasStatus(kind.Versions[version], name) {
			list.APIResources = append(list.APIResources, metav1.APIResource{
				Name: kind.Resource + "/status", Namespaced: resource.Namespaced, Kind: name,
				Verbs: metav1.Verbs{"get", "patch", "update"},
			})
		}
	}
	slices.SortFunc(list.APIResources, func(a, b metav1.APIResource) int {
		return strings.Compare(a.Name, b.Name)
	})
	return list
}

// listJSON returns the objects of a list as a Kubernetes list of the kind.
func listJSON(p *plan) ([]byte, error) {
	items := make([]jsontext.Value, len(p.objects))
	for i, o := range p.objects {
		items[i] = o
	}
	return json.Marshal(map[string]any{
		"apiVersion": p.info.Group + "/" + p.info.Version,
		"kind":       p.info.Kind + "List",
		"metadata":   map[string]any{},
		"items":      items,
	})
}

// healthCheckResult is Grafana's answer to a health check.
type healthCheckResult struct {
	Kind       string         `json:"kind"`
	APIVersion string         `json:"apiVersion"`
	Status     string         `json:"status"`
	Message    string         `json:"message,omitempty"`
	Details    jsontext.Value `json:"details,omitzero"`
}

// queryDataResponse is Grafana's answer to a query: the joined frames of each refId.
type queryDataResponse struct {
	Kind       string                  `json:"kind"`
	APIVersion string                  `json:"apiVersion"`
	Results    map[string]dataResponse `json:"results"`
}

type dataResponse struct {
	Status      int32         `json:"status,omitzero"`
	Frames      []*data.Frame `json:"frames"`
	Error       string        `json:"error,omitempty"`
	ErrorSource string        `json:"errorSource,omitempty"`
}

// queryResults joins the chunks of a query response into frames, as a receiver of the whole
// response does: the first chunk of a refId and frame ID has the schema, later ones add rows, and
// a frame that continues an earlier one is joined into it.
type queryResults struct {
	results map[string]*dataResponse
	frames  map[[2]string]*data.Frame
	schemas map[[2]string]jsontext.Value
}

func newQueryResults() *queryResults {
	return &queryResults{results: map[string]*dataResponse{}, frames: map[[2]string]*data.Frame{}, schemas: map[[2]string]jsontext.Value{}}
}

func (q *queryResults) add(res *pluginproto.QueryChunkedDataResponse) error {
	refID := res.GetRefId()
	result, ok := q.results[refID]
	if !ok {
		result = &dataResponse{Frames: []*data.Frame{}}
		q.results[refID] = result
	}
	if res.GetError() != "" || len(res.GetFrame()) == 0 {
		result.Status, result.Error, result.ErrorSource = res.GetStatus(), res.GetError(), res.GetErrorSource()
		return nil
	}
	if res.GetFormat() != pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON {
		return fmt.Errorf("refId %q: the plugin sent a %s frame, and the dev server reads only JSON frames", refID, res.GetFormat())
	}
	var chunk struct {
		Schema jsontext.Value `json:"schema,omitzero"`
		Data   jsontext.Value `json:"data,omitzero"`
	}
	if err := json.Unmarshal(res.GetFrame(), &chunk); err != nil {
		return fmt.Errorf("refId %q: frame: %w", refID, err)
	}
	key := [2]string{refID, res.GetFrameId()}
	earlier, seen := q.frames[key]
	if seen && res.GetFrameId() != "" {
		// A later chunk has only data: read it with the frame's schema.
		frame := &data.Frame{}
		// The schema comes first: a frame is read in that order.
		raw, err := json.Marshal(struct {
			Schema jsontext.Value `json:"schema"`
			Data   jsontext.Value `json:"data"`
		}{q.schemas[key], chunk.Data})
		if err == nil {
			err = json.Unmarshal(raw, frame)
		}
		if err != nil {
			return fmt.Errorf("refId %q frame %q: %w", refID, res.GetFrameId(), err)
		}
		if len(frame.Fields) != len(earlier.Fields) {
			return fmt.Errorf("refId %q frame %q: a chunk has %d fields, and the frame %d", refID, res.GetFrameId(), len(frame.Fields), len(earlier.Fields))
		}
		for i := range earlier.Fields {
			earlier.Fields[i].AppendAll(frame.Fields[i])
		}
		return nil
	}
	frame := &data.Frame{}
	if err := json.Unmarshal(res.GetFrame(), frame); err != nil {
		return fmt.Errorf("refId %q: frame: %w", refID, err)
	}
	if frame.Meta != nil && frame.Meta.Continues != nil {
		if target, ok := q.frames[[2]string{refID, frame.Meta.Continues.FrameID}]; ok {
			if err := data.JoinContinuation(target, frame); err != nil {
				return fmt.Errorf("refId %q frame %q: %w", refID, res.GetFrameId(), err)
			}
			q.frames[key], q.schemas[key] = target, chunk.Schema
			return nil
		}
	}
	if res.GetFrameId() != "" {
		q.frames[key], q.schemas[key] = frame, chunk.Schema
	}
	result.Frames = append(result.Frames, frame)
	return nil
}

func (q *queryResults) response() map[string]dataResponse {
	out := make(map[string]dataResponse, len(q.results))
	for refID, r := range q.results {
		out[refID] = *r
	}
	return out
}

// errClientGone stops a stream when the browser or client went away.
var errClientGone = errors.New("the client went away")

// receive opens a stream to the plugin and passes each message to each, until the stream ends. It
// returns nil at the end of the stream, the call's error, or the error each returns.
func receive[Res any](ctx context.Context, open func(context.Context) (grpc.ServerStreamingClient[Res], error), each func(*Res) error) error {
	stream, err := open(ctx)
	if err != nil {
		return err
	}
	for {
		res, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := each(res); err != nil {
			return err
		}
	}
}

// eventWriter writes the events of a streaming response, as newline-delimited JSON, flushing each.
type eventWriter struct {
	w       http.ResponseWriter
	flusher *http.ResponseController
	start   time.Time
}

func newEventWriter(w http.ResponseWriter, start time.Time) *eventWriter {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	return &eventWriter{w: w, flusher: http.NewResponseController(w), start: start}
}

// write writes ev, with the time since the start. It returns errClientGone if the client went away.
func (e *eventWriter) write(ev streamEvent) error {
	ev.ElapsedMS = since(e.start)
	if ev.Result != nil {
		ev.ElapsedMS = ev.Result.DurationMS
	}
	if err := json.MarshalWrite(e.w, ev); err != nil {
		return errClientGone
	}
	if _, err := io.WriteString(e.w, "\n"); err != nil {
		return errClientGone
	}
	if err := e.flusher.Flush(); err != nil {
		return errClientGone
	}
	return nil
}

// describeQueryChunk describes a QueryChunkedDataResponse for the page.
func describeQueryChunk(res *pluginproto.QueryChunkedDataResponse) queryChunk {
	chunk := queryChunk{
		RefID:       res.GetRefId(),
		FrameID:     res.GetFrameId(),
		Status:      res.GetStatus(),
		Error:       res.GetError(),
		ErrorSource: res.GetErrorSource(),
		FrameBytes:  len(res.GetFrame()),
	}
	if res.GetFormat() != pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_UNSPECIFIED {
		chunk.Format = strings.TrimPrefix(res.GetFormat().String(), "DATA_FRAME_FORMAT_")
	}
	if frame := jsontext.Value(res.GetFrame()); res.GetFormat() == pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON && frame.IsValid() {
		chunk.Frame = frame
	}
	return chunk
}

// describeRouteChunk describes a CallRouteResponse for the page.
func describeRouteChunk(res *pluginproto.CallRouteResponse) routeChunk {
	chunk := routeChunk{Code: res.GetCode()}
	for name, values := range res.GetHeaders() {
		if chunk.Headers == nil {
			chunk.Headers = make(map[string][]string)
		}
		chunk.Headers[name] = values.GetValues()
	}
	if body := res.GetBody(); utf8.Valid(body) {
		chunk.Body = string(body)
	} else {
		chunk.BodyBase64 = body
	}
	return chunk
}
