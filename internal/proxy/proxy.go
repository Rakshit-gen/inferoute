// Package proxy implements the OpenAI-compatible HTTP handler that reads
// the "model" field from the request body (resolving it through Aliases
// first, if set), picks a healthy backend for it, and forwards the request,
// retrying the next backend on failure and streaming the response through
// unbuffered for SSE. When a Cache is configured, chat requests — streaming
// included — are served from and populate a semantic cache instead of
// always hitting a backend.
package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/Rakshit-gen/inferoute/internal/admission"
	"github.com/Rakshit-gen/inferoute/internal/apiauth"
	"github.com/Rakshit-gen/inferoute/internal/apierr"
	"github.com/Rakshit-gen/inferoute/internal/backend"
	"github.com/Rakshit-gen/inferoute/internal/cache"
	"github.com/Rakshit-gen/inferoute/internal/metrics"
	"github.com/Rakshit-gen/inferoute/internal/usage"
)

const (
	// DefaultMaxBodyBytes fits large prompts and inline images.
	DefaultMaxBodyBytes = 16 << 20
	bodyReadTimeout     = 30 * time.Second
	maxCacheWrites      = 16
)

type Handler struct {
	Cache  *cache.Cache // nil disables semantic caching
	Client *http.Client
	// MaxBodyBytes limits the size of a request body.
	MaxBodyBytes int64
	// UpstreamTimeout limits the wait for a backend's response headers.
	UpstreamTimeout time.Duration
	// StreamIdleTimeout limits the gap between response chunks.
	StreamIdleTimeout time.Duration

	// StreamUsage asks backends to report token usage at the end of a
	// stream (stream_options.include_usage), so streams can be metered.
	StreamUsage bool
	// Budget, when set, refuses callers that have spent BudgetTokens in the
	// current window. Callers are identified by CallerKey.
	Budget       usage.Budget
	BudgetTokens int64
	// DefaultReserve is the completion tokens reserved for a request that
	// sets no max_tokens.
	DefaultReserve int64
	// CallerKey identifies who a request counts against, for budgets and
	// per-caller concurrency.
	CallerKey func(*http.Request) string

	perCaller callerLimit
	paths     pathSet

	retries retryBudget // caps retries to a share of traffic
	bodies  bodyBudget  // caps memory held by request bodies
	active  atomic.Int64

	admit    *admission.Queue // nil means no concurrency limit
	stores   chan struct{}    // limits concurrent background cache writes
	storesWG sync.WaitGroup

	routes   atomic.Pointer[Routes]
	routesMu sync.Mutex // serializes the setters that change part of routes
}

// Routes is everything that decides where a model goes. A request reads it
// once, so a reload never shows it half of the old config and half of the
// new one.
type Routes struct {
	Pool *backend.Pool
	// Aliases maps a requested model to the one backends actually serve.
	Aliases map[string]string
	// Fallbacks lists, per served model, the models to use instead while it
	// has no healthy backend.
	Fallbacks map[string][]string
}

func New(pool *backend.Pool) *Handler {
	// http.DefaultTransport keeps only 2 idle connections per host, and a
	// gateway sends everything to a handful of hosts. The idle pool covers
	// the default max_concurrent_requests, or bursts would close connections
	// and redial them moments later.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 0 // no limit beyond the one per host
	transport.MaxIdleConnsPerHost = 1024
	// Shorter than the 5s after which uvicorn (vLLM, SGLang) closes an idle
	// connection, so a request is not sent down one as the server closes it.
	// That failure cannot be told from a crash and is not retried.
	transport.IdleConnTimeout = 4 * time.Second
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 5 * time.Second

	h := &Handler{
		MaxBodyBytes:      DefaultMaxBodyBytes,
		UpstreamTimeout:   5 * time.Minute, // non-streaming generations send headers last
		StreamIdleTimeout: 2 * time.Minute,
		Client:            &http.Client{Transport: transport, CheckRedirect: noRedirects},
		stores:            make(chan struct{}, maxCacheWrites),
	}
	h.routes.Store(&Routes{Pool: pool})
	return h
}

// SetMaxBufferedBytes limits the request bodies held in memory at once to n
// bytes in total; requests past it get 503. n <= 0 removes the limit. Call
// it before serving.
func (h *Handler) SetMaxBufferedBytes(n int64) { h.bodies.max = max(n, 0) }

// SetMaxConcurrent limits requests handled at once to n, with up to
// queueSize more waiting at most maxWait for a slot; n <= 0 removes the
// limit. Call it before serving.
func (h *Handler) SetMaxConcurrent(n, queueSize int, maxWait time.Duration) {
	h.admit = nil
	if n > 0 {
		h.admit = admission.New(n, queueSize, maxWait)
	}
}

// Queued is how many requests are waiting for a slot.
func (h *Handler) Queued() int {
	if h.admit == nil {
		return 0
	}
	return h.admit.Waiting()
}

