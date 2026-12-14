// Package backend tracks a set of inference backends grouped by the models
// they serve, health-checks them, and hands out the next healthy one for a
// given model according to the configured load-balancing strategy.
package backend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/config"
)

// Load-balancing strategies, as accepted in the "load_balancing" config key.
const (
	RoundRobin     = "round_robin"
	LeastPending   = "least_pending"
	Weighted       = "weighted"
	PrefixAffinity = "prefix_affinity"
	LeastLatency   = "least_latency"
)

// Errors returned by Next. They are wrapped with the model name.
var (
	ErrUnknownModel = errors.New("no backend serves this model")
	ErrUnavailable  = errors.New("no backend is available for this model")
)

type Backend struct {
	Name       string
	URL        *url.URL
	PathPrefix string
	APIKey     string
	HealthPath string // overrides the pool-wide health check path
	Models     []string
	Weight     int
	// MaxConcurrent caps in-flight requests; 0 means no cap.
	MaxConcurrent int

	*state
}

// state is what a backend has learned at runtime. A reload that keeps a
// backend's name and URL keeps its state, so a sick backend is not trusted
// again, and in-flight counts and prefix memory survive.
type state struct {
	healthy  atomic.Bool
	inflight atomic.Int64 // requests currently being proxied (least_pending)
	checking atomic.Bool  // a health check for this backend is in flight

	probed       atomic.Bool  // at least one health check has finished
	probeFails   atomic.Int32 // consecutive failed health checks
	failures     atomic.Int32 // consecutive failed requests
	ejectedUntil atomic.Int64 // unix nanos; no traffic before this time
	drained      atomic.Bool  // an operator took it out of rotation

	prefixes prefixMemory // prefix_affinity: what this backend was recently sent
	latency  peakEWMA     // least_latency: recent time to first byte
}

// Inherit gives each backend in p the runtime state of the backend in old
// with the same name and URL. Call it before p takes traffic.
func (p *Pool) Inherit(old *Pool) {
	if old == nil {
		return
	}
	for _, b := range p.all {
		for _, o := range old.all {
			if o.Name == b.Name && o.URL.String() == b.URL.String() {
				b.state = o.state
			}
		}
	}
}

// ejectCooldown is how long a backend receives no traffic after failing.
const ejectCooldown = 15 * time.Second

// lastCooldown is the same for a model's last healthy backend. It is long
// enough for model fallbacks to take over while the backend is down.
const lastCooldown = time.Second

// Healthy reports whether the backend passes health checks and is not
// serving an ejection.
func (b *Backend) Healthy() bool {
	return b.healthy.Load() && !b.drained.Load() && time.Now().UnixNano() >= b.ejectedUntil.Load()
}

// SetDrained takes every backend called name out of rotation (or puts it
// back), along with those DNS discovery made from it ("name/address").
// Requests in flight finish. It returns the names it matched; the setting
// carries over reloads.
func (p *Pool) SetDrained(name string, drained bool) []string {
	var matched []string
	for _, b := range p.all {
		if b.Name == name || strings.HasPrefix(b.Name, name+"/") {
			b.drained.Store(drained)
			matched = append(matched, b.Name)
		}
	}
	return matched
}

type Pool struct {
	// HealthTimeout bounds one health check. Set it before starting checks.
	HealthTimeout time.Duration

	client   *http.Client
	all      []*Backend
	byModel  map[string][]*Backend
	counters map[string]*atomic.Uint64
	strategy string
	ejectMu  sync.Mutex // serializes ejections for failed requests
}

