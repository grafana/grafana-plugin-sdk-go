// Package arrow encodes and decodes data frames as Apache Arrow IPC files.
//
// # Arrow is off by default
//
// In v3, plugins send data frames to Grafana as JSON. They use Arrow only when they import this
// package, usually with a blank import in the main package of the plugin:
//
//	import _ "github.com/grafana/grafana-plugin-sdk-go/v3/data/arrow"
//
// A plugin that does not import it does not link github.com/apache/arrow-go, which makes its
// binary smaller. Packages data and backend never import arrow-go.
//
// JSON frames need a Grafana version that accepts them: Grafana 13.0.0 or later. A plugin that
// must work with an older Grafana imports this package.
//
// # How the import turns Arrow on
//
// The init function of this package registers its codec in the internal package
// internal/arrowcodec. Package backend reads it there when it puts frames on the wire:
//
//   - A QueryData response (backend.ConvertToProtobuf.QueryDataResponse) and the chunks of a
//     QueryChunkedData response (backend.NewChunkedDataWriter) are Arrow when the request asks
//     for backend.DataFrameFormat_ARROW and the codec is registered. Otherwise they are JSON.
//     DataFrameFormat_ARROW is the zero value of the request format, so a request that does not
//     set a format gets Arrow from a plugin that imports this package and JSON from one that
//     does not. Each response says which format its frames have.
//   - A request for backend.DataFrameFormat_JSON gets JSON either way.
//   - queryclient.Client.Query also accepts Grafana's protobuf query response, whose frames are
//     Arrow, and reads it with the registered codec. Without it, Query asks only for JSON.
//
// Stream packets (backend.StreamSender and backend.NewInitialFrame) are always JSON.
//
// # From v0
//
// The Arrow functions of v0's data package moved here:
//
//	(*data.Frame).MarshalArrow()      MarshalFrame(f)
//	data.Frames.MarshalArrow()        MarshalFrames(frames)
//	data.UnmarshalArrowFrame(b)       UnmarshalFrame(b)
//	data.UnmarshalArrowFrames(bs)     UnmarshalFrames(bs)
//	data.FromArrowRecord(record)      FrameFromRecord(record)
//	data.FrameToArrowTable(f)         FrameToTable(f)
//	data.ArrowToJSON(record, inc)     RecordToJSON(record, inc)
//	data.ArrowBufferToJSON(b, inc)    BufferToJSON(b, inc)
//
// This package is EXPERIMENTAL and will change.
package arrow