// SetRoutes replaces the pool, aliases and fallbacks together, without
// disturbing requests in flight.
func (h *Handler) SetRoutes(r Routes) {
	h.routesMu.Lock()
	defer h.routesMu.Unlock()
	h.routes.Store(&r)
}

func (h *Handler) changeRoutes(change func(*Routes)) {
	h.routesMu.Lock()
	defer h.routesMu.Unlock()
	r := *h.routes.Load()
	change(&r)
	h.routes.Store(&r)
}

// SetPool replaces only the backend pool.
func (h *Handler) SetPool(pool *backend.Pool) { h.changeRoutes(func(r *Routes) { r.Pool = pool }) }

// SetAliases replaces only the requested-model to served-model map.
func (h *Handler) SetAliases(m map[string]string) { h.changeRoutes(func(r *Routes) { r.Aliases = m }) }

// SetFallbacks replaces only the model fallbacks.
func (h *Handler) SetFallbacks(m map[string][]string) {
	h.changeRoutes(func(r *Routes) { r.Fallbacks = m })
}

// CurrentPool returns the pool currently in use, for introspection.
func (h *Handler) CurrentPool() *backend.Pool { return h.routes.Load().Pool }

// Aliases returns the current requested-model to served-model map, for
// introspection.
func (h *Handler) Aliases() map[string]string { return h.routes.Load().Aliases }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.active.Add(1)
	defer h.active.Add(-1)
	start := time.Now()
	// Only listed endpoints reach a backend, and only by their plain
	// spelling: an escaped or dotted path could reach a different route on
	// the backend than the one checked here.
	if r.URL.RawPath != "" || !h.paths.allows(r.URL.Path) {
		apierr.Write(w, http.StatusNotFound, apierr.InvalidRequest, "unknown_endpoint", "this endpoint is not served")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		apierr.Write(w, http.StatusMethodNotAllowed, apierr.InvalidRequest, "method_not_allowed", "this endpoint accepts POST")
		return
	}
	// The body is read before taking a concurrency slot, so clients that
	// upload slowly (or not at all) cannot hold slots other callers need.
	// A deadline on the body alone: http.Server.ReadTimeout would also cancel
	// the request while a slow generation is running.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // one may be left from this connection's last response
	_ = rc.SetReadDeadline(time.Now().Add(bodyReadTimeout))
	body, releaseBody, err := h.bodies.read(http.MaxBytesReader(w, r.Body, h.MaxBodyBytes), min(r.ContentLength, h.MaxBodyBytes))
	defer releaseBody()
	_ = rc.SetReadDeadline(time.Time{})
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			apierr.Write(w, http.StatusRequestEntityTooLarge, apierr.InvalidRequest, "request_too_large", "request body is too large")
		case errors.Is(err, errTooManyBodies):
			metrics.Rejected.WithLabelValues("body_memory").Inc()
			w.Header().Set("Retry-After", "1")
			apierr.Write(w, http.StatusServiceUnavailable, apierr.Server, "overloaded", "the gateway is holding too many request bodies")
		default:
			apierr.Write(w, http.StatusBadRequest, apierr.InvalidRequest, "invalid_body", "could not read the request body")
		}
		return
	}
	r.Body.Close()

	var caller string
	if h.CallerKey != nil {
		caller = h.CallerKey(r)
	}
	policy := apiauth.PolicyOf(r.Context())
	budget := h.BudgetFor(policy)
	if h.Budget == nil {
		budget = 0
	}
	// Before the queue: a caller at its own limit must not take up a place
	// in it, or a gateway slot, only to be refused.
	maxInflight := h.perCaller.max
	if policy != nil && policy.MaxConcurrent > 0 {
		maxInflight = policy.MaxConcurrent
	}
	if !h.perCaller.acquire(caller, maxInflight) {
		metrics.Rejected.WithLabelValues("caller_concurrency").Inc()
		w.Header().Set("Retry-After", "1")
		apierr.Write(w, http.StatusTooManyRequests, apierr.RateLimit, "too_many_concurrent_requests", "too many requests in flight for this caller")
		return
	}
	defer h.perCaller.release(caller, maxInflight)
	if h.admit != nil {
		var priority int
		if policy != nil {
			priority = policy.Priority
		}
		queuedAt := time.Now()
		release, err := h.admit.Acquire(r.Context(), caller, priority)
		if err != nil {
			reason := "overloaded"
			switch {
			case errors.Is(err, admission.ErrTimeout):
				reason = "queue_timeout"
			case errors.Is(err, admission.ErrShed):
				reason = "queue_shed"
			case r.Context().Err() != nil:
				return // the client left while waiting
			}
			metrics.Rejected.WithLabelValues(reason).Inc()
			w.Header().Set("Retry-After", "1")
			apierr.Write(w, http.StatusServiceUnavailable, apierr.Server, "overloaded", "the gateway is at capacity")
			return
		}
		defer release()
		waited := time.Since(queuedAt)
		metrics.QueueWait.Observe(waited.Seconds())
		trace.SpanFromContext(r.Context()).SetAttributes(attribute.Float64("inferoute.queue_wait_ms", float64(waited.Microseconds())/1000))
	}

	q, err := parseRequest(body)
	if err != nil {
		apierr.Write(w, http.StatusBadRequest, apierr.InvalidRequest, "invalid_body", err.Error())
		return
	}
	routes := h.routes.Load()
	model := q.model
	if alias, ok := routes.Aliases[model]; ok {
		// The backend needs to see the resolved model name, not the alias
		// the client asked for.
		model = alias
		q.setModel(model)
	}
	if (h.StreamUsage || budget > 0) && q.stream {
		// A budget needs every stream metered, so it turns this on too.
		q.askForUsage()
	}
	if !policy.AllowsModel(model) {
		metrics.Rejected.WithLabelValues("model_not_allowed").Inc()
		apierr.Write(w, http.StatusForbidden, apierr.Permission, "model_not_allowed", "this API key may not use model "+strconv.Quote(q.model))
		return
	}
	pool := routes.Pool
	if !pool.Serves(model) {
		metrics.RequestsTotal.WithLabelValues("unknown", "none", "404").Inc()
		apierr.Write(w, http.StatusNotFound, apierr.InvalidRequest, "model_not_found", "no backend serves this model")
		return
	}
	if fbs := routes.Fallbacks[model]; len(fbs) > 0 && !pool.HealthyFor(model) {
		for _, fb := range fbs {
			if policy.AllowsModel(fb) && pool.HealthyFor(fb) {
				metrics.Fallbacks.WithLabelValues(model, fb).Inc()
				w.Header().Set("X-Inferoute-Fallback", model+" -> "+fb)
				trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("inferoute.fallback_from", model))
				model = fb
				q.setModel(model)
				break
			}
		}
	}
	body = q.bytes(body)
	defer metrics.ObserveDuration(model, start)
	span := trace.SpanFromContext(r.Context())
	span.SetAttributes(attribute.String("gen_ai.request.model", model), attribute.Bool("gen_ai.request.stream", q.stream))

	var prefixes []uint64
	var anchor int
	if pool.Strategy() == backend.PrefixAffinity {
		prefixes, anchor = messagePrefixes(q.messages)
	}

	var messages []cache.Message
	cacheable := false
	if h.Cache != nil && !bypassesCache(r) && !q.usesTools() {
		messages, cacheable = cache.ParseMessages(q.messages)
	}
	var cacheKey cache.Key
	var scope string
	var vector []float32
	if cacheable {
		cacheKey = cache.NewKey(messages)
		scope = h.cacheScope(r, q)
		if found, err := h.Cache.Lookup(r.Context(), scope, cacheKey); errors.Is(err, cache.ErrUnavailable) {
			cacheable = false // don't queue writes against a cache that is down
			metrics.CacheLookups.WithLabelValues("skipped").Inc()
		} else if err != nil {
			log.Printf("inferoute: cache lookup: %v", err)
			metrics.CacheLookups.WithLabelValues("error").Inc()
		} else if vector = found.Vector; found.Hit {
			metrics.CacheLookups.WithLabelValues("hit").Inc()
			w.Header().Set("Content-Type", found.ContentType)
			w.Header().Set("X-Inferoute-Cache", "hit")
			w.Header().Set("X-Inferoute-Backend", "cache")
			_ = rc.SetWriteDeadline(time.Now().Add(h.StreamIdleTimeout))
			w.Write(freshIDs(found.Body))
			metrics.RequestsTotal.WithLabelValues(model, "cache", "200").Inc()
			return
		} else {
			metrics.CacheLookups.WithLabelValues("miss").Inc()
		}
	}

	// Budgets charge an estimate up front, atomically, so concurrent requests
	// cannot all pass a check that only one of them fits under; the charge
	// is replaced by the real usage when the request ends.
	promptEstimate := q.promptEstimate()
	var charge int64   // what the request is settled at; 0 unless a backend did work
	var reserved int64 // the up-front charge, kept when the real cost is unknowable
	if budget > 0 {
		n := promptEstimate + q.completionLimit(r.URL.Path, h.DefaultReserve)
		resv, ok, err := h.Budget.Reserve(caller, n, budget)
		if err != nil {
			metrics.Rejected.WithLabelValues("token_budget_unavailable").Inc()
			w.Header().Set("Retry-After", "1")
			apierr.Write(w, http.StatusServiceUnavailable, apierr.Server, "token_budget_unavailable", "token budgets cannot be checked right now")
			return
		}
		if !ok {
			metrics.Rejected.WithLabelValues("token_budget").Inc()
			secs := int(time.Until(h.Budget.Resets()).Seconds()) + 1
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			apierr.Write(w, http.StatusTooManyRequests, apierr.RateLimit, "token_budget_exceeded", "token budget for this window is used up")
			return
		}
		// Deferred calls also run when an aborted stream panics, so every
		// reservation is settled exactly once.
		defer func() { h.Budget.Settle(resv, charge) }()
		reserved = resv.Amount()
	}

	const maxAttempts = 3
	h.retries.deposit()
	var tried []*backend.Backend
	var failure *upstreamFailure
	for attempt := 0; attempt < maxAttempts; attempt++ {
		b, release, err := pool.NextFor(model, prefixes, anchor, tried...)
		if err != nil {
			if attempt > 0 {
				break // every available backend has been tried
			}
			metrics.RequestsTotal.WithLabelValues(model, "none", "503").Inc()
			w.Header().Set("Retry-After", "1")
			apierr.Write(w, http.StatusServiceUnavailable, apierr.Server, "no_backend_available", err.Error())
			return
		}

		if attempt > 0 && !h.retries.take() {
			release()
			metrics.Rejected.WithLabelValues("retry_budget").Inc()
			break // retrying everything would multiply load on a struggling fleet
		}

		tried = append(tried, b)
		// If this attempt panics, what it cost is unknown.
		charge = reserved
		res := func() outcome {
			defer release()
			return h.forward(w, r, model, b, body, cacheable, budget > 0)
		}()
		charge = 0
		if res.wrote {
			metrics.RequestsTotal.WithLabelValues(model, b.Name, strconv.Itoa(res.status)).Inc()
			charge = h.recordUsage(r, model, b.Name, res, promptEstimate, reserved)
			if res.broken {
				pool.ReportFailure(b)
				log.Printf("inferoute: backend %s failed mid-response", b.Name)
				if r.Context().Value(http.ServerContextKey) != nil {
					panic(http.ErrAbortHandler) // makes the truncation visible to the client
				}
				return
			}
			if res.status >= 500 {
				pool.ReportFailure(b)
			} else {
				pool.ReportSuccess(b)
			}
			if cacheable && res.status == http.StatusOK && replayable(res.contentType, res.captured) {
				select {
				case h.stores <- struct{}{}:
					h.storesWG.Go(func() {
						defer func() { <-h.stores }()
						h.storeInCache(scope, cacheKey, vector, res.captured, res.contentType)
					})
				default: // the cache is behind; skipping a write only costs a future miss
					metrics.CacheWrites.WithLabelValues("dropped").Inc()
				}
			}
			return
		}
		if res.sent {
			// The backend may have generated the whole answer; without a
			// response there is nothing better to charge than the estimate.
			charge = reserved
			metrics.Unmetered.WithLabelValues(model, "timeout").Inc()
		}
		if r.Context().Err() != nil {
			// The caller went away; that says nothing about the backend.
			metrics.RequestsTotal.WithLabelValues(model, b.Name, "499").Inc()
			return
		}
		if res.sent || res.timedOut {
			// The backend has the request and may be generating. Retrying
			// would pay for the generation twice, and a slow answer says
			// nothing about the host, so it stays in rotation. One that did
			// not even take the request in all that time is not well.
			if res.timedOut {
				if !res.sent {
					pool.ReportFailure(b)
				}
				metrics.RequestsTotal.WithLabelValues(model, b.Name, "504").Inc()
				w.Header().Set("X-Inferoute-Backend", b.Name)
				apierr.Write(w, http.StatusGatewayTimeout, apierr.Server, "upstream_timeout", "backend "+b.Name+" did not respond within upstream_timeout")
				return
			}
			pool.ReportFailure(b)
			metrics.RequestsTotal.WithLabelValues(model, b.Name, "502").Inc()
			w.Header().Set("X-Inferoute-Backend", b.Name)
			apierr.Write(w, http.StatusBadGateway, apierr.Server, "upstream_failed", "backend "+b.Name+" closed the connection before responding")
			return
		}
		metrics.Failovers.WithLabelValues(b.Name).Inc()
		if res.failure != nil {
			failure = res.failure
			switch {
			case res.unreachable:
				pool.MarkUnhealthy(b) // down, like a refused connection
			case res.failure.status != http.StatusTooManyRequests: // 429 means busy, not broken
				pool.ReportFailure(b)
			}
		} else if res.connected {
			// It hung up while the request was being sent. That can be the
			// request's doing (too large, say), so it counts like an error.
			pool.ReportFailure(b)
		} else {
			pool.MarkUnhealthy(b) // no connection could be made
		}
		log.Printf("inferoute: backend %s failed, retrying (attempt %d/%d)", b.Name, attempt+1, maxAttempts)
	}
	if failure != nil {
		metrics.RequestsTotal.WithLabelValues(model, failure.backend, strconv.Itoa(failure.status)).Inc()
		copyResponseHeaders(w.Header(), failure.header)
		w.Header().Del("Content-Length") // the kept body may be truncated
		w.Header().Set("X-Inferoute-Backend", failure.backend)
		w.WriteHeader(failure.status)
		_, _ = w.Write(failure.body)
		return
	}
	names := make([]string, len(tried))
	for i, b := range tried {
		names[i] = b.Name
	}
	metrics.RequestsTotal.WithLabelValues(model, "none", "502").Inc()
	apierr.Write(w, http.StatusBadGateway, apierr.Server, "all_backends_failed", "could not send the request to backends: "+strings.Join(names, ", "))
}