// NewPool builds a pool from specs. strategy is one of RoundRobin (the
// default when empty or unrecognised), LeastPending, Weighted,
// PrefixAffinity, or LeastLatency.
func NewPool(specs []config.Backend, strategy ...string) (*Pool, error) {
	p := &Pool{
		HealthTimeout: 2 * time.Second,
		client:        &http.Client{},

		byModel:  make(map[string][]*Backend),
		counters: make(map[string]*atomic.Uint64),
		strategy: RoundRobin,
	}
	if len(strategy) > 0 {
		switch strategy[0] {
		case LeastPending, Weighted, PrefixAffinity, LeastLatency:
			p.strategy = strategy[0]
		}
	}
	seen := make(map[string]*Backend)
	for _, s := range specs {
		u, err := url.Parse(s.URL)
		if err != nil {
			return nil, fmt.Errorf("backend %s: invalid url %q: %w", s.Name, s.URL, err)
		}
		b, ok := seen[s.Name]
		if !ok {
			b = &Backend{Name: s.Name, URL: u, PathPrefix: s.PathPrefix, APIKey: s.APIKey, HealthPath: s.HealthCheckPath, Weight: s.Weight, MaxConcurrent: s.MaxConcurrent, state: &state{}}
			b.healthy.Store(true) // assume healthy until the first check
			seen[s.Name] = b
			p.all = append(p.all, b)
		}
		for _, m := range s.Models {
			if p.counters[m] == nil {
				p.counters[m] = new(atomic.Uint64)
			}
			if !slices.Contains(b.Models, m) {
				b.Models = append(b.Models, m)
				p.byModel[m] = append(p.byModel[m], b)
			}
		}
	}
	return p, nil
}

// Strategy returns the pool's load-balancing strategy.
func (p *Pool) Strategy() string { return p.strategy }

// Next returns a healthy backend serving model, chosen by the pool's
// load-balancing strategy, plus a release func the caller must call once it
// has finished proxying to that backend, which frees its in-flight slot. It
// returns an error if no backend serves the model or all of them are
// currently unhealthy. Backends in exclude are not considered.
func (p *Pool) Next(model string, exclude ...*Backend) (*Backend, func(), error) {
	return p.NextFor(model, nil, 0, exclude...)
}

// NextFor is Next for a chat request whose message prefixes hash to
// prefixes, where prefixes[i] covers messages 0..i, and prefixes[anchor]
// covers the conversation's opening (through its first user message). Under PrefixAffinity the
// request goes to the backend that most recently served its longest prefix,
// while that backend is healthy and not overloaded. Without prefixes it falls
// back to LeastPending. Other strategies ignore prefixes.
func (p *Pool) NextFor(model string, prefixes []uint64, anchor int, exclude ...*Backend) (*Backend, func(), error) {
	candidates := p.byModel[model]
	if len(candidates) == 0 {
		return nil, nil, fmt.Errorf("%w: %q", ErrUnknownModel, model)
	}
	// Strategies choose among healthy backends only. Skipping over a sick one
	// while walking the full list would give its share to its neighbour.
	candidates = slices.DeleteFunc(slices.Clone(candidates), func(b *Backend) bool {
		return !b.Healthy() || slices.Contains(exclude, b)
	})

	for len(candidates) > 0 {
		var b *Backend
		switch p.strategy {
		case LeastPending:
			b = pickLeastPending(candidates, p.counters[model].Add(1))
		case Weighted:
			b = pickWeighted(candidates)
		case LeastLatency:
			b = pickLeastLatency(candidates)
		case PrefixAffinity:
			if len(prefixes) > 0 {
				b = pickByPrefix(candidates, prefixes, anchor)
			}
			if b == nil { // no prefixes, or loads moved mid-pick
				b = pickLeastPending(candidates, p.counters[model].Add(1))
			}
		default:
			b = candidates[p.counters[model].Add(1)%uint64(len(candidates))]
		}
		if b.acquire() {
			if p.strategy == PrefixAffinity && len(prefixes) > 0 {
				b.prefixes.add(prefixes)
			}
			return b, func() { b.inflight.Add(-1) }, nil
		}
		candidates = slices.DeleteFunc(candidates, func(c *Backend) bool { return c == b })
	}
	return nil, nil, fmt.Errorf("%w: %q", ErrUnavailable, model)
}

// acquire reserves an in-flight slot, failing if b is at MaxConcurrent.
func (b *Backend) acquire() bool {
	n := b.inflight.Add(1)
	if b.MaxConcurrent > 0 && n > int64(b.MaxConcurrent) {
		b.inflight.Add(-1)
		return false
	}
	return true
}

