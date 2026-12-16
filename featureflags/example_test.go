package featureflags_test

import (
	"context"
	"fmt"
	"log"

	"github.com/open-feature/go-sdk/openfeature"

	"github.com/grafana/grafana-plugin-sdk-go/v3/featureflags"
)

func Example() {
	// This example stands in for the environment Grafana gives the plugin. A
	// plugin calls featureflags.New() without WithLookup, once, at startup.
	grafanaEnv := map[string]string{"GF_INSTANCE_FEATURE_TOGGLES_ENABLE": "newQueryEditor"}
	lookup := func(key string) (string, bool) {
		v, ok := grafanaEnv[key]
		return v, ok
	}

	flags, err := featureflags.New(featureflags.WithLookup(lookup))
	if err != nil {
		log.Fatal(err)
	}

	// In a handler, pass the handler's context: the client targets the
	// request's namespace. On error, the value is the default passed in.
	ctx := context.Background()
	newEditor, _ := flags.BooleanValue(ctx, "newQueryEditor", false, openfeature.EvaluationContext{})
	betaPanel, _ := flags.BooleanValue(ctx, "betaPanel", false, openfeature.EvaluationContext{})
	fmt.Println(newEditor, betaPanel)
	// Output: true false
}
