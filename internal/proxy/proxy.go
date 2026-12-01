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

	admit    *admission.Queue // nil means no concurrency limit
	stores   chan struct{}    // limits concurrent background cache writes
	storesWG sync.WaitGroup

	pool    atomic.Pointer[backend.Pool]
	aliases atomic.Pointer[map[string]string] // requested model -> model backends actually serve
	// fallbacks lists, per served model, the models to use instead while
	// it has no healthy backend.
	fallbacks atomic.Pointer[map[string][]string]
}

func New(pool *backend.Pool) *Handler {
	// http.DefaultTransport keeps only 2 idle connections per host. A
	// gateway funnels every request for a model at a handful of backends,
	// so under concurrent load that cap turns almost every request into a
	// fresh TCP (and TLS) handshake — connection churn, latency, and
	// ephemeral-port pressure. Raise the idle pool to match how this is
	// actually used; keep the transport's own timeouts modest so a dead
	// backend fails fast enough to retry another.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 256
	transport.MaxIdleConnsPerHost = 64
	transport.IdleConnTimeout = 90 * time.Second
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 5 * time.Second

	h := &Handler{
		MaxBodyBytes:      DefaultMaxBodyBytes,
		UpstreamTimeout:   5 * time.Minute, // non-streaming generations send headers last
		StreamIdleTimeout: 2 * time.Minute,
		Client:            &http.Client{Transport: transport},
		stores:            make(chan struct{}, maxCacheWrites),
	}
	h.pool.Store(pool)
	empty := map[string]string{}
	h.aliases.Store(&empty)
	h.fallbacks.Store(&map[string][]string{})
	return h
}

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

// SetPool atomically swaps the backend pool a running Handler routes
// against, so it can pick up config changes (e.g. a SIGHUP reload) without
// disrupting in-flight requests.
func (h *Handler) SetPool(pool *backend.Pool) { h.pool.Store(pool) }

// CurrentPool returns the pool currently in use, for introspection.
func (h *Handler) CurrentPool() *backend.Pool { return h.pool.Load() }

// SetAliases atomically swaps the requested-model -> served-model map.
func (h *Handler) SetAliases(aliases map[string]string) { h.aliases.Store(&aliases) }

// SetFallbacks replaces the model fallbacks; safe to call while serving.
func (h *Handler) SetFallbacks(fallbacks map[string][]string) { h.fallbacks.Store(&fallbacks) }