// pickLeastPending picks the backend with the fewest requests in flight per
// unit of weight, scanning from a rotating start so ties are shared evenly.
func pickLeastPending(candidates []*Backend, start uint64) *Backend {
	var best *Backend
	var bestN, bestW int64
	for i := range candidates {
		b := candidates[(start+uint64(i))%uint64(len(candidates))]
		n, w := b.inflight.Load(), int64(weightOf(b))
		if best == nil || n*bestW < bestN*w { // n/w < bestN/bestW
			best, bestN, bestW = b, n, w
		}
	}
	return best
}

func pickWeighted(candidates []*Backend) *Backend {
	total := 0
	for _, b := range candidates {
		total += weightOf(b)
	}
	r := rand.IntN(total)
	for _, b := range candidates {
		if r -= weightOf(b); r < 0 {
			return b
		}
	}
	return nil // unreachable: r starts below the total
}

// affinityLoadFactor bounds how far above the average in-flight count a
// backend may run and still be picked for its cached prefixes. Past it,
// requests go to their next best backend. This is consistent hashing with
// bounded loads (Mirrokni et al., 2016): a prefix every caller shares, such
// as one system prompt, cannot pin all traffic to one backend.
const affinityLoadFactor = 1.25

// pickByPrefix picks, among candidates under the load bound, the one
// that was most recently sent the longest prefix of this request, as a
// stand-in for whose KV cache already holds it. Ties go to a rendezvous hash
// of the conversation's opening, prefixes[anchor], so every turn of a
// conversation, and every gateway instance, prefers the same backend even
// with no memory of it, as after a restart.
func pickByPrefix(candidates []*Backend, prefixes []uint64, anchor int) *Backend {
	var total int64
	for _, b := range candidates {
		total += b.inflight.Load()
	}
	limit := max(int64(math.Ceil(affinityLoadFactor*float64(total+1)/float64(len(candidates)))), 2)
	opening := prefixes[min(max(anchor, 0), len(prefixes)-1)]
	type option struct {
		b     *Backend
		depth int
		load  int64
	}
	var opts []option
	bestDepth, minLoad := -1, int64(math.MaxInt64)
	for _, b := range candidates {
		load := b.inflight.Load()
		if load+1 > limit {
			continue
		}
		depth := b.prefixes.depth(prefixes)
		if depth <= anchor {
			// Only the shared preamble (a system prompt) matched. That says
			// nothing about this conversation, and letting it count would
			// pull new conversations to whichever backend saw it first.
			depth = 0
		}
		o := option{b, depth, load}
		opts = append(opts, o)
		if o.depth > bestDepth {
			bestDepth, minLoad = o.depth, o.load
		} else if o.depth == bestDepth {
			minLoad = min(minLoad, o.load)
		}
	}
	// Among the deepest matches, any within one request of the least busy
	// may win, and the hash picks which. Replicas under even load agree, and
	// conversations that all open the same way still spread.
	var best *Backend
	var bestScore uint64
	for _, o := range opts {
		if o.depth != bestDepth || o.load > minLoad+1 {
			continue
		}
		if score := mix64(opening ^ hashString(o.b.Name)); best == nil || score > bestScore {
			best, bestScore = o.b, score
		}
	}
	return best
}

// prefixMemorySize is how many prefix hashes each backend remembers per
// generation. A backend's real cache may hold more or less; a stale entry
// only costs the cache miss any other strategy would have had.
const prefixMemorySize = 8192

// prefixMemory holds the prefix hashes recently routed to one backend. Two
// generations approximate an LRU: when the current one fills, the previous
// one is dropped and anything still in use has been promoted out of it.
type prefixMemory struct {
	mu        sync.Mutex
	cur, prev map[uint64]struct{}
}

