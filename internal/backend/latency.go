package backend

import (
	"math"
	"math/rand/v2"
	"sync"
	"time"
)

// latencyDecay is the time constant of the moving average: a sample from
// latencyDecay ago counts about 37% as much as one taken now.
const latencyDecay = 10 * time.Second

// peakEWMA tracks a backend's recent time to first byte. A sample above the
// average replaces it at once, and lower samples pull it down gradually, so
// a backend that slows down is avoided quickly and trusted again slowly.
// This is the cost model Finagle and Linkerd use for latency-aware balancing.
type peakEWMA struct {
	mu   sync.Mutex
	ewma float64 // nanoseconds; 0 until the first sample
	last int64   // unix nanos of the last sample
}

func (e *peakEWMA) observe(d time.Duration, now int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x := float64(d)
	if x > e.ewma || e.last == 0 {
		e.ewma = x
	} else {
		w := math.Exp(-float64(now-e.last) / float64(latencyDecay))
		e.ewma = e.ewma*w + x*(1-w)
	}
	e.last = now
}

func (e *peakEWMA) value() float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ewma
}

// faded is the average after decaying since the last sample.
func (e *peakEWMA) faded(now int64) float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ewma * math.Exp(-float64(now-e.last)/float64(latencyDecay))
}

// ObserveLatency records how long b took to send its first response byte.
func (b *Backend) ObserveLatency(d time.Duration) {
	b.latency.observe(d, time.Now().UnixNano())
}

// LatencyEstimate is b's current peak-EWMA time to first byte, or 0 before
// any sample.
func (b *Backend) LatencyEstimate() time.Duration { return time.Duration(b.latency.value()) }

// unprobedCost ranks a backend with no latency sample that is already busy.
// It is above any real latency, so a new backend gets one request at a time
// until it answers, instead of all of them.
const unprobedCost = float64(time.Hour)

// cost is the expected wait on b: its latency times the requests ahead of
// a new one, per unit of weight.
func cost(b *Backend) float64 {
	n := float64(b.inflight.Load())
	ewma := b.latency.value()
	if n == 0 {
		// A backend that looks slow gets no traffic, so nothing would ever
		// show that it recovered. Its record fades while it is idle, until it
		// is worth a request; while that one runs the full record counts
		// again, so the probe is a single request.
		ewma = b.latency.faded(time.Now().UnixNano())
	}
	if ewma == 0 {
		if n == 0 {
			return 0
		}
		return unprobedCost + n
	}
	return ewma * (n + 1) / float64(weightOf(b))
}

// pickLeastLatency compares two random candidates and takes the
// cheaper (power of two choices). Comparing two instead of all of them keeps
// gateway replicas, which each see slightly stale loads, from all piling
// onto the same backend at once.
func pickLeastLatency(candidates []*Backend) *Backend {
	if len(candidates) == 1 {
		return candidates[0]
	}
	i := rand.IntN(len(candidates))
	j := rand.IntN(len(candidates) - 1)
	if j >= i {
		j++
	}
	a, b := candidates[i], candidates[j]
	if cost(b) < cost(a) {
		return b
	}
	return a
}
