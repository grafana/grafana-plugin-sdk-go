package arrow_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	sdkarrow "github.com/grafana/grafana-plugin-sdk-go/v3/data/arrow"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data/internal/testframes"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

func goldenDF() *data.Frame { return testframes.Golden() }

// jsonCodecs are the JSON codecs of package data, by the value of sdkjson.SetV2.
var jsonCodecs = map[string]bool{"iter": false, "v2": true}

// TestGoldenFrameJSON makes sure that the JSON produced from arrow and dataframes match.
func TestGoldenFrameJSON(t *testing.T) {
	for name, v2 := range jsonCodecs {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(sdkjson.SetV2(v2))
			f := goldenDF()
			a, err := sdkarrow.MarshalFrame(f)
			require.NoError(t, err)

			b, err := data.FrameToJSON(f, data.IncludeDataOnly)
			require.NoError(t, err)
			fromArrow, err := sdkarrow.BufferToJSON(a, data.IncludeDataOnly)
			require.NoError(t, err)
			require.JSONEq(t, string(b), string(fromArrow), "arrow and frames should produce the same data")

			// The schemas can differ in null config values, such as "max":null for an infinite max,
			// which the Arrow metadata does not keep. Both decode to the same frame.
			b, err = data.FrameToJSON(f, data.IncludeAll)
			require.NoError(t, err)
			fromArrow, err = sdkarrow.BufferToJSON(a, data.IncludeAll)
			require.NoError(t, err)
			want, got := &data.Frame{}, &data.Frame{}
			require.NoError(t, json.Unmarshal(b, want))
			require.NoError(t, json.Unmarshal(fromArrow, got))
			if diff := cmp.Diff(want, got, data.FrameTestCompareOptions()...); diff != "" {
				t.Errorf("Result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFrameContinuationRoundTrip(t *testing.T) {
	fillValue := 1.5
	frame := data.NewFrame("frame", data.NewField("value", nil, []int64{1})).SetMeta(&data.FrameMeta{
		Continues: &data.FrameContinuation{FrameID: "1", Fields: []int{-1}, FillValue: &fillValue},
	})
	b, err := sdkarrow.MarshalFrame(frame)
	require.NoError(t, err)
	got, err := sdkarrow.UnmarshalFrame(b)
	require.NoError(t, err)
	require.Equal(t, frame.Meta, got.Meta)
}

func TestRecordToJSONReleasesBuffers(t *testing.T) {
	// Exercise every supported Arrow column type, including a slice with an offset.
	types := []arrow.DataType{
		arrow.PrimitiveTypes.Uint8, arrow.PrimitiveTypes.Uint16, arrow.PrimitiveTypes.Uint32, arrow.PrimitiveTypes.Uint64,
		arrow.PrimitiveTypes.Int8, arrow.PrimitiveTypes.Int16, arrow.PrimitiveTypes.Int32, arrow.PrimitiveTypes.Int64,
		arrow.PrimitiveTypes.Float32, arrow.PrimitiveTypes.Float64, arrow.FixedWidthTypes.Boolean,
		arrow.BinaryTypes.String, arrow.BinaryTypes.Binary, &arrow.TimestampType{Unit: arrow.Nanosecond},
	}
	for name, v2 := range jsonCodecs {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(sdkjson.SetV2(v2))
			for _, typ := range types {
				t.Run(typ.String(), func(t *testing.T) {
					mem := memory.NewCheckedAllocator(memory.DefaultAllocator)
					defer mem.AssertSize(t, 0)
					builder := array.NewBuilder(mem, typ)
					builder.AppendEmptyValues(3)
					builder.AppendNull()
					col := builder.NewArray()
					builder.Release()
					defer col.Release()
					sliced := array.NewSlice(col, 1, 4)
					defer sliced.Release()
					rec := array.NewRecordBatch(arrow.NewSchema([]arrow.Field{{Name: "v", Type: typ, Nullable: true}}, nil), []arrow.Array{sliced}, 3)
					defer rec.Release()
					for range 2 {
						_, err := sdkarrow.RecordToJSON(rec, data.IncludeAll)
						require.NoError(t, err)
					}
				})
			}
		})
	}
}

func TestRecordToJSONTimestampUnits(t *testing.T) {
	for name, v2 := range jsonCodecs {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(sdkjson.SetV2(v2))
			for _, unit := range []arrow.TimeUnit{arrow.Second, arrow.Millisecond, arrow.Microsecond, arrow.Nanosecond} {
				t.Run(unit.String(), func(t *testing.T) {
					typ := &arrow.TimestampType{Unit: unit}
					builder := array.NewTimestampBuilder(memory.DefaultAllocator, typ)
					defer builder.Release()
					builder.AppendValues([]arrow.Timestamp{-1234567, 0, 1234567}, nil)
					col := builder.NewArray()
					defer col.Release()
					rec := array.NewRecordBatch(arrow.NewSchema([]arrow.Field{{Name: "t", Type: typ}}, nil), []arrow.Array{col}, 3)
					defer rec.Release()
					body, err := sdkarrow.RecordToJSON(rec, data.IncludeAll)
					require.NoError(t, err)
					var got data.Frame
					require.NoError(t, json.Unmarshal(body, &got))
					for i, value := range []arrow.Timestamp{-1234567, 0, 1234567} {
						require.True(t, value.ToTime(unit).Equal(got.Fields[0].At(i).(time.Time)), string(body))
					}
				})
			}
		})
	}
}

func TestBufferToJSONPreservesDuplicateNames(t *testing.T) {
	for name, v2 := range jsonCodecs {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(sdkjson.SetV2(v2))
			raw := json.RawMessage(`{"a":1,"a":2}`)
			frame := data.NewFrame("", data.NewField("json", nil, []json.RawMessage{raw}))
			b, err := sdkarrow.MarshalFrame(frame)
			require.NoError(t, err)
			body, err := sdkarrow.BufferToJSON(b, data.IncludeAll)
			require.NoError(t, err)
			require.Contains(t, string(body), `"values":[[{"a":1,"a":2}]]`)
		})
	}
}

func TestRecordToJSONRejectsTimestampOverflow(t *testing.T) {
	typ := &arrow.TimestampType{Unit: arrow.Second}
	for _, value := range []arrow.Timestamp{arrow.Timestamp(1<<63 - 1), arrow.Timestamp(-1 << 63)} {
		builder := array.NewTimestampBuilder(memory.DefaultAllocator, typ)
		builder.Append(value)
		col := builder.NewArray()
		builder.Release()
		rec := array.NewRecordBatch(arrow.NewSchema([]arrow.Field{{Name: "t", Type: typ}}, nil), []arrow.Array{col}, 1)
		col.Release()
		_, err := sdkarrow.RecordToJSON(rec, data.IncludeAll)
		rec.Release()
		require.ErrorContains(t, err, "overflows milliseconds")
	}
}

func BenchmarkBufferToJSON(b *testing.B) {
	encoded, err := sdkarrow.MarshalFrame(goldenDF())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := sdkarrow.BufferToJSON(encoded, data.IncludeAll); err != nil {
			b.Fatal(err)
		}
	}
}
