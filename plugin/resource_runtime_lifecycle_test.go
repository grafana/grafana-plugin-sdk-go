package plugin

import (
	"context"

	"errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"

	"github.com/grafana/grafana-plugin-sdk-go/v3/genproto/v3/plugin"
)

func TestResourceRuntimeIdleTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var closed atomic.Int32
		m, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
			return ResourceRuntime{Close: func() error { closed.Add(1); return nil }}, nil
		}, WithResourceRuntimeIdleTimeout(time.Minute))
		require.NoError(t, err)
		first, err := m.acquire(t.Context(), runtimeParent("a"))
		require.NoError(t, err)
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		require.Zero(t, closed.Load()) // Active requests are never idle.
		m.release(first)
		time.Sleep(30 * time.Second)
		again, err := m.acquire(t.Context(), runtimeParent("a"))
		require.NoError(t, err)
		require.Same(t, first, again)
		time.Sleep(time.Minute) // The earlier idle timer cannot retire this entry.
		synctest.Wait()
		require.Zero(t, closed.Load())
		m.release(again)
		time.Sleep(59 * time.Second)
		synctest.Wait()
		require.Zero(t, closed.Load())
		time.Sleep(time.Second)
		synctest.Wait()
		require.EqualValues(t, 1, closed.Load())
		require.Empty(t, m.entries)
		next, err := m.acquire(t.Context(), runtimeParent("a"))
		require.NoError(t, err)
		require.NotSame(t, first, next)
		m.release(next)
		require.NoError(t, m.close())
		time.Sleep(time.Hour)
		synctest.Wait()
		require.EqualValues(t, 2, closed.Load())
	})
}

func TestResourceRuntimeRevisionDrains(t *testing.T) {
	for _, versionChange := range []bool{false, true} {
		t.Run(map[bool]string{false: "revision", true: "api version"}[versionChange], func(t *testing.T) {
			closed := make(chan string, 4)
			m := testResourceRuntime(t, 10, func(_ context.Context, p *pluginproto.ResourceObject) (ResourceRuntime, error) {
				return ResourceRuntime{Close: func() error { closed <- p.GetVersion() + "/" + p.GetRv(); return nil }}, nil
			})
			old, err := m.acquire(t.Context(), runtimeParent("a"))
			require.NoError(t, err)
			alsoOld, err := m.acquire(t.Context(), runtimeParent("a"))
			require.NoError(t, err)
			require.Same(t, old, alsoOld)
			other, err := m.acquire(t.Context(), runtimeParent("b"))
			require.NoError(t, err)
			m.release(other)
			parent := runtimeParent("a")
			if versionChange {
				parent.SetVersion("v2")
			} else {
				parent.SetRv("2")
			}
			next, err := m.acquire(t.Context(), parent)
			require.NoError(t, err)
			require.True(t, old.retired)
			require.False(t, other.retired)
			require.Len(t, m.entries, 2)
			select {
			case <-closed:
				t.Fatal("closed before previous request finished")
			default:
			}
			m.release(old)
			select {
			case <-closed:
				t.Fatal("closed while another previous request was active")
			default:
			}
			m.release(alsoOld)
			require.Equal(t, "v1/1", receive(t, closed))
			m.release(next)
			// Opaque revisions follow arrival order, including a late older request.
			late, err := m.acquire(t.Context(), runtimeParent("a"))
			require.NoError(t, err)
			require.NotSame(t, old, late)
			require.Equal(t, parent.GetVersion()+"/"+parent.GetRv(), receive(t, closed))
			m.release(late)
		})
	}
}

func TestResourceRuntimeRetiredConstruction(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		t.Run(map[bool]string{false: "finish", true: "shutdown"}[shutdown], func(t *testing.T) {
			entered, finish := make(chan struct{}), make(chan struct{})
			closed := make(chan string, 2)
			m := testResourceRuntime(t, 10, func(ctx context.Context, p *pluginproto.ResourceObject) (ResourceRuntime, error) {
				if p.GetRv() == "1" {
					close(entered)
					select {
					case <-finish:
					case <-ctx.Done():
					}
				}
				return ResourceRuntime{Close: func() error { closed <- p.GetRv(); return nil }}, nil
			})
			result := make(chan *runtimeEntry, 1)
			errs := make(chan error, 1)
			go func() { e, err := m.acquire(t.Context(), runtimeParent("a")); result <- e; errs <- err }()
			receive(t, entered)
			parent := runtimeParent("a")
			parent.SetRv("2")
			next, err := m.acquire(t.Context(), parent)
			require.NoError(t, err)
			m.release(next)
			if shutdown {
				require.NoError(t, m.close()) // Also cancels retired factories.
				require.Error(t, receive(t, errs))
				require.Nil(t, receive(t, result))
			} else {
				close(finish)
				old := receive(t, result)
				require.NoError(t, receive(t, errs))
				require.True(t, old.retired)
				m.release(old)
				require.Equal(t, "1", receive(t, closed))
				m.mu.Lock()
				require.Same(t, next, m.entries[next.key])
				require.Equal(t, 1, m.lru.Len())
				m.mu.Unlock()
			}
		})
	}
}

