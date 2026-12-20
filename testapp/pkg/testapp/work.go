package testapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// The test app does some real work in its health check and queries, each step in a span, so a
// trace of a request has a shape worth reading and a CPU profile of it has functions to show.

// tracerName is the test app's tracer.
const tracerName = "github.com/grafana/grafana-plugin-sdk-go/v3/testapp/pkg/testapp"

func tracer() trace.Tracer { return otel.Tracer(tracerName) }

// endSpan ends span, with an error status if err is set.
func endSpan(span trace.Span, err error) {
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}

const (
	// selfTestRounds and selfTestSize size the health check's self test: about 60 ms of CPU for
	// the checksum and 75 ms for the spectrum, at the same time. The CPU profiler samples 100
	// times a second, so each has several samples.
	selfTestRounds = 1_000_000
	selfTestSize   = 4096
)

// selfTest is the health check's own work: a checksum and a spectrum, run at the same time, each
// in a span under "self test".
func selfTest(ctx context.Context) {
	ctx, span := tracer().Start(ctx, "self test")
	defer span.End()
	var wg sync.WaitGroup
	var sum string
	var peak int
	// Goroutines inherit the caller's profiler labels, so their CPU is the request's too.
	wg.Go(func() { sum = checksum(ctx, selfTestRounds) })
	wg.Go(func() { peak = spectrum(ctx, testSignal(selfTestSize, 5, 1)) })
	wg.Wait()
	span.SetAttributes(attribute.String("checksum", sum), attribute.Int("peak", peak))
}

// checksum hashes a block rounds times, each round hashing the last.
func checksum(ctx context.Context, rounds int) string {
	_, span := tracer().Start(ctx, "checksum", trace.WithAttributes(attribute.Int("rounds", rounds)))
	defer span.End()
	sum := sha256.Sum256([]byte("testapp"))
	for range rounds {
		sum = sha256.Sum256(sum[:])
	}
	return hex.EncodeToString(sum[:8])
}

// spectrum returns the frequency with the most power in values, by a discrete Fourier transform
// computed the slow way, in O(n²).
func spectrum(ctx context.Context, values []float64) int {
	_, span := tracer().Start(ctx, "spectrum", trace.WithAttributes(attribute.Int("size", len(values))))
	defer span.End()
	n := len(values)
	peak, best := 0, 0.0
	for k := 1; k < n/2; k++ {
		var re, im float64
		for t, v := range values {
			a := 2 * math.Pi * float64(k*t) / float64(n)
			re += v * math.Cos(a)
			im -= v * math.Sin(a)
		}
		if power := re*re + im*im; power > best {
			peak, best = k, power
		}
	}
	span.SetAttributes(attribute.Int("peak", peak))
	return peak
}

// testSignal is n samples of a wave at frequency, with a smaller one at seven times it.
func testSignal(n, frequency int, amplitude float64) []float64 {
	values := make([]float64, n)
	for i := range values {
		x := 2 * math.Pi * float64(i) / float64(n)
		values[i] = amplitude * (math.Sin(float64(frequency)*x) + 0.3*math.Sin(float64(7*frequency)*x))
	}
	return values
}
