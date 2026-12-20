package devserver

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

// POST /api/http answers with newline-delimited JSON (application/x-ndjson): a streamEvent that
// says what the request called, one for each message the plugin sends, as it arrives, and a last
// one with the result. A request that cannot be resolved is a JSON error instead.

// streamEvent is one line of a streaming response.
type streamEvent struct {
	// ElapsedMS is the time since the call started, in milliseconds.
	ElapsedMS float64 `json:"elapsedMs"`
	// Call says what the request called. It is the first event.
	Call *callInfo `json:"call,omitempty"`
	// Chunk describes a message from the plugin: a queryChunk or a routeChunk.
	Chunk any `json:"chunk,omitempty"`
	// Result ends the stream, with the call's gRPC status.
	Result *callResponse `json:"result,omitempty"`
}

// timeRange holds two times, each epoch milliseconds, RFC 3339, "now", or "now" plus or minus a
// duration, such as "now-1h" or "now-7d".
type timeRange struct {
	From jsontext.Value `json:"from"`
	To   jsontext.Value `json:"to"`
}

// queryChunk describes a QueryChunkedDataResponse.
type queryChunk struct {
	RefID       string `json:"refId"`
	FrameID     string `json:"frameId,omitempty"`
	Status      int32  `json:"status,omitzero"`
	Error       string `json:"error,omitempty"`
	ErrorSource string `json:"errorSource,omitempty"`
	// Format is JSON or ARROW.
	Format string `json:"format,omitempty"`
	// Frame is the frame, for JSON frames.
	Frame jsontext.Value `json:"frame,omitempty"`
	// FrameBytes is the size of the encoded frame.
	FrameBytes int `json:"frameBytes,omitzero"`
}

// routeChunk describes a CallRouteResponse. Only the first chunk of a response has a code and
// headers.
type routeChunk struct {
	Code    int32               `json:"code,omitzero"`
	Headers map[string][]string `json:"headers,omitempty"`
	// Body is the chunk's body, if it is UTF-8 text, and BodyBase64 otherwise.
	Body       string `json:"body,omitempty"`
	BodyBase64 []byte `json:"bodyBase64,omitempty"`
}

// parseTime reads a time in one of the forms timeRange allows. A string of digits is epoch
// milliseconds, as Grafana sends them.
func parseTime(v jsontext.Value, now time.Time) (time.Time, error) {
	switch v.Kind() {
	case '0':
		var ms int64
		if err := json.Unmarshal(v, &ms); err != nil {
			return time.Time{}, err
		}
		return time.UnixMilli(ms), nil
	case '"':
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return time.Time{}, err
		}
		if ms, err := strconv.ParseInt(s, 10, 64); err == nil {
			return time.UnixMilli(ms), nil
		}
		if rest, ok := strings.CutPrefix(s, "now"); ok {
			if rest == "" {
				return now, nil
			}
			d, err := parseRelative(rest)
			if err != nil {
				return time.Time{}, fmt.Errorf("%q: use now, now-1h, now-7d or now+30m", s)
			}
			return now.Add(d), nil
		}
		return time.Parse(time.RFC3339, s)
	}
	return time.Time{}, errors.New(`use epoch milliseconds, RFC 3339 or "now-1h"`)
}

// parseRelative reads the part of a relative time after "now": a Go duration, or a sign, a
// number and one of Grafana's units s, m, h, d or w.
func parseRelative(s string) (time.Duration, error) {
	if d, err := time.ParseDuration(s); err == nil {
		return d, nil
	}
	if len(s) < 3 || (s[0] != '-' && s[0] != '+') {
		return 0, errors.New("not a relative time")
	}
	n, err := strconv.Atoi(s[1 : len(s)-1])
	if err != nil {
		return 0, err
	}
	unit := map[byte]time.Duration{'s': time.Second, 'm': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour, 'w': 7 * 24 * time.Hour}[s[len(s)-1]]
	if unit == 0 {
		return 0, errors.New("unknown unit")
	}
	d := time.Duration(n) * unit
	if s[0] == '-' {
		d = -d
	}
	return d, nil
}

// stringLists converts request headers to the protobuf form.
func stringLists(headers map[string][]string) map[string]*pluginproto.StringList {
	if len(headers) == 0 {
		return nil
	}
	m := make(map[string]*pluginproto.StringList, len(headers))
	for name, values := range headers {
		m[name] = pluginproto.StringList_builder{Values: values}.Build()
	}
	return m
}
