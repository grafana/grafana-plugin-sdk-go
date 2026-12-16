package arrow

import (
	"encoding/json"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

func buildStringArray(pool memory.Allocator, vec *[]string) arrow.Array {
	builder := array.NewStringBuilder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableStringArray(pool memory.Allocator, vec *[]*string) arrow.Array {
	builder := array.NewStringBuilder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildInt8Array(pool memory.Allocator, vec *[]int8) arrow.Array {
	builder := array.NewInt8Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableInt8Array(pool memory.Allocator, vec *[]*int8) arrow.Array {
	builder := array.NewInt8Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildInt16Array(pool memory.Allocator, vec *[]int16) arrow.Array {
	builder := array.NewInt16Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableInt16Array(pool memory.Allocator, vec *[]*int16) arrow.Array {
	builder := array.NewInt16Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildInt32Array(pool memory.Allocator, vec *[]int32) arrow.Array {
	builder := array.NewInt32Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableInt32Array(pool memory.Allocator, vec *[]*int32) arrow.Array {
	builder := array.NewInt32Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildInt64Array(pool memory.Allocator, vec *[]int64) arrow.Array {
	builder := array.NewInt64Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableInt64Array(pool memory.Allocator, vec *[]*int64) arrow.Array {
	builder := array.NewInt64Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildUInt8Array(pool memory.Allocator, vec *[]uint8) arrow.Array {
	builder := array.NewUint8Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableUInt8Array(pool memory.Allocator, vec *[]*uint8) arrow.Array {
	builder := array.NewUint8Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildUInt16Array(pool memory.Allocator, vec *[]uint16) arrow.Array {
	builder := array.NewUint16Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableUInt16Array(pool memory.Allocator, vec *[]*uint16) arrow.Array {
	builder := array.NewUint16Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildUInt32Array(pool memory.Allocator, vec *[]uint32) arrow.Array {
	builder := array.NewUint32Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableUInt32Array(pool memory.Allocator, vec *[]*uint32) arrow.Array {
	builder := array.NewUint32Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildUInt64Array(pool memory.Allocator, vec *[]uint64) arrow.Array {
	builder := array.NewUint64Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableUInt64Array(pool memory.Allocator, vec *[]*uint64) arrow.Array {
	builder := array.NewUint64Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildFloat32Array(pool memory.Allocator, vec *[]float32) arrow.Array {
	builder := array.NewFloat32Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableFloat32Array(pool memory.Allocator, vec *[]*float32) arrow.Array {
	builder := array.NewFloat32Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildFloat64Array(pool memory.Allocator, vec *[]float64) arrow.Array {
	builder := array.NewFloat64Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableFloat64Array(pool memory.Allocator, vec *[]*float64) arrow.Array {
	builder := array.NewFloat64Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildBoolArray(pool memory.Allocator, vec *[]bool) arrow.Array {
	builder := array.NewBooleanBuilder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableBoolArray(pool memory.Allocator, vec *[]*bool) arrow.Array {
	builder := array.NewBooleanBuilder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildTimeArray(pool memory.Allocator, vec *[]time.Time) arrow.Array {
	builder := array.NewTimestampBuilder(pool, &arrow.TimestampType{
		Unit: arrow.Nanosecond,
	})
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(arrow.Timestamp((v).UnixNano()))
	}

	return builder.NewTimestampArray()
}

func buildNullableTimeArray(pool memory.Allocator, vec *[]*time.Time) arrow.Array {
	builder := array.NewTimestampBuilder(pool, &arrow.TimestampType{
		Unit: arrow.Nanosecond,
	})
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(arrow.Timestamp(v.UnixNano()))
	}

	return builder.NewArray()
}

func buildJSONArray(pool memory.Allocator, vec *[]json.RawMessage) arrow.Array {
	builder := array.NewBinaryBuilder(pool, &arrow.BinaryType{})
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(v)
	}

	return builder.NewArray()
}

func buildNullableJSONArray(pool memory.Allocator, vec *[]*json.RawMessage) arrow.Array {
	builder := array.NewBinaryBuilder(pool, &arrow.BinaryType{})
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append(*v)
	}

	return builder.NewArray()
}

func buildNullableEnumArray(pool memory.Allocator, vec *[]*data.EnumItemIndex) arrow.Array {
	builder := array.NewUint16Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		if v == nil {
			builder.AppendNull()
			continue
		}
		builder.Append((uint16)(*v))
	}

	return builder.NewArray()
}

func buildEnumArray(pool memory.Allocator, vec *[]data.EnumItemIndex) arrow.Array {
	builder := array.NewUint16Builder(pool)
	builder.Reserve(len(*vec))
	defer builder.Release()

	for _, v := range *vec {
		builder.Append(uint16(v))
	}

	return builder.NewArray()
}
