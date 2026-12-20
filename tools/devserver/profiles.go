package devserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/pprof/profile"
)

// Each request has a CPU profile of the plugin: the CPU time the plugin spent on it, by stack.
// While any traced request is in flight, the dev server records the plugin's CPU profile from
// its admin server (GF_PLUGIN_ADMIN_PPROF), one second at a time, since a Go process runs one
// CPU profile at a time and /debug/pprof/profile takes whole seconds. A request's profile is the
// seconds that overlap it, merged, with only the samples labeled with its trace ID: the plugin's
// tracer provider labels the goroutines of each traced call (otel-profiling-go), and goroutines
// they start inherit the labels, and it marks the plugin's span of the call with a
// pyroscope.profile.id attribute. When the plugin labels its samples, a request that used too
// little CPU to be sampled has none. When it does not (no span has the attribute and no sample
// is labeled), the profile is all of the plugin's CPU use in those seconds.
//
//	GET /api/traces/{id}/profile   the profile as a flame graph (see profileView)
//	GET /api/traces/{id}/pprof     the profile for go tool pprof
//
// The CPU profiler samples 100 times a second, so a request that uses less than about 10 ms of
// CPU may have no samples. The first milliseconds of a request can come before the profiler starts.

const (
	// profileChunk is how long each CPU profile the dev server records runs, in seconds.
	profileChunkSeconds = 1
	// maxProfileChunks bounds the profiles kept, about five minutes' worth.
	maxProfileChunks = 300
	// traceIDLabel is the pprof label otel-profiling-go sets to a call's trace ID.
	traceIDLabel = "trace_id"
	// profileIDAttribute is the span attribute otel-profiling-go sets on the plugin's span of each
	// call whose samples it labels.
	profileIDAttribute = "pyroscope.profile.id"
	// minFlameShare drops flame graph nodes with less than this share of the total.
	minFlameShare = 0.001
)

// cpuProfiler records the plugin's CPU profile while requests are in flight.
type cpuProfiler struct {
	url    string
	client *http.Client
	ctx    context.Context

	mu      sync.Mutex
	active  int
	running bool
	chunks  []cpuChunk
	// err says why the last profile could not be recorded.
	err string
}

// cpuChunk is one recorded CPU profile, and when it was asked for and received.
type cpuChunk struct {
	start, end time.Time
	profile    *profile.Profile
}

func newCPUProfiler(ctx context.Context, adminAddress string) *cpuProfiler {
	return &cpuProfiler{
		url:    fmt.Sprintf("http://%s/debug/pprof/profile?seconds=%d", adminAddress, profileChunkSeconds),
		client: &http.Client{Timeout: (profileChunkSeconds + 10) * time.Second},
		ctx:    ctx,
	}
}

// begin records profiles until the returned function is called, and the profile running then
// ends.
func (p *cpuProfiler) begin() func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.active++
	if !p.running {
		p.running = true
		go p.loop()
	}
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.active--
	}
}

func (p *cpuProfiler) loop() {
	for {
		p.mu.Lock()
		if p.active == 0 || p.ctx.Err() != nil {
			p.running = false
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()

		start := time.Now()
		prof, err := p.fetch()
		end := time.Now()

		p.mu.Lock()
		if err != nil {
			// Stop until the next request: the plugin may be down, or run without pprof.
			p.err = err.Error()
			p.running = false
			p.mu.Unlock()
			return
		}
		p.err = ""
		p.chunks = append(p.chunks, cpuChunk{start: start, end: end, profile: prof})
		if len(p.chunks) > maxProfileChunks {
			p.chunks = slices.Delete(p.chunks, 0, len(p.chunks)-maxProfileChunks)
		}
		p.mu.Unlock()
	}
}

func (p *cpuProfiler) fetch() (*profile.Profile, error) {
	req, err := http.NewRequestWithContext(p.ctx, http.MethodGet, p.url, nil)
	if err != nil {
		return nil, err
	}
	res, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the plugin's admin server: %w", err)
	}
	defer res.Body.Close() //nolint:errcheck
	body, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case res.StatusCode == http.StatusNotFound:
		return nil, errors.New("the plugin's admin server has no /debug/pprof: run the plugin with GF_PLUGIN_ADMIN_PPROF=true")
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("/debug/pprof/profile: %s: %s", res.Status, strings.TrimSpace(string(body)))
	}
	return profile.Parse(bytes.NewReader(body))
}

