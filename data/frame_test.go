package data_test

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	jsoniter "github.com/json-iterator/go"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

func TestFrame(t *testing.T) {
	df := data.NewFrame("http_requests_total",
		data.NewField("timestamp", nil, []time.Time{time.Now(), time.Now(), time.Now()}).SetConfig(&data.FieldConfig{
			DisplayName: "A time Column.",
		}),
		data.NewField("value", data.Labels{"service": "auth"}, []float64{1.0, 2.0, 3.0}),
		data.NewField("category", data.Labels{"service": "auth"}, []string{"foo", "bar", "test"}),
		data.NewField("valid", data.Labels{"service": "auth"}, []bool{true, false, true}),
	)

	if df.Rows() != 3 {
		t.Fatal("unexpected length")
	}
}

func assertPanic(t *testing.T, f func()) {
	t.Helper()

	defer func() {
		if r := recover(); r == nil {
			t.Errorf("The code did not panic")
		}
	}()
	f()
}

func TestDeleteRow(t *testing.T) {
	tests := []struct {
		name      string
		idx       int
		input     *data.Frame
		output    *data.Frame
		wantPanic bool
	}{
		{
			name: "idx is less than the row length",
			input: data.NewFrame("http_requests_total",
				data.NewField("timestamp", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 18, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 19, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 20, 0, time.UTC),
				}),
				data.NewField("value", data.Labels{"service": "auth"}, []float64{
					1.0,
					2.0,
					3.0,
				}),
				data.NewField("category", data.Labels{"service": "auth"}, []string{
					"foo",
					"bar",
					"test",
				}),
				data.NewField("valid", data.Labels{"service": "auth"}, []bool{true, false, true}),
			),
			idx: 1,
			output: data.NewFrame("http_requests_total",
				data.NewField("timestamp", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 18, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 20, 0, time.UTC),
				}),
				data.NewField("value", data.Labels{"service": "auth"}, []float64{
					1.0,
					3.0,
				}),
				data.NewField("category", data.Labels{"service": "auth"}, []string{
					"foo",
					"test",
				}),
				data.NewField("valid", data.Labels{"service": "auth"}, []bool{true, true}),
			),
		},
		{
			name: "idx equals the row length",
			input: data.NewFrame("http_requests_total",
				data.NewField("timestamp", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 18, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 19, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 20, 0, time.UTC),
				}),
				data.NewField("value", data.Labels{"service": "auth"}, []float64{
					1.0,
					2.0,
					3.0,
				}),
				data.NewField("category", data.Labels{"service": "auth"}, []string{
					"foo",
					"bar",
					"test",
				}),
				data.NewField("valid", data.Labels{"service": "auth"}, []bool{
					true,
					false,
					true,
				}),
			),
			idx:       3,
			wantPanic: true,
		},
		{
			name: "idx is negative",
			input: data.NewFrame("http_requests_total",
				data.NewField("timestamp", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 18, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 19, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 20, 0, time.UTC),
				}),
				data.NewField("value", data.Labels{"service": "auth"}, []float64{
					1.0,
					2.0,
					3.0,
				}),
				data.NewField("category", data.Labels{"service": "auth"}, []string{
					"foo",
					"bar",
					"test",
				}),
				data.NewField("valid", data.Labels{"service": "auth"}, []bool{
					true,
					false,
					true,
				}),
			),
			idx:       -1,
			wantPanic: true,
		},
	}
	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			if tt.wantPanic {
				assertPanic(t, func() { tt.input.DeleteRow(tt.idx) })
			} else {
				tt.input.DeleteRow(tt.idx)
				if diff := cmp.Diff(tt.output, tt.input, data.FrameTestCompareOptions()...); diff != "" {
					t.Errorf("Result mismatch (-want +got):\n%s", diff)
				}
			}
		})
	}
}

