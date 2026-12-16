package arrow

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/arrio"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/memory"

	"github.com/grafana/grafana-plugin-sdk-go/v4/data"
	"github.com/grafana/grafana-plugin-sdk-go/v4/data/internal/fieldvalues"
)

// keys added to arrow field metadata
const metadataKeyName = "name"     // standard property
const metadataKeyConfig = "config" // FieldConfig serialized as JSON
const metadataKeyLabels = "labels" // labels serialized as JSON
const metadataKeyTSType = "tstype" // typescript type
const metadataKeyRefID = "refId"   // added to the table metadata
const metadataKeyMeta = "meta"     // FrameMeta serialized as JSON, added to the table metadata

// MarshalFrame encodes f as an Arrow IPC file with one record batch.
// The returned slice has at most 12.5 percent spare capacity.
// All fields of a Frame must be of the same length or an error is returned.
func MarshalFrame(f *data.Frame) ([]byte, error) {
	var buf bytes.Buffer
	if err := marshalFrame(f, &buf); err != nil {
		return nil, err
	}
	return trimSlack(&buf), nil
}

// MarshalFrames encodes frames into a slice of []byte, one Arrow IPC file per Frame.
// Each returned slice has at most 12.5 percent spare capacity. If an error occurs [][]byte will be nil.
// See UnmarshalFrames for the inverse operation.
func MarshalFrames(frames data.Frames) ([][]byte, error) {
	bs := make([][]byte, len(frames))
	var buf bytes.Buffer
	for i, frame := range frames {
		if frame == nil {
			return nil, errors.New("frame can not be nil")
		}
		buf.Reset()
		if err := marshalFrame(frame, &buf); err != nil {
			return nil, err
		}
		if buf.Len() >= scratchReuseLimit {
			bs[i] = trimSlack(&buf)
			buf = bytes.Buffer{}
			continue
		}
		bs[i] = exactSizeCopy(buf.Bytes())
	}
	return bs, nil
}

// UnmarshalFrame decodes an Arrow IPC file into a Frame.
// The returned Frame does not retain b.
func UnmarshalFrame(b []byte) (*data.Frame, error) {
	fR, err := ipc.NewMappedFileReader(b)
	if err != nil {
		return nil, err
	}
	defer func() { _ = fR.Close() }()

	schema := fR.Schema()
	frame := &data.Frame{}
	if err := populateFrameFromSchema(schema, frame); err != nil {
		return nil, err
	}

	if err := initializeFrameFields(schema, frame); err != nil {
		return nil, err
	}

	if err = populateFrameFields(fR, frame); err != nil {
		return nil, err
	}

	return frame, nil
}

// UnmarshalFrames decodes a slice of Arrow encoded frames to Frames ([]*Frame) by calling
// UnmarshalFrame on each encoded frame.
// If an error occurs Frames will be nil.
// See MarshalFrames for the inverse operation.
func UnmarshalFrames(bFrames [][]byte) (data.Frames, error) {
	frames := make(data.Frames, len(bFrames))
	var err error
	for i, encodedFrame := range bFrames {
		frames[i], err = UnmarshalFrame(encodedFrame)
		if err != nil {
			return nil, err
		}
	}
	return frames, nil
}

// FrameFromRecord converts an Arrow record batch into a Frame.
func FrameFromRecord(record arrow.RecordBatch) (*data.Frame, error) {
	schema := record.Schema()
	frame := &data.Frame{}
	if err := populateFrameFromSchema(schema, frame); err != nil {
		return nil, err
	}

	if err := initializeFrameFields(schema, frame); err != nil {
		return nil, err
	}

	if err := populateFrameFieldsFromRecord(record, frame); err != nil {
		return nil, err
	}
	return frame, nil
}

// FrameToTable creates a new arrow.Table from a data frame
// To release the allocated memory be sure to call:
//
//	defer table.Release()
func FrameToTable(f *data.Frame) (arrow.Table, error) {
	if _, err := f.RowLen(); err != nil {
		return nil, err
	}

	arrowFields, err := buildArrowFields(f)
	if err != nil {
		return nil, err
	}

	schema, err := buildArrowSchema(f, arrowFields)
	if err != nil {
		return nil, err
	}

	arrays, err := buildArrowArrays(f, memory.DefaultAllocator)
	if err != nil {
		return nil, err
	}
	columns := make([]arrow.Column, len(arrays))
	for i, arr := range arrays {
		columns[i] = arrow.NewColumnFromArr(arrowFields[i], arr)
		arr.Release()
	}

	// Create a table from the schema and columns.
	table := array.NewTable(schema, columns, -1)
	for i := range columns {
		columns[i].Release()
	}
	return table, nil
}