// retryBudget lets retries add at most retryRatio to the request rate, plus
// a small burst, so a fleet that is failing everything is not hit with
// three times its normal load.
type retryBudget struct {
	mu     sync.Mutex
	tokens float64
	primed bool
}

const (
	retryRatio = 0.2
	retryBurst = 10
)

func (b *retryBudget) deposit() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.primed {
		b.tokens, b.primed = retryBurst, true
	}
	b.tokens = min(retryBurst, b.tokens+retryRatio)
}

func (b *retryBudget) take() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// recordUsage counts the tokens a response used and returns what to
// charge for it. A successful response that reported no usage, or was cut
// off before its usage arrived, is charged an estimate: the prompt plus the
// text that reached the client, or the whole reservation when the text
// could not be read. Error responses are free, except a 504 from a proxy in
// front of the engine, which may have generated the answer all the same.
func (h *Handler) recordUsage(r *http.Request, model, backendName string, res outcome, promptEstimate, reserved int64) int64 {
	if res.status == http.StatusGatewayTimeout {
		metrics.Unmetered.WithLabelValues(model, "timeout").Inc()
		return reserved
	}
	if res.status >= 300 {
		return 0
	}
	if !res.metered {
		reason := "no_usage"
		if res.truncated {
			reason = "truncated"
		}
		metrics.Unmetered.WithLabelValues(model, reason).Inc()
		if res.meter == nil {
			return max(reserved, promptEstimate)
		}
		return promptEstimate + res.meter.CompletionEstimate()
	}
	label := "anonymous"
	if p := apiauth.PolicyOf(r.Context()); p != nil && p.Name != "" {
		label = p.Name
	} else if id := apiauth.Identity(r.Context()); id != "" {
		label = id[:12]
	}
	trace.SpanFromContext(r.Context()).SetAttributes(
		attribute.Int64("gen_ai.usage.input_tokens", res.tokens.Prompt),
		attribute.Int64("gen_ai.usage.output_tokens", res.tokens.Completion),
	)
	metrics.Tokens.WithLabelValues(model, backendName, label, "prompt").Add(float64(res.tokens.Prompt))
	metrics.Tokens.WithLabelValues(model, backendName, label, "completion").Add(float64(res.tokens.Completion))
	return res.tokens.Prompt + res.tokens.Completion
}