func ExampleNewFrame() {
	aTime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	var anInt64 int64 = 12
	frame := data.NewFrame("Frame Name",
		data.NewField("Time", nil, []time.Time{aTime, aTime.Add(time.Minute)}),
		data.NewField("Temp", data.Labels{"place": "Ecuador"}, []float64{1, math.NaN()}),
		data.NewField("Count", data.Labels{"place": "Ecuador"}, []*int64{&anInt64, nil}),
	)
	st, _ := frame.StringTable(-1, -1)
	fmt.Println(st)
	// Output:
	// Name: Frame Name
	// Dimensions: 3 Fields by 2 Rows
	// +-------------------------------+-----------------------+-----------------------+
	// | Name: Time                    | Name: Temp            | Name: Count           |
	// | Labels:                       | Labels: place=Ecuador | Labels: place=Ecuador |
	// | Type: []time.Time             | Type: []float64       | Type: []*int64        |
	// +-------------------------------+-----------------------+-----------------------+
	// | 2020-01-02 03:04:05 +0000 UTC | 1                     | 12                    |
	// | 2020-01-02 03:05:05 +0000 UTC | NaN                   | null                  |
	// +-------------------------------+-----------------------+-----------------------+
}

type mockPoint struct {
	Time  time.Time
	Value float64
}

type mockSeries struct {
	Name   string
	Labels map[string]string
	Points []mockPoint
}

type mockResponse struct {
	Series []mockSeries
}

func ExampleFrame_timeSeriesMulti() {
	// A common tsdb response pattern is to return a collection
	// of time series where each time series is uniquely identified
	// by a Name and a set of key value pairs (Labels (a.k.a Tags)).

	// In the case where the responses does not share identical time values and length (a single time index),
	// then the proper representation is Frames ([]*Frame). Where each Frame has a Time type field and one or more
	// Number fields.

	// Each Frame should have its value sorted by time in ascending order.

	// See https://grafana.github.io/dataplane/contract/timeseries for more information.

	res := mockResponse{
		[]mockSeries{
			{
				Name:   "cpu",
				Labels: map[string]string{"host": "a"},
				Points: []mockPoint{
					{
						time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC), 3,
					},
					{
						time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), 6,
					},
				},
			},
			{
				Name:   "cpu",
				Labels: map[string]string{"host": "b"},
				Points: []mockPoint{
					{
						time.Date(2020, 1, 2, 3, 4, 1, 0, time.UTC), 4,
					},
					{
						time.Date(2020, 1, 2, 3, 5, 1, 0, time.UTC), 7,
					},
				},
			},
		},
	}

	frames := make([]*data.Frame, len(res.Series))
	for i, series := range res.Series {
		frames[i] = data.NewFrame("multiExample",
			data.NewField("time", nil, make([]time.Time, len(series.Points))),
			data.NewField(series.Name, series.Labels, make([]float64, len(series.Points))),
		).SetMeta(&data.FrameMeta{
			Type:        data.FrameTypeTimeSeriesMulti,
			TypeVersion: data.FrameTypeVersion{0, 1},
		})

		for pIdx, point := range series.Points {
			frames[i].Set(0, pIdx, point.Time)
			frames[i].Set(1, pIdx, point.Value)
		}
	}

	for _, frame := range frames {
		st, _ := frame.StringTable(-1, -1)
		fmt.Println(st)
	}
	// Output:
	// Name: multiExample
	// Dimensions: 2 Fields by 2 Rows
	// +-------------------------------+-----------------+
	// | Name: time                    | Name: cpu       |
	// | Labels:                       | Labels: host=a  |
	// | Type: []time.Time             | Type: []float64 |
	// +-------------------------------+-----------------+
	// | 2020-01-02 03:04:00 +0000 UTC | 3               |
	// | 2020-01-02 03:05:00 +0000 UTC | 6               |
	// +-------------------------------+-----------------+
	//
	// Name: multiExample
	// Dimensions: 2 Fields by 2 Rows
	// +-------------------------------+-----------------+
	// | Name: time                    | Name: cpu       |
	// | Labels:                       | Labels: host=b  |
	// | Type: []time.Time             | Type: []float64 |
	// +-------------------------------+-----------------+
	// | 2020-01-02 03:04:01 +0000 UTC | 4               |
	// | 2020-01-02 03:05:01 +0000 UTC | 7               |
	// +-------------------------------+-----------------+
}