// depth returns how many leading prefixes, counted from the longest one
// remembered, this backend has seen: i+1 for the largest i found.
func (m *prefixMemory) depth(prefixes []uint64) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(prefixes) - 1; i >= 0; i-- {
		if _, ok := m.cur[prefixes[i]]; ok {
			return i + 1
		}
		if _, ok := m.prev[prefixes[i]]; ok {
			return i + 1
		}
	}
	return 0
}

func (m *prefixMemory) add(prefixes []uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, h := range prefixes {
		if m.cur == nil || len(m.cur) >= prefixMemorySize {
			m.prev, m.cur = m.cur, make(map[uint64]struct{}, prefixMemorySize)
		}
		m.cur[h] = struct{}{}
	}
}

// FNV-1a constants, also used by HashPrefixes.
const (
	fnvOffset = 14695981039346656037
	fnvPrime  = 1099511628211
)

// hashString is 64-bit FNV-1a.
func hashString(s string) uint64 {
	h := uint64(fnvOffset)
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * fnvPrime
	}
	return h
}

// HashPrefixes returns, for each message, a hash of that message and every
// one before it. Each hash chains the previous one, so equal hashes mean an
// equal prefix and the whole slice costs one pass over the messages.
func HashPrefixes(messages [][]byte) []uint64 {
	out := make([]uint64, len(messages))
	h := uint64(fnvOffset)
	for i, m := range messages {
		for _, c := range m {
			h = (h ^ uint64(c)) * fnvPrime
		}
		h = (h ^ 0xff) * fnvPrime // message boundary
		out[i] = h
	}
	return out
}

// mix64 is the splitmix64 finalizer. FNV alone mixes too little for
// rendezvous scores built from XORed hashes.
func mix64(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	return x ^ x>>31
}

func weightOf(b *Backend) int {
	if b.Weight <= 0 {
		return 1
	}
	return b.Weight
}

// MarkUnhealthy ejects b for ejectCooldown, or only lastCooldown when a
// model has no other healthy backend: ejecting that one cannot send traffic
// anywhere better, and would outlast most restarts. Health checks cannot end
// an ejection early.
func (p *Pool) MarkUnhealthy(b *Backend) {
	d := ejectCooldown
	if p.lastFor(b) {
		d = lastCooldown
	}
	b.ejectedUntil.Store(time.Now().Add(d).UnixNano())
}

// lastFor reports whether b is the only healthy backend for one of its
// models.
func (p *Pool) lastFor(b *Backend) bool {
	return slices.ContainsFunc(b.Models, func(m string) bool {
		return !slices.ContainsFunc(p.byModel[m], func(o *Backend) bool { return o != b && o.Healthy() })
	})
}

// probeFailThreshold is how many consecutive failed health checks mark a
// backend down once it has been seen.
const probeFailThreshold = 2

func (b *Backend) recordProbe(ok bool) {
	first := !b.probed.Swap(true)
	if ok {
		b.probeFails.Store(0)
		b.healthy.Store(true)
		return
	}
	if b.probeFails.Add(1) >= probeFailThreshold || first {
		b.healthy.Store(false)
	}
}

// failureThreshold is how many consecutive failed requests eject a backend.
const failureThreshold = 3

// ReportFailure records a failed request and ejects b at failureThreshold,
// unless that would take out more than a third of the pool or the last
// healthy backend for one of b's models. Failed requests can be caused by
// the request rather than the backend, so they must never be able to empty
// the pool; only connection failures (MarkUnhealthy) and health checks can.
func (p *Pool) ReportFailure(b *Backend) {
	if b.failures.Add(1) < failureThreshold {
		return
	}
	b.failures.Store(0)
	p.ejectMu.Lock()
	defer p.ejectMu.Unlock()
	if p.mayEject(b) {
		p.MarkUnhealthy(b)
	}
}

// mayEject reports whether b can be ejected for failing requests.
func (p *Pool) mayEject(b *Backend) bool {
	if !b.Healthy() {
		return false
	}
	ejected := 0
	for _, o := range p.all {
		if o != b && !o.Healthy() {
			ejected++
		}
	}
	if ejected+1 > max(1, len(p.all)/3) {
		return false
	}
	return !p.lastFor(b)
}