func TestResourceRuntimeMetrics(t *testing.T) {
	m := testResourceRuntime(t, 1, func(_ context.Context, p *pluginproto.ResourceObject) (ResourceRuntime, error) {
		if p.GetRv() == "bad" {
			return ResourceRuntime{}, errors.New("bad config")
		}
		return ResourceRuntime{}, nil
	})
	cached := runtimeMetricValue(t, m.metrics.cached.WithLabelValues("example.grafana.app", "settings"))
	draining := runtimeMetricValue(t, m.metrics.draining.WithLabelValues("example.grafana.app", "settings"))
	failures := runtimeMetricValue(t, m.metrics.failures.WithLabelValues("example.grafana.app", "settings"))
	revisions := runtimeMetricValue(t, m.metrics.evictions.WithLabelValues("example.grafana.app", "settings", "revision"))
	old, err := m.acquire(t.Context(), runtimeParent("a"))
	require.NoError(t, err)
	require.Equal(t, cached+1, runtimeMetricValue(t, m.metrics.cached.WithLabelValues("example.grafana.app", "settings")))
	parent := runtimeParent("a")
	parent.SetRv("bad")
	_, err = m.acquire(t.Context(), parent)
	require.Error(t, err)
	require.Equal(t, cached, runtimeMetricValue(t, m.metrics.cached.WithLabelValues("example.grafana.app", "settings")))
	require.Equal(t, draining+1, runtimeMetricValue(t, m.metrics.draining.WithLabelValues("example.grafana.app", "settings")))
	require.Equal(t, failures+1, runtimeMetricValue(t, m.metrics.failures.WithLabelValues("example.grafana.app", "settings")))
	require.Equal(t, revisions+1, runtimeMetricValue(t, m.metrics.evictions.WithLabelValues("example.grafana.app", "settings", "revision")))
	m.release(old)
	require.NoError(t, m.close())
	require.NoError(t, m.close())
	require.Equal(t, draining, runtimeMetricValue(t, m.metrics.draining.WithLabelValues("example.grafana.app", "settings")))
	require.Equal(t, cached, runtimeMetricValue(t, m.metrics.cached.WithLabelValues("example.grafana.app", "settings")))
}

func TestResourceRuntimeIdleOptions(t *testing.T) {
	factory := func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		return ResourceRuntime{}, nil
	}
	_, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory, WithResourceRuntimeIdleTimeout(-time.Second))
	require.Error(t, err)
	m, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory, WithResourceRuntimeIdleTimeout(time.Minute), WithResourceRuntimeIdleTimeout(0))
	require.NoError(t, err)
	require.Zero(t, m.idleTimeout)
	require.NoError(t, m.close())
}

func runtimeMetricValue(t *testing.T, metric prometheus.Metric) float64 {
	t.Helper()
	value := &dto.Metric{}
	require.NoError(t, metric.Write(value))
	if value.Gauge != nil {
		return value.GetGauge().GetValue()
	}
	return value.GetCounter().GetValue()
}

func TestResourceRuntimeExpirationMetrics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		factory := func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
			return ResourceRuntime{}, nil
		}
		m, err := newResourceRuntimeManager(Handlers{}, schema.GroupResource{Group: "example.grafana.app", Resource: "settings"}, factory, WithResourceRuntimeIdleTimeout(time.Minute), WithResourceRuntimeTTL(2*time.Minute), WithResourceRuntimeCapacity(1))
		require.NoError(t, err)
		count := func(reason string) float64 {
			return runtimeMetricValue(t, m.metrics.evictions.WithLabelValues("example.grafana.app", "settings", reason))
		}
		idle, ttl, capacity, shutdown := count("idle"), count("ttl"), count("capacity"), count("shutdown")
		a, err := m.acquire(t.Context(), runtimeParent("a"))
		require.NoError(t, err)
		m.release(a)
		b, err := m.acquire(t.Context(), runtimeParent("b"))
		require.NoError(t, err)
		require.Equal(t, capacity+1, count("capacity"))
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		require.Equal(t, ttl+1, count("ttl")) // TTL applies even with an active request.
		require.Equal(t, idle, count("idle")) // a's idle timer was canceled on eviction.
		m.release(b)
		c, err := m.acquire(t.Context(), runtimeParent("c"))
		require.NoError(t, err)
		m.release(c)
		time.Sleep(time.Minute)
		synctest.Wait()
		require.Equal(t, idle+1, count("idle"))
		d, err := m.acquire(t.Context(), runtimeParent("d"))
		require.NoError(t, err)
		m.release(d)
		require.NoError(t, m.close())
		time.Sleep(time.Hour)
		synctest.Wait()
		require.Equal(t, shutdown+1, count("shutdown"))
		require.Equal(t, idle+1, count("idle"))
		require.Equal(t, ttl+1, count("ttl"))
	})
}