// hopHeaders apply to a single connection and are never forwarded.
var hopHeaders = []string{
	"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
	"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
}

// stripHop removes hop-by-hop headers, including any Connection nominates.
func stripHop(h http.Header) {
	for _, v := range h.Values("Connection") {
		for _, name := range strings.Split(v, ",") {
			h.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range hopHeaders {
		h.Del(name)
	}
}

// upstreamHeaders returns the client's headers as sent to a backend.
func upstreamHeaders(in http.Header) http.Header {
	out := in.Clone()
	stripHop(out)
	out.Del("Cookie")
	out.Del("Expect")
	out.Del("Content-Encoding") // likewise: it is plain JSON, whatever the client said
	// http.Transport resends a POST with one of these headers when its
	// connection breaks, even after the backend got it. Under a key in lower
	// case it still goes out but is not recognised.
	for _, k := range []string{"Idempotency-Key", "X-Idempotency-Key"} {
		if v, ok := out[k]; ok {
			delete(out, k)
			out[strings.ToLower(k)] = v
		}
	}
	out.Set("Content-Type", "application/json") // the body was parsed as JSON
	return out
}

// copyResponseHeaders adds a backend's end-to-end headers to dst, except
// those the gateway has already set. Alt-Svc would invite clients to go
// around the gateway.
func copyResponseHeaders(dst, src http.Header) {
	src = src.Clone()
	stripHop(src)
	src.Del("Set-Cookie")
	src.Del("Alt-Svc")
	for k, vs := range src {
		if strings.HasPrefix(k, "Access-Control-") || strings.HasPrefix(k, "X-Inferoute-") {
			continue
		}
		if _, set := dst[k]; set && k != "Vary" {
			continue
		}
		dst[k] = append(dst[k], vs...)
	}
}

// Drain waits for requests to finish settling their budgets and for
// background cache writes, or for ctx to end.
func (h *Handler) Drain(ctx context.Context) {
	for h.active.Load() > 0 && ctx.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	done := make(chan struct{})
	go func() { h.storesWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func bypassesCache(r *http.Request) bool {
	cc := strings.ToLower(r.Header.Get("Cache-Control"))
	return strings.Contains(cc, "no-store") || strings.Contains(cc, "no-cache")
}

// cacheScope covers everything that changes the answer other than the
// messages: who is asking, the endpoint, its query and all other body
// fields, including the resolved model and stream flag. Without API keys the caller
// is the client address, so anonymous clients never share entries.
func (h *Handler) cacheScope(r *http.Request, q *request) string {
	caller := apiauth.Identity(r.Context())
	if auth := r.Header.Get("Authorization"); caller == "" && auth != "" {
		caller = apiauth.Fingerprint(auth)
	}
	if caller == "" && h.CallerKey != nil {
		caller = h.CallerKey(r)
	}
	return cache.Scope(r.URL.Path, r.URL.RawQuery, caller, q.parameters())
}

// freshIDs gives a replayed response a new id and created time, so clients
// that key on them do not see two answers as one.
func freshIDs(body []byte) []byte {
	id := "chatcmpl-cache-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	created := strconv.FormatInt(time.Now().Unix(), 10)
	lines := bytes.SplitAfter(body, []byte("\n"))
	if !bytes.HasPrefix(body, []byte("data:")) {
		lines = [][]byte{body} // one JSON body, maybe spread over lines
	}
	var out bytes.Buffer
	for _, line := range lines {
		data, isSSE := bytes.CutPrefix(line, []byte("data: "))
		if !isSSE {
			data = line
		}
		var obj map[string]json.RawMessage
		trimmed := bytes.TrimSpace(data)
		if len(trimmed) == 0 || trimmed[0] != '{' || json.Unmarshal(trimmed, &obj) != nil || obj["id"] == nil {
			out.Write(line)
			continue
		}
		obj["id"], _ = json.Marshal(id)
		if obj["created"] != nil {
			obj["created"] = json.RawMessage(created)
		}
		b, _ := json.Marshal(obj)
		if isSSE {
			out.WriteString("data: ")
		}
		// Keep the whitespace TrimSpace took, line ending included.
		lead := len(data) - len(bytes.TrimLeftFunc(data, unicode.IsSpace))
		out.Write(data[:lead])
		out.Write(b)
		out.Write(data[lead+len(trimmed):])
	}
	return out.Bytes()
}

func (h *Handler) storeInCache(scope string, key cache.Key, vector []float32, response []byte, contentType string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := h.Cache.Store(ctx, scope, key, vector, response, contentType); err != nil {
		log.Printf("inferoute: cache store: %v", err)
		metrics.CacheWrites.WithLabelValues("error").Inc()
		return
	}
	metrics.CacheWrites.WithLabelValues("stored").Inc()
}

// outcome reports what one attempt against a backend did.
type outcome struct {
	wrote       bool // a response was started, so no retry is possible
	sent        bool // the request reached the backend but no response came back
	timedOut    bool // upstream_timeout ran out before a response
	connected   bool // a connection was made, whatever happened next
	status      int
	captured    []byte
	contentType string
	broken      bool         // the backend failed after the response started
	tokens      usage.Tokens // what the response reported using, if metered
	metered     bool
	meter       *usage.Meter     // nil when the response could not be metered
	truncated   bool             // the response stopped before its end
	failure     *upstreamFailure // set when the backend answered with an error
	unreachable bool             // a CDN in front of the backend could not reach it
}

// upstreamFailure is a retryable error response, kept to relay if no other
// backend succeeds.
type upstreamFailure struct {
	status  int
	header  http.Header
	body    []byte
	backend string
}

func redirected(backendName string) *upstreamFailure {
	body, _ := json.Marshal(map[string]any{"error": map[string]any{
		"message": "backend " + backendName + " answered with a redirect", "type": apierr.Server, "code": "upstream_redirect",
	}})
	return &upstreamFailure{http.StatusBadGateway, http.Header{"Content-Type": {"application/json"}}, body, backendName}
}

// maxCachedResponse is the largest response stored in the cache.
const maxCachedResponse = 1 << 20

// maxFailureBody bounds how much of an error response is kept.
const maxFailureBody = 64 << 10

// retryable reports whether a backend turned the request away without
// working on it, so that another may be asked: it was busy or not ready
// (429, 503). A 500 means the engine ran the request and failed. A 502 or
// 504 comes from a proxy that lost an engine which may be generating still,
// and asking another would pay for the answer twice.
func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable
}

// unreachable reports whether status is one a CDN in front of the backend
// (Cloudflare's 521, 522, 523 and 530) sends when it could not reach the
// origin at all. The request never got to the engine, so it is as safe to
// retry as a refused connection, and the backend is as down as one. 524 is
// not here: the origin took the request and may be generating.
func unreachable(status int) bool {
	switch status {
	case 521, 522, 523, 530:
		return true
	}
	return false
}

// delivery follows one request through http.Transport to answer whether the
// backend may have all of it. The transport can use several connections for
// one request, and can return an error before the goroutine writing the
// request has said how far it got.
type delivery struct {
	conns, writes atomic.Int32
	complete      atomic.Bool
}

func (d *delivery) trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { d.conns.Add(1) },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				d.complete.Store(true)
			}
			d.writes.Add(1)
		},
	}
}

