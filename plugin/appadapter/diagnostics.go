package appadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"

	"github.com/grafana/grafana-plugin-sdk-go/v3/app"
	pluginv3 "github.com/grafana/grafana-plugin-sdk-go/v3/genproto/pluginv3"
	"github.com/grafana/grafana-plugin-sdk-go/v3/logging"
	"github.com/grafana/grafana-plugin-sdk-go/v3/resource"
)

var _ pluginv3.DiagnosticsServiceServer = (*diagnosticsAdapter)(nil)

// NewDiagnosticsAdapter returns a [pluginv3.DiagnosticsServiceServer] backed by a.
//
// CheckHealth runs a's HealthChecks, then app.HealthCheckHandler if a implements it.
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
	handler, _ := a.(app.HealthCheckHandler)
	return &diagnosticsAdapter{
		app:      a,
		handler:  handler,
		gatherer: prometheus.Gatherers{prometheus.DefaultGatherer, registry},
	}
}

type diagnosticsAdapter struct {
	app      app.App
	handler  app.HealthCheckHandler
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

	res, err := d.handler.CheckHealth(ctx, healthCheckRequest(req))
	if err != nil {
		return nil, err
	}
	if res == nil {
		return healthResponse(pluginv3.CheckHealthResponse_HEALTH_STATUS_UNSPECIFIED, "", nil), nil
	}
	return healthResponse(healthStatusToProto(res.Status), res.Message, res.JSONDetails), nil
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

func healthCheckRequest(req *pluginv3.CheckHealthRequest) *app.HealthCheckRequest {
	out := &app.HealthCheckRequest{
		Namespace: req.GetNamespace(),
		Headers:   make(http.Header, len(req.GetHeaders())),
	}
	for k, v := range req.GetHeaders() {
		out.Headers.Set(k, v)
	}
	if p := req.GetParent(); p != nil {
		out.Parent = &app.HealthCheckParent{
			Resource:        p.GetResource(),
			Name:            p.GetName(),
			ResourceVersion: p.GetRv(),
			Raw:             p.GetRaw(),
		}
		if values := p.GetDecryptedSecureValues(); len(values) > 0 {
			out.Parent.DecryptedSecureValues = make(resource.DecryptedSecureValues, len(values))
			for k, v := range values {
				out.Parent.DecryptedSecureValues[k] = resource.RawSecureValue(v)
			}
		}
	}
	return out
}

func healthResponse(status pluginv3.CheckHealthResponse_HealthStatus, message string, details []byte) *pluginv3.CheckHealthResponse {
	return pluginv3.CheckHealthResponse_builder{Status: &status, Message: &message, JsonDetails: details}.Build()
}

func healthStatusToProto(s app.HealthStatus) pluginv3.CheckHealthResponse_HealthStatus {
	switch s {
	case app.HealthStatusOK:
		return pluginv3.CheckHealthResponse_HEALTH_STATUS_OK
	case app.HealthStatusError:
		return pluginv3.CheckHealthResponse_HEALTH_STATUS_ERROR
	default:
		return pluginv3.CheckHealthResponse_HEALTH_STATUS_UNSPECIFIED
	}
}