// marshalFrame writes f to w as an Arrow IPC file with one record batch.
func marshalFrame(f *data.Frame, w *bytes.Buffer) error {
	rec, err := frameToRecord(f, memory.DefaultAllocator)
	if err != nil {
		return err
	}
	defer rec.Release()

	w.Grow(recordBodySize(rec))

	fw, err := ipc.NewFileWriter(w, ipc.WithSchema(rec.Schema()))
	if err != nil {
		return err
	}
	// A frame with no rows is encoded as schema and footer only, without a record batch.
	if rec.NumRows() > 0 {
		if err := fw.Write(rec); err != nil {
			return err
		}
	}
	return fw.Close()
}

// recordBodySize is the size of the buffers the record batch holds, a lower bound of its encoded size.
func recordBodySize(rec arrow.RecordBatch) int {
	size := 0
	for _, col := range rec.Columns() {
		for _, b := range col.Data().Buffers() {
			if b != nil {
				size += b.Len()
			}
		}
	}
	return size
}

func frameToRecord(f *data.Frame, mem memory.Allocator) (arrow.RecordBatch, error) {
	rows, err := f.RowLen()
	if err != nil {
		return nil, err
	}

	arrowFields, err := buildArrowFields(f)
	if err != nil {
		return nil, err
	}

	schema, err := buildArrowSchema(f, arrowFields)
	if err != nil {
		return nil, err
	}

	arrays, err := buildArrowArrays(f, mem)
	if err != nil {
		return nil, err
	}
	rec := array.NewRecordBatch(schema, arrays, int64(rows))
	for _, arr := range arrays {
		arr.Release()
	}
	return rec, nil
}

// buildArrowFields builds Arrow field definitions from a Frame.
func buildArrowFields(f *data.Frame) ([]arrow.Field, error) {
	arrowFields := make([]arrow.Field, len(f.Fields))

	for i, field := range f.Fields {
		t, nullable, err := fieldToArrow(field)
		if err != nil {
			return nil, err
		}
		tstype, _ := getTypeScriptTypeString(field.Type())
		fieldMeta := map[string]string{
			metadataKeyTSType: tstype,
		}

		if field.Labels != nil {
			if fieldMeta[metadataKeyLabels], err = toJSONString(field.Labels); err != nil {
				return nil, err
			}
		}

		if field.Config != nil {
			str, err := toJSONString(field.Config)
			if err != nil {
				return nil, err
			}
			fieldMeta[metadataKeyConfig] = str
		}

		arrowFields[i] = arrow.Field{
			Name:     field.Name,
			Type:     t,
			Metadata: arrow.MetadataFrom(fieldMeta),
			Nullable: nullable,
		}
	}

	return arrowFields, nil
}

