package concurrent

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
	"github.com/stretchr/testify/require"
)

func Test_QueryData(t *testing.T) {
	t.Run("executes all queries concurrently", func(t *testing.T) {
		secondExecuted := make(chan bool, 1)
		fn := func(_ context.Context, query Query) (res backend.DataResponse) {
			if query.DataQuery.RefID == "A" {
				// Blocks until the second query is executed
				<-secondExecuted
			}
			if query.DataQuery.RefID == "B" {
				secondExecuted <- true
			}
			return backend.DataResponse{}
		}

		req := &backend.QueryDataRequest{}
		req.Queries = append(req.Queries, backend.DataQuery{RefID: "A"})
		req.Queries = append(req.Queries, backend.DataQuery{RefID: "B"})
		// Limit to 2 queries
		_, err := QueryData(context.Background(), req, fn, 2)
		require.NoError(t, err)
	})

	t.Run("executes all queries concurrently with limit", func(t *testing.T) {
		mux := sync.Mutex{}
		counter := 0
		fn := func(_ context.Context, query Query) (res backend.DataResponse) {
			mux.Lock()
			defer mux.Unlock()
			// Checks that the query with RefID "C" is executed after a previous query is done
			if query.DataQuery.RefID == "C" {
				if counter == 0 {
					return backend.DataResponse{
						Error: errors.New("query executed without respecting the limit"),
					}
				}
			}
			counter++
			return backend.DataResponse{}
		}

		req := &backend.QueryDataRequest{}
		req.Queries = append(req.Queries, backend.DataQuery{RefID: "A"})
		req.Queries = append(req.Queries, backend.DataQuery{RefID: "B"})
		req.Queries = append(req.Queries, backend.DataQuery{RefID: "C"})
		// Limit to 2 queries concurrently
		res, err := QueryData(context.Background(), req, fn, 2)
		require.NoError(t, err)
		require.Len(t, res.Responses, 3)
		require.Equal(t, nil, res.Responses["C"].Error)
	})

	t.Run("handles panics", func(t *testing.T) {
		fn := func(_ context.Context, query Query) (res backend.DataResponse) {
			if query.DataQuery.RefID == "A" {
				panic("panic")
			}
			return backend.DataResponse{}
		}

		req := &backend.QueryDataRequest{}
		req.Queries = append(req.Queries, backend.DataQuery{RefID: "A"})
		req.Queries = append(req.Queries, backend.DataQuery{RefID: "B"})
		// Limit to 2 queries
		res, err := QueryData(context.Background(), req, fn, 2)
		require.NoError(t, err)
		require.Len(t, res.Responses, 2)
		require.EqualError(t, res.Responses["A"].Error, "internal error while running query A")
		require.NotContains(t, res.Responses["A"].Error.Error(), "panic")
		require.Equal(t, backend.StatusInternal, res.Responses["A"].Status)
		require.Equal(t, backend.ErrorSourcePlugin, res.Responses["A"].ErrorSource)
		require.Equal(t, nil, res.Responses["B"].Error)
	})

	t.Run("handles panics of any type", func(t *testing.T) {
		for name, value := range map[string]any{"error": errors.New("boom"), "int": 42, "struct": struct{ A int }{1}} {
			t.Run(name, func(t *testing.T) {
				fn := func(_ context.Context, query Query) (res backend.DataResponse) {
					panic(value)
				}
				req := &backend.QueryDataRequest{Queries: []backend.DataQuery{{RefID: "A"}}}
				res, err := QueryData(context.Background(), req, fn, 1)
				require.NoError(t, err)
				require.EqualError(t, res.Responses["A"].Error, "internal error while running query A")
			})
		}
	})

	t.Run("logs the panic with the details needed to find it", func(t *testing.T) {
		var logged []any
		fn := func(_ context.Context, query Query) (res backend.DataResponse) { return panicsInNamedFunc() }
		old := log.DefaultLogger
		log.DefaultLogger = &captureLogger{Logger: old, onError: func(kv []any) { logged = kv }}
		defer func() { log.DefaultLogger = old }()

		req := &backend.QueryDataRequest{Queries: []backend.DataQuery{{RefID: "A", QueryType: "table"}}}
		_, err := QueryData(context.Background(), req, fn, 1)
		require.NoError(t, err)

		fields := map[string]any{}
		for i := 0; i+1 < len(logged); i += 2 {
			fields[logged[i].(string)] = logged[i+1]
		}
		require.Equal(t, "boom", fields["error"])
		require.Equal(t, "A", fields["refID"])
		require.Equal(t, "table", fields["queryType"])
		require.Contains(t, fields["stack"], "panicsInNamedFunc")
	})
}

// captureLogger records the arguments of the last Error call.
type captureLogger struct {
	log.Logger
	onError func(args []any)
}

func (l *captureLogger) Error(_ string, args ...any) { l.onError(args) }

func (l *captureLogger) FromContext(context.Context) log.Logger { return l }

// panicsInNamedFunc panics from a named function, so that the test can check that the logged
// stack contains the frame where the panic started.
//
//go:noinline
func panicsInNamedFunc() backend.DataResponse { panic("boom") }