func (d *delivery) connected() bool { return d.conns.Load() > 0 }

// sent reports, once the transport has failed, whether the backend may have
// the request. If that stays unclear the answer is yes.
func (d *delivery) sent() bool {
	for range 100 {
		if d.complete.Load() {
			return true
		}
		if d.writes.Load() >= d.conns.Load() {
			return d.complete.Load() // set before writes, so read after it
		}
		time.Sleep(time.Millisecond)
	}
	return true
}

// forward sends the request to b and streams the response to w. Unless wrote
// is set in the result, nothing has reached the client and the caller can
// retry another backend. When tee is true, the response body (including an
// SSE stream, verbatim) is also captured for the cache.
func (h *Handler) forward(w http.ResponseWriter, r *http.Request, model string, b *backend.Backend, body []byte, tee, metered bool) (res outcome) {
	outURL := b.URL.JoinPath(b.PathPrefix, r.URL.EscapedPath())
	outURL.RawQuery = r.URL.RawQuery

	// One watchdog cancels the attempt: first if headers take too long, then
	// whenever the stream goes quiet.
	ctx, span := tracer.Start(r.Context(), operation(r.URL.Path)+" "+model, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(
		attribute.String("gen_ai.request.model", model),
		attribute.String("inferoute.backend", b.Name),
		attribute.String("server.address", b.URL.Hostname()),
	))
	defer func() {
		if res.status != 0 {
			span.SetAttributes(attribute.Int("http.response.status_code", res.status))
		}
		switch {
		case res.timedOut:
			span.SetStatus(codes.Error, "upstream timeout")
		case res.broken:
			span.SetStatus(codes.Error, "stream broken")
		case !res.wrote && !res.sent:
			span.SetStatus(codes.Error, "backend refused")
		case res.status >= 500:
			span.SetStatus(codes.Error, http.StatusText(res.status))
		}
		span.End()
	}()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var fired atomic.Bool
	var sending delivery
	watchdog := time.AfterFunc(h.UpstreamTimeout, func() { fired.Store(true); cancel() })
	defer watchdog.Stop()
	ctx = httptrace.WithClientTrace(ctx, sending.trace())

	req, err := http.NewRequestWithContext(ctx, r.Method, outURL.String(), bytes.NewReader(body))
	if err != nil {
		return outcome{}
	}
	req.Header = upstreamHeaders(r.Header)
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))
	if b.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+b.APIKey)
	}
	if tee || metered {
		// Cached bytes must be replayable to anyone, and a compressed body
		// can't be metered, which would let a caller dodge the budget.
		req.Header.Set("Accept-Encoding", "identity")
	}

	sentAt := time.Now()
	resp, err := h.Client.Do(req)
	if err != nil {
		res := outcome{sent: sending.sent(), timedOut: fired.Load(), connected: sending.connected()}
		if res.sent && res.timedOut {
			b.ObserveLatency(time.Since(sentAt)) // a hung backend must not look fast
		}
		return res
	}
	defer resp.Body.Close()

	if unreachable(resp.StatusCode) {
		// The CDN's page is HTML about its own network; callers get an
		// OpenAI-style error instead.
		log.Printf("inferoute: backend %s is unreachable behind its CDN (%d)", b.Name, resp.StatusCode)
		body, _ := json.Marshal(map[string]any{"error": map[string]any{
			"message": "backend " + b.Name + " is unreachable", "type": apierr.Server, "code": "upstream_unreachable",
		}})
		return outcome{connected: true, failure: &upstreamFailure{http.StatusBadGateway, http.Header{"Content-Type": {"application/json"}}, body, b.Name}, unreachable: true}
	}
	if retryable(resp.StatusCode) {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxFailureBody))
		return outcome{connected: true, failure: &upstreamFailure{resp.StatusCode, resp.Header, errBody, b.Name}}
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		// Not followed, and not passed on: it is about the backend's address,
		// which is none of the client's business.
		log.Printf("inferoute: backend %s answered with a redirect (%d); check its url and path_prefix", b.Name, resp.StatusCode)
		return outcome{connected: true, failure: redirected(b.Name)}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 999 { // not a final HTTP status
		return outcome{sent: true, connected: true}
	}

	ct := resp.Header.Get("Content-Type")
	plain := resp.Header.Get("Content-Encoding") == ""
	tee = tee && plain
	var buf bytes.Buffer
	var meter *usage.Meter
	if plain {
		meter = usage.NewMeter(ct)
		meter.UsageOnly = !metered
	}

	copyResponseHeaders(w.Header(), resp.Header)
	// Tell the caller which backend actually served this — the playground
	// and dashboard surface it, and it pairs with X-Inferoute-Cache.
	w.Header().Set("X-Inferoute-Backend", b.Name)
	w.WriteHeader(resp.StatusCode)
	res = outcome{wrote: true, status: resp.StatusCode, meter: meter}
	defer func() {
		if meter != nil {
			res.tokens, res.metered = meter.Tokens()
		}
	}()

	stream := strings.HasPrefix(ct, "text/event-stream")
	var firstAt, lastAt time.Time
	defer func() {
		// Tokens per second only means something for a stream that finished
		// and reported usage; a JSON body arrives all at once.
		if stream && res.metered && !res.truncated && res.tokens.Completion > 0 {
			if gen := lastAt.Sub(firstAt).Seconds(); gen > 0 {
				metrics.OutputTokensPerSecond.WithLabelValues(model, b.Name).Observe(float64(res.tokens.Completion) / gen)
			}
		}
	}()

	rc := http.NewResponseController(w)
	var writeBy time.Time
	rbuf := make([]byte, 4096)
	for {
		watchdog.Reset(h.StreamIdleTimeout)
		n, readErr := resp.Body.Read(rbuf)
		watchdog.Stop() // it times the backend, not a client that is slow to read
		if n > 0 {
			now := time.Now()
			if firstAt.IsZero() {
				firstAt = now
				ttfb := now.Sub(sentAt)
				if resp.StatusCode < 300 { // a fast error is not a fast backend
					b.ObserveLatency(ttfb)
				}
				metrics.TimeToFirstByte.WithLabelValues(model, b.Name, strconv.FormatBool(stream)).Observe(ttfb.Seconds())
			} else if stream {
				metrics.StreamChunkGap.WithLabelValues(model).Observe(now.Sub(lastAt).Seconds())
			}
			lastAt = now
			if meter != nil {
				meter.Write(rbuf[:n])
			}
			// A client that stops reading would otherwise hold its slot, and
			// the backend's, for as long as it likes. Moving the deadline on
			// every chunk costs more than it adds.
			if writeBy.Sub(now) < h.StreamIdleTimeout {
				writeBy = now.Add(2 * h.StreamIdleTimeout)
				_ = rc.SetWriteDeadline(writeBy)
			}
			if _, err := w.Write(rbuf[:n]); err != nil {
				res.truncated = true // the client disconnected or stalled
				return res
			}
			if tee {
				if buf.Len()+n > maxCachedResponse {
					tee = false // too big to cache; stop holding it
					buf = bytes.Buffer{}
				} else {
					buf.Write(rbuf[:n])
				}
			}
			if err := rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
				res.truncated = true
				return res
			}
		}
		if readErr != nil {
			res.broken = readErr != io.EOF && r.Context().Err() == nil
			res.truncated = readErr != io.EOF
			if tee && readErr == io.EOF {
				res.captured, res.contentType = buf.Bytes(), ct
			}
			return res
		}
	}
}

