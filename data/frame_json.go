package data

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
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
)

// FrameJSONCache holds a byte representation of the schema separate from the data.
// Methods of FrameJSON are not goroutine-safe.
type FrameJSONCache struct {
	schema json.RawMessage
	data   json.RawMessage
}

// Bytes can return a subset of the cached frame json.  Note that requesting a section
// that was not serialized on creation will return an empty value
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
	if f.data != nil && (args == IncludeAll || args == IncludeDataOnly) {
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
	includeSchema := include == IncludeAll || include == IncludeSchemaOnly
	includeData := include == IncludeAll || include == IncludeDataOnly
	return sdkjson.Marshal(func(enc *jsontext.Encoder) error {
		return writeDataFrame(enc, frame, includeSchema, includeData)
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

// AppendJSONData reads a {"data":...} payload and appends its rows to frame.
func AppendJSONData(frame *Frame, data []byte) error {
	return sdkjson.Unmarshal(data, func(dec *jsontext.Decoder) error {
		return sdkjson.ReadObject(dec, func(name string) error {
			switch name {
			case jsonKeySchema:
				return fmt.Errorf("the payload may not include the schema")
			case jsonKeyData:
				buffer := frame.EmptyCopy()
				if err := readFrameData(dec, buffer); err != nil {
					return err
				}
				for i, field := range frame.Fields {
					field.AppendAll(buffer.Fields[i])
				}
				return nil
			default:
				return fmt.Errorf("append data: unexpected field: %s", name)
			}
		})
	})
}

//-----------------------------------------------------------------
// Readers
//-----------------------------------------------------------------

func readDataFrameJSON(dec *jsontext.Decoder, frame *Frame) error {
	return sdkjson.ReadObject(dec, func(name string) error {
		switch name {
		case jsonKeySchema:
			schema := frameSchema{}
			if err := jsonv2.UnmarshalDecode(dec, &schema, sdkjson.V1); err != nil {
				return err
			}
			frame.Name = schema.Name
			frame.RefID = schema.RefID
			frame.Meta = schema.Meta

			// Create a new field for each object
			for _, f := range schema.Fields {
				if f == nil {
					return errors.New("bind schema: null field")
				}
				ft := f.TypeInfo.Frame
				if ft == FieldTypeUnknown {
					return fmt.Errorf("bind schema: field %q has no type", f.Name)
				}
				if f.TypeInfo.Nullable {
					ft = ft.NullableType()
				}
				tmp := NewFieldFromFieldType(ft, 0)
				tmp.Name = f.Name
				tmp.Labels = f.Labels
				tmp.Config = f.Config
				frame.Fields = append(frame.Fields, tmp)
			}
			return nil

		case jsonKeyData:
			return readFrameData(dec, frame)

		default:
			return fmt.Errorf("bind l1: unexpected field: %s", name)
		}
	})
}

func readDataFramesJSON(dec *jsontext.Decoder, frames *Frames) error {
	return sdkjson.ReadArray(dec, func() error {
		if null, err := sdkjson.ReadNull(dec); null || err != nil {
			if err == nil {
				*frames = append(*frames, nil)
			}
			return err
		}
		frame := &Frame{}
		if err := readDataFrameJSON(dec, frame); err != nil {
			return err
		}
		*frames = append(*frames, frame)
		return nil
	})
}

func readFrameData(dec *jsontext.Decoder, frame *Frame) error {
	var haveValues bool
	nanos := make([][]int64, len(frame.Fields)) // nanos that arrive before the values
	return sdkjson.ReadObject(dec, func(name string) error {
		switch name {
		case "values":
			fieldIndex := 0
			size := -1 // the first array sets the length that the others must match
			err := sdkjson.ReadArray(dec, func() error {
				if frame.Fields == nil {
					return errors.New("fields is nil, malformed key order or frame without schema")
				}
				if fieldIndex >= len(frame.Fields) {
					return fmt.Errorf("data has more value arrays than the %d fields in the schema", len(frame.Fields))
				}
				field := frame.Fields[fieldIndex]
				vec, err := readVector(dec, field.Type(), size)
				if err != nil {
					return fmt.Errorf("field %d (%q): %w", fieldIndex, field.Name, err)
				}
				field.vector = vec
				size = vec.Len()
				if ns := nanos[fieldIndex]; ns != nil {
					if err := addNanos(field, ns); err != nil {
						return err
					}
				}
				fieldIndex++
				return nil
			})
			haveValues = true
			return err

		case "entities":
			fieldIndex := 0
			return sdkjson.ReadArray(dec, func() error {
				if fieldIndex >= len(frame.Fields) {
					return fmt.Errorf("data has more entity lists than the %d fields in the schema", len(frame.Fields))
				}
				field := frame.Fields[fieldIndex]
				fieldIndex++
				if null, err := sdkjson.ReadNull(dec); null || err != nil {
					return err
				}
				if ft := field.Type().NonNullableType(); ft != FieldTypeFloat64 && ft != FieldTypeFloat32 {
					return fmt.Errorf("entities: field %q is not a float field", field.Name)
				}
				return sdkjson.ReadObject(dec, func(key string) error {
					replace := getReplacementValue(key, field.Type())
					return sdkjson.ReadArray(dec, func() error {
						idx, err := readIndex(dec, field.Len())
						if err != nil {
							return fmt.Errorf("entities: %w", err)
						}
						field.vector.SetConcrete(idx, replace)
						return nil
					})
				})
			})

		case "nanos":
			fieldIndex := 0
			return sdkjson.ReadArray(dec, func() error {
				if fieldIndex >= len(frame.Fields) {
					return fmt.Errorf("data has more nanosecond lists than the %d fields in the schema", len(frame.Fields))
				}
				field := frame.Fields[fieldIndex]
				i := fieldIndex
				fieldIndex++
				if null, err := sdkjson.ReadNull(dec); null || err != nil {
					return err
				}
				ns, err := readValues(dec, -1, parseInt[int64])
				if err != nil {
					return fmt.Errorf("nanos: %w", err)
				}
				if !haveValues {
					nanos[i] = ns
					return nil
				}
				return addNanos(field, ns)
			})

		default:
			return dec.SkipValue()
		}
	})
}

// addNanos adds the sub-millisecond part of each time, which the values only carry to the millisecond.
func addNanos(field *Field, ns []int64) error {
	if !field.Type().Time() {
		return fmt.Errorf("nanos: field %q is not a time field", field.Name)
	}
	if len(ns) > field.Len() {
		return fmt.Errorf("nanos: %d offsets for %d values", len(ns), field.Len())
	}
	for i, n := range ns {
		if n == 0 {
			continue
		}
		t, ok := field.ConcreteAt(i)
		if !ok {
			continue
		}
		field.vector.SetConcrete(i, t.(time.Time).Add(time.Duration(n)))
	}
	return nil
}

func readIndex(dec *jsontext.Decoder, size int) (int, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return 0, err
	}
	idx, err := parseInt[int64](tok)
	if err != nil {
		return 0, err
	}
	if idx < 0 || idx >= int64(size) {
		return 0, fmt.Errorf("index %d out of range for %d values", idx, size)
	}
	return int(idx), nil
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

// readVector reads one array of values. size is the length the array must have, or -1 if unknown.
//
// nolint:gocyclo
func readVector(dec *jsontext.Decoder, ft FieldType, size int) (vector, error) {
	switch ft {
	case FieldTypeUint8:
		return readVec[uint8, uint8Vector](dec, size, parseUint[uint8])
	case FieldTypeNullableUint8:
		return readNullableVec[uint8, nullableUint8Vector](dec, size, parseUint[uint8])
	case FieldTypeUint16:
		return readVec[uint16, uint16Vector](dec, size, parseUint[uint16])
	case FieldTypeNullableUint16:
		return readNullableVec[uint16, nullableUint16Vector](dec, size, parseUint[uint16])
	case FieldTypeUint32:
		return readVec[uint32, uint32Vector](dec, size, parseUint[uint32])
	case FieldTypeNullableUint32:
		return readNullableVec[uint32, nullableUint32Vector](dec, size, parseUint[uint32])
	case FieldTypeUint64:
		return readVec[uint64, uint64Vector](dec, size, parseUint[uint64])
	case FieldTypeNullableUint64:
		return readNullableVec[uint64, nullableUint64Vector](dec, size, parseUint[uint64])
	case FieldTypeInt8:
		return readVec[int8, int8Vector](dec, size, parseInt[int8])
	case FieldTypeNullableInt8:
		return readNullableVec[int8, nullableInt8Vector](dec, size, parseInt[int8])
	case FieldTypeInt16:
		return readVec[int16, int16Vector](dec, size, parseInt[int16])
	case FieldTypeNullableInt16:
		return readNullableVec[int16, nullableInt16Vector](dec, size, parseInt[int16])
	case FieldTypeInt32:
		return readVec[int32, int32Vector](dec, size, parseInt[int32])
	case FieldTypeNullableInt32:
		return readNullableVec[int32, nullableInt32Vector](dec, size, parseInt[int32])
	case FieldTypeInt64:
		return readVec[int64, int64Vector](dec, size, parseInt[int64])
	case FieldTypeNullableInt64:
		return readNullableVec[int64, nullableInt64Vector](dec, size, parseInt[int64])
	case FieldTypeFloat32:
		return readVec[float32, float32Vector](dec, size, parseFloat[float32])
	case FieldTypeNullableFloat32:
		return readNullableVec[float32, nullableFloat32Vector](dec, size, parseFloat[float32])
	case FieldTypeFloat64:
		return readVec[float64, float64Vector](dec, size, parseFloat[float64])
	case FieldTypeNullableFloat64:
		return readNullableVec[float64, nullableFloat64Vector](dec, size, parseFloat[float64])
	case FieldTypeString:
		return readVec[string, stringVector](dec, size, parseString)
	case FieldTypeNullableString:
		return readNullableVec[string, nullableStringVector](dec, size, parseString)
	case FieldTypeBool:
		return readVec[bool, boolVector](dec, size, parseBool)
	case FieldTypeNullableBool:
		return readNullableVec[bool, nullableBoolVector](dec, size, parseBool)
	case FieldTypeEnum:
		return readVec[EnumItemIndex, enumVector](dec, size, parseUint[EnumItemIndex])
	case FieldTypeNullableEnum:
		return readNullableVec[EnumItemIndex, nullableEnumVector](dec, size, parseUint[EnumItemIndex])
	case FieldTypeTime:
		return readVec[time.Time, timeTimeVector](dec, size, parseTime)
	case FieldTypeNullableTime:
		return readNullableVec[time.Time, nullableTimeTimeVector](dec, size, parseTime)
	case FieldTypeJSON, FieldTypeNullableJSON:
		return readJSONVector(dec, ft == FieldTypeNullableJSON, size)
	}
	return nil, fmt.Errorf("unsupported type: %s", ft.ItemTypeString())
}

// readVec reads an array into a vector whose nulls are zero values.
func readVec[T any, V ~[]T, P interface {
	*V
	vector
}](dec *jsontext.Decoder, size int, parse func(jsontext.Token) (T, error)) (vector, error) {
	vals, _, err := readValuesNulls(dec, size, parse, false)
	if err != nil {
		return nil, err
	}
	v := V(vals)
	return P(&v), nil
}

// readNullableVec reads an array into a vector of pointers. The values share one backing array,
// so a column costs a few allocations however long it is.
func readNullableVec[T any, V ~[]*T, P interface {
	*V
	vector
}](dec *jsontext.Decoder, size int, parse func(jsontext.Token) (T, error)) (vector, error) {
	vals, nulls, err := readValuesNulls(dec, size, parse, true)
	if err != nil {
		return nil, err
	}
	ptrs := make(V, len(vals))
	for i := range vals {
		if nulls == nil || !nulls[i] {
			ptrs[i] = &vals[i]
		}
	}
	return P(&ptrs), nil
}

func readValues[T any](dec *jsontext.Decoder, size int, parse func(jsontext.Token) (T, error)) ([]T, error) {
	vals, _, err := readValuesNulls(dec, size, parse, false)
	return vals, err
}

// readValuesNulls reads an array of scalars; a null is read as the zero value. If trackNulls is
// set, nulls[i] reports whether element i was null (nulls stays nil when there were none).
func readValuesNulls[T any](dec *jsontext.Decoder, size int, parse func(jsontext.Token) (T, error), trackNulls bool) ([]T, []bool, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, nil, err
	}
	switch tok.Kind() {
	case '[':
	case 'n':
		if size <= 0 {
			return []T{}, nil, nil
		}
		fallthrough
	default:
		return nil, nil, fmt.Errorf("expected an array of values, found %v", tok.Kind())
	}

	vals := make([]T, 0, max(size, 0))
	var nulls []bool
	for {
		tok, err := dec.ReadToken()
		if err != nil {
			return nil, nil, err
		}
		switch tok.Kind() {
		case ']':
			if size >= 0 && len(vals) != size {
				return nil, nil, fmt.Errorf("expected %d values, found %d", size, len(vals))
			}
			return vals, nulls, nil
		case 'n':
			if trackNulls {
				if nulls == nil {
					nulls = make([]bool, len(vals), max(size, len(vals)+1))
				}
				nulls = append(nulls, true)
			}
			var zero T
			vals = append(vals, zero)
		default:
			v, err := parse(tok)
			if err != nil {
				return nil, nil, fmt.Errorf("value %d: %w", len(vals), err)
			}
			if nulls != nil {
				nulls = append(nulls, false)
			}
			vals = append(vals, v)
		}
		if size >= 0 && len(vals) > size {
			return nil, nil, fmt.Errorf("expected %d values, found more", size)
		}
	}
}

func readJSONVector(dec *jsontext.Decoder, nullable bool, size int) (vector, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	switch tok.Kind() {
	case '[':
	case 'n':
		if size <= 0 {
			if nullable {
				return newNullableJsonRawMessageVector(0), nil
			}
			return newJsonRawMessageVector(0), nil
		}
		fallthrough
	default:
		return nil, fmt.Errorf("expected an array of values, found %v", tok.Kind())
	}

	var vals []*json.RawMessage
	for dec.PeekKind() != ']' {
		if dec.PeekKind() == 0 { // a read or syntax error; ReadToken reports it
			if _, err := dec.ReadToken(); err != nil {
				return nil, err
			}
			return nil, io.ErrUnexpectedEOF
		}
		if null, err := sdkjson.ReadNull(dec); err != nil {
			return nil, err
		} else if null {
			vals = append(vals, nil)
			continue
		}
		v, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		raw := json.RawMessage(bytes.Clone(v))
		vals = append(vals, &raw)
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	if size >= 0 && len(vals) != size {
		return nil, fmt.Errorf("expected %d values, found %d", size, len(vals))
	}

	if nullable {
		v := nullableJsonRawMessageVector(vals)
		return &v, nil
	}
	v := make(jsonRawMessageVector, len(vals))
	for i, raw := range vals {
		if raw != nil {
			v[i] = *raw
		}
	}
	return &v, nil
}

// The parse functions are lenient in the same ways the json-iterator reader was: numbers may be
// quoted, integers may be written as floats, and strings may be numbers or booleans.

type signed interface {
	~int8 | ~int16 | ~int32 | ~int64
}

type unsigned interface {
	~uint8 | ~uint16 | ~uint32 | ~uint64
}

func parseInt[T signed](tok jsontext.Token) (T, error) {
	var n int64
	var err error
	switch tok.Kind() {
	case '0':
		n, err = tok.Int()
		if err != nil && errors.Is(err, strconv.ErrSyntax) { // a fraction or an exponent
			var f float64
			if f, err = tok.Float(); err == nil {
				if f < math.MinInt64 || f >= math.MaxInt64 {
					err = strconv.ErrRange
				}
				n = int64(f)
			}
		}
	case '"':
		n, err = strconv.ParseInt(tok.String(), 0, 64)
	default:
		return 0, fmt.Errorf("expected a number, found %v", tok.Kind())
	}
	if err != nil {
		return 0, err
	}
	if v := T(n); int64(v) == n {
		return v, nil
	}
	return 0, fmt.Errorf("%d overflows %T", n, T(0))
}

func parseUint[T unsigned](tok jsontext.Token) (T, error) {
	var n uint64
	var err error
	switch tok.Kind() {
	case '0':
		n, err = tok.Uint()
		if err != nil && errors.Is(err, strconv.ErrSyntax) { // a fraction, an exponent or a sign
			var f float64
			if f, err = tok.Float(); err == nil {
				if f < 0 || f >= math.MaxUint64 {
					err = strconv.ErrRange
				}
				n = uint64(f)
			}
		}
	case '"':
		n, err = strconv.ParseUint(tok.String(), 0, 64)
	default:
		return 0, fmt.Errorf("expected a number, found %v", tok.Kind())
	}
	if err != nil {
		return 0, err
	}
	if v := T(n); uint64(v) == n {
		return v, nil
	}
	return 0, fmt.Errorf("%d overflows %T", n, T(0))
}

func parseFloat[T ~float32 | ~float64](tok jsontext.Token) (T, error) {
	switch tok.Kind() {
	case '0':
		f, err := tok.Float()
		return T(f), err
	case '"':
		f, err := strconv.ParseFloat(tok.String(), 64)
		return T(f), err
	}
	return 0, fmt.Errorf("expected a number, found %v", tok.Kind())
}

func parseString(tok jsontext.Token) (string, error) {
	switch tok.Kind() {
	case '"':
		return tok.String(), nil
	case '0':
		f, err := tok.Float()
		return fmt.Sprint(f), err
	case 't', 'f':
		return strconv.FormatBool(tok.Bool()), nil
	}
	return "", fmt.Errorf("expected a string, found %v", tok.Kind())
}

func parseBool(tok jsontext.Token) (bool, error) {
	switch tok.Kind() {
	case 't', 'f':
		return tok.Bool(), nil
	}
	return false, fmt.Errorf("expected a boolean, found %v", tok.Kind())
}

// parseTime reads epoch milliseconds.
func parseTime(tok jsontext.Token) (time.Time, error) {
	ms, err := parseInt[int64](tok)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(ms/1e3, (ms%1e3)*1e6).UTC(), nil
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

// addSpecial records idx if v is NaN or infinite, which JSON cannot represent, and reports whether it did.
func addSpecial(f **fieldEntityLookup, v float64, idx int) bool {
	if !math.IsNaN(v) && !math.IsInf(v, 0) {
		return false
	}
	if *f == nil {
		*f = &fieldEntityLookup{}
	}
	switch {
	case math.IsNaN(v):
		(*f).NaN = append((*f).NaN, idx)
	case v > 0:
		(*f).Inf = append((*f).Inf, idx)
	default:
		(*f).NegInf = append((*f).NegInf, idx)
	}
	return true
}

//-----------------------------------------------------------------
// Writers
//-----------------------------------------------------------------

func writeDataFrame(enc *jsontext.Encoder, frame *Frame, includeSchema bool, includeData bool) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if includeSchema {
		if err := enc.WriteToken(jsontext.String(jsonKeySchema)); err != nil {
			return err
		}
		if err := writeDataFrameSchema(enc, frame); err != nil {
			return err
		}
	}
	if includeData {
		if err := enc.WriteToken(jsontext.String(jsonKeyData)); err != nil {
			return err
		}
		if err := writeDataFrameData(enc, frame); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

func writeDataFrameSchema(enc *jsontext.Encoder, frame *Frame) error {
	w := sdkjson.NewWriter(enc)
	w.BeginObject()

	if len(frame.Name) > 0 {
		w.Name("name")
		w.String(frame.Name)
	}
	if len(frame.RefID) > 0 {
		w.Name("refId")
		w.String(frame.RefID)
	}
	if frame.Meta != nil {
		w.Name("meta")
		w.Value(frame.Meta)
	}

	w.Name("fields")
	w.BeginArray()
	for _, f := range frame.Fields {
		w.BeginObject()
		if len(f.Name) > 0 {
			w.Name("name")
			w.String(f.Name)
		}

		ft := f.Type()
		if t, ok := getTypeScriptTypeString(ft); ok {
			w.Name("type")
			w.String(t)
		}

		w.Name("typeInfo")
		w.BeginObject()
		w.Name("frame")
		w.String(ft.NonNullableType().ItemTypeString())
		if ft.Nullable() {
			w.Name("nullable")
			w.Bool(true)
		}
		w.EndObject()

		if f.Labels != nil {
			w.Name("labels")
			w.Do(f.Labels.MarshalJSONTo)
		}
		if f.Config != nil {
			w.Name("config")
			w.Value(f.Config)
		}
		w.EndObject()
	}
	w.EndArray()

	w.EndObject()
	return w.Err()
}

func writeDataFrameData(enc *jsontext.Encoder, frame *Frame) error {
	if _, err := frame.RowLen(); err != nil {
		return err
	}

	w := sdkjson.NewWriter(enc)
	w.BeginObject()

	entities := make([]*fieldEntityLookup, len(frame.Fields))
	entityCount := 0
	nanos := make([][]int64, len(frame.Fields))
	nanoCount := 0

	w.Name("values")
	w.BeginArray()
	for fidx, f := range frame.Fields {
		w.Do(func(enc *jsontext.Encoder) error {
			ent, ns, err := writeVector(enc, f.vector)
			if ent != nil {
				entities[fidx] = ent
				entityCount++
			}
			if ns != nil {
				nanos[fidx] = ns
				nanoCount++
			}
			return err
		})
	}
	w.EndArray()

	if entityCount > 0 {
		w.Name("entities")
		w.Value(entities)
	}
	if nanoCount > 0 {
		w.Name("nanos")
		w.Value(nanos)
	}

	w.EndObject()
	return w.Err()
}

// writeVector writes a field's values. NaN and infinite floats are written as null and returned
// as entities; times are written as epoch milliseconds and any sub-millisecond part is returned.
//
// nolint:gocyclo
func writeVector(enc *jsontext.Encoder, vec vector) (*fieldEntityLookup, []int64, error) {
	switch v := vec.(type) {
	case *float64Vector:
		ent, err := writeFloats(enc, *v, writeFloat64)
		return ent, nil, err
	case *nullableFloat64Vector:
		ent, err := writeNullableFloats(enc, *v, writeFloat64)
		return ent, nil, err
	case *float32Vector:
		ent, err := writeFloats(enc, *v, writeFloat32)
		return ent, nil, err
	case *nullableFloat32Vector:
		ent, err := writeNullableFloats(enc, *v, writeFloat32)
		return ent, nil, err
	case *timeTimeVector:
		ns, err := writeTimes(enc, *v)
		return nil, ns, err
	case *nullableTimeTimeVector:
		ns, err := writeNullableTimes(enc, *v)
		return nil, ns, err
	case *stringVector:
		return nil, nil, writeValues(enc, *v, jsontext.String)
	case *nullableStringVector:
		return nil, nil, writeNullableValues(enc, *v, jsontext.String)
	case *boolVector:
		return nil, nil, writeValues(enc, *v, jsontext.Bool)
	case *nullableBoolVector:
		return nil, nil, writeNullableValues(enc, *v, jsontext.Bool)
	case *int64Vector:
		return nil, nil, writeValues(enc, *v, intToken[int64])
	case *nullableInt64Vector:
		return nil, nil, writeNullableValues(enc, *v, intToken[int64])
	case *int32Vector:
		return nil, nil, writeValues(enc, *v, intToken[int32])
	case *nullableInt32Vector:
		return nil, nil, writeNullableValues(enc, *v, intToken[int32])
	case *int16Vector:
		return nil, nil, writeValues(enc, *v, intToken[int16])
	case *nullableInt16Vector:
		return nil, nil, writeNullableValues(enc, *v, intToken[int16])
	case *int8Vector:
		return nil, nil, writeValues(enc, *v, intToken[int8])
	case *nullableInt8Vector:
		return nil, nil, writeNullableValues(enc, *v, intToken[int8])
	case *uint64Vector:
		return nil, nil, writeValues(enc, *v, uintToken[uint64])
	case *nullableUint64Vector:
		return nil, nil, writeNullableValues(enc, *v, uintToken[uint64])
	case *uint32Vector:
		return nil, nil, writeValues(enc, *v, uintToken[uint32])
	case *nullableUint32Vector:
		return nil, nil, writeNullableValues(enc, *v, uintToken[uint32])
	case *uint16Vector:
		return nil, nil, writeValues(enc, *v, uintToken[uint16])
	case *nullableUint16Vector:
		return nil, nil, writeNullableValues(enc, *v, uintToken[uint16])
	case *uint8Vector:
		return nil, nil, writeValues(enc, *v, uintToken[uint8])
	case *nullableUint8Vector:
		return nil, nil, writeNullableValues(enc, *v, uintToken[uint8])
	case *enumVector:
		return nil, nil, writeValues(enc, *v, uintToken[EnumItemIndex])
	case *nullableEnumVector:
		return nil, nil, writeNullableValues(enc, *v, uintToken[EnumItemIndex])
	case *jsonRawMessageVector:
		return nil, nil, writeRawValues(enc, len(*v), func(i int) (json.RawMessage, bool) { return (*v)[i], true })
	case *nullableJsonRawMessageVector:
		return nil, nil, writeRawValues(enc, len(*v), func(i int) (json.RawMessage, bool) {
			if p := (*v)[i]; p != nil {
				return *p, true
			}
			return nil, false
		})
	}

	// Not reached for the vector types in this package.
	w := sdkjson.NewWriter(enc)
	w.BeginArray()
	for i := range vec.Len() {
		if v, ok := vec.ConcreteAt(i); ok {
			w.Value(v)
		} else {
			w.Null()
		}
	}
	w.EndArray()
	return nil, nil, w.Err()
}

func intToken[T signed](v T) jsontext.Token               { return jsontext.Int(int64(v)) }
func uintToken[T unsigned](v T) jsontext.Token            { return jsontext.Uint(uint64(v)) }
func writeFloat64(enc *jsontext.Encoder, v float64) error { return enc.WriteToken(jsontext.Float(v)) }

// writeFloat32 formats with 32-bit precision, as encoding/json v1 does: jsontext.Float would
// write the float64 expansion (0.1 becomes 0.10000000149011612).
func writeFloat32(enc *jsontext.Encoder, v float32) error {
	var buf [32]byte
	return enc.WriteValue(appendFloat32(buf[:0], v))
}

func appendFloat32(b []byte, v float32) []byte {
	format := byte('f')
	if abs := math.Abs(float64(v)); abs != 0 && (float32(abs) < 1e-6 || float32(abs) >= 1e21) {
		format = 'e'
	}
	b = strconv.AppendFloat(b, float64(v), format, -1, 32)
	if format == 'e' {
		// clean up e-09 to e-9
		if n := len(b); n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
	}
	return b
}

func writeValues[T any](enc *jsontext.Encoder, vals []T, tok func(T) jsontext.Token) error {
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, v := range vals {
		if err := enc.WriteToken(tok(v)); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}

func writeNullableValues[T any](enc *jsontext.Encoder, vals []*T, tok func(T) jsontext.Token) error {
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, v := range vals {
		t := jsontext.Null
		if v != nil {
			t = tok(*v)
		}
		if err := enc.WriteToken(t); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}

func writeFloats[T ~float32 | ~float64](enc *jsontext.Encoder, vals []T, write func(*jsontext.Encoder, T) error) (*fieldEntityLookup, error) {
	var ent *fieldEntityLookup
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return nil, err
	}
	for i, v := range vals {
		var err error
		if addSpecial(&ent, float64(v), i) {
			err = enc.WriteToken(jsontext.Null)
		} else {
			err = write(enc, v)
		}
		if err != nil {
			return nil, err
		}
	}
	return ent, enc.WriteToken(jsontext.EndArray)
}

func writeNullableFloats[T ~float32 | ~float64](enc *jsontext.Encoder, vals []*T, write func(*jsontext.Encoder, T) error) (*fieldEntityLookup, error) {
	var ent *fieldEntityLookup
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return nil, err
	}
	for i, v := range vals {
		var err error
		if v == nil || addSpecial(&ent, float64(*v), i) {
			err = enc.WriteToken(jsontext.Null)
		} else {
			err = write(enc, *v)
		}
		if err != nil {
			return nil, err
		}
	}
	return ent, enc.WriteToken(jsontext.EndArray)
}

// writeTimes writes epoch milliseconds and returns the sub-millisecond offsets, or nil if there are none.
func writeTimes(enc *jsontext.Encoder, vals []time.Time) ([]int64, error) {
	var nanos []int64
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return nil, err
	}
	for i, t := range vals {
		if err := enc.WriteToken(jsontext.Int(t.UnixMilli())); err != nil {
			return nil, err
		}
		if ns := t.Sub(t.Truncate(time.Millisecond)).Nanoseconds(); ns != 0 {
			if nanos == nil {
				nanos = make([]int64, len(vals))
			}
			nanos[i] = ns
		}
	}
	return nanos, enc.WriteToken(jsontext.EndArray)
}

func writeNullableTimes(enc *jsontext.Encoder, vals []*time.Time) ([]int64, error) {
	var nanos []int64
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return nil, err
	}
	for i, t := range vals {
		if t == nil {
			if err := enc.WriteToken(jsontext.Null); err != nil {
				return nil, err
			}
			continue
		}
		if err := enc.WriteToken(jsontext.Int(t.UnixMilli())); err != nil {
			return nil, err
		}
		if ns := t.Sub(t.Truncate(time.Millisecond)).Nanoseconds(); ns != 0 {
			if nanos == nil {
				nanos = make([]int64, len(vals))
			}
			nanos[i] = ns
		}
	}
	return nanos, enc.WriteToken(jsontext.EndArray)
}

// writeRawValues writes JSON values as they are. Empty or invalid values are written as null.
func writeRawValues(enc *jsontext.Encoder, n int, at func(int) (json.RawMessage, bool)) error {
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for i := range n {
		v, ok := at(i)
		var err error
		if ok && v.IsValid() {
			err = enc.WriteValue(v)
		} else {
			err = enc.WriteToken(jsontext.Null)
		}
		if err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}

func writeDataFrames(enc *jsontext.Encoder, frames *Frames) error {
	if frames == nil || *frames == nil {
		return enc.WriteToken(jsontext.Null)
	}
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, frame := range *frames {
		var err error
		if frame == nil {
			err = enc.WriteToken(jsontext.Null)
		} else {
			err = writeDataFrame(enc, frame, true, true)
		}
		if err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}

//-----------------------------------------------------------------
// Arrow
//-----------------------------------------------------------------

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
	return sdkjson.Marshal(func(enc *jsontext.Encoder) error {
		w := sdkjson.NewWriter(enc)
		w.BeginObject()
		if include == IncludeAll || include == IncludeSchemaOnly {
			w.Name("schema")
			w.Do(func(enc *jsontext.Encoder) error { return writeArrowSchema(enc, record) })
		}
		if include == IncludeAll || include == IncludeDataOnly {
			w.Name("data")
			w.Do(func(enc *jsontext.Encoder) error { return writeArrowData(enc, record) })
		}
		w.EndObject()
		return w.Err()
	})
}

func writeArrowSchema(enc *jsontext.Encoder, record arrow.Record) error { //nolint:staticcheck // SA1019: Using deprecated Record type for backwards compatibility
	metaData := record.Schema().Metadata()
	w := sdkjson.NewWriter(enc)
	w.BeginObject()

	name, _ := getMDKey(metadataKeyName, metaData) // No need to check ok, zero value ("") is returned
	refID, _ := getMDKey(metadataKeyRefID, metaData)

	if len(name) > 0 {
		w.Name("name")
		w.String(name)
	}
	if len(refID) > 0 {
		w.Name("refId")
		w.String(refID)
	}
	if metaAsString, ok := getMDKey("meta", metaData); ok {
		w.Name("meta")
		w.Raw([]byte(metaAsString))
	}

	w.Name("fields")
	w.BeginArray()
	for _, f := range record.Schema().Fields() {
		w.BeginObject()
		if len(f.Name) > 0 {
			w.Name("name")
			w.String(f.Name)
		}

		tsType, ok := getMDKey(metadataKeyTSType, f.Metadata)
		ft := getFieldTypeForArrow(f.Type, tsType)
		if !ok {
			tsType, ok = getTypeScriptTypeString(ft)
		}
		if ok {
			w.Name("type")
			w.String(tsType)

			w.Name("typeInfo")
			w.BeginObject()
			w.Name("frame")
			w.String(ft.NonNullableType().ItemTypeString())
			if f.Nullable {
				w.Name("nullable")
				w.Bool(true)
			}
			w.EndObject()
		}

		if labels, ok := getMDKey("labels", f.Metadata); ok {
			w.Name("labels")
			w.Raw([]byte(labels))
		}
		if config, ok := getMDKey("config", f.Metadata); ok {
			w.Name("config")
			w.Raw([]byte(config))
		}
		w.EndObject()
	}
	w.EndArray()

	w.EndObject()
	return w.Err()
}

func writeArrowData(enc *jsontext.Encoder, record arrow.Record) error { //nolint:staticcheck // SA1019: Using deprecated Record type for backwards compatibility
	fieldCount := len(record.Schema().Fields())
	w := sdkjson.NewWriter(enc)
	w.BeginObject()

	entities := make([]*fieldEntityLookup, fieldCount)
	nanos := make([][]int64, fieldCount)
	var hasNano bool
	entityCount := 0

	w.Name("values")
	w.BeginArray()
	if err := w.Err(); err != nil {
		return err
	}
	for fidx := range fieldCount {
		col := record.Column(fidx)
		var ent *fieldEntityLookup
		var err error
		switch col.DataType().ID() {
		case arrow.TIMESTAMP:
			var ns []int64
			ns, err = writeArrowTimestamps(enc, array.NewTimestampData(col.Data()))
			if ns != nil {
				nanos[fidx] = ns
				hasNano = true
			}
		case arrow.UINT8:
			err = writeArrowValues(enc, array.NewUint8Data(col.Data()), uintToken[uint8])
		case arrow.UINT16:
			err = writeArrowValues(enc, array.NewUint16Data(col.Data()), uintToken[uint16])
		case arrow.UINT32:
			err = writeArrowValues(enc, array.NewUint32Data(col.Data()), uintToken[uint32])
		case arrow.UINT64:
			err = writeArrowValues(enc, array.NewUint64Data(col.Data()), uintToken[uint64])
		case arrow.INT8:
			err = writeArrowValues(enc, array.NewInt8Data(col.Data()), intToken[int8])
		case arrow.INT16:
			err = writeArrowValues(enc, array.NewInt16Data(col.Data()), intToken[int16])
		case arrow.INT32:
			err = writeArrowValues(enc, array.NewInt32Data(col.Data()), intToken[int32])
		case arrow.INT64:
			err = writeArrowValues(enc, array.NewInt64Data(col.Data()), intToken[int64])
		case arrow.FLOAT32:
			ent, err = writeArrowFloats(enc, array.NewFloat32Data(col.Data()), writeFloat32)
		case arrow.FLOAT64:
			ent, err = writeArrowFloats(enc, array.NewFloat64Data(col.Data()), writeFloat64)
		case arrow.STRING:
			err = writeArrowValues(enc, array.NewStringData(col.Data()), jsontext.String)
		case arrow.BOOL:
			err = writeArrowValues(enc, array.NewBooleanData(col.Data()), jsontext.Bool)
		case arrow.BINARY:
			v := array.NewBinaryData(col.Data())
			err = writeRawValues(enc, v.Len(), func(i int) (json.RawMessage, bool) {
				return v.Value(i), !v.IsNull(i)
			})
		default:
			return fmt.Errorf("unsupported arrow type %s for JSON", col.DataType().ID())
		}
		if err != nil {
			return err
		}
		if ent != nil {
			entities[fidx] = ent
			entityCount++
		}
	}
	w.EndArray()

	if entityCount > 0 {
		w.Name("entities")
		w.Value(entities)
	}
	if hasNano {
		w.Name("nanos")
		w.Value(nanos)
	}

	w.EndObject()
	return w.Err()
}

type arrowValues[T any] interface {
	Len() int
	IsNull(i int) bool
	Value(i int) T
}

func writeArrowValues[T any](enc *jsontext.Encoder, col arrowValues[T], tok func(T) jsontext.Token) error {
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for i := range col.Len() {
		t := jsontext.Null
		if !col.IsNull(i) {
			t = tok(col.Value(i))
		}
		if err := enc.WriteToken(t); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}

func writeArrowFloats[T ~float32 | ~float64](enc *jsontext.Encoder, col arrowValues[T], write func(*jsontext.Encoder, T) error) (*fieldEntityLookup, error) {
	var ent *fieldEntityLookup
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return nil, err
	}
	for i := range col.Len() {
		var err error
		if col.IsNull(i) {
			err = enc.WriteToken(jsontext.Null)
		} else if v := col.Value(i); addSpecial(&ent, float64(v), i) {
			err = enc.WriteToken(jsontext.Null)
		} else {
			err = write(enc, v)
		}
		if err != nil {
			return nil, err
		}
	}
	return ent, enc.WriteToken(jsontext.EndArray)
}

// writeArrowTimestamps assumes nanosecond timestamps.
func writeArrowTimestamps(enc *jsontext.Encoder, col *array.Timestamp) ([]int64, error) {
	var nanos []int64
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return nil, err
	}
	for i := range col.Len() {
		if col.IsNull(i) {
			if err := enc.WriteToken(jsontext.Null); err != nil {
				return nil, err
			}
			continue
		}
		ns := int64(col.Value(i))
		ms := ns / int64(time.Millisecond)
		if err := enc.WriteToken(jsontext.Int(ms)); err != nil {
			return nil, err
		}
		if offset := ns - ms*int64(time.Millisecond); offset != 0 {
			if nanos == nil {
				nanos = make([]int64, col.Len())
			}
			nanos[i] = offset
		}
	}
	return nanos, enc.WriteToken(jsontext.EndArray)
}
