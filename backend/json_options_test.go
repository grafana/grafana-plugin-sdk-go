package backend_test

import (
	"bytes"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/backend"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

func TestExperimentalJSONV2OptionsSelectedPerCall(t *testing.T) {
	t.Cleanup(sdkjson.SetV2(false))
	for name, response := range streamTestResponses(t) {
		t.Run(name, func(t *testing.T) {
			legacy := marshalWith(t, false, response)
			v2 := marshalWith(t, true, response)
			var wg sync.WaitGroup
			for range 4 {
				wg.Go(func() {
					for range 5 {
						// The process default stays legacy while other calls explicitly select v2.
						got, err := json.Marshal(response)
						if err != nil || !bytes.Equal(legacy, got) {
							t.Errorf("legacy encoding changed: %s, %v", got, err)
							return
						}
						var buf bytes.Buffer
						if err := jsonv2.MarshalWrite(&buf, response, backend.ExperimentalJSONV2Options()); err != nil {
							t.Error(err)
							return
						}
						if !bytes.Equal(v2, bytes.TrimSpace(buf.Bytes())) {
							t.Errorf("unexpected v2 encoding: %s", buf.Bytes())
							return
						}
						var decoded backend.QueryDataResponse
						if err := jsonv2.UnmarshalRead(bytes.NewReader(legacy), &decoded, backend.ExperimentalJSONV2Options()); err != nil {
							t.Error(err)
							return
						}
						got, err = jsonv2.Marshal(&decoded, backend.ExperimentalJSONV2Options())
						if err != nil || !bytes.Equal(v2, got) {
							t.Errorf("v2 round trip changed: %s, %v", got, err)
							return
						}
					}
				})
			}
			wg.Wait()
		})
	}
}

func TestExperimentalJSONV2OptionsSelectsNestedFrameDecoder(t *testing.T) {
	for _, c := range codecs {
		t.Run(c.name, func(t *testing.T) {
			c.use(t)
			// The legacy frame decoder panics on a null schema field. Explicit options
			// must reach the v2 frame decoder even when the process default is legacy.
			body := `{"results":{"A":{"frames":[{"schema":{"fields":[null]}}]}}}`
			var response backend.QueryDataResponse
			var err error
			require.NotPanics(t, func() { err = jsonv2.Unmarshal([]byte(body), &response, backend.ExperimentalJSONV2Options()) })
			require.ErrorContains(t, err, "null field")
		})
	}
}

func ExampleExperimentalJSONV2Options() {
	response := backend.NewQueryDataResponse()
	response.Responses["A"] = backend.DataResponse{Frames: data.Frames{
		data.NewFrame("", data.NewField("value", nil, []int64{42})),
	}}
	var body bytes.Buffer
	// Grafana can select this temporary hook behind a request-scoped rollout flag,
	// while other requests continue using the existing JSON response encoder.
	if err := jsonv2.MarshalWrite(&body, response, backend.ExperimentalJSONV2Options()); err != nil {
		panic(err)
	}
	fmt.Println(strings.TrimSpace(body.String()))
	// Output: {"results":{"A":{"status":200,"frames":[{"schema":{"fields":[{"name":"value","type":"number","typeInfo":{"frame":"int64"}}]},"data":{"values":[[42]]}}]}}}
}
