package data

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestArrowEncoderMatchesMarshalArrowAndOwnsOutputs(t *testing.T) {
	encoder := NewArrowEncoder()
	small := NewFrame("small", NewField("value", nil, []int64{1}))
	largeValues := make([]int64, 11_000)
	large := NewFrame("large", NewField("value", nil, largeValues))

	first, err := encoder.MarshalArrow(small)
	require.NoError(t, err)
	firstCopy := bytes.Clone(first)
	require.Equal(t, mustMarshalArrow(t, small), first)
	require.LessOrEqual(t, cap(first), len(first)+len(first)/8)
	require.Less(t, encoder.buf.Cap(), arrowEncoderScratchLimit)

	largeBytes, err := encoder.MarshalArrow(large)
	require.NoError(t, err)
	largeCopy := bytes.Clone(largeBytes)
	require.Equal(t, mustMarshalArrow(t, large), largeBytes)
	require.GreaterOrEqual(t, len(largeBytes), arrowEncoderScratchLimit)
	require.LessOrEqual(t, cap(largeBytes), len(largeBytes)+len(largeBytes)/8)
	require.Zero(t, encoder.buf.Cap(), "large output must transfer ownership and discard scratch")
	require.Equal(t, firstCopy, first, "a later large encoding must not mutate a retained output")

	last, err := encoder.MarshalArrow(small)
	require.NoError(t, err)
	require.Equal(t, mustMarshalArrow(t, small), last)
	require.Equal(t, firstCopy, first, "a later small encoding must not mutate an earlier output")
	require.NotSame(t, &first[0], &last[0])
	require.Less(t, encoder.buf.Cap(), arrowEncoderScratchLimit)
	for range 3 {
		_, err = encoder.MarshalArrow(large)
		require.NoError(t, err)
		_, err = encoder.MarshalArrow(small)
		require.NoError(t, err)
	}
	require.Equal(t, largeCopy, largeBytes, "later encodings must not mutate a retained large output")
}

func TestArrowEncoderErrorDropsScratchAndCanRetry(t *testing.T) {
	encoder := NewArrowEncoder()
	valid := NewFrame("valid", NewField("value", nil, []int64{1}))
	_, err := encoder.MarshalArrow(valid)
	require.NoError(t, err)
	require.Positive(t, encoder.buf.Cap())
	invalid := NewFrame("invalid",
		NewField("a", nil, []int64{}),
		NewField("b", nil, []int64{1}),
	)
	_, err = encoder.MarshalArrow(invalid)
	require.Error(t, err)
	require.Zero(t, encoder.buf.Cap())

	got, err := encoder.MarshalArrow(valid)
	require.NoError(t, err)
	require.Equal(t, mustMarshalArrow(t, valid), got)
}

func TestArrowEncoderDiscardsOversizedCapacityForSmallOutput(t *testing.T) {
	encoder := NewArrowEncoder()
	encoder.buf.Grow(arrowEncoderScratchLimit)
	frame := NewFrame("small", NewField("value", nil, []int64{1}))
	got, err := encoder.MarshalArrow(frame)
	require.NoError(t, err)
	require.Less(t, len(got), arrowEncoderScratchLimit)
	require.Equal(t, mustMarshalArrow(t, frame), got)
	require.LessOrEqual(t, cap(got), len(got)+len(got)/8)
	require.Zero(t, encoder.buf.Cap())
}

func mustMarshalArrow(t *testing.T, frame *Frame) []byte {
	t.Helper()
	encoded, err := frame.MarshalArrow()
	require.NoError(t, err)
	return encoded
}
