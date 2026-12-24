package data_test

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/data"
)

func TestTimeSeriesSchema(t *testing.T) {
	tests := []struct {
		name   string
		frame  *data.Frame
		tsType data.TimeSeriesType
	}{
		{
			name:   "empty frame is not a time series",
			frame:  &data.Frame{},
			tsType: data.TimeSeriesTypeNot,
		},
		{
			name:   "time field only is not a time series",
			frame:  data.NewFrame("test", data.NewField("timeValues", nil, []time.Time{{}})),
			tsType: data.TimeSeriesTypeNot,
		},
		{
			name: "two time values is a wide series",
			frame: data.NewFrame("test", data.NewField("timeValues", nil, []time.Time{{}}),
				data.NewField("moreTimeValues", nil, []time.Time{{}})),
			tsType: data.TimeSeriesTypeWide,
		},
		{
			name:   "simple wide time series",
			frame:  data.NewFrame("test", data.NewField("timeValues", nil, []time.Time{{}}), data.NewField("floatValues", nil, []float64{1.0})),
			tsType: data.TimeSeriesTypeWide,
		},
		{
			name: "simple long time series with one facet",
			frame: data.NewFrame("test", data.NewField("timeValues", nil, []time.Time{{}}),
				data.NewField("floatValues", nil, []float64{1.0}),
				data.NewField("user", nil, []string{"Lord Slothius"})),
			tsType: data.TimeSeriesTypeLong,
		},
		{
			name: "simple long time series with bool facet",
			frame: data.NewFrame("test", data.NewField("timeValues", nil, []time.Time{{}}),
				data.NewField("floatValues", nil, []float64{1.0}),
				data.NewField("enabled", nil, []bool{true})),
			tsType: data.TimeSeriesTypeLong,
		},
		{
			name: "multi-value wide time series",
			frame: data.NewFrame("test", data.NewField("floatValues", nil, []float64{1.0}),
				data.NewField("timeValues", nil, []time.Time{{}}),
				data.NewField("int64 Values", nil, []int64{1})),
			tsType: data.TimeSeriesTypeWide,
		},
		{
			name: "multi-value and multi-facet long series",
			frame: data.NewFrame("test", data.NewField("floatValues", nil, []float64{1.0}),
				data.NewField("timeValues", nil, []time.Time{{}}),
				data.NewField("int64 Values", nil, []int64{1}),
				data.NewField("user", nil, []string{"Lord Slothius"}),
				data.NewField("location", nil, []string{"Slothingham"})),
			tsType: data.TimeSeriesTypeLong,
		},
	}
	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			tsSchema := tt.frame.TimeSeriesSchema()
			require.Equal(t, tt.tsType.String(), tsSchema.Type.String())
		})
	}
}

var FTV01 = data.FrameTypeVersion{0, 1}