// buildArrowArrays builds one Arrow array per field. The caller releases the returned arrays.
// nolint:gocyclo
func buildArrowArrays(f *data.Frame, pool memory.Allocator) ([]arrow.Array, error) {
	arrays := make([]arrow.Array, len(f.Fields))

	for fieldIdx, field := range f.Fields {
		switch v := fieldvalues.Slice(field).(type) {
		case *[]int8:
			arrays[fieldIdx] = buildInt8Array(pool, v)
		case *[]*int8:
			arrays[fieldIdx] = buildNullableInt8Array(pool, v)

		case *[]int16:
			arrays[fieldIdx] = buildInt16Array(pool, v)
		case *[]*int16:
			arrays[fieldIdx] = buildNullableInt16Array(pool, v)

		case *[]int32:
			arrays[fieldIdx] = buildInt32Array(pool, v)
		case *[]*int32:
			arrays[fieldIdx] = buildNullableInt32Array(pool, v)

		case *[]int64:
			arrays[fieldIdx] = buildInt64Array(pool, v)
		case *[]*int64:
			arrays[fieldIdx] = buildNullableInt64Array(pool, v)

		case *[]uint8:
			arrays[fieldIdx] = buildUInt8Array(pool, v)
		case *[]*uint8:
			arrays[fieldIdx] = buildNullableUInt8Array(pool, v)

		case *[]uint16:
			arrays[fieldIdx] = buildUInt16Array(pool, v)
		case *[]*uint16:
			arrays[fieldIdx] = buildNullableUInt16Array(pool, v)

		case *[]uint32:
			arrays[fieldIdx] = buildUInt32Array(pool, v)
		case *[]*uint32:
			arrays[fieldIdx] = buildNullableUInt32Array(pool, v)

		case *[]uint64:
			arrays[fieldIdx] = buildUInt64Array(pool, v)
		case *[]*uint64:
			arrays[fieldIdx] = buildNullableUInt64Array(pool, v)

		case *[]string:
			arrays[fieldIdx] = buildStringArray(pool, v)
		case *[]*string:
			arrays[fieldIdx] = buildNullableStringArray(pool, v)

		case *[]float32:
			arrays[fieldIdx] = buildFloat32Array(pool, v)
		case *[]*float32:
			arrays[fieldIdx] = buildNullableFloat32Array(pool, v)

		case *[]float64:
			arrays[fieldIdx] = buildFloat64Array(pool, v)
		case *[]*float64:
			arrays[fieldIdx] = buildNullableFloat64Array(pool, v)

		case *[]bool:
			arrays[fieldIdx] = buildBoolArray(pool, v)
		case *[]*bool:
			arrays[fieldIdx] = buildNullableBoolArray(pool, v)

		case *[]time.Time:
			arrays[fieldIdx] = buildTimeArray(pool, v)
		case *[]*time.Time:
			arrays[fieldIdx] = buildNullableTimeArray(pool, v)

		case *[]jsonv1.RawMessage:
			arrays[fieldIdx] = buildJSONArray(pool, v)
		case *[]*jsonv1.RawMessage:
			arrays[fieldIdx] = buildNullableJSONArray(pool, v)

		case *[]data.EnumItemIndex:
			arrays[fieldIdx] = buildEnumArray(pool, v)
		case *[]*data.EnumItemIndex:
			arrays[fieldIdx] = buildNullableEnumArray(pool, v)

		default:
			for _, arr := range arrays[:fieldIdx] {
				arr.Release()
			}
			return nil, fmt.Errorf("unsupported field type for conversion to arrow: %s", field.Type())
		}
	}
	return arrays, nil
}

// buildArrowSchema builds an Arrow schema for a Frame.
func buildArrowSchema(f *data.Frame, fs []arrow.Field) (*arrow.Schema, error) {
	tableMetaMap := map[string]string{
		metadataKeyName:  f.Name,
		metadataKeyRefID: f.RefID,
	}
	if f.Meta != nil {
		str, err := toJSONString(f.Meta)
		if err != nil {
			return nil, err
		}
		tableMetaMap[metadataKeyMeta] = str
	}
	tableMeta := arrow.MetadataFrom(tableMetaMap)

	return arrow.NewSchema(fs, &tableMeta), nil
}

// fieldToArrow returns the Arrow type of the field's values and whether the field is nullable.
// nolint:gocyclo
func fieldToArrow(f *data.Field) (arrow.DataType, bool, error) {
	ft := f.Type()
	if ft == data.FieldTypeUnknown {
		return nil, false, fmt.Errorf("unsupported type for conversion to arrow: %s", ft)
	}
	var t arrow.DataType
	switch ft.NonNullableType() {
	case data.FieldTypeString:
		t = &arrow.StringType{}
	case data.FieldTypeInt8:
		t = &arrow.Int8Type{}
	case data.FieldTypeInt16:
		t = &arrow.Int16Type{}
	case data.FieldTypeInt32:
		t = &arrow.Int32Type{}
	case data.FieldTypeInt64:
		t = &arrow.Int64Type{}
	case data.FieldTypeUint8:
		t = &arrow.Uint8Type{}
	case data.FieldTypeUint16, data.FieldTypeEnum:
		t = &arrow.Uint16Type{}
	case data.FieldTypeUint32:
		t = &arrow.Uint32Type{}
	case data.FieldTypeUint64:
		t = &arrow.Uint64Type{}
	case data.FieldTypeFloat32:
		t = &arrow.Float32Type{}
	case data.FieldTypeFloat64:
		t = &arrow.Float64Type{}
	case data.FieldTypeBool:
		t = &arrow.BooleanType{}
	case data.FieldTypeTime:
		t = &arrow.TimestampType{Unit: arrow.Nanosecond}
	case data.FieldTypeJSON:
		t = &arrow.BinaryType{}
	default:
		return nil, false, fmt.Errorf("unsupported type for conversion to arrow: %s", ft)
	}
	return t, ft.Nullable(), nil
}

