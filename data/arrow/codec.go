package arrow

import (
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/arrowcodec"
)

func init() { //nolint:gochecknoinits // importing this package is what turns Arrow on, see the package documentation
	arrowcodec.Arrow = codec{}
}

// codec is the Arrow codec that this package registers with internal/arrowcodec.
type codec struct{}

func (codec) MarshalFrame(f *data.Frame) ([]byte, error)         { return MarshalFrame(f) }
func (codec) MarshalFrames(frames data.Frames) ([][]byte, error) { return MarshalFrames(frames) }
func (codec) UnmarshalFrame(b []byte) (*data.Frame, error)       { return UnmarshalFrame(b) }
