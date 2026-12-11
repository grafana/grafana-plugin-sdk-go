package concurrent

import (
	"context"
	"fmt"
	"net/http"
	"runtime/debug"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
	"golang.org/x/sync/errgroup"
)

type splitResponse struct {
	response backend.DataResponse
	refID    string
}

// Query is a single query to be executed concurrently
// Index is the index of the query in the request
// PluginContext is the plugin context
// Headers are the HTTP headers of the request
// DataQuery is the query to be executed
type Query struct {
	PluginContext backend.PluginContext
	Headers       http.Header
	DataQuery     backend.DataQuery
}

// QueryDataFunc is the function that plugins need to define to execute a single query
type QueryDataFunc func(ctx context.Context, query Query) (res backend.DataResponse)

// QueryData executes all queries from a request concurrently, using the provided function to execute each query.
// The concurrency limit is set by the limit parameter. A negative limit means no limit.
func QueryData(ctx context.Context, req *backend.QueryDataRequest, fn QueryDataFunc, limit int) (*backend.QueryDataResponse, error) {
	ctxLogger := log.DefaultLogger.FromContext(ctx)
	ctxLogger.Debug("Concurrent QueryData", "queries", len(req.Queries))

	if limit <= 0 || limit > 10 {
		ctxLogger.Warn("QueryData concurrency limit is not set or is too high, setting to 10", "limit", limit)
		limit = 10
	}

	headers := req.GetHTTPHeaders()
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(limit)
	rchan := make(chan splitResponse, len(req.Queries))

	recoveryFn := func(q backend.DataQuery) {
		if r := recover(); r != nil {
			// Log the panic as a single line with the details needed to find the cause. The
			// stack goes in a field so it stays in one log line: per-line log sampling can
			// drop most lines of a multi-line stack trace printed to stderr.
			ctxLogger.Error("query datasource panic",
				"error", fmt.Sprint(r),
				"refID", q.RefID,
				"queryType", q.QueryType,
				"stack", string(debug.Stack()),
			)
			// The panic text can contain internal details, so it is logged and not returned.
			rchan <- splitResponse{backend.DataResponse{
				Status:      backend.StatusInternal,
				ErrorSource: backend.ErrorSourcePlugin,
				Error:       fmt.Errorf("internal error while running query %s", q.RefID),
			}, q.RefID}
		}
	}

	// Execute each query and store the results by query RefID
	for _, q := range req.Queries {
		iQuery := q
		g.Go(func() error {
			// Handle panics from the query execution
			defer recoveryFn(iQuery)

			ctxLogger.Debug("Starting single query", "query", iQuery.RefID)
			res := fn(ctx, Query{
				PluginContext: req.PluginContext,
				Headers:       headers,
				DataQuery:     iQuery,
			})
			ctxLogger.Debug("Finished single query", "query", iQuery.RefID)
			rchan <- splitResponse{res, iQuery.RefID}
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}
	close(rchan)

	response := backend.NewQueryDataResponse()
	for result := range rchan {
		response.Responses[result.refID] = result.response
	}

	return response, nil
}