func ExampleFrame_timeSeriesWide() {
	// In the case where you do know all the response will share the same time index, then
	// a "wide" dataframe can be created that holds all the responses. So your response is
	// all in a Single Frame.

	// See https://grafana.github.io/dataplane/contract/timeseries for more information.

	singleTimeIndexRes := mockResponse{
		[]mockSeries{
			{
				Name:   "cpu",
				Labels: map[string]string{"host": "a"},
				Points: []mockPoint{
					{
						time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC), 3,
					},
					{
						time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), 6,
					},
				},
			},
			{
				Name:   "cpu",
				Labels: map[string]string{"host": "b"},
				Points: []mockPoint{
					{
						time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC), 4,
					},
					{
						time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), 7,
					},
				},
			},
		},
	}

	frame := &data.Frame{Name: "wideExample"}
	frame = frame.SetMeta(&data.FrameMeta{
		Type:        data.FrameTypeTimeSeriesWide,
		TypeVersion: data.FrameTypeVersion{0, 1},
	})

	for i, series := range singleTimeIndexRes.Series {
		if i == 0 {
			frame.Fields = append(frame.Fields,
				data.NewField("time", nil, make([]time.Time, len(series.Points))),
			)
		}
		frame.Fields = append(frame.Fields,
			data.NewField(series.Name, series.Labels, make([]float64, len(series.Points))),
		)
		for pIdx, point := range series.Points {
			if i == 0 {
				frame.Set(i, pIdx, point.Time)
			}
			frame.Set(i+1, pIdx, point.Value)
		}
	}

	st, _ := frame.StringTable(-1, -1)
	fmt.Println(st)
	// Output:
	// Name: wideExample
	// Dimensions: 3 Fields by 2 Rows
	// +-------------------------------+-----------------+-----------------+
	// | Name: time                    | Name: cpu       | Name: cpu       |
	// | Labels:                       | Labels: host=a  | Labels: host=b  |
	// | Type: []time.Time             | Type: []float64 | Type: []float64 |
	// +-------------------------------+-----------------+-----------------+
	// | 2020-01-02 03:04:00 +0000 UTC | 3               | 4               |
	// | 2020-01-02 03:05:00 +0000 UTC | 6               | 7               |
	// +-------------------------------+-----------------+-----------------+
}

func ExampleFrame_timeSeriesLong() {
	// a common SQL or CSV like pattern is to have repeated times, multiple numbered value
	// columns, and string columns to identify a factors. This is a "Long" time series.

	// Presently the backend supports converting Long formatted series to "Wide" format
	// which the frontend understands. Goal is frontend support eventually
	// (https://github.com/grafana/grafana/issues/22219).

	// See https://grafana.github.io/dataplane/contract/timeseries for more information.

	type aTable struct {
		Headers []string
		Rows    [][]any
	}

	iSlice := func(is ...any) []any {
		s := make([]any, len(is))
		copy(s, is)
		return s
	}

	myLongTable := aTable{
		Headers: []string{"time", "aMetric", "bMetric", "SomeFactor"},
	}
	myLongTable.Rows = append(myLongTable.Rows,
		iSlice(time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC), 2.0, 10.0, "foo"),
		iSlice(time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC), 5.0, 15.0, "bar"),

		iSlice(time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), 3.0, 11.0, "foo"),
		iSlice(time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), 6.0, 16.0, "bar"),
	)

	frame := data.NewFrameOfFieldTypes("Long", 0,
		data.FieldTypeTime,
		data.FieldTypeFloat64, data.FieldTypeFloat64,
		data.FieldTypeString,
	).SetMeta(&data.FrameMeta{
		Type:        data.FrameTypeTimeSeriesLong,
		TypeVersion: data.FrameTypeVersion{0, 1},
	})
	_ = frame.SetFieldNames(myLongTable.Headers...)
	for _, row := range myLongTable.Rows {
		frame.AppendRow(row...)
	}
	st, _ := frame.StringTable(-1, -1)
	fmt.Println(st)
	// Output:
	// Name: Long
	// Dimensions: 4 Fields by 4 Rows
	// +-------------------------------+-----------------+-----------------+------------------+
	// | Name: time                    | Name: aMetric   | Name: bMetric   | Name: SomeFactor |
	// | Labels:                       | Labels:         | Labels:         | Labels:          |
	// | Type: []time.Time             | Type: []float64 | Type: []float64 | Type: []string   |
	// +-------------------------------+-----------------+-----------------+------------------+
	// | 2020-01-02 03:04:00 +0000 UTC | 2               | 10              | foo              |
	// | 2020-01-02 03:04:00 +0000 UTC | 5               | 15              | bar              |
	// | 2020-01-02 03:05:00 +0000 UTC | 3               | 11              | foo              |
	// | 2020-01-02 03:05:00 +0000 UTC | 6               | 16              | bar              |
	// +-------------------------------+-----------------+-----------------+------------------+
}

