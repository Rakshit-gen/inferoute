package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"sort"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	site "github.com/Rakshit-gen/inferoute/docs/site"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/Rakshit-gen/inferoute/internal/apiauth"
	"github.com/Rakshit-gen/inferoute/internal/apierr"
	"github.com/Rakshit-gen/inferoute/internal/backend"
	"github.com/Rakshit-gen/inferoute/internal/config"
	"github.com/Rakshit-gen/inferoute/internal/proxy"
	"github.com/Rakshit-gen/inferoute/internal/ratelimit"
)

// app is the running gateway's shared state.
type app struct {
	h    *proxy.Handler
	gate *apiauth.Gate
	cfg  atomic.Pointer[config.Config]

	// proxied is h wrapped with rate limiting, when enabled.
	proxied http.Handler
	// draining is set on SIGTERM so /readyz sends traffic elsewhere.
	draining atomic.Bool

	// disc and specs (the backends the pool was last built from, after
	// DNS discovery) are used only by the goroutine that applies reloads.
	disc  *discoverer
	specs []config.Backend

	reloads    chan chan error // /admin/reload asks the reload goroutine
	reloadedAt atomic.Int64    // unix seconds of the last config load
}

// routes builds the HTTP API. Everything under /v1 and /metrics sits behind
// the API-key gate: they expose backend addresses, models and traffic.
func (a *app) routes() http.Handler {
	v1 := http.NewServeMux()
	v1.Handle("/v1/", a.proxied)
	v1.HandleFunc("GET /v1/backends", a.backends)
	v1.HandleFunc("GET /v1/config", a.config)
	v1.HandleFunc("GET /v1/models", a.models)
	v1.HandleFunc("GET /v1/usage", a.usage)
	v1.Handle("/metrics", promhttp.Handler())
	gated := a.gate.Middleware(v1)

	mux := http.NewServeMux()
	mux.Handle("/v1/", gated)
	mux.Handle("/metrics", gated)
	mux.Handle("/admin/", a.adminRoutes(a.cfg.Load().AdminKey))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if a.draining.Load() || !a.h.CurrentPool().AnyHealthy() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	mux.HandleFunc("GET /docs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(site.Index)
	})
	return mux
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (a *app) backends(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, a.h.CurrentPool().Snapshot())
}

func (a *app) config(w http.ResponseWriter, r *http.Request) {
	cfg := a.cfg.Load()
	writeJSON(w, map[string]any{
		"model_aliases":         a.h.Aliases(),
		"model_fallbacks":       cfg.ModelFallbacks,
		"load_balancing":        cfg.LoadBalancing,
		"health_check_interval": cfg.HealthCheckInterval.String(),
		"rate_limit": map[string]any{
			"enabled":             cfg.RateLimit.Enabled,
			"requests_per_second": cfg.RateLimit.RequestsPerSecond,
			"burst":               cfg.RateLimit.Burst,
		},
		"cache": map[string]any{
			"enabled":      cfg.Cache.Enabled,
			"mode":         cfg.Cache.Mode,
			"max_distance": cfg.Cache.MaxDistance,
		},
		"api_keys_required": a.gate.Required(),
		"usage": map[string]any{
			"stream_usage":  cfg.Usage.StreamUsage || cfg.Usage.BudgetTokens > 0,
			"budget_tokens": cfg.Usage.BudgetTokens,
			"budget_window": cfg.Usage.BudgetWindow.String(),
		},
	})
}

// usage reports the caller's own token budget for the current window.
func (a *app) usage(w http.ResponseWriter, r *http.Request) {
	budget := a.h.BudgetFor(apiauth.PolicyOf(r.Context()))
	if a.h.Budget == nil || budget == 0 {
		apierr.Write(w, http.StatusNotFound, apierr.InvalidRequest, "no_token_budget", "no token budget is configured")
		return
	}
	used := a.h.Budget.Used(a.h.CallerKey(r))
	writeJSON(w, map[string]any{
		"budget_tokens": budget,
		"used_tokens":   used,
		"remaining":     max(budget-used, 0),
		"resets_at":     a.h.Budget.Resets().UTC().Format(time.RFC3339),
	})
}

// models is the OpenAI-compatible model list: every model a backend serves
// and every alias a client can ask for, less what the caller's key may not use.
func (a *app) models(w http.ResponseWriter, r *http.Request) {
	policy := apiauth.PolicyOf(r.Context())
	ids := map[string]bool{}
	for _, m := range a.h.CurrentPool().Models() {
		ids[m] = policy.AllowsModel(m)
	}
	for alias, target := range a.h.Aliases() {
		ids[alias] = policy.AllowsModel(target)
	}
	sorted := make([]string, 0, len(ids))
	for id, ok := range ids {
		if ok {
			sorted = append(sorted, id)
		}
	}
	sort.Strings(sorted)
	data := make([]map[string]any, 0, len(sorted))
	for _, id := range sorted {
		data = append(data, map[string]any{"id": id, "object": "model", "created": 0, "owned_by": "inferoute"})
	}
	writeJSON(w, map[string]any{"object": "list", "data": data})
}

