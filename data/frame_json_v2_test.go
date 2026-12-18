package data_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/data"
	"github.com/grafana/grafana-plugin-sdk-go/internal/sdkjson"
)

func TestV2FrameRejectsMissingColumns(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(true))
	for _, values := range []string{`[[1]]`, `[]`, `null`} {
		var frame data.Frame
		err := frame.UnmarshalJSON([]byte(`{"schema":{"fields":[{"typeInfo":{"frame":"int64"}},{"typeInfo":{"frame":"int64"}}]},"data":{"values":` + values + `}}`))
		require.Error(t, err, values)
	}
}

func TestV2AppendJSONDataIsAtomic(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(true))
	for _, body := range []string{
		`{"data":{"values":[[2],[3]]}} trailing`,
		`{"data":{"values":[[2],[3]]},"schema":{}}`,
		`{"data":{"values":[[2],[3]]}`, // missing closing brace
		`{"data":{"values":[[2]]}}`,
		`{"data":{"values":[[2],[3]]},"data":{"values":[[4],[5]]}}`,
	} {
		frame := data.NewFrame("", data.NewField("a", nil, []int64{1}), data.NewField("b", nil, []int64{1}))
		before, err := frame.MarshalJSON()
		require.NoError(t, err)
		require.Error(t, data.AppendJSONData(frame, []byte(body)), body)
		after, err := frame.MarshalJSON()
		require.NoError(t, err)
		require.Equal(t, string(before), string(after), body)
	}
	frame := data.NewFrame("", data.NewField("a", nil, []int64{1}))
	require.NoError(t, data.AppendJSONData(frame, []byte(`{"data":{"values":[[2,3]]}}`)))
	require.Equal(t, 3, frame.Fields[0].Len())
	require.Equal(t, int64(3), frame.Fields[0].At(2))
}

func TestV2ArrowJSONReleasesBuffers(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(true))
	// Exercise every supported Arrow column type, including a slice with an offset.
	types := []arrow.DataType{
		arrow.PrimitiveTypes.Uint8, arrow.PrimitiveTypes.Uint16, arrow.PrimitiveTypes.Uint32, arrow.PrimitiveTypes.Uint64,
		arrow.PrimitiveTypes.Int8, arrow.PrimitiveTypes.Int16, arrow.PrimitiveTypes.Int32, arrow.PrimitiveTypes.Int64,
		arrow.PrimitiveTypes.Float32, arrow.PrimitiveTypes.Float64, arrow.FixedWidthTypes.Boolean,
		arrow.BinaryTypes.String, arrow.BinaryTypes.Binary, &arrow.TimestampType{Unit: arrow.Nanosecond},
	}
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
				_, err := data.ArrowToJSON(rec, data.IncludeAll)
				require.NoError(t, err)
			}
		})
	}
}

func TestV2ArrowJSONTimestampUnits(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(true))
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
			body, err := data.ArrowToJSON(rec, data.IncludeAll)
			require.NoError(t, err)
			var got data.Frame
			require.NoError(t, json.Unmarshal(body, &got))
			for i, value := range []arrow.Timestamp{-1234567, 0, 1234567} {
				require.True(t, value.ToTime(unit).Equal(got.Fields[0].At(i).(time.Time)), string(body))
			}
		})
	}
}

func TestV2RawJSONPreservesDuplicateNames(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(true))
	raw := json.RawMessage(`{"a":1,"a":2}`)
	frame := data.NewFrame("", data.NewField("json", nil, []json.RawMessage{raw}))
	for _, encode := range []func() ([]byte, error){
		frame.MarshalJSON,
		func() ([]byte, error) {
			b, err := frame.MarshalArrow()
			require.NoError(t, err)
			return data.ArrowBufferToJSON(b, data.IncludeAll)
		},
	} {
		body, err := encode()
		require.NoError(t, err)
		require.Contains(t, string(body), `"values":[[{"a":1,"a":2}]]`)
	}
}