func getMDKey(key string, metaData arrow.Metadata) (string, bool) {
	idx := metaData.FindKey(key)
	if idx < 0 {
		return "", false
	}
	return metaData.Values()[idx], true
}

func initializeFrameFields(schema *arrow.Schema, frame *data.Frame) error {
	for _, field := range schema.Fields() {
		ft, err := fieldTypeFromArrow(field)
		if err != nil {
			return err
		}
		sdkField := data.NewFieldFromFieldType(ft, 0)
		sdkField.Name = field.Name
		if labelsAsString, ok := getMDKey(metadataKeyLabels, field.Metadata); ok {
			if err := json.Unmarshal([]byte(labelsAsString), &sdkField.Labels, jsonv1.DefaultOptionsV1()); err != nil {
				return err
			}
		}
		if configAsString, ok := getMDKey(metadataKeyConfig, field.Metadata); ok {
			// make sure that Config is not nil, otherwise create a new one
			if sdkField.Config == nil {
				sdkField.Config = &data.FieldConfig{}
			}
			if err := json.Unmarshal([]byte(configAsString), sdkField.Config, jsonv1.DefaultOptionsV1()); err != nil {
				return err
			}
		}

		frame.Fields = append(frame.Fields, sdkField)
	}
	return nil
}

// fieldTypeFromArrow returns the field type for an Arrow field.
// nolint:gocyclo
func fieldTypeFromArrow(field arrow.Field) (data.FieldType, error) {
	var ft data.FieldType
	switch field.Type.ID() {
	case arrow.STRING, arrow.STRING_VIEW:
		ft = data.FieldTypeString
	case arrow.INT8:
		ft = data.FieldTypeInt8
	case arrow.INT16:
		ft = data.FieldTypeInt16
	case arrow.INT32:
		ft = data.FieldTypeInt32
	case arrow.INT64:
		ft = data.FieldTypeInt64
	case arrow.UINT8:
		ft = data.FieldTypeUint8
	case arrow.UINT16:
		ft = data.FieldTypeUint16
		if tstype, ok := getMDKey(metadataKeyTSType, field.Metadata); ok && tstype == simpleTypeEnum {
			ft = data.FieldTypeEnum
		}
	case arrow.UINT32:
		ft = data.FieldTypeUint32
	case arrow.UINT64:
		ft = data.FieldTypeUint64
	case arrow.FLOAT32:
		ft = data.FieldTypeFloat32
	case arrow.FLOAT64:
		ft = data.FieldTypeFloat64
	case arrow.BOOL:
		ft = data.FieldTypeBool
	case arrow.TIMESTAMP:
		ft = data.FieldTypeTime
	case arrow.BINARY:
		ft = data.FieldTypeJSON
	default:
		return data.FieldTypeUnknown, fmt.Errorf("unsupported conversion from arrow to sdk type for arrow type %v", field.Type.ID().String())
	}
	if field.Nullable {
		ft = ft.NullableType()
	}
	return ft, nil
}

func populateFrameFieldsFromRecord(record arrow.RecordBatch, frame *data.Frame) error {
	frame.SetRowCapacity(int(record.NumRows()))
	for i := 0; i < len(frame.Fields); i++ {
		col := record.Column(i)
		if err := parseColumn(col, frame.Fields[i]); err != nil {
			return err
		}
	}
	return nil
}

func populateFrameFields(fR arrio.Reader, frame *data.Frame) error {
	for {
		record, err := fR.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}

		if err = populateFrameFieldsFromRecord(record, frame); err != nil {
			return err
		}
	}
	return nil
}

