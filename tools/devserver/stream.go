package devserver

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// The streaming endpoints, POST /api/query and POST /api/route, answer with newline-delimited
// JSON (application/x-ndjson): one streamEvent for each message the plugin sends, as it arrives,
// and a last one with the result. A body that is not valid is a 400 with a JSON error instead.

// streamEvent is one line of a streaming response.
type streamEvent struct {
	// ElapsedMS is the time since the call started, in milliseconds.
	ElapsedMS float64 `json:"elapsedMs"`
	// Chunk describes a message from the plugin: a queryChunk or a routeChunk.
	Chunk any `json:"chunk,omitempty"`
	// Result ends the stream, with the call's gRPC status.
	Result *callResponse `json:"result,omitempty"`
}

// queryRequest is the request of POST /api/query: a QueryChunkedDataRequest in the shape of its
// protobuf JSON, except that the resource is the object itself (see resourceFrom), each query's
// json is the query model, and a query's time range can be relative to now.
type queryRequest struct {
	// ResourceType is the plural API resource name, required by managed handlers.
	ResourceType string              `json:"resourceType,omitempty"`
	Resource     jsontext.Value      `json:"resource,omitzero"`
	Headers      map[string][]string `json:"headers,omitempty"`
	// Format is "JSON", "ARROW", or empty to let the plugin choose. The UI shows only JSON frames.
	Format  string      `json:"format,omitempty"`
	Queries []dataQuery `json:"queries,omitempty"`
}

type dataQuery struct {
	RefID         string     `json:"refId"`
	QueryType     string     `json:"queryType,omitempty"`
	MaxDataPoints int64      `json:"maxDataPoints,omitzero"`
	IntervalMS    int64      `json:"intervalMs,omitzero"`
	TimeRange     *timeRange `json:"timeRange,omitempty"`
	// JSON is the query model, sent as DataQuery.json.
	JSON jsontext.Value `json:"json,omitempty"`
}

// timeRange holds two times, each epoch milliseconds, RFC 3339, "now", or "now" plus or minus a Go
// duration, such as "now-1h".
type timeRange struct {
	From jsontext.Value `json:"from"`
	To   jsontext.Value `json:"to"`
}

// queryChunk describes a QueryChunkedDataResponse.
type queryChunk struct {
	RefID       string `json:"refId"`
	FrameID     string `json:"frameId,omitempty"`
	Status      int32  `json:"status,omitzero"`
	Error       string `json:"error,omitempty"`
	ErrorSource string `json:"errorSource,omitempty"`
	// Format is JSON or ARROW.
	Format string `json:"format,omitempty"`
	// Frame is the frame, for JSON frames.
	Frame jsontext.Value `json:"frame,omitempty"`
	// FrameBytes is the size of the encoded frame.
	FrameBytes int `json:"frameBytes,omitzero"`
}

// defaultQuery is a query for the last hour, in the default namespace.
const defaultQuery = `{
  "resource": {"metadata": {"namespace": "default"}},
  "format": "JSON",
  "queries": [
    {
      "refId": "A",
      "timeRange": {"from": "now-1h", "to": "now"},
      "json": {}
    }
  ]
}`

func (s *Server) handleQuery(w http.ResponseWriter, r *http.Request) {
	req := &pluginproto.QueryChunkedDataRequest{}
	ctx, token, ok := s.readCall(w, r, func(raw jsontext.Value) error {
		var in queryRequest
		if err := json.Unmarshal(raw, &in, json.RejectUnknownMembers(true)); err != nil {
			return err
		}
		return in.build(req, time.Now())
	})
	if !ok {
		return
	}
	streamCall(w, ctx, token,
		func(ctx context.Context) (grpc.ServerStreamingClient[pluginproto.QueryChunkedDataResponse], error) {
			return s.data.QueryChunkedData(ctx, req)
		},
		func(res *pluginproto.QueryChunkedDataResponse) any {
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
		})
}