func TestLongToWide(t *testing.T) {
	tests := []struct {
		name          string
		longFrame     *data.Frame
		wideFrame     *data.Frame
		tsFillMissing *data.FillMissing
		Err           require.ErrorAssertionFunc
	}{
		{
			name: "one value, one factor",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
				}),
				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
				})),
			tsFillMissing: nil,
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat"}, []float64{
					1.0,
					3.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth"}, []float64{
					2.0,
					4.0,
				})).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "one value, two factors",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
				}),
				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
				}),
				data.NewField("Location", nil, []string{
					"Florida",
					"Central & South America",
					"Florida",
					"Central & South America",
				})),
			tsFillMissing: nil,
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`,
					data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []float64{
						1.0,
						3.0,
					}),
				data.NewField(`Values Floats`,
					data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []float64{
						2.0,
						4.0,
					})).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "two values, one factor",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
				}),
				data.NewField("Values Int64", nil, []int64{
					1,
					2,
					3,
					4,
				}),
				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
				})),
			tsFillMissing: nil,
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat"}, []float64{
					1.0,
					3.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth"}, []float64{
					2.0,
					4.0,
				}),
				data.NewField(`Values Int64`, data.Labels{"Animal Factor": "cat"}, []int64{
					1,
					3,
				}),
				data.NewField(`Values Int64`, data.Labels{"Animal Factor": "sloth"}, []int64{
					2,
					4,
				})).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "two values, two factor",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
				}),
				data.NewField("Values Int64", nil, []int64{
					1,
					2,
					3,
					4,
				}),
				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
				}),
				data.NewField("Location", nil, []string{
					"Florida",
					"Central & South America",
					"Florida",
					"Central & South America",
				})),
			tsFillMissing: nil,
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []float64{
					1.0,
					3.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []float64{
					2.0,
					4.0,
				}),
				data.NewField(`Values Int64`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []int64{
					1,
					3,
				}),
				data.NewField(`Values Int64`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []int64{
					2,
					4,
				})).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "pointers: one value, one factor. Time becomes non-pointer since null time not supported",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []*time.Time{
					new(time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC)),
					new(time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC)),
					new(time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC)),
					new(time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC)),
				}),
				data.NewField("Values Floats", nil, []*float64{
					new(1.0),
					new(2.0),
					new(3.0),
					new(4.0),
				}),
				data.NewField("Animal Factor", nil, []*string{
					new("cat"),
					new("sloth"),
					new("cat"),
					new("sloth"),
				})),
			tsFillMissing: nil,
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat"}, []*float64{
					new(1.0),
					new(3.0),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth"}, []*float64{
					new(2.0),
					new(4.0),
				})).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "sparse: one value, two factor",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
					55.0,
					6.0,
				}),

				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
					"pangolin", // single factor sample
					"sloth",
				}),
				data.NewField("Location", nil, []string{
					"Florida",
					"Central & South America",
					"Florida",
					"Central & South America",
					"", // single factor sample
					"Central & South America",
				})),
			tsFillMissing: nil,
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []float64{
					1.0,
					3.0,
					0.0,
					0.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []float64{
					0.0,
					0.0,
					55.0,
					0.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []float64{
					2.0,
					4.0,
					0.0,
					6.0,
				})).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),

			Err: require.NoError,
		},
		{
			name: "sparse & pointer: one value, two factor",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []*float64{
					new(1.0),
					new(2.0),
					new(3.0),
					new(4.0),
					new(55.0),
					new(6.0),
				}),

				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
					"pangolin", // single factor sample
					"sloth",
				}),
				data.NewField("Location", nil, []*string{
					new("Florida"),
					new("Central & South America"),
					new("Florida"),
					new("Central & South America"),
					nil, // single factor sample
					new("Central & South America"),
				})),
			tsFillMissing: nil,
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*float64{
					new(1.0),
					new(3.0),
					nil,
					nil,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*float64{
					nil,
					nil,
					new(55.0),
					nil,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*float64{
					new(2.0),
					new(4.0),
					nil,
					new(6.0),
				})).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "sparse: two value, two factor - fill missing value",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
					55.0,
					6.0,
				}),
				data.NewField("Values Ints", nil, []int64{
					1,
					2,
					3,
					4,
					55,
					6,
				}),

				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
					"pangolin", // single factor sample
					"sloth",
				}),
				data.NewField("Location", nil, []string{
					"Florida",
					"Central & South America",
					"Florida",
					"Central & South America",
					"", // single factor sample
					"Central & South America",
				})),
			tsFillMissing: &data.FillMissing{
				Mode:  data.FillModeValue,
				Value: -1,
			},
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []float64{
					1.0,
					3.0,
					-1.0,
					-1.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []float64{
					-1.0,
					-1.0,
					55.0,
					-1.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []float64{
					2.0,
					4.0,
					-1.0,
					6.0,
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []int64{
					1,
					3,
					-1,
					-1,
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []int64{
					-1,
					-1,
					55,
					-1,
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []int64{
					2,
					4,
					-1,
					6,
				}),
			).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "sparse: two value, two factor - fill missing previous",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
					55.0,
					6.0,
				}),
				data.NewField("Values Ints", nil, []int64{
					1,
					2,
					3,
					4,
					55,
					6,
				}),

				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
					"pangolin", // single factor sample
					"sloth",
				}),
				data.NewField("Location", nil, []string{
					"Florida",
					"Central & South America",
					"Florida",
					"Central & South America",
					"", // single factor sample
					"Central & South America",
				})),
			tsFillMissing: &data.FillMissing{
				Mode:  data.FillModePrevious,
				Value: -1,
			},
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*float64{
					new(1.0),
					new(3.0),
					new(3.0),
					new(3.0),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*float64{
					nil,
					nil,
					new(55.0),
					new(55.0),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*float64{
					new(2.0),
					new(4.0),
					new(4.0),
					new(6.0),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*int64{
					new(int64(1)),
					new(int64(3)),
					new(int64(3)),
					new(int64(3)),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*int64{
					nil,
					nil,
					new(int64(55)),
					new(int64(55)),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*int64{
					new(int64(2)),
					new(int64(4)),
					new(int64(4)),
					new(int64(6)),
				}),
			).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "sparse: two value, two factor - fill missing null",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
					55.0,
					6.0,
				}),
				data.NewField("Values Ints", nil, []int64{
					1,
					2,
					3,
					4,
					55,
					6,
				}),

				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
					"pangolin", // single factor sample
					"sloth",
				}),
				data.NewField("Location", nil, []string{
					"Florida",
					"Central & South America",
					"Florida",
					"Central & South America",
					"", // single factor sample
					"Central & South America",
				})),
			tsFillMissing: &data.FillMissing{
				Mode:  data.FillModeNull,
				Value: -1,
			},
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*float64{
					new(1.0),
					new(3.0),
					nil,
					nil,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*float64{
					nil,
					nil,
					new(55.0),
					nil,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*float64{
					new(2.0),
					new(4.0),
					nil,
					new(6.0),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*int64{
					new(int64(1)),
					new(int64(3)),
					nil,
					nil,
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*int64{
					nil,
					nil,
					new(int64(55)),
					nil,
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*int64{
					new(int64(2)),
					new(int64(4)),
					nil,
					new(int64(6)),
				}),
			).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "sparse & pointer: two values, two factor - fill missing value",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []*float64{
					new(1.0),
					new(2.0),
					new(3.0),
					new(4.0),
					new(55.0),
					new(6.0),
				}),
				data.NewField("Values Ints", nil, []*int64{
					new(int64(1)),
					new(int64(2)),
					new(int64(3)),
					new(int64(4)),
					new(int64(55)),
					new(int64(6)),
				}),

				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
					"pangolin", // single factor sample
					"sloth",
				}),
				data.NewField("Location", nil, []*string{
					new("Florida"),
					new("Central & South America"),
					new("Florida"),
					new("Central & South America"),
					nil, // single factor sample
					new("Central & South America"),
				})),
			tsFillMissing: &data.FillMissing{
				Mode:  data.FillModeValue,
				Value: -1,
			},
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*float64{
					new(1.0),
					new(3.0),
					new(-1.0),
					new(-1.0),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*float64{
					new(-1.0),
					new(-1.0),
					new(55.0),
					new(-1.0),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*float64{
					new(2.0),
					new(4.0),
					new(-1.0),
					new(6.0),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*int64{
					new(int64(1)),
					new(int64(3)),
					new(int64(-1)),
					new(int64(-1)),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*int64{
					new(int64(-1)),
					new(int64(-1)),
					new(int64(55)),
					new(int64(-1)),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*int64{
					new(int64(2)),
					new(int64(4)),
					new(int64(-1)),
					new(int64(6)),
				}),
			).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "sparse & pointer: two values, two factor - fill missing previous",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []*float64{
					new(1.0),
					new(2.0),
					new(3.0),
					new(4.0),
					new(55.0),
					new(6.0),
				}),
				data.NewField("Values Ints", nil, []*int64{
					new(int64(1)),
					new(int64(2)),
					new(int64(3)),
					new(int64(4)),
					new(int64(55)),
					new(int64(6)),
				}),

				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
					"pangolin", // single factor sample
					"sloth",
				}),
				data.NewField("Location", nil, []*string{
					new("Florida"),
					new("Central & South America"),
					new("Florida"),
					new("Central & South America"),
					nil, // single factor sample
					new("Central & South America"),
				})),
			tsFillMissing: &data.FillMissing{
				Mode: data.FillModePrevious,
			},
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*float64{
					new(1.0),
					new(3.0),
					new(3.0),
					new(3.0),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*float64{
					nil,
					nil,
					new(55.0),
					new(55.0),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*float64{
					new(2.0),
					new(4.0),
					new(4.0),
					new(6.0),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*int64{
					new(int64(1)),
					new(int64(3)),
					new(int64(3)),
					new(int64(3)),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*int64{
					nil,
					nil,
					new(int64(55)),
					new(int64(55)),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*int64{
					new(int64(2)),
					new(int64(4)),
					new(int64(4)),
					new(int64(6)),
				}),
			).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
		{
			name: "sparse & pointer: two value, two factor - fill missing null",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []*float64{
					new(1.0),
					new(2.0),
					new(3.0),
					new(4.0),
					new(55.0),
					new(6.0),
				}),
				data.NewField("Values Ints", nil, []*int64{
					new(int64(1)),
					new(int64(2)),
					new(int64(3)),
					new(int64(4)),
					new(int64(55)),
					new(int64(6)),
				}),

				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
					"pangolin", // single factor sample
					"sloth",
				}),
				data.NewField("Location", nil, []*string{
					new("Florida"),
					new("Central & South America"),
					new("Florida"),
					new("Central & South America"),
					nil, // single factor sample
					new("Central & South America"),
				})),
			tsFillMissing: &data.FillMissing{
				Mode: data.FillModeNull,
			},
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*float64{
					new(1.0),
					new(3.0),
					nil,
					nil,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*float64{
					nil,
					nil,
					new(55.0),
					nil,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*float64{
					new(2.0),
					new(4.0),
					nil,
					new(6.0),
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []*int64{
					new(int64(1)),
					new(int64(3)),
					nil,
					nil,
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []*int64{
					nil,
					nil,
					new(int64(55)),
					nil,
				}),
				data.NewField(`Values Ints`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []*int64{
					new(int64(2.0)),
					new(int64(4.0)),
					nil,
					new(int64(6.0)),
				}),
			).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
	}
	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			frame, err := data.LongToWide(tt.longFrame, tt.tsFillMissing)
			tt.Err(t, err)
			if diff := cmp.Diff(tt.wideFrame, frame, data.FrameTestCompareOptions()...); diff != "" {
				t.Errorf("Result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestLongToWidePreservesFieldConfig(t *testing.T) {
	valueConfig := &data.FieldConfig{
		Unit: "short",
		TypeConfig: &data.FieldTypeConfig{
			Enum: &data.EnumFieldConfig{Text: []string{"INFO", "ERROR"}},
		},
	}
	timeConfig := &data.FieldConfig{DisplayName: "Timestamp"}

	long := data.NewFrame("logs",
		data.NewField("Time", nil, []time.Time{
			time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
			time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
		}).SetConfig(timeConfig),
		data.NewField("severity", nil, []data.EnumItemIndex{0, 1}).SetConfig(valueConfig),
		data.NewField("host", nil, []string{"a", "b"}),
	)

	wide, err := data.LongToWide(long, nil)
	require.NoError(t, err)

	require.Equal(t, timeConfig, wide.Fields[0].Config, "time field config should be preserved")
	require.NotSame(t, timeConfig, wide.Fields[0].Config, "time field config should be a copy")

	var severity []*data.Field
	for _, f := range wide.Fields {
		if f.Name == "severity" {
			require.Equal(t, valueConfig, f.Config, "value field config (the enum name map) should be preserved")
			severity = append(severity, f)
		}
	}
	require.Len(t, severity, 2, "expected one wide severity field per host")

	require.NotSame(t, valueConfig, severity[0].Config)
	require.NotSame(t, severity[0].Config, severity[1].Config)
	require.NotSame(t, valueConfig.TypeConfig, severity[0].Config.TypeConfig)
	require.NotSame(t, severity[0].Config.TypeConfig, severity[1].Config.TypeConfig)

	severity[0].Config.DisplayNameFromDS = "first series"
	severity[0].Config.TypeConfig.Enum.Text[0] = "DEBUG"
	require.Empty(t, severity[1].Config.DisplayNameFromDS)
	require.Empty(t, valueConfig.DisplayNameFromDS)
	require.Equal(t, []string{"INFO", "ERROR"}, severity[1].Config.TypeConfig.Enum.Text)
	require.Equal(t, []string{"INFO", "ERROR"}, valueConfig.TypeConfig.Enum.Text)
}

func TestLongToWideBool(t *testing.T) {
	tests := []struct {
		name          string
		longFrame     *data.Frame
		wideFrame     *data.Frame
		tsFillMissing *data.FillMissing
		Err           require.ErrorAssertionFunc
	}{
		{
			name: "one value, one bool factor",
			longFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
				}),
				data.NewField("Enabled Factor", nil, []bool{
					true,
					false,
					true,
					false,
				})),
			tsFillMissing: nil,
			wideFrame: data.NewFrame("long_to_wide_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Enabled Factor": "false"}, []float64{
					2.0,
					4.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Enabled Factor": "true"}, []float64{
					1.0,
					3.0,
				})).SetMeta(&data.FrameMeta{
				Type:        data.FrameTypeTimeSeriesWide,
				TypeVersion: FTV01,
			}),
			Err: require.NoError,
		},
	}
	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			frame, err := data.LongToWide(tt.longFrame, tt.tsFillMissing)
			tt.Err(t, err)
			if diff := cmp.Diff(tt.wideFrame, frame, data.FrameTestCompareOptions()...); diff != "" {
				t.Errorf("Result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestWideToLong(t *testing.T) {
	tests := []struct {
		name      string
		wideFrame *data.Frame
		longFrame *data.Frame
		Err       require.ErrorAssertionFunc
	}{
		{
			name: "one value, one factor",
			wideFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat"}, []float64{
					1.0,
					3.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth"}, []float64{
					2.0,
					4.0,
				})),

			longFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
				}),
				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
				})).SetMeta(&data.FrameMeta{
				Type: data.FrameTypeTimeSeriesLong,
			}),
			Err: require.NoError,
		},

		{
			name: "one value, two factors",
			wideFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`,
					data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []float64{
						1.0,
						3.0,
					}),
				data.NewField(`Values Floats`,
					data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []float64{
						2.0,
						4.0,
					})),
			Err: require.NoError,

			longFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
				}),
				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
				}),
				data.NewField("Location", nil, []string{
					"Florida",
					"Central & South America",
					"Florida",
					"Central & South America",
				})).SetMeta(&data.FrameMeta{
				Type: data.FrameTypeTimeSeriesLong,
			}),
		},
		{
			name: "two values, one factor",
			wideFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat"}, []float64{
					1.0,
					3.0,
				}),
				data.NewField(`Values Int64`, data.Labels{"Animal Factor": "cat"}, []int64{
					1,
					3,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth"}, []float64{
					2.0,
					4.0,
				}),
				data.NewField(`Values Int64`, data.Labels{"Animal Factor": "sloth"}, []int64{
					2,
					4,
				})),

			longFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
				}),
				data.NewField("Values Int64", nil, []int64{
					1,
					2,
					3,
					4,
				}),
				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
				})).SetMeta(&data.FrameMeta{
				Type: data.FrameTypeTimeSeriesLong,
			}),
			Err: require.NoError,
		},
		{
			name: "two values, two factor",
			wideFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []float64{
					1.0,
					3.0,
				}),
				data.NewField(`Values Int64`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []int64{
					1,
					3,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []float64{
					2.0,
					4.0,
				}),
				data.NewField(`Values Int64`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []int64{
					2,
					4,
				})),

			longFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					2.0,
					3.0,
					4.0,
				}),
				data.NewField("Values Int64", nil, []int64{
					1,
					2,
					3,
					4,
				}),
				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
				}),
				data.NewField("Location", nil, []string{
					"Florida",
					"Central & South America",
					"Florida",
					"Central & South America",
				})).SetMeta(&data.FrameMeta{
				Type: data.FrameTypeTimeSeriesLong,
			}),
			Err: require.NoError,
		},
		{
			name: "pointers: one value, one factor. Time becomes non-pointer since null time not supported",
			wideFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []*time.Time{
					new(time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC)),
					new(time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC)),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat"}, []*float64{
					new(1.0),
					new(3.0),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth"}, []*float64{
					new(2.0),
					new(4.0),
				})),
			Err: require.NoError,

			longFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []*float64{
					new(1.0),
					new(2.0),
					new(3.0),
					new(4.0),
				}),
				data.NewField("Animal Factor", nil, []string{
					"cat",
					"sloth",
					"cat",
					"sloth",
				})).SetMeta(&data.FrameMeta{
				Type: data.FrameTypeTimeSeriesLong,
			}),
		},
		{
			name: "sparse: one value, two factor",
			wideFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "cat", "Location": "Florida"}, []float64{
					1.0,
					3.0,
					0.0,
					0.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "sloth", "Location": "Central & South America"}, []float64{
					2.0,
					4.0,
					0.0,
					6.0,
				}),
				data.NewField(`Values Floats`, data.Labels{"Animal Factor": "pangolin", "Location": ""}, []float64{
					0.0,
					0.0,
					55.0,
					0.0,
				})),

			longFrame: data.NewFrame("wide_to_long_test",
				data.NewField("Time", nil, []time.Time{
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 0, 0, time.UTC), // single time sample
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
					time.Date(2020, 1, 2, 3, 5, 30, 0, time.UTC),
				}),
				data.NewField("Values Floats", nil, []float64{
					1.0,
					0.0,
					2.0,
					3.0,
					0.0,
					4.0,
					0.0,
					55.0,
					0.0,
					0.0,
					0.0,
					6.0,
				}),

				data.NewField("Animal Factor", nil, []string{
					"cat",
					"pangolin",
					"sloth",
					"cat",
					"pangolin",
					"sloth",
					"cat",
					"pangolin",
					"sloth",
					"cat",
					"pangolin",
					"sloth",
				}),
				data.NewField("Location", nil, []string{
					"Florida",
					"",
					"Central & South America",
					"Florida",
					"",
					"Central & South America",
					"Florida",
					"",
					"Central & South America",
					"Florida",
					"",
					"Central & South America",
				})).SetMeta(&data.FrameMeta{
				Type: data.FrameTypeTimeSeriesLong,
			}),

			Err: require.NoError,
		},
	}
	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			frame, err := data.WideToLong(tt.wideFrame)
			tt.Err(t, err)
			if diff := cmp.Diff(tt.longFrame, frame, data.FrameTestCompareOptions()...); diff != "" {
				t.Errorf("Result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFloatAt(t *testing.T) {
	mixedFrame := data.NewFrame("",
		data.NewField("", nil, []*int64{nil, new(int64(-5)), new(int64(5))}),
		data.NewField("", nil, []*string{nil, new("-5"), new("5")}),
		data.NewField("", nil, []*bool{nil, new(true), new(false)}),
		data.NewField("", nil, []*time.Time{
			nil,
			new(time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC)),
			new(time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC)),
		}),
		data.NewField("", nil, []uint64{0, 12, math.MaxUint64}),
	)

	expectedFloatFrame := data.NewFrame("",
		data.NewField("", nil, []float64{math.NaN(), -5, 5}),
		data.NewField("", nil, []float64{math.NaN(), -5, 5}),
		data.NewField("", nil, []float64{0, 1, 0}),
		data.NewField("", nil, []float64{math.NaN(), 1577934240000, 1577934270000}),
		data.NewField("", nil, []float64{0, 12, 1.8446744073709552e+19}), // Note: loss of precision.
	)

	floatFrame := data.NewFrame("")
	floatFrame.Fields = make([]*data.Field, len(mixedFrame.Fields))
	for fieldIdx, field := range mixedFrame.Fields {
		floatFrame.Fields[fieldIdx] = data.NewFieldFromFieldType(data.FieldTypeFloat64, field.Len())
		for i := 0; i < field.Len(); i++ {
			fv, err := field.FloatAt(i)
			require.NoError(t, err)
			floatFrame.Set(fieldIdx, i, fv)
		}
	}

	if diff := cmp.Diff(expectedFloatFrame, floatFrame, data.FrameTestCompareOptions()...); diff != "" {
		t.Errorf("Result mismatch (-want +got):\n%s", diff)
	}
}

