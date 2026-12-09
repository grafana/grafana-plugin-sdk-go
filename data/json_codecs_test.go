package data_test

import (
	jsonv2 "encoding/json/v2"
	"github.com/grafana/grafana-plugin-sdk-go/v3/data"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/v3/internal/sdkjson"
)

// codecs lists both JSON codecs. Tests run a subtest for each and call use(t) first.
var codecs = []codec{{"jsoniter", false}, {"v2", true}}

type codec struct {
	name string
	v2   bool
}

// use switches to the codec until the test ends.
func (c codec) use(t *testing.T) {
	t.Helper()
	t.Cleanup(sdkjson.SetV2(c.v2))
}

func (c codec) jsonOptions() jsonv2.Options {
	if c.v2 {
		return data.ExperimentalJSONV2Options()
	}
	return nil
}