// build fills in req from q.
func (q queryRequest) build(req *pluginproto.QueryChunkedDataRequest, now time.Time) error {
	resource, err := resourceFrom(q.Resource, q.ResourceType)
	if err != nil {
		return err
	}
	req.SetResource(resource)
	req.SetHeaders(stringLists(q.Headers))
	switch strings.ToUpper(q.Format) {
	case "":
	case "JSON":
		req.SetFormat(pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_JSON)
	case "ARROW":
		req.SetFormat(pluginproto.DataFrameFormat_DATA_FRAME_FORMAT_ARROW)
	default:
		return fmt.Errorf("format %q: use JSON, ARROW or nothing", q.Format)
	}
	queries := make([]*pluginproto.DataQuery, len(q.Queries))
	for i, in := range q.Queries {
		dq := pluginproto.DataQuery_builder{
			RefId:         new(in.RefID),
			QueryType:     new(in.QueryType),
			MaxDataPoints: new(in.MaxDataPoints),
			IntervalMs:    new(in.IntervalMS),
		}.Build()
		if len(in.JSON) > 0 {
			model := in.JSON.Clone()
			if err := model.Compact(); err != nil {
				return fmt.Errorf("query %q: json: %w", in.RefID, err)
			}
			dq.SetJson(model)
		}
		if in.TimeRange != nil {
			from, err := parseTime(in.TimeRange.From, now)
			if err != nil {
				return fmt.Errorf("query %q: timeRange.from: %w", in.RefID, err)
			}
			to, err := parseTime(in.TimeRange.To, now)
			if err != nil {
				return fmt.Errorf("query %q: timeRange.to: %w", in.RefID, err)
			}
			dq.SetTimeRange(pluginproto.TimeRange_builder{FromEpochMs: new(from.UnixMilli()), ToEpochMs: new(to.UnixMilli())}.Build())
		}
		queries[i] = dq
	}
	req.SetQueries(queries)
	return nil
}

// parseTime reads a time in one of the forms timeRange allows.
func parseTime(v jsontext.Value, now time.Time) (time.Time, error) {
	switch v.Kind() {
	case '0':
		var ms int64
		if err := json.Unmarshal(v, &ms); err != nil {
			return time.Time{}, err
		}
		return time.UnixMilli(ms), nil
	case '"':
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return time.Time{}, err
		}
		if rest, ok := strings.CutPrefix(s, "now"); ok {
			if rest == "" {
				return now, nil
			}
			d, err := time.ParseDuration(rest)
			if err != nil {
				return time.Time{}, fmt.Errorf("%q: use now, now-1h or now+30m", s)
			}
			return now.Add(d), nil
		}
		return time.Parse(time.RFC3339, s)
	}
	return time.Time{}, errors.New(`use epoch milliseconds, RFC 3339 or "now-1h"`)
}

// routeRequest is the request of POST /api/route: the HTTP request Grafana would pass to the
// plugin. The dev server reads the group, version, namespace and parent resource from its path.
type routeRequest struct {
	// Method is the HTTP method. The default is GET.
	Method string `json:"method,omitempty"`
	// Path is the request's path and query string:
	// /apis/{group}/{version}[/namespaces/{namespace}][/{resource}/{name}]/{route}[?{query}].
	Path    string              `json:"path"`
	Headers map[string][]string `json:"headers,omitempty"`
	// Parent makes the call a route on a resource, named in the path after the namespace. It is
	// the resource, as Grafana would send it; {} sends none.
	Parent jsontext.Value `json:"parent,omitzero"`
	Body   string         `json:"body,omitempty"`
}

// routeChunk describes a CallRouteResponse. Only the first chunk of a response has a code and
// headers.
type routeChunk struct {
	Code    int32               `json:"code,omitzero"`
	Headers map[string][]string `json:"headers,omitempty"`
	// Body is the chunk's body, if it is UTF-8 text, and BodyBase64 otherwise.
	Body       string `json:"body,omitempty"`
	BodyBase64 []byte `json:"bodyBase64,omitempty"`
}