// parseColumn appends the values of col to field.
// nolint:gocyclo
func parseColumn(col arrow.Array, field *data.Field) error {
	nullable := field.Nullable()
	switch col.DataType().ID() {
	case arrow.STRING:
		v := array.NewStringData(col.Data())
		defer v.Release()
		appendStrings(field, v, nullable)
	case arrow.STRING_VIEW:
		v := array.NewStringViewData(col.Data())
		defer v.Release()
		for rIdx := 0; rIdx < col.Len(); rIdx++ {
			if nullable {
				if v.IsNull(rIdx) {
					var ns *string
					field.Append(ns)
					continue
				}
				rv := strings.Clone(v.Value(rIdx))
				field.Append(&rv)
				continue
			}
			field.Append(strings.Clone(v.Value(rIdx)))
		}
	case arrow.INT8:
		v := array.NewInt8Data(col.Data())
		defer v.Release()
		if vec, ok := fieldvalues.Slice(field).(*[]int8); ok {
			*vec = append(*vec, v.Int8Values()...)
			break
		}
		for rIdx := 0; rIdx < col.Len(); rIdx++ {
			if v.IsNull(rIdx) {
				var ns *int8
				field.Append(ns)
				continue
			}
			rv := v.Value(rIdx)
			field.Append(&rv)
		}
	case arrow.INT16:
		v := array.NewInt16Data(col.Data())
		defer v.Release()
		if vec, ok := fieldvalues.Slice(field).(*[]int16); ok {
			*vec = append(*vec, v.Int16Values()...)
			break
		}
		for rIdx := 0; rIdx < col.Len(); rIdx++ {
			if v.IsNull(rIdx) {
				var ns *int16
				field.Append(ns)
				continue
			}
			rv := v.Value(rIdx)
			field.Append(&rv)
		}
	case arrow.INT32:
		v := array.NewInt32Data(col.Data())
		defer v.Release()
		if vec, ok := fieldvalues.Slice(field).(*[]int32); ok {
			*vec = append(*vec, v.Int32Values()...)
			break
		}
		for rIdx := 0; rIdx < col.Len(); rIdx++ {
			if v.IsNull(rIdx) {
				var ns *int32
				field.Append(ns)
				continue
			}
			rv := v.Value(rIdx)
			field.Append(&rv)
		}
	case arrow.INT64:
		v := array.NewInt64Data(col.Data())
		defer v.Release()
		if vec, ok := fieldvalues.Slice(field).(*[]int64); ok {
			*vec = append(*vec, v.Int64Values()...)
			break
		}
		for rIdx := 0; rIdx < col.Len(); rIdx++ {
			if v.IsNull(rIdx) {
				var ns *int64
				field.Append(ns)
				continue
			}
			rv := v.Value(rIdx)
			field.Append(&rv)
		}
	case arrow.UINT8:
		v := array.NewUint8Data(col.Data())
		defer v.Release()
		if vec, ok := fieldvalues.Slice(field).(*[]uint8); ok {
			*vec = append(*vec, v.Uint8Values()...)
			break
		}
		for rIdx := 0; rIdx < col.Len(); rIdx++ {
			if v.IsNull(rIdx) {
				var ns *uint8
				field.Append(ns)
				continue
			}
			rv := v.Value(rIdx)
			field.Append(&rv)
		}
	case arrow.UINT32:
		v := array.NewUint32Data(col.Data())
		defer v.Release()
		if vec, ok := fieldvalues.Slice(field).(*[]uint32); ok {
			*vec = append(*vec, v.Uint32Values()...)
			break
		}
		for rIdx := 0; rIdx < col.Len(); rIdx++ {
			if v.IsNull(rIdx) {
				var ns *uint32
				field.Append(ns)
				continue
			}
			rv := v.Value(rIdx)
			field.Append(&rv)
		}
	case arrow.UINT64:
		v := array.NewUint64Data(col.Data())
		defer v.Release()
		if vec, ok := fieldvalues.Slice(field).(*[]uint64); ok {
			*vec = append(*vec, v.Uint64Values()...)
			break
		}
		for rIdx := 0; rIdx < col.Len(); rIdx++ {
			if v.IsNull(rIdx) {
				var ns *uint64
				field.Append(ns)
				continue
			}
			rv := v.Value(rIdx)
			field.Append(&rv)
		}
	case arrow.UINT16:
		v := array.NewUint16Data(col.Data())
		defer v.Release()
		switch vec := fieldvalues.Slice(field).(type) {
		case *[]uint16:
			*vec = append(*vec, v.Uint16Values()...)
		case *[]data.EnumItemIndex:
			for rIdx := 0; rIdx < col.Len(); rIdx++ {
				*vec = append(*vec, data.EnumItemIndex(v.Value(rIdx)))
			}
		case *[]*data.EnumItemIndex:
			for rIdx := 0; rIdx < col.Len(); rIdx++ {
				if v.IsNull(rIdx) {
					*vec = append(*vec, nil)
					continue
				}
				rv := data.EnumItemIndex(v.Value(rIdx))
				*vec = append(*vec, &rv)
			}
		default:
			for rIdx := 0; rIdx < col.Len(); rIdx++ {
				if v.IsNull(rIdx) {
					var ns *uint16
					field.Append(ns)
					continue
				}
				rv := v.Value(rIdx)
				field.Append(&rv)
			}
		}
	case arrow.FLOAT32:
		v := array.NewFloat32Data(col.Data())
		defer v.Release()
		if vec, ok := fieldvalues.Slice(field).(*[]float32); ok {
			*vec = append(*vec, v.Float32Values()...)
			break
		}
		for vIdx, f := range v.Float32Values() {
			if v.IsNull(vIdx) {
				var nf *float32
				field.Append(nf)
				continue
			}
			vF := f
			field.Append(&vF)
		}
	case arrow.FLOAT64:
		v := array.NewFloat64Data(col.Data())
		defer v.Release()
		if vec, ok := fieldvalues.Slice(field).(*[]float64); ok {
			*vec = append(*vec, v.Float64Values()...)
			break
		}
		for vIdx, f := range v.Float64Values() {
			if v.IsNull(vIdx) {
				var nf *float64
				field.Append(nf)
				continue
			}
			vF := f
			field.Append(&vF)
		}
	case arrow.BOOL:
		v := array.NewBooleanData(col.Data())
		defer v.Release()
		if vec, ok := fieldvalues.Slice(field).(*[]bool); ok {
			for sIdx := 0; sIdx < col.Len(); sIdx++ {
				*vec = append(*vec, v.Value(sIdx))
			}
			break
		}
		for sIdx := 0; sIdx < col.Len(); sIdx++ {
			if v.IsNull(sIdx) {
				var ns *bool
				field.Append(ns)
				continue
			}
			vB := v.Value(sIdx)
			field.Append(&vB)
		}
	case arrow.TIMESTAMP:
		v := array.NewTimestampData(col.Data())
		defer v.Release()
		return appendTimestamps(field, v)
	case arrow.BINARY:
		v := array.NewBinaryData(col.Data())
		defer v.Release()
		if v.Len() == 0 {
			break
		}
		values := bytes.Clone(v.ValueBytes())
		offsets := v.ValueOffsets()
		for sIdx := 0; sIdx < v.Len(); sIdx++ {
			if nullable && v.IsNull(sIdx) {
				var nb *jsonv1.RawMessage
				field.Append(nb)
				continue
			}
			start, end := offsets[sIdx]-offsets[0], offsets[sIdx+1]-offsets[0]
			r := jsonv1.RawMessage(values[start:end:end])
			if nullable {
				field.Append(&r)
				continue
			}
			field.Append(r)
		}
	default:
		return fmt.Errorf("unsupported arrow type %s for conversion", col.DataType().ID())
	}

	return nil
}