// window returns the profiles that overlap start to end. pending is set while the profile that
// covers end is still running.
func (p *cpuProfiler) window(start, end time.Time) (profiles []*profile.Profile, pending bool, err string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	covered := false
	for _, c := range p.chunks {
		if c.end.After(start) && c.start.Before(end) {
			profiles = append(profiles, c.profile)
		}
		if !c.end.Before(end) {
			covered = true
		}
	}
	return profiles, !covered && p.running, p.err
}

// profileView is the body of GET /api/traces/{id}/profile.
type profileView struct {
	// State is pending while the profile is recorded, ready, or unavailable, with Message.
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
	// Filtered is set when the samples are those labeled with the trace, and not all of the
	// plugin's CPU use while the request ran.
	Filtered bool `json:"filtered,omitempty"`
	// CPUNS is the CPU time of the samples, in nanoseconds.
	CPUNS   int64 `json:"cpuNs"`
	Samples int64 `json:"samples"`
	// ProfiledMS is how long the profiles that cover the request ran, in milliseconds.
	ProfiledMS float64    `json:"profiledMs"`
	Root       *flameNode `json:"root,omitempty"`
}

// flameNode is a function in a flame graph: the CPU time of the stacks through it, Total, and of
// those that end in it, Self, in nanoseconds.
type flameNode struct {
	Name     string       `json:"name"`
	Total    int64        `json:"total"`
	Self     int64        `json:"self,omitzero"`
	Children []*flameNode `json:"children,omitempty"`

	index map[string]*flameNode
}

// spanWait is how long after a request ends the dev server waits for the plugin's spans before
// it decides, from them, whether the plugin labels its samples.
const spanWait = 2 * time.Second

// traceProfile returns the CPU profile of trace id, encoded for go tool pprof, if it is ready, its
// view, and the status code to answer with. A profile that is ready, or that cannot be made, is
// kept with the trace, so it is made once and outlives the recorded seconds it came from.
func (s *Server) traceProfile(id string) ([]byte, profileView, int) {
	if cached, ok := s.traces.cachedProfile(id); ok {
		return cached.pprof, cached.view, http.StatusOK
	}
	merged, view, code, final := s.makeProfile(id)
	var pprof []byte
	if merged != nil {
		var out bytes.Buffer
		if err := merged.Write(&out); err != nil {
			return nil, profileView{State: "unavailable", Message: "encode the CPU profile: " + err.Error()}, http.StatusOK
		}
		pprof = out.Bytes()
	}
	if final {
		s.traces.cacheProfile(id, pprof, view)
	}
	return pprof, view, code
}

// makeProfile makes the CPU profile of trace id from the recorded profiles. final is set when the
// result will not change.
func (s *Server) makeProfile(id string) (*profile.Profile, profileView, int, bool) {
	if s.profiler == nil {
		return nil, profileView{State: "unavailable", Message: "The dev server has no plugin admin address to record profiles from."}, http.StatusOK, false
	}
	start, end, ok := s.traces.window(id)
	if !ok {
		return nil, profileView{}, http.StatusNotFound, false
	}
	pending := profileView{State: "pending"}
	if end.IsZero() {
		return nil, pending, http.StatusOK, false
	}
	profiles, recording, lastErr := s.profiler.window(start, end)
	if recording {
		return nil, pending, http.StatusOK, false
	}
	if len(profiles) == 0 {
		message := "No CPU profile was recorded while the request ran."
		if lastErr != "" {
			message += " " + lastErr
		}
		return nil, profileView{State: "unavailable", Message: message}, http.StatusOK, true
	}
	merged, err := profile.Merge(profiles)
	if err != nil {
		return nil, profileView{State: "unavailable", Message: "merge the CPU profiles: " + err.Error()}, http.StatusOK, true
	}
	// The plugin labels its samples if its span of the call says so, or if any sample is labeled.
	// A request that used too little CPU to be sampled then has no samples, rather than all of
	// the plugin's. The plugin's spans arrive shortly after the call, so wait for them.
	labeled := s.traces.profiled(id) ||
		slices.ContainsFunc(merged.Sample, func(sample *profile.Sample) bool { return len(sample.Label[traceIDLabel]) > 0 })
	if !labeled && !s.traces.hasPluginSpans(id) && time.Since(end) < spanWait {
		return nil, pending, http.StatusOK, false
	}
	view := profileView{State: "ready"}
	for _, p := range profiles {
		view.ProfiledMS += float64(p.DurationNanos) / 1e6
	}
	if labeled {
		view.Filtered = true
		merged.Sample = slices.DeleteFunc(merged.Sample, func(sample *profile.Sample) bool {
			return !slices.Contains(sample.Label[traceIDLabel], id)
		})
	} else {
		view.Message = "The samples are all of the plugin's CPU use while the request ran: no sample is labeled with a trace ID, which the plugin's tracing adds."
	}
	view.Root = flameGraph(merged, cpuIndex(merged))
	view.CPUNS = view.Root.Total
	for _, sample := range merged.Sample {
		if len(sample.Value) > 0 {
			view.Samples += sample.Value[0]
		}
	}
	if view.Samples == 0 && view.Filtered {
		view.Message = "No CPU samples: the plugin used less than about 10 ms of CPU on this request, or none while the profiler ran."
	}
	return merged, view, http.StatusOK, true
}

