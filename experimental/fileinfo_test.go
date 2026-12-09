package experimental

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFolderInfoFrame(t *testing.T) {
	frame, err := GetDirectoryFrame(".", false)
	require.NoError(t, err)

	names := frame.Fields[0]
	found := false
	for i := range names.Len() {
		if names.At(i) == "fileinfo.go" {
			found = true
		}
	}
	require.True(t, found, "the frame lists fileinfo.go")
}