func TestNullabelFloatAt(t *testing.T) {
	mixedFrame := data.NewFrame("",
		data.NewField("", nil, []*int64{nil, new(int64(-5)), new(int64(5))}),
		data.NewField("", nil, []*string{nil, new("-5"), new("5")}),
		data.NewField("", nil, []*bool{nil, new(true), new(false)}),
		data.NewField("", nil, []*time.Time{
			nil,
			new(time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC)),
			new(time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC)),
		}),
		data.NewField("", nil, []*uint64{nil, new(uint64(12)), new(uint64(math.MaxUint64))}),
	)

	expectedFloatFrame := data.NewFrame("",
		data.NewField("", nil, []*float64{nil, new(float64(-5)), new(float64(5))}),
		data.NewField("", nil, []*float64{nil, new(float64(-5)), new(float64(5))}),
		data.NewField("", nil, []*float64{nil, new(float64(1)), new(float64(0))}),
		data.NewField("", nil, []*float64{nil, new(float64(1577934240000)), new(float64(1577934270000))}),
		data.NewField("", nil, []*float64{nil, new(float64(12)), new(1.8446744073709552e+19)}), // Note: loss of precision.
	)

	floatFrame := data.NewFrame("")
	floatFrame.Fields = make([]*data.Field, len(mixedFrame.Fields))
	for fieldIdx, field := range mixedFrame.Fields {
		floatFrame.Fields[fieldIdx] = data.NewFieldFromFieldType(data.FieldTypeNullableFloat64, field.Len())
		for i := 0; i < field.Len(); i++ {
			fv, err := field.NullableFloatAt(i)
			require.NoError(t, err)
			floatFrame.Set(fieldIdx, i, fv)
		}
	}

	if diff := cmp.Diff(expectedFloatFrame, floatFrame, data.FrameTestCompareOptions()...); diff != "" {
		t.Errorf("Result mismatch (-want +got):\n%s", diff)
	}
}

