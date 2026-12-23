// Package queryclient runs data source queries through Grafana's query service, in place of
// calls to /api/ds/query.
//
// Query sends the request that /api/ds/query takes to
// /apis/datasource.grafana.app/v0alpha1/namespaces/{namespace}/query, where {namespace} is the
// request's namespace, and returns the results by refId. The query service runs queries of any
// data source, and expressions, in one request.
//
// Grafana answers with the whole response as JSON, or streams it as JSON lines (text/jsonl) when
// it can stream the request. Query asks for either, reads the one the response's Content-Type
// names, and collects a stream into the response Grafana sends when it does not stream.
//
// A plugin that imports data/arrow also accepts a protobuf response with Arrow frames
// (application/vnd.grafana.pluginv2.QueryDataResponse), which is smaller and faster to read:
//
//	import _ "github.com/grafana/grafana-plugin-sdk-go/v3/data/arrow"
//
// Without the import, Query does not ask for it, and a response with Arrow frames fails with an
// error that names the import.
//
// Make one Client from the plugin's grafanaclient.Client in Configure, and pass each call the
// context of the request it is made for. A call in a handler queries as its caller. A call with
// auth.AsApp, or from background work with auth.WithRequestNamespace, queries as the plugin.
//
//	api, err := grafanaclient.New()
//	if err != nil {
//		return plugin.RunOpts{}, err
//	}
//	queries := queryclient.New(api)
//
//	rsp, err := queries.Query(ctx, queryclient.Request{
//		From: "now-1h",
//		To:   "now",
//		Queries: []queryclient.Query{{
//			RefID:      "A",
//			Datasource: queryclient.DataSourceRef{Type: "prometheus", UID: "prometheus"},
//			Model:      map[string]any{"expr": "up"},
//		}},
//	})
package queryclient

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/arrowcodec"
)

// Path is the query service's path. grafanaclient replaces {namespace} with the request's
// namespace.
const Path = "/apis/datasource.grafana.app/v0alpha1/namespaces/{namespace}/query"

// APIClient sends requests to Grafana's API server. *grafanaclient.Client implements it.
type APIClient interface {
	// NewRequest returns a request to path, below the API server's root URL, for the caller of
	// the request ctx belongs to.
	NewRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error)
	// Do sends a request made by NewRequest. The caller closes the response body.
	Do(req *http.Request) (*http.Response, error)
}

// Client runs queries through Grafana's query service. It is safe for concurrent use.
type Client struct {
	api APIClient
}

// New returns a Client that sends its requests with api, usually the plugin's
// *grafanaclient.Client.
func New(api APIClient) *Client {
	return &Client{api: api}
}

// Request is a query request: what /api/ds/query takes.
type Request struct {
	// From and To are the time range of the queries that have no TimeRange of their own: Grafana
	// time expressions such as "now-1h", RFC 3339 timestamps, or epoch milliseconds.
	From, To string
	// Queries are the queries to run. Each needs a RefID, unique in the request: the results are
	// keyed by it.
	Queries []Query
	// Debug asks Grafana for debug information about the request with the results.
	Debug bool
}

// Query is one query of a Request: the fields Grafana reads for every data source, and the data
// source's own.
type Query struct {
	// RefID identifies the query in the request and its results.
	RefID string
	// Datasource is the data source that runs the query. An expression uses
	// DataSourceRef{Type: "__expr__", UID: "__expr__"}.
	Datasource DataSourceRef
	// QueryType selects one of the data source's query models.
	QueryType string
	// MaxDataPoints is the most points to return for each series. Zero leaves it unset.
	MaxDataPoints int64
	// IntervalMS is the suggested interval between points, in milliseconds. Zero leaves it unset.
	IntervalMS float64
	// Hide runs the query only as the input of an expression: its results are left out.
	Hide bool
	// TimeRange overrides the request's time range for this query.
	TimeRange *TimeRange
	// Model is the data source's own fields, such as {"expr": "up"}: a value that encodes as a
	// JSON object, such as a struct, a map or a jsontext.Value. Its fields go beside the fields
	// above, which take their place when both set one.
	Model any
}

// DataSourceRef names a data source by its type and UID.
type DataSourceRef struct {
	Type string `json:"type,omitempty"`
	UID  string `json:"uid,omitempty"`
}