func TestV2ArrowJSONRejectsTimestampOverflow(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(true))
	typ := &arrow.TimestampType{Unit: arrow.Second}
	for _, value := range []arrow.Timestamp{arrow.Timestamp(1<<63 - 1), arrow.Timestamp(-1 << 63)} {
		builder := array.NewTimestampBuilder(memory.DefaultAllocator, typ)
		builder.Append(value)
		col := builder.NewArray()
		builder.Release()
		rec := array.NewRecordBatch(arrow.NewSchema([]arrow.Field{{Name: "t", Type: typ}}, nil), []arrow.Array{col}, 1)
		col.Release()
		_, err := data.ArrowToJSON(rec, data.IncludeAll)
		rec.Release()
		require.ErrorContains(t, err, "overflows milliseconds")
	}
}

func TestIncludeDataAndNoticesAndAppendJSONData(t *testing.T) {
	for _, tc := range []struct {
		name string
		v2   bool
	}{
		{name: "iter", v2: false},
		{name: "v2", v2: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(sdkjson.SetV2(tc.v2))

			rowLimitNotice := data.Notice{
				Severity: data.NoticeSeverityWarning,
				Text:     "Results have been limited to 100 because the SQL row limit was reached",
				Link:     "https://example.com/docs",
				Inspect:  data.InspectTypeMeta,
			}

			t.Run("no notices omits schema", func(t *testing.T) {
				f := data.NewFrame("later", data.NewField("v", nil, []int64{3, 4})).
					SetRefID("A").
					SetMeta(&data.FrameMeta{ExecutedQueryString: "SELECT 1"})

				b, err := data.FrameToJSON(f, data.IncludeDataAndNotices)
				require.NoError(t, err)
				require.JSONEq(t, `{"data":{"values":[[3,4]]}}`, string(b))

				arrowBytes, err := f.MarshalArrow()
				require.NoError(t, err)
				ab, err := data.ArrowBufferToJSON(arrowBytes, data.IncludeDataAndNotices)
				require.NoError(t, err)
				require.JSONEq(t, `{"data":{"values":[[3,4]]}}`, string(ab))
			})

			t.Run("with notices includes only schema.meta.notices", func(t *testing.T) {
				f := data.NewFrame("later", data.NewField("v", nil, []int64{3, 4})).
					SetRefID("A").
					SetMeta(&data.FrameMeta{
						ExecutedQueryString: "SELECT 1",
						Continues:           &data.FrameContinuation{FrameID: "0", Fields: []int{0}},
						Notices:             []data.Notice{rowLimitNotice},
					})

				want := `{"schema":{"meta":{"notices":[{"severity":"warning","text":"Results have been limited to 100 because the SQL row limit was reached","link":"https://example.com/docs","inspect":1}]}},"data":{"values":[[3,4]]}}`

				b, err := data.FrameToJSON(f, data.IncludeDataAndNotices)
				require.NoError(t, err)
				require.JSONEq(t, want, string(b))

				arrowBytes, err := f.MarshalArrow()
				require.NoError(t, err)
				ab, err := data.ArrowBufferToJSON(arrowBytes, data.IncludeDataAndNotices)
				require.NoError(t, err)
				require.JSONEq(t, want, string(ab))
			})

			t.Run("FrameJSONCache gives only the data", func(t *testing.T) {
				f := data.NewFrame("later", data.NewField("v", nil, []int64{3})).
					SetMeta(&data.FrameMeta{Notices: []data.Notice{rowLimitNotice}})

				cache, err := data.FrameToJSONCache(f)
				require.NoError(t, err)
				require.JSONEq(t, `{"data":{"values":[[3]]}}`, string(cache.Bytes(data.IncludeDataAndNotices)))
			})

			t.Run("IncludeDataOnly still omits notices", func(t *testing.T) {
				f := data.NewFrame("later", data.NewField("v", nil, []int64{3})).
					SetMeta(&data.FrameMeta{Notices: []data.Notice{rowLimitNotice}})

				b, err := data.FrameToJSON(f, data.IncludeDataOnly)
				require.NoError(t, err)
				require.JSONEq(t, `{"data":{"values":[[3]]}}`, string(b))
			})

			t.Run("AppendJSONData appends notices in either key order and preserves existing meta", func(t *testing.T) {
				firstNotice := data.Notice{Severity: data.NoticeSeverityInfo, Text: "initial"}
				finalNotice := data.Notice{Severity: data.NoticeSeverityWarning, Text: "after last row"}

				frame := data.NewFrame("first", data.NewField("v", nil, []int64{1})).
					SetRefID("A").
					SetMeta(&data.FrameMeta{
						ExecutedQueryString: "SELECT 1",
						Notices:             []data.Notice{firstNotice},
					})

				// schema before data (produced by IncludeDataAndNotices)
				chunk1, err := data.FrameToJSON(
					data.NewFrame("ignored", data.NewField("v", nil, []int64{2})).SetMeta(&data.FrameMeta{
						ExecutedQueryString: "IGNORED",
						Notices:             []data.Notice{rowLimitNotice},
					}),
					data.IncludeDataAndNotices,
				)
				require.NoError(t, err)
				require.NoError(t, data.AppendJSONData(frame, chunk1))

				// data before schema, zero rows
				chunk2 := []byte(`{"data":{"values":[[]]},"schema":{"meta":{"notices":[{"severity":"warning","text":"after last row"}]}}}`)
				require.NoError(t, data.AppendJSONData(frame, chunk2))

				require.Equal(t, "first", frame.Name)
				require.Equal(t, "SELECT 1", frame.Meta.ExecutedQueryString)
				require.Equal(t, []data.Notice{firstNotice, rowLimitNotice, finalNotice}, frame.Meta.Notices)
				require.Equal(t, 2, frame.Fields[0].Len())
				require.Equal(t, int64(2), frame.Fields[0].At(1))
			})

			t.Run("AppendJSONData initializes nil Meta when notices arrive", func(t *testing.T) {
				frame := data.NewFrame("first", data.NewField("v", nil, []int64{1}))
				chunk := []byte(`{"schema":{"meta":{"notices":[{"severity":"warning","text":"late"}]}},"data":{"values":[[2]]}}`)
				require.NoError(t, data.AppendJSONData(frame, chunk))
				require.NotNil(t, frame.Meta)
				require.Equal(t, []data.Notice{{Severity: data.NoticeSeverityWarning, Text: "late"}}, frame.Meta.Notices)
			})

			t.Run("AppendJSONData rejects disallowed schema or meta fields atomically", func(t *testing.T) {
				badPayloads := []string{
					`{"schema":{},"data":{"values":[[2]]}}`,
					`{"schema":null,"data":{"values":[[2]]}}`,
					`{"schema":{"name":"x"},"data":{"values":[[2]]}}`,
					`{"schema":{"refId":"A"},"data":{"values":[[2]]}}`,
					`{"schema":{"fields":[{"name":"v","type":"number","typeInfo":{"frame":"int64"}}]},"data":{"values":[[2]]}}`,
					`{"schema":{"meta":{}},"data":{"values":[[2]]}}`,
					`{"schema":{"meta":null},"data":{"values":[[2]]}}`,
					`{"schema":{"meta":{"notices":null}},"data":{"values":[[2]]}}`,
					`{"schema":{"meta":{"executedQueryString":"SELECT 2"}},"data":{"values":[[2]]}}`,
					`{"schema":{"meta":{"notices":[{"severity":"info","text":"ok"}],"executedQueryString":"SELECT 2"}},"data":{"values":[[2]]}}`,
					`{"schema":{"meta":{"notices":[{"severity":"info","text":"ok"}]},"name":"x"},"data":{"values":[[2]]}}`,
					`{"schema":{"meta":{"notices":[{"severity":"info","text":"ok"}]}},"schema":{"meta":{"notices":[{"severity":"info","text":"dup"}]}},"data":{"values":[[2]]}}`,
					`{"schema":{"meta":{"notices":[{"severity":"info","text":"ok"}]}},"data":{"values":[[1,2],[3,4]]}}`,
					`{"data":{"values":[[2]]},"data":{"values":[[3]]}}`,
				}
				for _, payload := range badPayloads {
					frame := data.NewFrame("first", data.NewField("v", nil, []int64{1})).
						SetMeta(&data.FrameMeta{ExecutedQueryString: "SELECT 1"})
					before, err := frame.MarshalJSON()
					require.NoError(t, err)

					require.Error(t, data.AppendJSONData(frame, []byte(payload)), payload)

					after, err := frame.MarshalJSON()
					require.NoError(t, err)
					require.Equal(t, string(before), string(after), payload)
				}
			})
		})
	}
}