// summary is the profile's line in the list of traces, without its flame graph.
func (v profileView) summary() *profileView {
	v.Root = nil
	return &v
}

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	_, view, code := s.traceProfile(id)
	if code == http.StatusNotFound {
		writeError(w, code, fmt.Errorf("no trace %q: the dev server keeps the last %d", id, maxTraces))
		return
	}
	writeJSON(w, code, view)
}

func (s *Server) handlePprof(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pprof, view, code := s.traceProfile(id)
	switch {
	case code == http.StatusNotFound:
		writeError(w, code, fmt.Errorf("no trace %q: the dev server keeps the last %d", id, maxTraces))
		return
	case pprof == nil:
		writeError(w, http.StatusConflict, fmt.Errorf("the profile is %s: %s", view.State, view.Message))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="cpu-%s.pb.gz"`, id))
	_, _ = w.Write(pprof)
}

// cpuIndex returns the index of the CPU time in a profile's sample values.
func cpuIndex(p *profile.Profile) int {
	for i, st := range p.SampleType {
		if st.Type == "cpu" {
			return i
		}
	}
	return len(p.SampleType) - 1
}

// flameGraph builds the call tree of a profile's samples, from the root of each stack to its
// leaf, with the value at index. Inlined calls are frames of their own.
func flameGraph(p *profile.Profile, index int) *flameNode {
	root := &flameNode{Name: "all"}
	for _, sample := range p.Sample {
		if index < 0 || index >= len(sample.Value) {
			continue
		}
		v := sample.Value[index]
		root.Total += v
		node := root
		for _, loc := range slices.Backward(sample.Location) {
			if len(loc.Line) == 0 {
				node = node.child(fmt.Sprintf("0x%x", loc.Address), v)
				continue
			}
			for _, line := range slices.Backward(loc.Line) {
				name := "?"
				if fn := line.Function; fn != nil {
					name = fn.Name
				}
				node = node.child(name, v)
			}
		}
		node.Self += v
	}
	root.prune(int64(float64(root.Total) * minFlameShare))
	return root
}

func (n *flameNode) child(name string, v int64) *flameNode {
	if n.index == nil {
		n.index = map[string]*flameNode{}
	}
	c, ok := n.index[name]
	if !ok {
		c = &flameNode{Name: name}
		n.index[name] = c
		n.Children = append(n.Children, c)
	}
	c.Total += v
	return c
}

// prune drops the nodes below min, and sorts children by total, largest first.
func (n *flameNode) prune(min int64) {
	n.Children = slices.DeleteFunc(n.Children, func(c *flameNode) bool { return c.Total < min || c.Total == 0 })
	slices.SortStableFunc(n.Children, func(a, b *flameNode) int {
		switch {
		case a.Total > b.Total:
			return -1
		case a.Total < b.Total:
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	for _, c := range n.Children {
		c.prune(min)
	}
}