func TestStringTable(t *testing.T) {
	frame := data.NewFrame("sTest",
		data.NewField("", nil, make([]bool, 3)),
		data.NewField("", nil, make([]bool, 3)),
		data.NewField("", nil, make([]bool, 3)),
	)
	tests := []struct {
		name      string
		maxWidth  int
		maxLength int
		output    string
	}{
		{
			name:      "at max width and length",
			maxWidth:  3,
			maxLength: 3,
			output: `Name: sTest
Dimensions: 3 Fields by 3 Rows
+--------------+--------------+--------------+
| Name:        | Name:        | Name:        |
| Labels:      | Labels:      | Labels:      |
| Type: []bool | Type: []bool | Type: []bool |
+--------------+--------------+--------------+
| false        | false        | false        |
| false        | false        | false        |
| false        | false        | false        |
+--------------+--------------+--------------+
`,
		},
		{
			name:      "above max width and length",
			maxWidth:  2,
			maxLength: 2,
			output: `Name: sTest
Dimensions: 3 Fields by 3 Rows
+--------------+----------------+
| Name:        | ...+2 field... |
| Labels:      |                |
| Type: []bool |                |
+--------------+----------------+
| false        | ...            |
| ...          | ...            |
+--------------+----------------+
`,
		},
		{
			name:      "no length",
			maxWidth:  10,
			maxLength: 0,
			output: `Name: sTest
Dimensions: 3 Fields by 3 Rows
+--------------+--------------+--------------+
| Name:        | Name:        | Name:        |
| Labels:      | Labels:      | Labels:      |
| Type: []bool | Type: []bool | Type: []bool |
+--------------+--------------+--------------+
`,
		},
	}
	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			s, err := frame.StringTable(tt.maxWidth, tt.maxLength)
			require.NoError(t, err)
			require.Equal(t, tt.output, s)
		})
	}
}

func TestStringTableMultiline(t *testing.T) {
	frame := data.NewFrame("multiline",
		data.NewField("message", nil, []string{"first\nsecond", "last"}),
		data.NewField("value", nil, []int64{1, 2}),
	)
	s, err := frame.StringTable(-1, -1)
	require.NoError(t, err)
	require.Equal(t, `Name: multiline
Dimensions: 2 Fields by 2 Rows
+----------------+---------------+
| Name: message  | Name: value   |
| Labels:        | Labels:       |
| Type: []string | Type: []int64 |
+----------------+---------------+
| first          | 1             |
| second         |               |
| last           | 2             |
+----------------+---------------+
`, s)
}

func TestStringTableValues(t *testing.T) {
	value := "café\tvalue"
	message := json.RawMessage(`{"value":1}`)
	frame := data.NewFrame("values",
		data.NewField("text", nil, []*string{&value, nil}),
		data.NewField("json", nil, []json.RawMessage{message, nil}),
		data.NewField("nullable json", nil, []*json.RawMessage{&message, nil}),
	)
	s, err := frame.StringTable(-1, -1)
	require.NoError(t, err)
	require.Contains(t, s, value)
	require.Contains(t, s, string(message))
	require.Contains(t, s, "null")
}

func TestStringTableEmptyAndInvalid(t *testing.T) {
	frame := data.NewFrame("empty")
	s, err := frame.StringTable(-1, -1)
	require.NoError(t, err)
	require.Equal(t, "Name: empty\nDimensions: 0 Fields by 0 Rows\n", s)

	_, err = frame.StringTable(1, -1)
	require.Error(t, err)

	frame = data.NewFrame("mismatched",
		data.NewField("a", nil, []int64{1}),
		data.NewField("b", nil, []int64{1, 2}),
	)
	_, err = frame.StringTable(-1, -1)
	require.Error(t, err)
}