// Aliases returns the current requested-model -> served-model map, for
// introspection.
func (h *Handler) Aliases() map[string]string { return *h.aliases.Load() }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	_ = rc.SetReadDeadline(time.Now().Add(bodyReadTimeout))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.MaxBodyBytes))
	_ = rc.SetReadDeadline(time.Time{})
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			apierr.Write(w, http.StatusRequestEntityTooLarge, apierr.InvalidRequest, "request_too_large", "request body is too large")
			return
		}
		apierr.Write(w, http.StatusBadRequest, apierr.InvalidRequest, "invalid_body", "could not read the request body")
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

	var parsed struct {
		Model               string          `json:"model"`
		Messages            json.RawMessage `json:"messages"`
		Prompt              json.RawMessage `json:"prompt"`
		Input               json.RawMessage `json:"input"`
		MaxTokens           *int64          `json:"max_tokens"`
		MaxCompletionTokens *int64          `json:"max_completion_tokens"`
		Stream              bool            `json:"stream"`
		StreamOptions       struct {
			IncludeUsage bool `json:"include_usage"`
		} `json:"stream_options"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Model == "" {
		apierr.Write(w, http.StatusBadRequest, apierr.InvalidRequest, "invalid_body", `request body must be JSON with a "model" field`)
		return
	}
	model := parsed.Model
	if alias, ok := (*h.aliases.Load())[model]; ok {
		model = alias
		// The backend needs to see the resolved model name, not the alias
		// the client asked for.
		body = setField(body, func(f map[string]json.RawMessage) { f["model"], _ = json.Marshal(model) })
	}
	if (h.StreamUsage || budget > 0) && parsed.Stream && !parsed.StreamOptions.IncludeUsage {
		// A budget needs every stream metered, so it turns this on too.
		body = setField(body, func(f map[string]json.RawMessage) {
			var opts map[string]json.RawMessage
			_ = json.Unmarshal(f["stream_options"], &opts)
			if opts == nil {
				opts = map[string]json.RawMessage{}
			}
			opts["include_usage"] = json.RawMessage("true")
			f["stream_options"], _ = json.Marshal(opts)
		})
	}
	if !policy.AllowsModel(model) {
		metrics.Rejected.WithLabelValues("model_not_allowed").Inc()
		apierr.Write(w, http.StatusForbidden, apierr.Permission, "model_not_allowed", "this API key may not use model "+strconv.Quote(parsed.Model))
		return
	}
	pool := h.pool.Load()
	if !pool.Serves(model) {
		metrics.RequestsTotal.WithLabelValues("unknown", "none", "404").Inc()
		apierr.Write(w, http.StatusNotFound, apierr.InvalidRequest, "model_not_found", "no backend serves this model")
		return
	}
	if fbs := (*h.fallbacks.Load())[model]; len(fbs) > 0 && !pool.HealthyFor(model) {
		for _, fb := range fbs {
			if policy.AllowsModel(fb) && pool.HealthyFor(fb) {
				metrics.Fallbacks.WithLabelValues(model, fb).Inc()
				w.Header().Set("X-Inferoute-Fallback", model+" -> "+fb)
				trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("inferoute.fallback_from", model))
				model = fb
				body = setField(body, func(f map[string]json.RawMessage) { f["model"], _ = json.Marshal(model) })
				break
			}
		}
	}
	defer metrics.ObserveDuration(model, start)
	span := trace.SpanFromContext(r.Context())
	span.SetAttributes(attribute.String("gen_ai.request.model", model), attribute.Bool("gen_ai.request.stream", parsed.Stream))

	var prefixes []uint64
	var anchor int
	if pool.Strategy() == backend.PrefixAffinity {
		prefixes, anchor = messagePrefixes(parsed.Messages)
	}

	var messages []cache.Message
	cacheable := false
	if h.Cache != nil && !bypassesCache(r) && !usesTools(body) {
		messages, cacheable = cache.ParseMessages(parsed.Messages)
	}
	var cacheKey cache.Key
	var scope string
	var vector []float32
	if cacheable {
		cacheKey = cache.NewKey(messages)
		scope = h.cacheScope(r, body)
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
	promptEstimate := usage.EstimateTokens(int64(len(parsed.Messages) + len(parsed.Prompt) + len(parsed.Input)))
	var charge int64   // what the request is settled at; 0 unless a backend did work
	var reserved int64 // the up-front charge, kept when the real cost is unknowable
	if budget > 0 {
		completion := h.DefaultReserve
		if parsed.MaxCompletionTokens != nil {
			completion = *parsed.MaxCompletionTokens
		} else if parsed.MaxTokens != nil {
			completion = *parsed.MaxTokens
		}
		resv, ok, err := h.Budget.Reserve(caller, promptEstimate+max(0, completion), budget)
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
		if attempt > 0 && !h.retries.take() {
			metrics.Rejected.WithLabelValues("retry_budget").Inc()
			break // retrying everything would multiply load on a struggling fleet
		}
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

		tried = append(tried, b)
		res := h.forward(w, r, model, b, body, cacheable, budget > 0)
		release()
		if res.wrote {
			metrics.RequestsTotal.WithLabelValues(model, b.Name, strconv.Itoa(res.status)).Inc()
			charge = h.recordUsage(r, model, b.Name, res, promptEstimate)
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
			if cacheable && res.status == http.StatusOK && len(res.captured) > 0 {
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
		if res.sent {
			// The backend has the request and may be generating. Retrying
			// would pay for the generation twice, and a slow answer says
			// nothing about the host, so it stays in rotation.
			if res.timedOut {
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
			if res.failure.status != http.StatusTooManyRequests { // 429 means busy, not broken
				pool.ReportFailure(b)
			}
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
	apierr.Write(w, http.StatusBadGateway, apierr.Server, "all_backends_failed", "could not connect to backends: "+strings.Join(names, ", "))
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

// setField rewrites top-level fields of a JSON object body. Other fields
// keep their bytes; the body is returned unchanged if it is not an object.
func setField(body []byte, set func(map[string]json.RawMessage)) []byte {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return body
	}
	set(fields)
	if out, err := json.Marshal(fields); err == nil {
		return out
	}
	return body
}

// recordUsage counts the tokens a response used and returns what to
// charge for it. A successful response that reported no usage, or was cut
// off before its usage arrived, is charged an estimate: the prompt plus the
// text that reached the client. Error responses are free.
func (h *Handler) recordUsage(r *http.Request, model, backendName string, res outcome, promptEstimate int64) int64 {
	if res.status >= 300 {
		return 0
	}
	if !res.metered {
		reason := "no_usage"
		if res.truncated {
			reason = "truncated"
		}
		metrics.Unmetered.WithLabelValues(model, reason).Inc()
		var completion int64
		if res.meter != nil {
			completion = res.meter.CompletionEstimate()
		}
		return promptEstimate + completion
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
	out.Set("Content-Type", "application/json") // the body was parsed as JSON
	return out
}

// copyResponseHeaders adds a backend's end-to-end headers to dst.
func copyResponseHeaders(dst, src http.Header) {
	src = src.Clone()
	stripHop(src)
	src.Del("Set-Cookie")
	for k, vs := range src {
		if strings.HasPrefix(k, "Access-Control-") || strings.HasPrefix(k, "X-Inferoute-") {
			continue
		}
		dst[k] = append(dst[k], vs...)
	}
}

// Drain waits for background cache writes to finish or ctx to end.
func (h *Handler) Drain(ctx context.Context) {
	done := make(chan struct{})
	go func() { h.storesWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// messagePrefixes hashes each prefix of a chat request's messages, for
// prefix-affinity routing. A conversation's next turn repeats every earlier
// message, so its prefixes match the ones its previous turn was routed with.
// messagePrefixes hashes every prefix of a messages array, and returns the
// index of the first user message: the end of the conversation's opening,
// which every later turn shares.
func messagePrefixes(raw json.RawMessage) (prefixes []uint64, anchor int) {
	var msgs []json.RawMessage
	if json.Unmarshal(raw, &msgs) != nil {
		return nil, 0
	}
	parts := make([][]byte, len(msgs))
	anchor = -1
	for i, m := range msgs {
		parts[i] = m
		var role struct {
			Role string `json:"role"`
		}
		if anchor < 0 && json.Unmarshal(m, &role) == nil && role.Role == "user" {
			anchor = i
		}
	}
	return backend.HashPrefixes(parts), max(anchor, 0)
}

func bypassesCache(r *http.Request) bool {
	cc := strings.ToLower(r.Header.Get("Cache-Control"))
	return strings.Contains(cc, "no-store") || strings.Contains(cc, "no-cache")
}

// usesTools reports whether a request offers the model tools or functions.
// Its answer is an action to take, not a fact to reuse, so it is not cached.
func usesTools(body []byte) bool {
	var f struct {
		Tools      json.RawMessage `json:"tools"`
		ToolChoice json.RawMessage `json:"tool_choice"`
		Functions  json.RawMessage `json:"functions"`
	}
	_ = json.Unmarshal(body, &f)
	set := func(r json.RawMessage) bool { return len(r) > 0 && string(r) != "null" && string(r) != "[]" }
	return set(f.Tools) || set(f.ToolChoice) || set(f.Functions)
}

// cacheScope covers everything that changes the answer other than the
// messages: who is asking, the endpoint and all other body fields,
// including the resolved model and stream flag. Without API keys the caller
// is the client address, so anonymous clients never share entries.
func (h *Handler) cacheScope(r *http.Request, body []byte) string {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(body, &fields)
	delete(fields, "messages")
	canonical, _ := json.Marshal(fields) // map keys are sorted
	caller := apiauth.Identity(r.Context())
	if auth := r.Header.Get("Authorization"); caller == "" && auth != "" {
		caller = apiauth.Fingerprint(auth)
	}
	if caller == "" && h.CallerKey != nil {
		caller = h.CallerKey(r)
	}
	return cache.Scope(r.URL.Path, caller, string(canonical))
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
	timedOut    bool // with sent: upstream_timeout ran out
	status      int
	captured    []byte
	contentType string
	broken      bool         // the backend failed after the response started
	tokens      usage.Tokens // what the response reported using, if metered
	metered     bool
	meter       *usage.Meter     // nil when the response could not be metered
	truncated   bool             // the response stopped before its end
	failure     *upstreamFailure // set when the backend answered with an error
}

// upstreamFailure is a retryable error response, kept to relay if no other
// backend succeeds.
type upstreamFailure struct {
	status  int
	header  http.Header
	body    []byte
	backend string
}

// maxCachedResponse is the largest response stored in the cache.
const maxCachedResponse = 1 << 20

// maxFailureBody bounds how much of an error response is kept.
const maxFailureBody = 64 << 10

// retryable reports whether another backend might answer differently
// without the first one having done the work: it was busy (429, 503) or a
// proxy in front of it failed (502, 504). A 500 means the engine ran the
// request and failed on it, so it is relayed, not retried.
func retryable(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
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
	var fired, wroteRequest atomic.Bool
	watchdog := time.AfterFunc(h.UpstreamTimeout, func() { fired.Store(true); cancel() })
	defer watchdog.Stop()
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteRequest: func(info httptrace.WroteRequestInfo) { wroteRequest.Store(info.Err == nil) },
	})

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
		if wroteRequest.Load() {
			if fired.Load() {
				b.ObserveLatency(time.Since(sentAt)) // a hung backend must not look fast
			}
			return outcome{sent: true, timedOut: fired.Load()}
		}
		return outcome{} // no connection, or it broke before the request was sent
	}
	defer resp.Body.Close()

	if retryable(resp.StatusCode) {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxFailureBody))
		return outcome{failure: &upstreamFailure{resp.StatusCode, resp.Header, errBody, b.Name}}
	}

	ct := resp.Header.Get("Content-Type")
	plain := resp.Header.Get("Content-Encoding") == ""
	tee = tee && plain
	var buf bytes.Buffer
	var meter *usage.Meter
	if plain {
		meter = usage.NewMeter(ct)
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

	flusher, canFlush := w.(http.Flusher)
	rbuf := make([]byte, 4096)
	for {
		watchdog.Reset(h.StreamIdleTimeout)
		n, readErr := resp.Body.Read(rbuf)
		if n > 0 {
			now := time.Now()
			if firstAt.IsZero() {
				firstAt = now
				ttfb := now.Sub(sentAt)
				if resp.StatusCode < 500 { // a fast error is not a fast backend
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
			if _, err := w.Write(rbuf[:n]); err != nil {
				res.truncated = true // the client disconnected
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
			if canFlush {
				flusher.Flush() // keeps SSE/streaming chunks arriving as they're produced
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