// buildPool creates a pool for cfg and learns its real health before it
// receives any traffic.
func buildPool(ctx context.Context, cfg *config.Config, specs []config.Backend, old *backend.Pool) (*backend.Pool, error) {
	pool, err := backend.NewPool(specs, cfg.LoadBalancing)
	if err != nil {
		return nil, err
	}
	pool.Inherit(old)
	pool.HealthTimeout = time.Duration(cfg.HealthCheckTimeout)
	pool.CheckAll(ctx, cfg.HealthCheckPath)
	return pool, nil
}

// watchHealth runs pool's health loop until the returned func is called.
func watchHealth(ctx context.Context, pool *backend.Pool, cfg *config.Config) context.CancelFunc {
	ctx, cancel := context.WithCancel(ctx)
	go pool.StartHealthChecks(ctx, cfg.HealthCheckPath, time.Duration(cfg.HealthCheckInterval))
	return cancel
}

// reload applies path's backends, aliases, API keys and health settings. The
// running config is untouched if the new one is invalid.
func (a *app) reload(ctx context.Context, path string, stopHealth *context.CancelFunc) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	if err := a.swapPool(ctx, cfg, a.disc.expand(ctx, cfg.Backends), stopHealth); err != nil {
		return err
	}
	a.reloadedAt.Store(time.Now().Unix())
	a.gate.SetKeys(gateKeys(cfg))

	// Settings that need a restart keep describing what is actually running.
	running := *a.cfg.Load()
	running.Backends, running.ModelAliases, running.ModelFallbacks, running.APIKeys = cfg.Backends, cfg.ModelAliases, cfg.ModelFallbacks, cfg.APIKeys
	running.LoadBalancing, running.HealthCheckPath = cfg.LoadBalancing, cfg.HealthCheckPath
	running.HealthCheckInterval, running.HealthCheckTimeout = cfg.HealthCheckInterval, cfg.HealthCheckTimeout
	a.cfg.Store(&running)
	return nil
}

// swapPool builds a pool from specs, carrying over the state of backends
// that are still there, and starts routing to it.
func (a *app) swapPool(ctx context.Context, cfg *config.Config, specs []config.Backend, stopHealth *context.CancelFunc) error {
	pool, err := buildPool(ctx, cfg, specs, a.h.CurrentPool())
	if err != nil {
		return err
	}
	(*stopHealth)()
	*stopHealth = watchHealth(ctx, pool, cfg)
	a.h.SetRoutes(proxy.Routes{Pool: pool, Aliases: cfg.ModelAliases, Fallbacks: cfg.ModelFallbacks})
	a.specs = specs
	return nil
}

// newServer returns a server hardened against slow clients. There is no
// WriteTimeout or ReadTimeout: generations legitimately run for minutes, and
// the proxy applies its own body and upstream deadlines.
func newServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
}

// serve runs srv on ln until ctx ends, then lets in-flight requests finish
// for up to grace before closing what remains. It returns after shutdown.
// drainTimeout bounds the work left after the last connection has closed.
const drainTimeout = 5 * time.Second

func serve(ctx context.Context, srv *http.Server, ln net.Listener, grace time.Duration, drain func(context.Context)) error {
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), grace)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("inferouted: shutdown: %v; closing remaining connections", err)
			_ = srv.Close()
		}
		// The grace period may be used up by now, and what is left (settling
		// budgets, cache writes) is short but must not be skipped.
		drainCtx, cancelDrain := context.WithTimeout(context.Background(), drainTimeout)
		defer cancelDrain()
		drain(drainCtx)
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}

func withSecurityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		h.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the connection.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

var tracer = otel.Tracer("github.com/Rakshit-gen/inferoute/cmd/inferouted")

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// withRequestLog assigns a request id and writes one access-log line per
// request, including ones aborted by a broken upstream stream.
func withRequestLog(h http.Handler, trusted []netip.Prefix) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if !validRequestID.MatchString(id) {
			id = rand.Text()
			r.Header.Set("X-Request-Id", id)
		}
		w.Header().Set("X-Request-Id", id)
		// The proxy leaves a write deadline behind, and on a connection kept
		// alive it would apply to this response.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		sw := &statusWriter{ResponseWriter: w}
		start := time.Now()
		caller := "anonymous" // read now: the gate removes the key
		if token := apiauth.Bearer(r); token != "" {
			caller = apiauth.Fingerprint(token)[:12]
		}
		switch r.URL.Path {
		case "/healthz", "/readyz", "/metrics":
			h.ServeHTTP(sw, r) // probes and scrapes: no log line, no span
			return
		}
		ctx := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracer.Start(ctx, r.Method, trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(
			attribute.String("http.request.method", r.Method),
			attribute.String("url.path", r.URL.Path),
			attribute.String("inferoute.request_id", id),
		))
		r = r.WithContext(ctx)
		defer func() {
			span.SetAttributes(attribute.Int("http.response.status_code", sw.status))
			if sw.status >= 500 {
				span.SetStatus(codes.Error, http.StatusText(sw.status))
			}
			span.End()
			attrs := []any{"id", id, "method", r.Method, "path", r.URL.Path, "status", sw.status,
				"duration_ms", time.Since(start).Milliseconds(), "client", ratelimit.ClientIP(r, trusted),
				"backend", w.Header().Get("X-Inferoute-Backend"), "caller", caller}
			if sc := span.SpanContext(); sc.IsValid() {
				attrs = append(attrs, "trace_id", sc.TraceID().String())
			}
			slog.Info("request", attrs...)
		}()
		h.ServeHTTP(sw, r)
	})
}