func TestNullabelFloatAtFromNonNullables(t *testing.T) {
	mixedFrame := data.NewFrame("",
		data.NewField("", nil, []int64{0, -5, 5}),
		data.NewField("", nil, []string{"0", "-5", "5"}),
		data.NewField("", nil, []bool{false, true, false}),
		data.NewField("", nil, []time.Time{
			time.Date(0, 0, 0, 0, 0, 0, 0, time.UTC),
			time.Date(2020, 1, 2, 3, 4, 0, 0, time.UTC),
			time.Date(2020, 1, 2, 3, 4, 30, 0, time.UTC),
		}),
		data.NewField("", nil, []uint64{0, 12, math.MaxUint64}),
	)

	expectedFloatFrame := data.NewFrame("",
		data.NewField("", nil, []*float64{new(float64(0)), new(float64(-5)), new(float64(5))}),
		data.NewField("", nil, []*float64{new(float64(0)), new(float64(-5)), new(float64(5))}),
		data.NewField("", nil, []*float64{new(float64(0)), new(float64(1)), new(float64(0))}),
		data.NewField("", nil, []*float64{new(float64(time.Date(0, 0, 0, 0, 0, 0, 0, time.UTC).UnixMilli())), new(float64(1577934240000)), new(float64(1577934270000))}),
		data.NewField("", nil, []*float64{new(float64(0)), new(float64(12)), new(1.8446744073709552e+19)}), // Note: loss of precision.
	)

	floatFrame := data.NewFrame("")
	floatFrame.Fields = make([]*data.Field, len(mixedFrame.Fields))
	for fieldIdx, field := range mixedFrame.Fields {
		floatFrame.Fields[fieldIdx] = data.NewFieldFromFieldType(data.FieldTypeNullableFloat64, field.Len())
		for i := 0; i < field.Len(); i++ {
			fv, err := field.NullableFloatAt(i)
			require.NoError(t, err)
			floatFrame.Set(fieldIdx, i, fv)
		}
	}

	if diff := cmp.Diff(expectedFloatFrame, floatFrame, data.FrameTestCompareOptions()...); diff != "" {
		t.Errorf("Result mismatch (-want +got):\n%s", diff)
	}
}

