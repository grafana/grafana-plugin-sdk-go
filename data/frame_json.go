package data

// The JSON API for frames. The work is done by the codecs in frame_json_iter.go (json-iterator,
// the default) or frame_json_v2.go (encoding/json/v2, when GF_PLUGIN_JSON_V2 is set).

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/mattetti/filebuffer"

	"github.com/grafana/grafana-plugin-sdk-go/internal/sdkjson"
)

const simpleTypeString = "string"
const simpleTypeNumber = "number"
const simpleTypeBool = "boolean"
const simpleTypeTime = "time"
const simpleTypeEnum = "enum"
const simpleTypeOther = "other"

const jsonKeySchema = "schema"
const jsonKeyData = "data"

// FrameInclude - custom type to hold Frame serialization options.
type FrameInclude int

// Known FrameInclude constants.
const (
	// IncludeAll serializes the entire Frame with both Schema and Data.
	IncludeAll FrameInclude = iota + 1
	// IncludeDataOnly only serializes data part of a frame.
	IncludeDataOnly
	// IncludeSchemaOnly only serializes schema part of a frame.
	IncludeSchemaOnly
	// IncludeDataAndNotices serializes the data part of a frame and, when
	// frame.Meta.Notices is non-empty, includes a minimal schema containing
	// only meta.notices. Use it only for later chunks of a chunked frame.
	// Other readers, such as Grafana Live, read a schema key as a new schema.
	// FrameJSONCache does not keep the notices, so its Bytes gives only the data.
	IncludeDataAndNotices
)

// FrameJSONCache holds a byte representation of the schema separate from the data.
// Methods of FrameJSON are not goroutine-safe.
type FrameJSONCache struct {
	schema json.RawMessage
	data   json.RawMessage
}

// Bytes can return a subset of the cached frame json.  Note that requesting a section
// that was not serialized on creation will return an empty value.
// The cache does not keep the notices separately, so IncludeDataAndNotices gives the
// same bytes as IncludeDataOnly.
func (f *FrameJSONCache) Bytes(args FrameInclude) []byte {
	if f.schema != nil && (args == IncludeAll || args == IncludeSchemaOnly) {
		out := append([]byte(`{"`+jsonKeySchema+`":`), f.schema...)

		if f.data != nil && (args == IncludeAll || args == IncludeDataOnly) {
			out = append(out, `,"`+jsonKeyData+`":`...)
			out = append(out, f.data...)
		}
		return append(out, "}"...)
	}

	// only data
	if f.data != nil && (args == IncludeAll || args == IncludeDataOnly || args == IncludeDataAndNotices) {
		out := []byte(`{"` + jsonKeyData + `":`)
		out = append(out, f.data...)
		return append(out, []byte("}")...)
	}

	return []byte("{}")
}

// SameSchema checks if both structures have the same schema
func (f *FrameJSONCache) SameSchema(dst *FrameJSONCache) bool {
	if f == nil || dst == nil {
		return false
	}
	return bytes.Equal(f.schema, dst.schema)
}

// setData updates the data bytes with new values
func (f *FrameJSONCache) setData(frame *Frame) error {
	if !sdkjson.V2() {
		return f.iterSetData(frame)
	}
	data, err := sdkjson.Marshal(func(enc *jsontext.Encoder) error {
		return writeDataFrameData(enc, frame)
	})
	if err != nil {
		return err
	}
	f.data = data
	return nil
}

// setSchema updates the schema bytes with new values
func (f *FrameJSONCache) setSchema(frame *Frame) error {
	if !sdkjson.V2() {
		return f.iterSetSchema(frame)
	}
	schema, err := sdkjson.Marshal(func(enc *jsontext.Encoder) error {
		return writeDataFrameSchema(enc, frame)
	})
	if err != nil {
		return err
	}
	f.schema = schema
	return nil
}

// MarshalJSON marshals Frame to JSON.
func (f *FrameJSONCache) MarshalJSON() ([]byte, error) {
	return f.Bytes(IncludeAll), nil
}

// FrameToJSON creates an object that holds schema and data independently.  This is
// useful for explicit control between the data and schema.
// For standard json serialization use `json.Marshal(frame)`
//
// NOTE: the format should be considered experimental until grafana 8 is released.
func FrameToJSON(frame *Frame, include FrameInclude) ([]byte, error) {
	if !sdkjson.V2() {
		return iterFrameToJSON(frame, include)
	}
	includeSchema := include == IncludeAll || include == IncludeSchemaOnly
	includeData := include == IncludeAll || include == IncludeDataOnly || include == IncludeDataAndNotices
	includeNotices := include == IncludeDataAndNotices && frame.Meta != nil && len(frame.Meta.Notices) > 0
	return sdkjson.Marshal(func(enc *jsontext.Encoder) error {
		return writeDataFrame(enc, frame, includeSchema, includeNotices, includeData)
	})
}

// FrameToJSONCache creates an object that holds schema and data independently.  This is
// useful for explicit control between the data and schema.
// For standard json serialization use `json.Marshal(frame)`
//
// NOTE: the format should be considered experimental until grafana 8 is released.
func FrameToJSONCache(frame *Frame) (FrameJSONCache, error) {
	wrap := FrameJSONCache{}

	err := wrap.setSchema(frame)
	if err != nil {
		return wrap, err
	}

	err = wrap.setData(frame)
	if err != nil {
		return wrap, err
	}

	return wrap, nil
}