func (s *Server) handleRoute(w http.ResponseWriter, r *http.Request) {
	req := &pluginproto.CallRouteRequest{}
	ctx, token, ok := s.readCall(w, r, func(raw jsontext.Value) error {
		var in routeRequest
		if err := json.Unmarshal(raw, &in, json.RejectUnknownMembers(true)); err != nil {
			return err
		}
		return in.build(req)
	})
	if !ok {
		return
	}
	streamCall(w, ctx, token,
		func(ctx context.Context) (grpc.ServerStreamingClient[pluginproto.CallRouteResponse], error) {
			return s.route.CallRoute(ctx, req)
		},
		func(res *pluginproto.CallRouteResponse) any {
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
		})
}

// build fills in req from q.
func (q routeRequest) build(req *pluginproto.CallRouteRequest) error {
	method := strings.ToUpper(q.Method)
	if method == "" {
		method = http.MethodGet
	}
	path, query, hasQuery := strings.Cut(strings.TrimSpace(q.Path), "?")
	segments := strings.Split(strings.Trim(path, "/"), "/")
	if len(segments) < 3 || segments[0] != "apis" || segments[1] == "" || segments[2] == "" {
		return errors.New("path: use /apis/{group}/{version}/…")
	}
	group, version, rest := segments[1], segments[2], segments[3:]
	namespace := ""
	if len(rest) >= 2 && rest[0] == "namespaces" {
		namespace, rest = rest[1], rest[2:]
	}
	if len(q.Parent) > 0 && q.Parent.Kind() != 'n' {
		if q.Parent.Kind() != '{' {
			return errors.New("parent must be a JSON object")
		}
		if len(rest) < 2 {
			return errors.New("path: a route on a resource names it: …/{resource}/{name}/{route}")
		}
		parent := pluginproto.ResourceObject_builder{Group: new(group), Version: new(version), Resource: new(rest[0]), Name: new(rest[1])}.Build()
		rest = rest[2:]
		object, meta, err := readObject(q.Parent)
		if err != nil {
			return fmt.Errorf("parent: %w", err)
		}
		parent.SetRv(meta.Metadata.ResourceVersion)
		parent.SetNamespace(meta.Metadata.Namespace)
		if string(object) != "{}" {
			parent.SetRaw(object)
		}
		req.SetResource(parent)
	}

	u := "/" + strings.Join(segments, "/")
	if hasQuery {
		u += "?" + query
	}
	req.SetGroup(group)
	req.SetVersion(version)
	req.SetNamespace(namespace)
	req.SetMethod(method)
	req.SetPath(strings.Join(rest, "/"))
	req.SetUrl(u)
	req.SetHeaders(stringLists(q.Headers))
	if q.Body != "" {
		req.SetBody([]byte(q.Body))
	}
	return nil
}

// streamCall opens a stream to the plugin and writes a streamEvent for each message, described
// by describe, then one with the result.
func streamCall[Res any](
	w http.ResponseWriter, ctx context.Context, token string,
	open func(context.Context) (grpc.ServerStreamingClient[Res], error),
	describe func(*Res) any,
) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	flusher := http.NewResponseController(w)
	write := func(ev streamEvent) error {
		if err := json.MarshalWrite(w, ev); err != nil {
			return err
		}
		if _, err := io.WriteString(w, "\n"); err != nil {
			return err
		}
		return flusher.Flush()
	}

	start := time.Now()
	result := &callResponse{Code: "OK", AccessToken: token}
	stream, err := open(ctx)
	for err == nil {
		var res *Res
		res, err = stream.Recv()
		if err != nil {
			break
		}
		result.Chunks++
		if err := write(streamEvent{ElapsedMS: since(start), Chunk: describe(res)}); err != nil {
			return // the browser went away, which cancels ctx and the call
		}
	}
	if !errors.Is(err, io.EOF) {
		result.setError(err)
	}
	result.DurationMS = since(start)
	_ = write(streamEvent{ElapsedMS: result.DurationMS, Result: result})
}

// stringLists converts request file headers to the protobuf form.
func stringLists(headers map[string][]string) map[string]*pluginproto.StringList {
	if len(headers) == 0 {
		return nil
	}
	m := make(map[string]*pluginproto.StringList, len(headers))
	for name, values := range headers {
		m[name] = pluginproto.StringList_builder{Values: values}.Build()
	}
	return m
}