func longFrameForWideLimit(timestamps, series int) *data.Frame {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	times := make([]time.Time, 0, timestamps*series)
	labels := make([]string, 0, timestamps*series)
	values := make([]float64, 0, timestamps*series)
	for ts := range timestamps {
		for s := range series {
			times = append(times, base.Add(time.Duration(ts)*time.Second))
			labels = append(labels, fmt.Sprintf("series-%d", s))
			values = append(values, float64(s))
		}
	}
	return data.NewFrame("long",
		data.NewField("time", nil, times),
		data.NewField("label", nil, labels),
		data.NewField("value", nil, values),
	)
}

func TestLongToWideWithLimit(t *testing.T) {
	// 4 timestamps x 3 series x 1 value field pivots to 4 rows x (1 + 3) fields = 16 cells.
	frame := longFrameForWideLimit(4, 3)

	tests := []struct {
		name  string
		limit int64
		err   error
	}{
		{name: "limit equal to the wide frame size passes", limit: 16},
		{name: "limit one below the wide frame size fails", limit: 15, err: data.ErrorWideFrameTooLarge},
		{name: "zero disables the limit", limit: 0},
		{name: "negative disables the limit", limit: -1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			wide, err := data.LongToWideWithLimit(frame, nil, tc.limit)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				require.Nil(t, wide)
				return
			}
			require.NoError(t, err)
			rows, err := wide.RowLen()
			require.NoError(t, err)
			require.Equal(t, 16, rows*len(wide.Fields))
		})
	}

	t.Run("each value field adds a wide field per series", func(t *testing.T) {
		base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		frame := data.NewFrame("long",
			data.NewField("time", nil, []time.Time{base, base.Add(time.Second)}),
			data.NewField("label", nil, []string{"a", "a"}),
			data.NewField("v1", nil, []float64{1, 2}),
			data.NewField("v2", nil, []float64{3, 4}),
		)
		// 2 rows x (1 + 1 series x 2 value fields) = 6 cells.
		_, err := data.LongToWideWithLimit(frame, nil, 6)
		require.NoError(t, err)
		_, err = data.LongToWideWithLimit(frame, nil, 5)
		require.ErrorIs(t, err, data.ErrorWideFrameTooLarge)
	})

	t.Run("matches LongToWide under the limit", func(t *testing.T) {
		fill := &data.FillMissing{Mode: data.FillModeNull}
		want, err := data.LongToWide(frame, fill)
		require.NoError(t, err)
		got, err := data.LongToWideWithLimit(frame, fill, 1000)
		require.NoError(t, err)
		if diff := cmp.Diff(want, got, data.FrameTestCompareOptions()...); diff != "" {
			t.Errorf("Result mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("unsorted input reports the sort error", func(t *testing.T) {
		base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		frame := data.NewFrame("long",
			data.NewField("time", nil, []time.Time{base.Add(time.Second), base}),
			data.NewField("label", nil, []string{"a", "b"}),
			data.NewField("value", nil, []float64{1, 2}),
		)
		_, err := data.LongToWideWithLimit(frame, nil, 1000)
		require.ErrorIs(t, err, data.ErrorSeriesUnsorted)
	})

	t.Run("a frame far past the limit fails", func(t *testing.T) {
		// 200 timestamps x 200 series pivots to 200 x 201 = 40,200 cells.
		_, err := data.LongToWideWithLimit(longFrameForWideLimit(200, 200), nil, 1000)
		require.ErrorIs(t, err, data.ErrorWideFrameTooLarge)
	})
}