func TestResourceRuntimeMetricsSharedAcrossRuntimes(t *testing.T) {
	factory := func(context.Context, *pluginproto.ResourceObject) (ResourceRuntime, error) {
		return ResourceRuntime{}, nil
	}
	first := testResourceRuntime(t, 1, factory)
	second := testResourceRuntime(t, 1, factory)
	before := runtimeMetricValue(t, first.metrics.cached.WithLabelValues("example.grafana.app", "settings"))
	a, err := first.acquire(t.Context(), runtimeParent("a"))
	require.NoError(t, err)
	b, err := second.acquire(t.Context(), runtimeParent("a"))
	require.NoError(t, err)
	require.Equal(t, before+2, runtimeMetricValue(t, first.metrics.cached.WithLabelValues("example.grafana.app", "settings")))
	require.Equal(t, before+2, runtimeMetricValue(t, second.metrics.cached.WithLabelValues("example.grafana.app", "settings")))
	first.release(a)
	require.NoError(t, first.close())
	require.Equal(t, before+1, runtimeMetricValue(t, second.metrics.cached.WithLabelValues("example.grafana.app", "settings")))
	second.release(b)
	require.NoError(t, second.close())
	require.Equal(t, before, runtimeMetricValue(t, first.metrics.cached.WithLabelValues("example.grafana.app", "settings")))
}

func TestResourceRuntimeMetricLabels(t *testing.T) {
	m := testResourceRuntime(t, 10, func(_ context.Context, p *pluginproto.ResourceObject) (ResourceRuntime, error) {
		if p.GetRv() == "bad" {
			return ResourceRuntime{}, errors.New("invalid config")
		}
		return ResourceRuntime{}, nil
	})
	parents := []*pluginproto.ResourceObject{runtimeParent("a"), runtimeParent("b"), runtimeParent("c")}
	parents[0].SetGroup("labels.example.app")
	parents[1].SetGroup("other-labels.example.app")
	parents[2].SetGroup("labels.example.app")
	parents[2].SetResource("widgets")
	entries := make([]*runtimeEntry, len(parents))
	for i, p := range parents {
		entry, err := m.acquire(t.Context(), p)
		require.NoError(t, err)
		entries[i] = entry
	}
	target := parents[0]
	failures := m.metrics.failures.WithLabelValues(target.GetGroup(), target.GetResource())
	before := runtimeMetricValue(t, failures)
	target.SetRv("bad")
	_, err := m.acquire(t.Context(), target)
	require.Error(t, err)
	require.Equal(t, before+1, runtimeMetricValue(t, failures))
	for i, p := range parents {
		labels := []string{p.GetGroup(), p.GetResource()}
		wantCached, wantDraining := 1.0, 0.0
		if i == 0 {
			wantCached, wantDraining = 0, 1
		}
		require.Equal(t, wantCached, runtimeMetricValue(t, m.metrics.cached.WithLabelValues(labels...)))
		require.Equal(t, wantDraining, runtimeMetricValue(t, m.metrics.draining.WithLabelValues(labels...)))
		sample := &dto.Metric{}
		require.NoError(t, m.metrics.cached.WithLabelValues(labels...).Write(sample))
		require.Len(t, sample.GetLabel(), 2)
		require.Equal(t, "group", sample.GetLabel()[0].GetName())
		require.Equal(t, p.GetGroup(), sample.GetLabel()[0].GetValue())
		require.Equal(t, "resource", sample.GetLabel()[1].GetName())
		require.Equal(t, p.GetResource(), sample.GetLabel()[1].GetValue())
		m.release(entries[i])
	}
	require.NoError(t, m.close())
	for _, p := range parents {
		require.Zero(t, runtimeMetricValue(t, m.metrics.cached.WithLabelValues(p.GetGroup(), p.GetResource())))
		require.Zero(t, runtimeMetricValue(t, m.metrics.draining.WithLabelValues(p.GetGroup(), p.GetResource())))
	}
}
