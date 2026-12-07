package v0alpha1

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/data"
	"github.com/grafana/grafana-plugin-sdk-go/data/converters"
	"github.com/grafana/grafana-plugin-sdk-go/internal/sdkjson"
)

const (
	refIDKey            = "refId"
	resultAssertionsKey = "resultAssertions"
	datasourceKey       = "datasource"
	datasourceIDKey     = "datasourceId"
	queryTypeKey        = "queryType"
	maxDataPointsKey    = "maxDataPoints"
	intervalMsKey       = "intervalMs"
	hideKey             = "hide"

	openAPIPrefix = "com.github.grafana.grafana-plugin-sdk-go.experimental.apis.datasource.v0alpha1."
)

type QueryDataRequest struct {
	// Time range applied to each query (when not included in the query body)
	TimeRange `json:",inline"`

	// Datasource queries
	Queries []DataQuery `json:"queries"`

	// Optionally include debug information in the response
	Debug bool `json:"debug,omitempty"`
}

// DataQuery is a replacement for `dtos.MetricRequest` with more explicit typing
type DataQuery struct {
	CommonQueryProperties `json:",inline"`

	// Additional Properties (that live at the root)
	additional map[string]any `json:"-"` // note this uses custom JSON marshalling
}

func (DataQuery) OpenAPIModelName() string {
	return openAPIPrefix + "DataResponse"
}

func NewDataQuery(body map[string]any) DataQuery {
	g := &DataQuery{
		additional: make(map[string]any),
	}
	for k, v := range body {
		_ = g.Set(k, v)
	}
	return *g
}

// Set allows setting values using key/value pairs
func (g *DataQuery) Set(key string, val any) *DataQuery {
	switch key {
	case refIDKey:
		g.RefID, _ = val.(string)
	case resultAssertionsKey:
		v, ok := val.(ResultAssertions)
		if ok {
			g.ResultAssertions = &v
			return g
		}
		body, err := json.Marshal(val)
		if err == nil {
			err = json.Unmarshal(body, &g.ResultAssertions)
			if err != nil {
				backend.Logger.Warn("error reading resultAssertions from value. %w", err)
			}
		}
	case timeRangeKey:
		v, ok := val.(TimeRange)
		if ok {
			g.TimeRange = &v
			return g
		}
		body, err := json.Marshal(val)
		if err == nil {
			err = json.Unmarshal(body, &g.TimeRange)
			if err != nil {
				backend.Logger.Warn("error reading timeRange from value. %w", err)
			}
		}
	case datasourceKey:
		v, ok := val.(DataSourceRef)
		if ok {
			g.Datasource = &v
			return g
		}
		body, err := json.Marshal(val)
		if err == nil {
			err = json.Unmarshal(body, &g.Datasource)
			if err != nil {
				backend.Logger.Warn("error reading datasource from value. %w", err)
			}
		}
	case datasourceIDKey:
		v, err := converters.JSONValueToInt64.Converter(val)
		if err == nil {
			g.DatasourceID, _ = v.(int64)
		}
	case queryTypeKey:
		g.QueryType, _ = val.(string)
	case maxDataPointsKey:
		v, err := converters.JSONValueToInt64.Converter(val)
		if err == nil {
			g.MaxDataPoints, _ = v.(int64)
		}
	case intervalMsKey:
		v, err := converters.JSONValueToFloat64.Converter(val)
		if err == nil {
			g.IntervalMS, _ = v.(float64)
		}
	case hideKey:
		g.Hide, _ = val.(bool)
	default:
		if g.additional == nil {
			g.additional = make(map[string]any)
		}
		g.additional[key] = val
	}
	return g
}

func (g *DataQuery) Get(key string) (any, bool) {
	switch key {
	case refIDKey:
		return g.RefID, true
	case resultAssertionsKey:
		return g.ResultAssertions, true
	case timeRangeKey:
		return g.TimeRange, true
	case datasourceKey:
		return g.Datasource, true
	case datasourceIDKey:
		return g.DatasourceID, true
	case queryTypeKey:
		return g.QueryType, true
	case maxDataPointsKey:
		return g.MaxDataPoints, true
	case intervalMsKey:
		return g.IntervalMS, true
	case hideKey:
		return g.Hide, true
	}
	v, ok := g.additional[key]
	return v, ok
}

