package appadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
)

var _ pluginv3.DiagnosticsServiceServer = (*diagnosticsAdapter)(nil)

// CheckHealthHandler is optionally implemented by an App to answer the host's health checks,
// for example to test the credentials in the settings object the request carries as its parent.
// It takes and returns the generated protobuf types: v3 puts no hand-written types in front of
// them.
//
// The adapter runs the App's HealthChecks first: if any of them fails, the check reports an error
// without calling CheckHealth. An error returned by CheckHealth fails the request itself; report a
// failed check as a response with HEALTH_STATUS_ERROR instead.
type CheckHealthHandler interface {
	CheckHealth(ctx context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error)
}

// NewDiagnosticsAdapter returns a [pluginv3.DiagnosticsServiceServer] backed by a.
//
// CheckHealth runs a's HealthChecks, then [CheckHealthHandler] if a implements it.
// CollectMetrics returns the process's default Prometheus registry together with a's
// PrometheusCollectors, in the Prometheus text format.
func NewDiagnosticsAdapter(a app.App) pluginv3.DiagnosticsServiceServer {
	registry := prometheus.NewRegistry()
	for _, c := range a.PrometheusCollectors() {
		if err := registry.Register(c); err != nil {
			if _, ok := errors.AsType[prometheus.AlreadyRegisteredError](err); !ok {
				logging.DefaultLogger.Warn("Could not register app metrics collector", "error", err)
			}
		}
	}
	handler, _ := a.(CheckHealthHandler)
	return &diagnosticsAdapter{
		app:      a,
		handler:  handler,
		gatherer: prometheus.Gatherers{prometheus.DefaultGatherer, registry},
	}
}

type diagnosticsAdapter struct {
	app      app.App
	handler  CheckHealthHandler
	gatherer prometheus.Gatherer
}

type failedCheck struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

// CheckHealth implements [pluginv3.DiagnosticsServiceServer].
func (d *diagnosticsAdapter) CheckHealth(ctx context.Context, req *pluginv3.CheckHealthRequest) (*pluginv3.CheckHealthResponse, error) {
	checks := d.app.HealthChecks()
	var failed []failedCheck
	for _, check := range checks {
		if err := check.HealthCheck(ctx); err != nil {
			failed = append(failed, failedCheck{Name: check.HealthCheckName(), Error: err.Error()})
		}
	}
	if len(failed) > 0 {
		details, err := json.Marshal(map[string]any{"failedChecks": failed})
		if err != nil {
			return nil, err
		}
		names := make([]string, len(failed))
		for i, f := range failed {
			names[i] = f.Name
		}
		return healthResponse(pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR,
			fmt.Sprintf("%d of %d health checks failed: %s", len(failed), len(checks), strings.Join(names, ", ")), details), nil
	}

	if d.handler == nil {
		msg := "OK"
		if len(checks) > 0 {
			msg = fmt.Sprintf("%d health checks passed", len(checks))
		}
		return healthResponse(pluginv3.CheckHealthResponse_HEALTH_STATUS_OK, msg, nil), nil
	}

	res, err := d.handler.CheckHealth(ctx, req)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return healthResponse(pluginv3.CheckHealthResponse_HEALTH_STATUS_UNSPECIFIED, "", nil), nil
	}
	return res, nil
}

// CollectMetrics implements [pluginv3.DiagnosticsServiceServer].
func (d *diagnosticsAdapter) CollectMetrics(_ context.Context, _ *pluginv3.CollectMetricsRequest) (*pluginv3.CollectMetricsResponse, error) {
	families, err := d.gatherer.Gather()
	if err != nil && len(families) == 0 {
		return nil, err
	}
	if err != nil {
		// Gatherers returns what it could gather along with the error.
		logging.DefaultLogger.Warn("Some metrics could not be gathered", "error", err)
	}
	var buf bytes.Buffer
	for _, mf := range families {
		if _, err := expfmt.MetricFamilyToText(&buf, mf); err != nil {
			return nil, err
		}
	}
	return pluginv3.CollectMetricsResponse_builder{
		Metrics: pluginv3.CollectMetricsResponse_Payload_builder{Prometheus: buf.Bytes()}.Build(),
	}.Build(), nil
}

func healthResponse(status pluginv3.CheckHealthResponse_HealthStatus, message string, details []byte) *pluginv3.CheckHealthResponse {
	return pluginv3.CheckHealthResponse_builder{Status: &status, Message: &message, JsonDetails: details}.Build()
}