// appendTimestamps appends the timestamps of v to field, in the unit of the column.
func appendTimestamps(field *data.Field, v *array.Timestamp) error {
	unit := v.DataType().(*arrow.TimestampType).Unit
	var toTime func(int64) time.Time
	switch unit {
	case arrow.Second:
		toTime = func(s int64) time.Time { return time.Unix(s, 0) }
	case arrow.Millisecond:
		toTime = time.UnixMilli
	case arrow.Microsecond:
		toTime = time.UnixMicro
	case arrow.Nanosecond:
		toTime = func(ns int64) time.Time { return time.Unix(0, ns) }
	default:
		return fmt.Errorf("unsupported timestamp unit %v", unit)
	}
	if vec, ok := fieldvalues.Slice(field).(*[]time.Time); ok {
		for _, ts := range v.TimestampValues() {
			if err := checkTimestamp(int64(ts), unit); err != nil {
				return err
			}
			*vec = append(*vec, toTime(int64(ts)))
		}
		return nil
	}
	for vIdx, ts := range v.TimestampValues() {
		if v.IsNull(vIdx) {
			var nt *time.Time
			field.Append(nt)
			continue
		}
		if err := checkTimestamp(int64(ts), unit); err != nil {
			return err
		}
		t := toTime(int64(ts))
		field.Append(&t)
	}
	return nil
}