func (g *DataQuery) GetString(key string) string {
	v, ok := g.Get(key)
	if ok {
		// At the root convert to string
		s, ok := v.(string)
		if ok {
			return s
		}
	}
	return ""
}

// MarshalJSON writes JSON including the common and custom values
func (g DataQuery) MarshalJSON() ([]byte, error) {
	if !sdkjson.V2() {
		return iterMarshalQuery(g)
	}
	return sdkjson.Marshal(g.MarshalJSONTo)
}

// MarshalJSONTo implements [encoding/json/v2.MarshalerTo].
func (g DataQuery) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !sdkjson.V2() {
		b, err := iterMarshalQuery(g)
		return sdkjson.WriteIterBytes(enc, b, err)
	}
	return writeQuery(&g, enc)
}

// UnmarshalJSON reads a query from json byte array
func (g *DataQuery) UnmarshalJSON(b []byte) error {
	if !sdkjson.V2() {
		return iterUnmarshalQuery(g, b)
	}
	return sdkjson.Unmarshal(b, g.UnmarshalJSONFrom)
}

// UnmarshalJSONFrom implements [encoding/json/v2.UnmarshalerFrom].
func (g *DataQuery) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if !sdkjson.V2() {
		return sdkjson.ReadIterBytes(dec, g.UnmarshalJSON)
	}
	q := DataQuery{}
	if err := q.readQuery(dec); err != nil {
		return err
	}
	*g = q
	return nil
}

// UnmarshalJSON reads a datasource reference from json byte array
func (g *DataSourceRef) UnmarshalJSON(b []byte) error {
	if !sdkjson.V2() {
		return iterUnmarshalDataSourceRef(g, b)
	}
	return sdkjson.Unmarshal(b, g.UnmarshalJSONFrom)
}

// UnmarshalJSONFrom implements [encoding/json/v2.UnmarshalerFrom].
// Long ago dashboards referenced data sources with only the name, so a string is read as the UID.
func (g *DataSourceRef) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if !sdkjson.V2() {
		return sdkjson.ReadIterBytes(dec, g.UnmarshalJSON)
	}
	q := DataSourceRef{}
	switch dec.PeekKind() {
	case 'n':
		_, err := dec.ReadToken()
		return err
	case '"':
		uid, err := readString(dec)
		if err != nil {
			return err
		}
		q.UID = uid
	case '{':
		err := sdkjson.ReadObject(dec, func(name string) error {
			var err error
			switch name {
			case "type":
				q.Type, err = readString(dec)
			case "uid":
				q.UID, err = readString(dec)
			case "apiVersion":
				q.APIVersion, err = readString(dec)
			default:
				err = dec.SkipValue() // ignore unused properties
			}
			return err
		})
		if err != nil {
			return err
		}
	default:
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		return fmt.Errorf("expected string or object")
	}
	*g = q
	return nil
}

func (g *DataQuery) DeepCopyInto(out *DataQuery) {
	*out = *g
	g.CommonQueryProperties.DeepCopyInto(&out.CommonQueryProperties)
	if g.additional != nil {
		out.additional = map[string]any{}
		if len(g.additional) > 0 {
			jj, err := json.Marshal(g.additional)
			if err == nil {
				_ = json.Unmarshal(jj, &out.additional)
			}
		}
	}
}

func writeQuery(g *DataQuery, enc *jsontext.Encoder) error {
	q := g.CommonQueryProperties
	w := sdkjson.NewWriter(enc)
	w.BeginObject()
	w.Name(refIDKey)
	w.String(g.RefID)

	if q.ResultAssertions != nil {
		w.Name(resultAssertionsKey)
		w.Value(g.ResultAssertions)
	}
	if q.TimeRange != nil {
		w.Name(timeRangeKey)
		w.Value(g.TimeRange)
	}
	if q.Datasource != nil {
		w.Name(datasourceKey)
		w.Value(g.Datasource)
	}
	if q.DatasourceID > 0 {
		w.Name(datasourceIDKey)
		w.Int(g.DatasourceID)
	}
	if q.QueryType != "" {
		w.Name(queryTypeKey)
		w.String(g.QueryType)
	}
	if q.MaxDataPoints > 0 {
		w.Name(maxDataPointsKey)
		w.Int(g.MaxDataPoints)
	}
	if q.IntervalMS > 0 {
		w.Name(intervalMsKey)
		w.Value(g.IntervalMS)
	}
	if q.Hide {
		w.Name(hideKey)
		w.Bool(g.Hide)
	}

	// The additional properties, sorted so the same query always produces the same JSON
	for _, k := range slices.Sorted(maps.Keys(g.additional)) {
		w.Name(k)
		w.Value(g.additional[k])
	}
	w.EndObject()
	return w.Err()
}

