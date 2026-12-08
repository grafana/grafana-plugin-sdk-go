package headertest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/httpclient"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
)

type fakeJSONData struct {
	OAuthPassThru bool     `json:"oauthPassThru"`
	KeepCookies   []string `json:"keepCookies"`
}

// fakeDatasource is a minimal plugin that builds its client like a typical
// data source: forwarding is switched on from jsonData and basic auth is
// configured from the instance settings.
type fakeDatasource struct {
	url    string
	client *http.Client
}

type factoryOpts struct {
	basicAuthFirst bool
	leakEncoding   bool
	dropForwarding bool
	dropIDToken    bool
}

func newFactory(o factoryOpts) func(ctx context.Context, s backend.DataSourceInstanceSettings) (instancemgmt.Instance, error) {
	return func(ctx context.Context, s backend.DataSourceInstanceSettings) (instancemgmt.Instance, error) {
		var jd fakeJSONData
		if len(s.JSONData) > 0 {
			if err := json.Unmarshal(s.JSONData, &jd); err != nil {
				return nil, err
			}
		}
		opts, err := s.HTTPClientOptions(ctx)
		if err != nil {
			return nil, err
		}
		opts.ForwardHTTPHeaders = !o.dropForwarding && (jd.OAuthPassThru || len(jd.KeepCookies) > 0)
		if !o.basicAuthFirst {
			opts.ConfigureMiddleware = httpclient.ConfigureBasicAuthAfterContextualMiddleware
		}
		if !o.leakEncoding {
			opts.Middlewares = append(httpclient.DefaultMiddlewares(), httpclient.NamedMiddlewareFunc("DropAcceptEncoding", func(_ httpclient.Options, next http.RoundTripper) http.RoundTripper {
				return httpclient.RoundTripperFunc(func(req *http.Request) (*http.Response, error) {
					req.Header.Del("Accept-Encoding")
					return next.RoundTrip(req)
				})
			}))
		}
		if o.dropIDToken {
			opts.Middlewares = append(opts.Middlewares, httpclient.NamedMiddlewareFunc("DropIDToken", func(_ httpclient.Options, next http.RoundTripper) http.RoundTripper {
				return httpclient.RoundTripperFunc(func(req *http.Request) (*http.Response, error) {
					req.Header.Del("X-Id-Token")
					return next.RoundTrip(req)
				})
			}))
		}
		client, err := httpclient.New(opts)
		if err != nil {
			return nil, err
		}
		return &fakeDatasource{url: s.URL, client: client}, nil
	}
}