// TimeRange is a time range: Grafana time expressions such as "now-1h", RFC 3339 timestamps, or
// epoch milliseconds.
type TimeRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// MarshalJSON encodes the query as the query service reads it: the model's fields, with the
// common fields set beside them.
func (q Query) MarshalJSON() ([]byte, error) {
	fields := make(map[string]jsontext.Value)
	if q.Model != nil {
		model, err := json.Marshal(q.Model)
		if err != nil {
			return nil, fmt.Errorf("query %q: model: %w", q.RefID, err)
		}
		if string(model) != "null" {
			if err := json.Unmarshal(model, &fields); err != nil {
				return nil, fmt.Errorf("query %q: model: not a JSON object: %w", q.RefID, err)
			}
		}
	}
	set := func(name string, v any) error {
		raw, err := json.Marshal(v)
		fields[name] = raw
		return err
	}
	var errs []error
	if q.RefID != "" {
		errs = append(errs, set("refId", q.RefID))
	}
	if q.Datasource != (DataSourceRef{}) {
		errs = append(errs, set("datasource", q.Datasource))
	}
	if q.QueryType != "" {
		errs = append(errs, set("queryType", q.QueryType))
	}
	if q.MaxDataPoints != 0 {
		errs = append(errs, set("maxDataPoints", q.MaxDataPoints))
	}
	if q.IntervalMS != 0 {
		errs = append(errs, set("intervalMs", q.IntervalMS))
	}
	if q.Hide {
		errs = append(errs, set("hide", true))
	}
	if q.TimeRange != nil {
		errs = append(errs, set("timeRange", q.TimeRange))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return json.Marshal(fields, json.Deterministic(true))
}

// wireRequest is the body of a query request.
type wireRequest struct {
	From    string  `json:"from,omitempty"`
	To      string  `json:"to,omitempty"`
	Queries []Query `json:"queries"`
	Debug   bool    `json:"debug,omitzero"`
}

// Query runs the request's queries and returns their results by refId.
//
// Grafana streams the results of a request it can stream, such as one to a single data source
// without expressions, and Query collects them: the response is the one Grafana sends when it
// does not stream.
//
// A query that fails has its error and status in its result: Grafana answers with every result,
// and Query returns them without an error, even when the response's HTTP status is not 200.
// Query returns an error when the request is not valid, when Grafana cannot be called, or when
// Grafana answers without results. That error is an *Error when Grafana answered.
func (c *Client) Query(ctx context.Context, req Request) (*backend.QueryDataResponse, error) {
	if err := req.validate(); err != nil {
		return nil, err
	}
	body, err := json.Marshal(wireRequest(req))
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	httpReq, err := c.api.NewRequest(ctx, http.MethodPost, Path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", accept())
	resp, err := c.api.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	// ParseMediaType lowercases the type, and media types are compared without case.
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if strings.EqualFold(mediaType, protobufResponse) {
		// The results come with the status of the first failure, as in JSON.
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("query: read the response: %w", err)
		}
		rsp, err := readProtobuf(b)
		if err != nil {
			return nil, err
		}
		// An empty byte slice is a valid protobuf message, even on an HTTP failure.
		if resp.StatusCode/100 != 2 && len(rsp.Responses) == 0 {
			return nil, &Error{StatusCode: resp.StatusCode}
		}
		return rsp, nil
	}
	if resp.StatusCode/100 == 2 {
		switch mediaType {
		case jsonLines:
			return readJSONLines(resp.Body, req.Queries)
		case "application/json", "":
			rsp := &backend.QueryDataResponse{}
			if err := json.UnmarshalRead(resp.Body, rsp); err != nil {
				return nil, fmt.Errorf("query: read the response: %w", err)
			}
			// The backend decoder initializes the map only when it sees "results".
			if rsp.Responses == nil {
				return nil, errors.New("query: read the response: missing results")
			}
			return rsp, nil
		default:
			return nil, fmt.Errorf("query: the response is %s, and queryclient reads JSON, JSON lines and protobuf", mediaType)
		}
	}
	// Failed queries come with the others' results, and the status of the first failure.
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("query: read the response: %w", err)
	}
	rsp := &backend.QueryDataResponse{}
	if json.Unmarshal(data, rsp) == nil && len(rsp.Responses) > 0 {
		return rsp, nil
	}
	return nil, newError(resp.StatusCode, data)
}

// accept is the Accept header of a query request. Grafana streams the response as JSON lines when
// it can, and sends it whole otherwise. A program that imports data/arrow also accepts the
// protobuf response, whose frames are Arrow: without the import, Query could not read them.
func accept() string {
	if arrowcodec.Arrow != nil {
		return protobufResponse + ", " + jsonLines + ", application/json"
	}
	return jsonLines + ", application/json"
}

func (r Request) validate() error {
	if len(r.Queries) == 0 {
		return errors.New("query: no queries")
	}
	refIDs := make(map[string]bool, len(r.Queries))
	for i, q := range r.Queries {
		switch {
		case q.RefID == "":
			return fmt.Errorf("query: queries[%d] has no RefID", i)
		case refIDs[q.RefID]:
			return fmt.Errorf("query: RefID %q is used twice", q.RefID)
		case q.TimeRange != nil && (q.TimeRange.From == "" || q.TimeRange.To == ""):
			return fmt.Errorf("query %q: incomplete time range: set both From and To on TimeRange", q.RefID)
		case q.TimeRange == nil && (r.From == "" || r.To == ""):
			return fmt.Errorf("query %q: no time range: set From and To on the request, or TimeRange on the query", q.RefID)
		}
		refIDs[q.RefID] = true
	}
	return nil
}

// Error is Grafana's answer to a query request that it did not run, such as a request it could
// not read or one the caller may not make.
type Error struct {
	// StatusCode is the response's HTTP status.
	StatusCode int
	// Reason is the Kubernetes status reason, such as "Forbidden", if Grafana sent one.
	Reason string
	// Message is Grafana's message, or the start of the response's body.
	Message string
}

func (e *Error) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.StatusCode)
	}
	return fmt.Sprintf("query: %d: %s", e.StatusCode, msg)
}

// newError reads Grafana's error response: a Kubernetes Status, or another body.
func newError(statusCode int, body []byte) *Error {
	e := &Error{StatusCode: statusCode}
	var status struct {
		Kind    string `json:"kind"`
		Reason  string `json:"reason"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &status) == nil && status.Kind == "Status" {
		e.Reason, e.Message = status.Reason, status.Message
		return e
	}
	const most = 512
	msg := strings.TrimSpace(string(body))
	if len(msg) > most {
		msg = msg[:most] + "…"
	}
	e.Message = msg
	return e
}