func (g *DataQuery) readQuery(dec *jsontext.Decoder) error {
	return g.CommonQueryProperties.readQuery(dec, func(key string, dec *jsontext.Decoder) error {
		if g.additional == nil {
			g.additional = make(map[string]any)
		}
		var v any
		err := jsonv2.UnmarshalDecode(dec, &v, sdkjson.V1)
		g.additional[key] = v
		return err
	})
}

func (g *CommonQueryProperties) readQuery(dec *jsontext.Decoder,
	processUnknownKey func(key string, dec *jsontext.Decoder) error,
) error {
	return sdkjson.ReadObject(dec, func(field string) error {
		var err error
		switch field {
		case refIDKey:
			g.RefID, err = readString(dec)
		case resultAssertionsKey:
			err = jsonv2.UnmarshalDecode(dec, &g.ResultAssertions, sdkjson.V1)
		case timeRangeKey:
			err = jsonv2.UnmarshalDecode(dec, &g.TimeRange, sdkjson.V1)
		case datasourceKey:
			// Old datasource values may just be a string
			err = jsonv2.UnmarshalDecode(dec, &g.Datasource, sdkjson.V1)
		case datasourceIDKey:
			g.DatasourceID, err = readInt64(dec, false)
		case queryTypeKey:
			g.QueryType, err = readString(dec)
		case maxDataPointsKey:
			g.MaxDataPoints, err = readInt64(dec, true)
		case intervalMsKey:
			g.IntervalMS, err = readFloat64(dec)
		case hideKey:
			g.Hide, err = readBool(dec)
		default:
			err = processUnknownKey(field, dec)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		return nil
	})
}

// readString reads a string; null reads as "".
func readString(dec *jsontext.Decoder) (string, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return "", err
	}
	switch tok.Kind() {
	case '"':
		return tok.String(), nil
	case 'n':
		return "", nil
	}
	return "", fmt.Errorf("expected a string, found %v", tok.Kind())
}

// readInt64 reads an integer; null reads as 0. A float is truncated.
func readInt64(dec *jsontext.Decoder, allowString bool) (int64, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return 0, err
	}
	switch tok.Kind() {
	case '0':
		v, err := tok.Int()
		if errors.Is(err, strconv.ErrSyntax) {
			var f float64
			f, err = tok.Float()
			v = int64(f)
		}
		return v, err
	case '"':
		if allowString {
			return strconv.ParseInt(tok.String(), 10, 64)
		}
	case 'n':
		return 0, nil
	}
	return 0, fmt.Errorf("expected a number, found %v", tok.Kind())
}

// readFloat64 reads a number; null reads as 0.
func readFloat64(dec *jsontext.Decoder) (float64, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return 0, err
	}
	switch tok.Kind() {
	case '0':
		return tok.Float()
	case 'n':
		return 0, nil
	}
	return 0, fmt.Errorf("expected a number, found %v", tok.Kind())
}

// readBool reads a boolean; null reads as false.
func readBool(dec *jsontext.Decoder) (bool, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return false, err
	}
	switch tok.Kind() {
	case 't', 'f':
		return tok.Bool(), nil
	case 'n':
		return false, nil
	}
	return false, fmt.Errorf("expected a boolean, found %v", tok.Kind())
}