func TestDataFrameFilterRowsByField(t *testing.T) {
	tests := []struct {
		name          string
		frame         *data.Frame
		filteredFrame *data.Frame
		fieldIdx      int
		filterFunc    func(i any) (bool, error)
		shouldErr     require.ErrorAssertionFunc
	}{
		{
			name: "time filter test",
			frame: data.NewFrame("time_filter_test", data.NewField("time", nil, []time.Time{
				time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
				time.Date(2020, 1, 2, 3, 4, 15, 0, time.UTC),
				time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				time.Date(2020, 1, 2, 3, 4, 45, 0, time.UTC),
			}),
				data.NewField("floats", nil, []float64{
					1.0, 2.0, 3.0, 4.0,
				})),
			filteredFrame: data.NewFrame("time_filter_test", data.NewField("time", nil, []time.Time{
				time.Date(2020, 1, 2, 3, 4, 15, 0, time.UTC),
				time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
			}),
				data.NewField("floats", nil, []float64{
					2.0, 3.0,
				})),
			fieldIdx: 0,
			filterFunc: func(i any) (bool, error) {
				val, ok := i.(time.Time)
				if !ok {
					return false, fmt.Errorf("wrong type dumbface. Oh ya, stupid error even-dumber-face")
				}
				if val.After(time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC)) && val.Before(time.Date(2020, 1, 2, 3, 4, 45, 0, time.UTC)) {
					return true, nil
				}
				return false, nil
			},
			shouldErr: require.NoError,
		},
	}
	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			filteredFrame, err := tt.frame.FilterRowsByField(tt.fieldIdx, tt.filterFunc)
			tt.shouldErr(t, err)
			if diff := cmp.Diff(tt.filteredFrame, filteredFrame, data.FrameTestCompareOptions()...); diff != "" {
				t.Errorf("Result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFrameTestCompareOptionsForConfFloat64(t *testing.T) {
	var f1 data.ConfFloat64 = 1.23456789
	var f2 data.ConfFloat64 = 2.3456789
	var nan = data.ConfFloat64(math.NaN())
	var posInf = data.ConfFloat64(math.Inf(1))
	var negInf = data.ConfFloat64(math.Inf(-1))
	var pnil *data.ConfFloat64
	t.Run("ConfFloat64 should compare without crashing", func(t *testing.T) {
		if diff := cmp.Diff(f1, f1, data.FrameTestCompareOptions()...); diff != "" {
			t.Fatal(diff)
		}
		if diff := cmp.Diff(f1, f2, data.FrameTestCompareOptions()...); diff == "" {
			t.Fatal("Expecting diff, got nothing")
		}
	})
	t.Run("*ConfFloat64 should compare without crashing", func(t *testing.T) {
		if diff := cmp.Diff(&f1, &f1, data.FrameTestCompareOptions()...); diff != "" {
			t.Fatal(diff)
		}
		if diff := cmp.Diff(&f1, &f2, data.FrameTestCompareOptions()...); diff == "" {
			t.Fatal("Expecting diff, got nothing")
		}
	})
	t.Run("nil *ConfFloat64 should compare without crashing", func(t *testing.T) {
		if diff := cmp.Diff(pnil, pnil, data.FrameTestCompareOptions()...); diff != "" {
			t.Fatal(diff)
		}
	})
	t.Run("nil and non-nil *ConfFloat64 should compare without crashing", func(t *testing.T) {
		if diff := cmp.Diff(&f1, pnil, data.FrameTestCompareOptions()...); diff == "" {
			t.Fatal("Expecting diff, got nothing")
		}
		if diff := cmp.Diff(pnil, &f1, data.FrameTestCompareOptions()...); diff == "" {
			t.Fatal("Expecting diff, got nothing")
		}
	})
	t.Run("nil *ConfFloat64 is equivalent to NaN/+Inf/-Inf", func(t *testing.T) {
		for _, p := range []*data.ConfFloat64{&nan, &posInf, &negInf} {
			if diff := cmp.Diff(pnil, p, data.FrameTestCompareOptions()...); diff != "" {
				t.Fatal(diff)
			}
			if diff := cmp.Diff(p, pnil, data.FrameTestCompareOptions()...); diff != "" {
				t.Fatal(diff)
			}
		}
	})
}

func TestJSON(t *testing.T) {
	frames := data.Frames{
		data.NewFrame("http_requests_total",
			data.NewField("timestamp", nil, []time.Time{time.Now(), time.Now(), time.Now()}).SetConfig(&data.FieldConfig{
				DisplayName: "A time Column.",
			}),
			data.NewField("valid", data.Labels{"service": "auth"}, []bool{true, false, true}),
		),
		data.NewFrame("other",
			data.NewField("value", data.Labels{"service": "auth"}, []float64{1.0, 2.0, 3.0}),
			data.NewField("category", data.Labels{"service": "auth"}, []string{"foo", "bar", "test"}),
		),
	}

	t.Run("json.Unmarshal and json.Marshal", func(t *testing.T) {
		t.Run("Should run without error", func(t *testing.T) {
			b, err := json.Marshal(frames)
			if err != nil {
				t.Fatal(err)
			}
			f := data.Frames{}
			if err := json.Unmarshal(b, &f); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("Should create equal data", func(t *testing.T) {
			b, err := json.Marshal(frames)
			if err != nil {
				t.Fatal(err)
			}

			f := data.Frames{}

			if err := json.Unmarshal(b, &f); err != nil {
				t.Fatal(err)
			}

			for i, v := range f {
				if diff := cmp.Diff(frames[i], v, data.FrameTestCompareOptions()...); diff != "" {
					t.Fatal(diff)
				}
			}
		})
	})

	t.Run("Should keep every frame through Frames.MarshalJSON", func(t *testing.T) {
		tests := []struct {
			name    string
			marshal func() ([]byte, error)
		}{
			{"Frames.MarshalJSON", frames.MarshalJSON},
			{"json.Marshal of *Frames", func() ([]byte, error) { return json.Marshal(&frames) }},
			{"jsoniter.Marshal of *Frames", func() ([]byte, error) { return jsoniter.ConfigCompatibleWithStandardLibrary.Marshal(&frames) }},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				b, err := tc.marshal()
				if err != nil {
					t.Fatal(err)
				}
				var got data.Frames
				if err := got.UnmarshalJSON(b); err != nil {
					t.Fatal(err)
				}
				if diff := cmp.Diff(frames, got, data.FrameTestCompareOptions()...); diff != "" {
					t.Fatal(diff)
				}
			})
		}
	})

	t.Run("Should return an error for a malformed array", func(t *testing.T) {
		for _, in := range []string{`[{}{}]`, `[{}`} {
			var got data.Frames
			if err := got.UnmarshalJSON([]byte(in)); err == nil {
				t.Errorf("UnmarshalJSON(%s) returned %d frames and no error", in, len(got))
			}
		}
	})
}

func TestFrameFieldIndexByName(t *testing.T) {
	frame := data.NewFrame("Frame Name",
		data.NewField("Time", nil, []time.Time{}),
		data.NewField("Temp", nil, []float64{}),
		data.NewField("Count", nil, []*int64{}),
	)
	f, i := frame.FieldByName("Time")
	require.NotNil(t, f)
	require.Equal(t, 0, i)
	f, i = frame.FieldByName("time")
	require.Nil(t, f)
	require.Equal(t, -1, i)
	f, i = frame.FieldByName("no-such-field")
	require.Nil(t, f)
	require.Equal(t, -1, i)
}

func BenchmarkFrameBufferClear(b *testing.B) {
	b.ReportAllocs()

	rows := int64(5000)
	f := data.NewFrameOfFieldTypes("test", 0, data.FieldTypeString, data.FieldTypeInt64)
	for i := range rows {
		f.AppendRow(fmt.Sprintf("%d", i), i)
	}

	for b.Loop() {
		f.Clear()
		for i := range rows {
			f.AppendRow(fmt.Sprintf("%d", i), i)
		}
	}
}

func BenchmarkFrameBufferCopy(b *testing.B) {
	b.ReportAllocs()

	rows := int64(5000)
	f := data.NewFrameOfFieldTypes("test", 0, data.FieldTypeString, data.FieldTypeInt64)
	for i := range rows {
		f.AppendRow(fmt.Sprintf("%d", i), i)
	}

	for b.Loop() {
		c := f.EmptyCopy()
		for i := range rows {
			c.AppendRow(fmt.Sprintf("%d", i), i)
		}
	}
}
