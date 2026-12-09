// Package arrowcodec connects package data/arrow to the packages that put frames on the wire.
//
// Package data/arrow sets Arrow when it is imported. Packages such as backend read it to
// decide whether to encode frames as Arrow or as JSON, so that they never import arrow-go
// themselves. See the documentation of data/arrow.
package arrowcodec

import (
	"errors"

	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

// Codec encodes and decodes frames as Arrow IPC files.
type Codec interface {
	MarshalFrame(f *data.Frame) ([]byte, error)
	MarshalFrames(frames data.Frames) ([][]byte, error)
	UnmarshalFrame(b []byte) (*data.Frame, error)
}

// Arrow is the Arrow codec. It is nil unless the program imports data/arrow.
var Arrow Codec

// ErrNotLinked is returned when frames are Arrow encoded but data/arrow is not imported.
var ErrNotLinked = errors.New("the frames are encoded as Arrow: import github.com/grafana/grafana-plugin-sdk-go/v3/data/arrow to decode them")