// CommonQueryProperties are properties that can be added to all queries.
// These properties live in the same JSON level as datasource specific properties,
// so care must be taken to ensure they do not overlap
type CommonQueryProperties struct {
	// RefID is the unique identifier of the query, set by the frontend call.
	RefID string `json:"refId,omitempty"`

	// Optionally define expected query result behavior
	ResultAssertions *ResultAssertions `json:"resultAssertions,omitempty"`

	// TimeRange represents the query range
	// NOTE: unlike generic /ds/query, we can now send explicit time values in each query
	// NOTE: the values for timeRange are not saved in a dashboard, they are constructed on the fly
	TimeRange *TimeRange `json:"timeRange,omitempty"`

	// The datasource
	Datasource *DataSourceRef `json:"datasource,omitempty"`

	// Deprecated -- use datasource ref instead
	DatasourceID int64 `json:"datasourceId,omitempty"`

	// QueryType is an optional identifier for the type of query.
	// It can be used to distinguish different types of queries.
	QueryType string `json:"queryType,omitempty"`

	// MaxDataPoints is the maximum number of data points that should be returned from a time series query.
	// NOTE: the values for maxDataPoints is not saved in the query model.  It is typically calculated
	// from the number of pixels visible in a visualization
	MaxDataPoints int64 `json:"maxDataPoints,omitempty"`

	// Interval is the suggested duration between time points in a time series query.
	// NOTE: the values for intervalMs is not saved in the query model.  It is typically calculated
	// from the interval required to fill a pixels in the visualization
	IntervalMS float64 `json:"intervalMs,omitempty"`

	// true if query is disabled (ie should not be returned to the dashboard)
	// NOTE: this does not always imply that the query should not be executed since
	// the results from a hidden query may be used as the input to other queries (SSE etc)
	Hide bool `json:"hide,omitempty"`
}

type DataSourceRef struct {
	// The datasource plugin type
	Type string `json:"type"`

	// Datasource UID (NOTE: name in k8s)
	UID string `json:"uid,omitempty"`

	// The apiserver version
	APIVersion string `json:"apiVersion,omitempty"`
}

func (DataSourceRef) OpenAPIModelName() string {
	return openAPIPrefix + "DataSourceRef"
}

// TimeRange represents a time range for a query and is a property of DataQuery.
type TimeRange struct {
	// From is the start time of the query.
	From string `json:"from" jsonschema:"default=now-6h"`

	// To is the end time of the query.
	To string `json:"to" jsonschema:"default=now"`
}

func (TimeRange) OpenAPIModelName() string {
	return openAPIPrefix + "TimeRange"
}

// ResultAssertions define the expected response shape and query behavior.  This is useful to
// enforce behavior over time.  The assertions are passed to the query engine and can be used
// to fail queries *before* returning them to a client (select * from bigquery!)
type ResultAssertions struct {
	// Type asserts that the frame matches a known type structure.
	Type data.FrameType `json:"type,omitempty"`

	// TypeVersion is the version of the Type property. Versions greater than 0.0 correspond to the dataplane
	// contract documentation https://grafana.github.io/dataplane/contract/.
	TypeVersion data.FrameTypeVersion `json:"typeVersion"`

	// Maximum frame count
	MaxFrames int64 `json:"maxFrames,omitempty"`

	// Once we can support this, adding max bytes would be helpful
	// // Maximum bytes that can be read -- if the query planning expects more then this, the query may fail fast
	// MaxBytes int64 `json:"maxBytes,omitempty"`
}

func (r *ResultAssertions) Validate(frames data.Frames) error {
	if r.Type != data.FrameTypeUnknown {
		for _, frame := range frames {
			if frame.Meta == nil {
				return fmt.Errorf("result missing frame type (and metadata)")
			}
			if frame.Meta.Type == data.FrameTypeUnknown {
				// ?? should we try to detect? and see if we can use it as that type?
				return fmt.Errorf("expected frame type [%s], but the type is unknown", r.Type)
			}
			if frame.Meta.Type != r.Type {
				return fmt.Errorf("expected frame type [%s], but found [%s]", r.Type, frame.Meta.Type)
			}
			if !r.TypeVersion.IsZero() {
				if r.TypeVersion == frame.Meta.TypeVersion {
					return fmt.Errorf("type versions do not match.  Expected [%s], but found [%s]", r.TypeVersion, frame.Meta.TypeVersion)
				}
			}
		}
	}

	if r.MaxFrames > 0 && len(frames) > int(r.MaxFrames) {
		return fmt.Errorf("more than expected frames found")
	}
	return nil
}
