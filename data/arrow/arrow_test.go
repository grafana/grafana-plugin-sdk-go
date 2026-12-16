package arrow_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	sdkarrow "github.com/grafana/grafana-plugin-sdk-go/v3/data/arrow"
)

var update = flag.Bool("update", false, "update .golden.arrow files")

func TestEncode(t *testing.T) {
	df := goldenDF()
	b, err := sdkarrow.MarshalFrame(df)
	if err != nil {
		t.Fatal(err)
	}

	goldenFile := filepath.Join("testdata", "all_types.golden.arrow")

	if *update {
		if err := os.WriteFile(goldenFile, b, 0600); err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(goldenFile) // #nosec G304 -- Test file is read from testdata directory
	if err != nil {
		t.Fatal(err)
	}

	// Check for the same exact file after encode
	if !bytes.Equal(b, want) {
		// check if the file still represents the same frame or not
		newDf, err := sdkarrow.UnmarshalFrame(want)
		if err != nil {
			t.Fatal("unable to create frame from encoded arrow file")
		}

		if diff := cmp.Diff(df, newDf, data.FrameTestCompareOptions()...); diff != "" {
			t.Errorf("Arrow frame result mismatch (-want +got):\n%s", diff)
		}

		t.Fatalf("arrow file doesn't match golden file (new version?)")
	}
}

// protip: `go get github.com/apache/arrow/go/arrow/ipc/cmd/arrow-cat` (in GOPATH to install cmd).
// Then in shell: `arrow-cat data/arrow/testdata/all_types.golden.arrow`
// also: `go get github.com/apache/arrow/go/arrow/ipc/cmd/arrow-ls` to see metadata

func TestDecode(t *testing.T) {
	goldenFile := filepath.Join("testdata", "all_types.golden.arrow")
	b, err := os.ReadFile(goldenFile) // #nosec G304 -- Test file is read from testdata directory
	if err != nil {
		t.Fatal(err)
	}

	newDf, err := sdkarrow.UnmarshalFrame(b)
	if err != nil {
		t.Fatal(err)
	}

	df := goldenDF()

	if diff := cmp.Diff(df, newDf, data.FrameTestCompareOptions()...); diff != "" {
		t.Errorf("Result mismatch (-want +got):\n%s", diff)
	}
}

func TestEncodeAndDecodeDuplicateFieldNames(t *testing.T) {
	frame := data.NewFrame("frame_dup_field_names",
		data.NewField("Duplicate", nil, []bool{true, false}),
		data.NewField("Duplicate", nil, []bool{false, true}),
	)

	encoded, err := sdkarrow.MarshalFrame(frame)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := sdkarrow.UnmarshalFrame(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(frame, decoded, data.FrameTestCompareOptions()...); diff != "" {
		t.Errorf("Result mismatch (-want +got):\n%s", diff)
	}
}

func TestFrameMarshalArrowRowLenError(t *testing.T) {
	f := data.NewFrame("unequal length fields",
		data.NewField("1", nil, []string{}),
		data.NewField("1", nil, []string{"a"}),
	)
	_, err := sdkarrow.MarshalFrame(f)
	require.Error(t, err)
}

func TestFrameMarshalArrowNoFields(t *testing.T) {
	f := data.NewFrame("no fields")
	_, err := sdkarrow.MarshalFrame(f)
	require.NoError(t, err)
}

func TestFromRecord(t *testing.T) {
	df := goldenDF()
	b, err := sdkarrow.MarshalFrame(df)
	if err != nil {
		t.Fatal(err)
	}

	// Write golden data frame to file so we can read it back in via Record reader
	fd, err := os.CreateTemp("", "data-test-from-record")
	require.NoError(t, err)
	name := fd.Name()
	defer func() { _ = os.Remove(name) }()
	n, err := fd.Write(b)
	require.NoError(t, err)
	require.Equal(t, len(b), n)

	// Read serialised data frame back into Arrow Record.
	r, err := ipc.NewFileReader(fd)
	require.NoError(t, err)
	record, err := r.Read()
	require.NoError(t, err)

	// Convert Arrow record to data frame.
	got, err := sdkarrow.FrameFromRecord(record)
	require.NoError(t, err)

	if diff := cmp.Diff(df, got, data.FrameTestCompareOptions()...); diff != "" {
		t.Errorf("Result mismatch (-want +got):\n%s", diff)
	}
}

func TestFromRecordStringView(t *testing.T) {
	pool := memory.NewGoAllocator()
	require.NotNil(t, pool)
	schema := arrow.NewSchema([]arrow.Field{
		arrow.Field{Name: "sv", Type: &arrow.StringViewType{}, Nullable: false},
		arrow.Field{Name: "svn", Type: &arrow.StringViewType{}, Nullable: true},
	}, nil)
	require.NotNil(t, schema)
	b := array.NewRecordBuilder(pool, schema)
	defer b.Release()

	testStrings := []string{"foo", "", "", "🦥", "bar"}
	notNull := []bool{true, true, false, true, true}
	b.Field(0).(*array.StringViewBuilder).AppendValues(testStrings, nil)
	b.Field(1).(*array.StringViewBuilder).AppendValues(testStrings, notNull)
	record := b.NewRecordBatch()
	defer record.Release()

	got, err := sdkarrow.FrameFromRecord(record)
	require.NoError(t, err)

	want := data.NewFrame("",
		data.NewField("sv", data.Labels{}, testStrings),
		data.NewField("svn", data.Labels{}, []*string{
			new("foo"),
			new(""),
			nil,
			new("🦥"),
			new("bar"),
		}),
	)
	if diff := cmp.Diff(want, got, data.FrameTestCompareOptions()...); diff != "" {
		t.Errorf("Result mismatch (-want +got):\n%s", diff)
	}
}

// TestMarshalArrowShapes pins each shape's bytes by digest and checks cap == len, encoder agreement and a non-aliasing round trip.
func TestMarshalArrowShapes(t *testing.T) {
	shapes := arrowTestFrames()
	frames := make(data.Frames, len(shapes))
	for i, shape := range shapes {
		frames[i] = shape.frame
	}
	batch, err := sdkarrow.MarshalFrames(frames)
	require.NoError(t, err)
	require.Len(t, batch, len(shapes))

	for i, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			single, err := sdkarrow.MarshalFrame(shape.frame)
			require.NoError(t, err)
			require.Equal(t, single, batch[i], "MarshalFrames and MarshalFrame differ")
			require.LessOrEqual(t, cap(single), len(single)+len(single)/8, "MarshalFrame returned spare capacity")
			require.LessOrEqual(t, cap(batch[i]), len(batch[i])+len(batch[i])/8, "MarshalFrames returned spare capacity")

			sum := sha256.Sum256(single)
			require.Equal(t, shape.sha256, hex.EncodeToString(sum[:]), "encoding changed")

			got, err := sdkarrow.UnmarshalFrame(single)
			require.NoError(t, err)
			for k := range single {
				single[k] = 0
			}
			if diff := cmp.Diff(shape.frame, got, data.FrameTestCompareOptions()...); diff != "" {
				t.Errorf("Result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestUnmarshalArrowFrameV0297Encoding decodes the 4-byte validity bitmap variant that v0.297.0 wrote for small nullable string and JSON columns.
func TestUnmarshalArrowFrameV0297Encoding(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "nested_json.v0.297.0.arrow")) // #nosec G304 -- Test file is read from testdata directory
	require.NoError(t, err)
	got, err := sdkarrow.UnmarshalFrame(b)
	require.NoError(t, err)
	if diff := cmp.Diff(nestedJSONFrame(), got, data.FrameTestCompareOptions()...); diff != "" {
		t.Errorf("Result mismatch (-want +got):\n%s", diff)
	}
}

func TestUnmarshalArrowFrameInvalidInput(t *testing.T) {
	valid, err := sdkarrow.MarshalFrame(goldenDF())
	require.NoError(t, err)

	tests := []struct {
		name  string
		input []byte
	}{
		{name: "nil", input: nil},
		{name: "empty", input: []byte{}},
		{name: "magic only", input: []byte("ARROW1\x00\x00")},
		{name: "truncated half", input: valid[:len(valid)/2]},
		{name: "missing footer", input: valid[:len(valid)-10]},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := sdkarrow.UnmarshalFrame(tc.input)
			require.Error(t, err)
		})
	}
}

func TestUnmarshalArrowFrameUnalignedInput(t *testing.T) {
	encoded, err := sdkarrow.MarshalFrame(goldenDF())
	require.NoError(t, err)

	for offset := 1; offset < 8; offset++ {
		t.Run(fmt.Sprintf("offset %d", offset), func(t *testing.T) {
			input := make([]byte, offset+len(encoded))[offset:]
			copy(input, encoded)
			got, err := sdkarrow.UnmarshalFrame(input)
			require.NoError(t, err)
			if diff := cmp.Diff(goldenDF(), got, data.FrameTestCompareOptions()...); diff != "" {
				t.Errorf("Result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestUnmarshalArrowFrameDictionaryInput(t *testing.T) {
	mem := memory.DefaultAllocator
	dt := &arrow.DictionaryType{IndexType: arrow.PrimitiveTypes.Int32, ValueType: arrow.BinaryTypes.String}
	b := array.NewDictionaryBuilder(mem, dt).(*array.BinaryDictionaryBuilder)
	defer b.Release()
	require.NoError(t, b.AppendString("a"))
	arr := b.NewArray()
	defer arr.Release()

	schema := arrow.NewSchema([]arrow.Field{{Name: "s", Type: dt}}, nil)
	rec := array.NewRecordBatch(schema, []arrow.Array{arr}, 1)
	defer rec.Release()

	var buf bytes.Buffer
	fw, err := ipc.NewFileWriter(&buf, ipc.WithSchema(schema))
	require.NoError(t, err)
	require.NoError(t, fw.Write(rec))
	require.NoError(t, fw.Close())

	_, err = sdkarrow.UnmarshalFrame(buf.Bytes())
	require.EqualError(t, err, "unsupported conversion from arrow to sdk type for arrow type DICTIONARY")
}

func TestFrameToArrowTable(t *testing.T) {
	df := goldenDF()
	table, err := sdkarrow.FrameToTable(df)
	require.NoError(t, err)
	defer table.Release()

	rows, err := df.RowLen()
	require.NoError(t, err)
	require.Equal(t, int64(rows), table.NumRows())
	require.Equal(t, int64(len(df.Fields)), table.NumCols())

	reader := array.NewTableReader(table, -1)
	defer reader.Release()
	require.True(t, reader.Next())
	got, err := sdkarrow.FrameFromRecord(reader.RecordBatch())
	require.NoError(t, err)
	if diff := cmp.Diff(df, got, data.FrameTestCompareOptions()...); diff != "" {
		t.Errorf("Result mismatch (-want +got):\n%s", diff)
	}
}