// checkTimestamp rejects timestamps in seconds that do not fit in milliseconds, the unit of
// times in the JSON encoding of frames.
func checkTimestamp(value int64, unit arrow.TimeUnit) error {
	if unit == arrow.Second && (value > math.MaxInt64/1000 || value < math.MinInt64/1000) {
		return fmt.Errorf("timestamp %d seconds overflows milliseconds", value)
	}
	return nil
}

// appendStrings copies the column's bytes once so the decoded strings do not alias the input.
func appendStrings(field *data.Field, v *array.String, nullable bool) {
	n := v.Len()
	if n == 0 {
		return
	}
	values := string(v.ValueBytes())
	offsets := v.ValueOffsets()
	value := func(r int) string { return values[offsets[r]-offsets[0] : offsets[r+1]-offsets[0]] }
	if sv, ok := fieldvalues.Slice(field).(*[]string); ok {
		for r := range n {
			*sv = append(*sv, value(r))
		}
		return
	}
	for r := range n {
		if nullable && v.IsNull(r) {
			var ns *string
			field.Append(ns)
			continue
		}
		s := value(r)
		if nullable {
			field.Append(&s)
			continue
		}
		field.Append(s)
	}
}

func populateFrameFromSchema(schema *arrow.Schema, frame *data.Frame) error {
	metaData := schema.Metadata()
	frame.Name, _ = getMDKey(metadataKeyName, metaData) // No need to check ok, zero value ("") is returned
	frame.RefID, _ = getMDKey(metadataKeyRefID, metaData)

	var err error
	if metaAsString, ok := getMDKey(metadataKeyMeta, metaData); ok {
		frame.Meta, err = data.FrameMetaFromJSON(metaAsString)
	}

	return err
}

// toJSONString calls json.Marshal on val and returns it as a string. An
// error is returned if json.Marshal errors.
func toJSONString(val any) (string, error) {
	b, err := json.Marshal(val, jsonv1.DefaultOptionsV1())
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// scratchReuseLimit is the encoded size from which MarshalFrames hands the buffer to the caller instead of copying it.
const scratchReuseLimit = 256 << 10

// trimSlack returns the bytes of a buffer the caller no longer uses. It copies only when the
// unused capacity is large, so a large frame is not held twice.
func trimSlack(buf *bytes.Buffer) []byte {
	b := buf.Bytes()
	if cap(b)-len(b) <= len(b)/8 {
		return b
	}
	return exactSizeCopy(b)
}

func exactSizeCopy(b []byte) []byte {
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

const simpleTypeString = "string"
const simpleTypeNumber = "number"
const simpleTypeBool = "boolean"
const simpleTypeTime = "time"
const simpleTypeEnum = "enum"
const simpleTypeOther = "other"

// getTypeScriptTypeString returns the type name that is used in javascript. It matches the
// "type" of a field in the JSON encoding of package data.
func getTypeScriptTypeString(t data.FieldType) (string, bool) {
	if t.Time() {
		return simpleTypeTime, true
	}
	if t.Numeric() {
		return simpleTypeNumber, true
	}
	if t == data.FieldTypeUnknown {
		return "", false
	}
	switch t.NonNullableType() {
	case data.FieldTypeBool:
		return simpleTypeBool, true
	case data.FieldTypeString:
		return simpleTypeString, true
	case data.FieldTypeEnum:
		return simpleTypeEnum, true
	case data.FieldTypeJSON:
		return simpleTypeOther, true
	}
	return "", false
}