func (d *fakeDatasource) do(ctx context.Context, method string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, method, d.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	res, err := d.client.Do(req)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func queryDriver(ctx context.Context, inst instancemgmt.Instance, _ *backend.QueryDataRequest) error {
	return inst.(*fakeDatasource).do(ctx, http.MethodGet, nil)
}

func resourceDriver(ctx context.Context, inst instancemgmt.Instance, _ *backend.CallResourceRequest, _ backend.CallResourceResponseSender) error {
	return inst.(*fakeDatasource).do(ctx, http.MethodPost, []byte(`{}`))
}

func config(o factoryOpts) Config {
	return Config{
		Factory:               newFactory(o),
		Query:                 queryDriver,
		Resource:              resourceDriver,
		OAuthPassThruJSONData: json.RawMessage(`{"oauthPassThru":true}`),
		StripsAcceptEncoding:  true,
		KeepCookiesJSONData:   json.RawMessage(`{"keepCookies":["session"]}`),
	}
}

func TestRun(t *testing.T) {
	t.Run("a conforming plugin passes every case", func(t *testing.T) {
		Run(t, config(factoryOpts{}))
	})

	t.Run("a plugin that does not forward X-Id-Token passes", func(t *testing.T) {
		Run(t, config(factoryOpts{dropIDToken: true}))
	})

	t.Run("basic auth first order passes with BasicAuthWins", func(t *testing.T) {
		cfg := config(factoryOpts{basicAuthFirst: true})
		cfg.BasicAuthWins = true
		Run(t, cfg)
	})
}

// fakeReporter collects failures instead of failing the surrounding test.
type fakeReporter struct {
	failed   bool
	messages []string
	skipped  bool
	cleanups []func()
}

func (f *fakeReporter) Errorf(format string, args ...any) {
	f.failed = true
	f.messages = append(f.messages, fmt.Sprintf(format, args...))
}
func (f *fakeReporter) FailNow()             { f.failed = true; runtime.Goexit() }
func (f *fakeReporter) Helper()              {}
func (f *fakeReporter) Cleanup(fn func())    { f.cleanups = append(f.cleanups, fn) }
func (f *fakeReporter) Skipf(string, ...any) { f.skipped = true; runtime.Goexit() }

// runCases runs every case against cfg and returns the names of the failed ones.
func runCases(cfg Config) []string {
	var failed []string
	for _, tc := range cases {
		f := &fakeReporter{}
		done := make(chan struct{})
		go func() {
			defer close(done)
			tc.run(f, cfg)
		}()
		<-done
		for _, fn := range f.cleanups {
			fn()
		}
		if f.failed {
			failed = append(failed, tc.name)
		}
	}
	return failed
}

// TestRunDetectsViolations runs the cases against plugins with a known defect
// and checks that the matching case, and only that case, fails.
func TestRunDetectsViolations(t *testing.T) {
	tests := []struct {
		name   string
		opts   factoryOpts
		failed []string
	}{
		{
			name:   "conforming plugin",
			opts:   factoryOpts{},
			failed: nil,
		},
		{
			name: "forwarding dropped",
			opts: factoryOpts{dropForwarding: true},
			failed: []string{
				"Authorization is forwarded with oauthPassThru",
				"Cookie is forwarded with keepCookies",
				"Content-Type is forwarded on CallResource",
				"forwarded Authorization versus configured basic auth",
			},
		},
		{
			name:   "basic auth beats forwarded bearer",
			opts:   factoryOpts{basicAuthFirst: true},
			failed: []string{"forwarded Authorization versus configured basic auth"},
		},
		{
			name:   "accept encoding leaks",
			opts:   factoryOpts{leakEncoding: true},
			failed: []string{"Accept-Encoding is not forwarded on QueryData"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.ElementsMatch(t, tc.failed, runCases(config(tc.opts)))
		})
	}
}

// TestNewHeaderMiddlewareIsExported checks that the exported constructor
// behaves like the middleware installed by Serve: a forwarded header reaches
// the wire only when the client forwards HTTP headers.
func TestNewHeaderMiddlewareIsExported(t *testing.T) {
	for _, forward := range []bool{true, false} {
		t.Run(fmt.Sprintf("ForwardHTTPHeaders=%t", forward), func(t *testing.T) {
			var got http.Header
			upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = r.Header.Clone()
			}))
			t.Cleanup(upstream.Close)

			client, err := httpclient.New(httpclient.Options{ForwardHTTPHeaders: forward})
			require.NoError(t, err)

			final := backend.QueryDataHandlerFunc(func(ctx context.Context, _ *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstream.URL, nil)
				require.NoError(t, err)
				res, err := client.Do(req)
				require.NoError(t, err)
				require.NoError(t, res.Body.Close())
				return backend.NewQueryDataResponse(), nil
			})
			h, err := backend.HandlerFromMiddlewares(backend.Handlers{QueryDataHandler: final}, backend.NewHeaderMiddleware())
			require.NoError(t, err)

			req := &backend.QueryDataRequest{}
			req.SetHTTPHeader("Authorization", "Bearer 123")
			_, err = h.QueryData(context.Background(), req)
			require.NoError(t, err)

			if forward {
				assert.Equal(t, "Bearer 123", got.Get("Authorization"))
			} else {
				assert.Empty(t, got.Get("Authorization"))
			}
		})
	}
}

// TestAcceptEncodingIsOptIn checks that the Accept-Encoding case runs only when
// StripsAcceptEncoding is set, independently of OAuthPassThruJSONData.
func TestAcceptEncodingIsOptIn(t *testing.T) {
	cfg := config(factoryOpts{leakEncoding: true})
	cfg.StripsAcceptEncoding = false
	assert.Empty(t, runCases(cfg))

	cfg.StripsAcceptEncoding = true
	assert.Equal(t, []string{"Accept-Encoding is not forwarded on QueryData"}, runCases(cfg))
}

// TestDriverErrorReportedWithoutRequest checks that the error returned by the
// query driver is part of the failure message when the upstream got no request,
// and is left out when it did.
func TestDriverErrorReportedWithoutRequest(t *testing.T) {
	run := func(driver QueryDriver) *fakeReporter {
		cfg := config(factoryOpts{})
		cfg.Query = driver
		f := &fakeReporter{}
		done := make(chan struct{})
		go func() {
			defer close(done)
			cases[0].run(f, cfg)
		}()
		<-done
		for _, fn := range f.cleanups {
			fn()
		}
		return f
	}

	f := run(func(context.Context, instancemgmt.Instance, *backend.QueryDataRequest) error {
		return errors.New("driver exploded")
	})
	require.True(t, f.failed)
	require.NotEmpty(t, f.messages)
	assert.Contains(t, strings.Join(f.messages, "\n"), "driver exploded")

	f = run(func(ctx context.Context, inst instancemgmt.Instance, req *backend.QueryDataRequest) error {
		_ = queryDriver(ctx, inst, req)
		return errors.New("late error")
	})
	assert.False(t, f.failed)
	assert.NotContains(t, strings.Join(f.messages, "\n"), "late error")
}
