package queryclient

import (
	"bufio"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
)

// jsonLines is the media type of a streamed query response: one JSON record a line. Grafana's
// query service streams a request when its Accept header has this type and the request can be
// streamed, such as a request to one data source without expressions. The protocol is
// pkg/plugins/backendplugin/chunked/PROTOCOL.md in Grafana.
const jsonLines = "text/jsonl"

// record is one line of a streamed response: a chunk of one query's results, or a Kubernetes
// Status that ends a stream that failed.
type record struct {
	RefID       string         `json:"refId"`
	FrameID     string         `json:"frameId"`
	Frame       jsontext.Value `json:"frame"`
	Status      jsontext.Value `json:"status"`
	Error       string         `json:"error"`
	ErrorSource string         `json:"errorSource"`

	// The fields of a Kubernetes Status.
	Kind    string `json:"kind"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Code    int    `json:"code"`
}

// frameKey identifies a frame: frame IDs are unique within a refId.
type frameKey struct {
	refID, frameID string
}

// collector joins the chunks of a streamed response into the response Grafana sends when it
// does not stream.
type collector struct {
	responses backend.Responses
	frames    map[frameKey]*data.Frame
	// continued has the frame ID that continued each frame. A continued frame takes no more chunks.
	continued map[frameKey]string
}

// readJSONLines reads a streamed response to its end. Every query that is not hidden has a
// result, as in a response that is not streamed, even if the stream had no chunk for it.
func readJSONLines(body io.Reader, queries []Query) (*backend.QueryDataResponse, error) {
	c := &collector{responses: backend.Responses{}, frames: map[frameKey]*data.Frame{}, continued: map[frameKey]string{}}
	for _, q := range queries {
		if !q.Hide {
			c.responses[q.RefID] = backend.DataResponse{Status: backend.StatusOK}
		}
	}
	// Each line must be one complete record. A frame can exceed Scanner's 64 KiB default.
	lines := bufio.NewScanner(body)
	lines.Buffer(nil, math.MaxInt)
	records := 0
	for lines.Scan() {
		var rec record
		if err := json.Unmarshal(lines.Bytes(), &rec); err != nil {
			return nil, fmt.Errorf("query: read the response stream after %d records: %w", records, err)
		}
		if err := c.add(rec); err != nil {
			return nil, err
		}
		records++
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("query: read the response stream after %d records: %w", records, err)
	}
	return &backend.QueryDataResponse{Responses: c.responses}, nil
}

func (c *collector) add(rec record) error {
	if rec.Kind == "Status" || (rec.Kind == "" && rec.RefID == "" && string(rec.Status) == `"Failure"`) {
		// The stream failed after it started: the results so far are not complete.
		if string(rec.Status) != `"Failure"` {
			return fmt.Errorf("query: the response stream has a Status that is not a failure: %s", rec.Status)
		}
		code := rec.Code
		if code == 0 {
			code = 500
		}
		return &Error{StatusCode: code, Reason: rec.Reason, Message: rec.Message}
	}
	if rec.RefID == "" {
		return errors.New("query: the response stream has a record without a refId")
	}
	var status int32
	if rec.Status.Kind() == 'n' {
		return fmt.Errorf("query %q: status: expected a number, got null", rec.RefID)
	}
	if len(rec.Status) > 0 {
		if err := json.Unmarshal(rec.Status, &status); err != nil {
			return fmt.Errorf("query %q: status: %w", rec.RefID, err)
		}
	}

	rsp, ok := c.responses[rec.RefID]
	if !ok {
		rsp.Status = backend.StatusOK
	}
	// An error replaces the earlier one, with its status: 500 when it has none. A status without
	// an error does not replace a failure.
	switch {
	case rec.Error != "":
		rsp.Error = errors.New(rec.Error)
		rsp.ErrorSource = backend.ErrorSource(rec.ErrorSource)
		rsp.Status = backend.Status(status)
		if status == 0 {
			rsp.Status = backend.StatusInternal
		}
	case status != 0 && (rsp.Status == 0 || (rsp.Status >= 200 && rsp.Status < 300)):
		rsp.Status = backend.Status(status)
	}
	if rec.Frame != nil {
		frame, err := c.addFrame(rec)
		if err != nil {
			return fmt.Errorf("query %q: frame %q: %w", rec.RefID, rec.FrameID, err)
		}
		if frame != nil {
			rsp.Frames = append(rsp.Frames, frame)
		}
	}
	c.responses[rec.RefID] = rsp
	return nil
}

// addFrame adds a chunk to its frame. It returns the frame when the chunk starts one.
func (c *collector) addFrame(rec record) (*data.Frame, error) {
	if string(rec.Frame) == "null" {
		return nil, errors.New("the frame is null")
	}
	key := frameKey{rec.RefID, rec.FrameID}
	if by, ok := c.continued[key]; ok {
		return nil, fmt.Errorf("frame %q continued it, so it takes no more chunks", by)
	}
	// The general frame decoder also accepts schema-only frames. A query chunk
	// must carry data, even when its columns have zero rows.
	var chunk struct {
		Schema *struct{} `json:"schema"`
		Data   *struct{} `json:"data"`
	}
	if err := json.Unmarshal(rec.Frame, &chunk); err != nil {
		return nil, err
	}
	if chunk.Data == nil {
		return nil, errors.New("the chunk has no data")
	}
	if frame, ok := c.frames[key]; ok {
		return nil, data.AppendJSONData(frame, rec.Frame)
	}
	if chunk.Schema == nil {
		return nil, errors.New("the first chunk has no schema")
	}
	frame := &data.Frame{}
	if err := json.Unmarshal(rec.Frame, frame); err != nil {
		return nil, err
	}
	// A chunk without a frame ID is a frame of its own: no later chunk adds to it.
	if rec.FrameID == "" {
		return frame, nil
	}
	if frame.Meta == nil || frame.Meta.Continues == nil {
		c.frames[key] = frame
		return frame, nil
	}
	// The frame continues an earlier one, with more fields: join them.
	earlierKey := frameKey{rec.RefID, frame.Meta.Continues.FrameID}
	if by, ok := c.continued[earlierKey]; ok {
		return nil, fmt.Errorf("it continues frame %q, which frame %q already continued", earlierKey.frameID, by)
	}
	earlier, ok := c.frames[earlierKey]
	if !ok {
		return nil, fmt.Errorf("it continues frame %q, which is not in the response", earlierKey.frameID)
	}
	if err := data.JoinContinuation(earlier, frame); err != nil {
		return nil, err
	}
	c.continued[earlierKey] = rec.FrameID
	delete(c.frames, earlierKey)
	// Later chunks of this frame ID add rows to the joined frame, which is already in the response.
	c.frames[key] = earlier
	return nil, nil
}