// BudgetFor is the token budget that applies to a caller with policy p, or 0
// for none.
func (h *Handler) BudgetFor(p *apiauth.Policy) int64 {
	if p != nil && p.BudgetTokens > 0 {
		return p.BudgetTokens
	}
	return h.BudgetTokens
}

var tracer = otel.Tracer("github.com/Rakshit-gen/inferoute/internal/proxy")

// operation names a proxied path the way OpenTelemetry's GenAI
// conventions do, for span names.
func operation(path string) string {
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		return "chat"
	case strings.HasSuffix(path, "/completions"):
		return "text_completion"
	case strings.HasSuffix(path, "/embeddings"):
		return "embeddings"
	}
	return "request"
}

// callerLimit caps requests in flight per caller. Zero max means no cap.
type callerLimit struct {
	max      int
	mu       sync.Mutex
	inflight map[string]int
}

// SetMaxConcurrentPerCaller caps requests in flight for one caller (an API
// key, or a client IP without keys); n <= 0 removes the cap. Call it before
// serving.
func (h *Handler) SetMaxConcurrentPerCaller(n int) {
	h.perCaller = callerLimit{max: n, inflight: map[string]int{}}
}

// acquire takes a slot for caller under limit max, which is the gateway
// setting or the caller's own.
func (l *callerLimit) acquire(caller string, max int) bool {
	if max <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inflight == nil {
		l.inflight = map[string]int{}
	}
	if l.inflight[caller] >= max {
		return false
	}
	l.inflight[caller]++
	return true
}

func (l *callerLimit) release(caller string, max int) {
	if max <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inflight[caller]--; l.inflight[caller] <= 0 {
		delete(l.inflight, caller)
	}
}

// pathSet is the set of paths forwarded to backends. Empty allows any.
type pathSet map[string]bool

func (p pathSet) allows(path string) bool { return len(p) == 0 || p[path] }

// SetProxyPaths limits forwarding to these exact paths. Call it before
// serving; nil or empty forwards every path.
func (h *Handler) SetProxyPaths(paths []string) {
	h.paths = pathSet{}
	for _, p := range paths {
		h.paths[p] = true
	}
}
