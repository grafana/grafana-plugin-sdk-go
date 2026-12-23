package queryclient_test

import (
	"context"
	"fmt"

	"github.com/grafana/grafana-plugin-sdk-go/v3/grafanaclient"
	"github.com/grafana/grafana-plugin-sdk-go/v3/queryclient"
)

// A plugin makes one Client in Configure and queries a data source with the context of the
// request it is handling, so the query runs as that request's caller.
func Example() {
	api, err := grafanaclient.New()
	if err != nil {
		fmt.Println(err)
		return
	}
	queries := queryclient.New(api)

	handle := func(ctx context.Context) error {
		rsp, err := queries.Query(ctx, queryclient.Request{
			From: "now-1h",
			To:   "now",
			Queries: []queryclient.Query{{
				RefID:      "A",
				Datasource: queryclient.DataSourceRef{Type: "prometheus", UID: "prometheus"},
				Model:      map[string]any{"expr": "up"},
			}},
		})
		if err != nil {
			return err
		}
		if res := rsp.Responses["A"]; res.Error != nil {
			return res.Error
		}
		fmt.Println(len(rsp.Responses["A"].Frames))
		return nil
	}
	_ = handle
}