type frameSchema struct {
	Name   string         `json:"name,omitempty"`
	Fields []*schemaField `json:"fields,omitempty"`
	RefID  string         `json:"refId,omitempty"`
	Meta   *FrameMeta     `json:"meta,omitempty"`
}

type fieldTypeInfo struct {
	Frame    FieldType `json:"frame,omitempty"`
	Nullable bool      `json:"nullable,omitempty"`
}

// has vector... but without length
type schemaField struct {
	Field
	TypeInfo fieldTypeInfo `json:"typeInfo,omitempty"`
}

// AppendJSONData reads a {"data":...} payload (and optional notices-only
// {"schema":{"meta":{"notices":[...]}}}) and appends its rows and notices to frame.
func AppendJSONData(frame *Frame, data []byte) error {
	if sdkjson.V2() {
		return v2AppendJSONData(frame, data)
	}
	return iterAppendJSONData(frame, data)
}

func arrowRecordNotices(record arrow.Record) ([]Notice, error) { //nolint:staticcheck // SA1019: Using deprecated Record type for backwards compatibility
	metaAsString, ok := getMDKey("meta", record.Schema().Metadata())
	if !ok || metaAsString == "" {
		return nil, nil
	}
	var meta struct {
		Notices []Notice `json:"notices"`
	}
	if err := json.Unmarshal([]byte(metaAsString), &meta); err != nil {
		return nil, err
	}
	return meta.Notices, nil
}

func getReplacementValue(key string, ft FieldType) any {
	v := math.NaN()
	switch key {
	case "Inf":
		v = math.Inf(1)
	case "NegInf":
		v = math.Inf(-1)
	}
	if ft == FieldTypeFloat32 || ft == FieldTypeNullableFloat32 {
		return float32(v)
	}
	return v
}

// This returns the type name that is used in javascript
func getTypeScriptTypeString(t FieldType) (string, bool) {
	if t.Time() {
		return simpleTypeTime, true
	}
	if t.Numeric() {
		return simpleTypeNumber, true
	}
	switch t {
	case FieldTypeBool, FieldTypeNullableBool:
		return simpleTypeBool, true
	case FieldTypeString, FieldTypeNullableString:
		return simpleTypeString, true
	case FieldTypeEnum, FieldTypeNullableEnum:
		return simpleTypeEnum, true
	case FieldTypeJSON, FieldTypeNullableJSON:
		return simpleTypeOther, true
	}
	return "", false
}

func getFieldTypeForArrow(t arrow.DataType, tsType string) FieldType {
	switch t.ID() {
	case arrow.TIMESTAMP:
		return FieldTypeTime
	case arrow.UINT8:
		return FieldTypeUint8
	case arrow.UINT16:
		if tsType == simpleTypeEnum {
			return FieldTypeEnum
		}
		return FieldTypeUint16
	case arrow.UINT32:
		return FieldTypeUint32
	case arrow.UINT64:
		return FieldTypeUint64
	case arrow.INT8:
		return FieldTypeInt8
	case arrow.INT16:
		return FieldTypeInt16
	case arrow.INT32:
		return FieldTypeInt32
	case arrow.INT64:
		return FieldTypeInt64
	case arrow.FLOAT32:
		return FieldTypeFloat32
	case arrow.FLOAT64:
		return FieldTypeFloat64
	case arrow.STRING:
		return FieldTypeString
	case arrow.BOOL:
		return FieldTypeBool
	case arrow.BINARY:
		return FieldTypeJSON
	}
	return FieldTypeUnknown
}

// export interface FieldValueEntityLookup {
// 	NaN?: number[];
// 	Undef?: number[]; // Missing because of absence or join
// 	Inf?: number[];
// 	NegInf?: number[];
//   }

type fieldEntityLookup struct {
	NaN    []int `json:"NaN,omitempty"`
	Inf    []int `json:"Inf,omitempty"`
	NegInf []int `json:"NegInf,omitempty"`
}

// ArrowBufferToJSON writes a frame to JSON
// NOTE: the format should be considered experimental until grafana 8 is released.
func ArrowBufferToJSON(b []byte, include FrameInclude) ([]byte, error) {
	fB := filebuffer.New(b)
	fR, err := ipc.NewFileReader(fB)
	if err != nil {
		return nil, err
	}
	defer func() { _ = fR.Close() }()

	record, err := fR.Read()
	if errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("no records found")
	}
	if err != nil {
		return nil, err
	}
	// TODO?? multiple records in one file?

	return ArrowToJSON(record, include)
}

// ArrowToJSON writes a frame to JSON
// NOTE: the format should be considered experimental until grafana 8 is released.
func ArrowToJSON(record arrow.Record, include FrameInclude) ([]byte, error) { //nolint:staticcheck // SA1019: Using deprecated Record type for backwards compatibility
	if sdkjson.V2() {
		return v2ArrowToJSON(record, include)
	}
	return iterArrowToJSON(record, include)
}
