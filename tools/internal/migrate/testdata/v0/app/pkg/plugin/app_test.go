package plugin

import (
	"context"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
)

// testLogger records the messages of a test.
type testLogger struct{ messages []string }

func (l *testLogger) Debug(msg string, _ ...any) { l.messages = append(l.messages, msg) }
func (l *testLogger) Info(msg string, _ ...any)  { l.messages = append(l.messages, msg) }
func (l *testLogger) Warn(msg string, _ ...any)  { l.messages = append(l.messages, msg) }
func (l *testLogger) Error(msg string, _ ...any) { l.messages = append(l.messages, msg) }

// FromContext returns the logger.
func (l *testLogger) FromContext(context.Context) log.Logger { return l }

func TestCheckHealth(t *testing.T) {
	inst, err := NewApp(context.Background(), backend.AppInstanceSettings{JSONData: []byte(`{"apiUrl":"http://api"}`)})
	if err != nil {
		t.Fatal(err)
	}
	res, err := inst.(*App).CheckHealth(context.Background(), &backend.CheckHealthRequest{})
	if err != nil || res.Status != backend.HealthStatusOk {
		t.Fatalf("health: %v, %v", res, err)
	}
}