// ReportSuccess clears b's consecutive-failure count.
func (p *Pool) ReportSuccess(b *Backend) { b.failures.Store(0) }

// AnyHealthy reports whether at least one backend can take traffic.
func (p *Pool) AnyHealthy() bool { return slices.ContainsFunc(p.all, (*Backend).Healthy) }

// Serves reports whether any backend is configured for model.
func (p *Pool) Serves(model string) bool { return len(p.byModel[model]) > 0 }

// HealthyFor reports whether any backend serving model can take traffic.
func (p *Pool) HealthyFor(model string) bool {
	return slices.ContainsFunc(p.byModel[model], (*Backend).Healthy)
}

// Models returns every model name any backend in the pool serves, sorted
// and de-duplicated. Backs the OpenAI-compatible GET /v1/models.
func (p *Pool) Models() []string {
	out := make([]string, 0, len(p.byModel))
	for m := range p.byModel {
		out = append(out, m)
	}
	slices.Sort(out)
	return out
}

// Status is a point-in-time snapshot of one backend, for introspection.
type Status struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	Models  []string `json:"models"`
	Healthy bool     `json:"healthy"`
	// Inflight is the number of requests currently being proxied.
	Inflight int64 `json:"inflight"`
	// LatencyMS is the peak-EWMA time to first byte, 0 before any sample.
	LatencyMS float64 `json:"latency_ms"`
	// Drained is set by an operator; Ejected after failed requests.
	Drained bool `json:"drained"`
	Ejected bool `json:"ejected"`
}

// Snapshot returns the current health of every backend in the pool.
func (p *Pool) Snapshot() []Status {
	out := make([]Status, len(p.all))
	for i, b := range p.all {
		safe := *b.URL
		safe.User, safe.RawQuery = nil, ""
		out[i] = Status{
			Name: b.Name, URL: safe.String(), Models: b.Models, Healthy: b.Healthy(), Inflight: b.inflight.Load(),
			LatencyMS: float64(b.LatencyEstimate().Microseconds()) / 1000,
			Drained:   b.drained.Load(),
			Ejected:   time.Now().UnixNano() < b.ejectedUntil.Load(),
		}
	}
	return out
}

// check probes one backend's health path and records the result.
func (p *Pool) check(ctx context.Context, b *Backend, path string) {
	// Skip if the previous tick's check for this backend hasn't returned
	// yet, so a slow check can't land after (and overwrite) a newer one.
	if !b.checking.CompareAndSwap(false, true) {
		return
	}
	defer b.checking.Store(false)

	if b.HealthPath != "" {
		path = b.HealthPath
	}
	probeCtx, cancel := context.WithTimeout(ctx, p.HealthTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, b.URL.JoinPath(path).String(), nil)
	if err != nil {
		b.recordProbe(false)
		return
	}
	if b.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+b.APIKey)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			b.recordProbe(false)
		}
		return
	}
	defer resp.Body.Close()
	_, _ = io.CopyN(io.Discard, resp.Body, 64<<10)
	// Only a 2xx means the backend can serve: a 401 is a wrong api_key and a
	// 404 a wrong health_check_path, and both would fail every request.
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	if !ok && !b.probed.Load() {
		log.Printf("inferoute: backend %s answered its health check with %d; it stays down until it answers 2xx", b.Name, resp.StatusCode)
	}
	b.recordProbe(ok)
}

// CheckAll probes every backend in parallel and returns once all finish, so
// a new pool can know its real state before it receives traffic.
func (p *Pool) CheckAll(ctx context.Context, path string) {
	var wg sync.WaitGroup
	for _, b := range p.all {
		wg.Go(func() { p.check(ctx, b, path) })
	}
	wg.Wait()
}

// StartHealthChecks probes every backend immediately and then on interval
// until ctx is canceled.
func (p *Pool) StartHealthChecks(ctx context.Context, path string, interval time.Duration) {
	p.CheckAll(ctx, path)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, b := range p.all {
				go p.check(ctx, b, path)
			}
		}
	}
}
