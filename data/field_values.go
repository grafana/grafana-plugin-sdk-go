package data

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data/internal/fieldvalues"
)

func init() { //nolint:gochecknoinits // gives data/arrow the field slices without exporting the vector types
	fieldvalues.Slice = func(field any) any { return vectorSlice(field.(*Field).vector) }
}

// vectorSlice returns a pointer to the slice of v, with the slice type instead of the vector
// type, for example *[]int8 for an *int8Vector. See fieldvalues.Slice.
//
//nolint:gocyclo
func vectorSlice(v vector) any {
	switch v := v.(type) {
	case *int8Vector:
		return (*[]int8)(v)
	case *nullableInt8Vector:
		return (*[]*int8)(v)
	case *int16Vector:
		return (*[]int16)(v)
	case *nullableInt16Vector:
		return (*[]*int16)(v)
	case *int32Vector:
		return (*[]int32)(v)
	case *nullableInt32Vector:
		return (*[]*int32)(v)
	case *int64Vector:
		return (*[]int64)(v)
	case *nullableInt64Vector:
		return (*[]*int64)(v)
	case *uint8Vector:
		return (*[]uint8)(v)
	case *nullableUint8Vector:
		return (*[]*uint8)(v)
	case *uint16Vector:
		return (*[]uint16)(v)
	case *nullableUint16Vector:
		return (*[]*uint16)(v)
	case *uint32Vector:
		return (*[]uint32)(v)
	case *nullableUint32Vector:
		return (*[]*uint32)(v)
	case *uint64Vector:
		return (*[]uint64)(v)
	case *nullableUint64Vector:
		return (*[]*uint64)(v)
	case *float32Vector:
		return (*[]float32)(v)
	case *nullableFloat32Vector:
		return (*[]*float32)(v)
	case *float64Vector:
		return (*[]float64)(v)
	case *nullableFloat64Vector:
		return (*[]*float64)(v)
	case *stringVector:
		return (*[]string)(v)
	case *nullableStringVector:
		return (*[]*string)(v)
	case *boolVector:
		return (*[]bool)(v)
	case *nullableBoolVector:
		return (*[]*bool)(v)
	case *timeTimeVector:
		return (*[]time.Time)(v)
	case *nullableTimeTimeVector:
		return (*[]*time.Time)(v)
	case *jsonRawMessageVector:
		return (*[]json.RawMessage)(v)
	case *nullableJsonRawMessageVector:
		return (*[]*json.RawMessage)(v)
	case *enumVector:
		return (*[]EnumItemIndex)(v)
	case *nullableEnumVector:
		return (*[]*EnumItemIndex)(v)
	default:
		panic(fmt.Sprintf("unsupported vector type %T", v))
	}
}
