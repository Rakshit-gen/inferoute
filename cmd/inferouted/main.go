// Command inferouted runs the inferoute gateway: an OpenAI-compatible HTTP
// proxy that load-balances and fails over across multiple LLM inference
// backends (e.g. several Ollama or vLLM instances) serving the same model,
// with optional per-key rate limiting and NuclaDB-backed semantic caching.
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/apiauth"
	"github.com/Rakshit-gen/inferoute/internal/cache"
	"github.com/Rakshit-gen/inferoute/internal/config"
	"github.com/Rakshit-gen/inferoute/internal/metrics"
	"github.com/Rakshit-gen/inferoute/internal/proxy"
	"github.com/Rakshit-gen/inferoute/internal/ratelimit"
	"github.com/Rakshit-gen/inferoute/internal/usage"
)

// version is set at release build time.
var version = "dev"

func main() {
	// JSON logs; the standard log package is routed through this too.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))

	// Registered first: SIGHUP's default action would kill the process.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)

	configPath := flag.String("config", "config.json", "path to the JSON config file listing backends")
	check := flag.Bool("check", false, "validate the config file and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("inferouted", version)
		return
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("inferouted: %v", err)
	}

	if *check {
		log.Printf("inferouted: %s is valid", *configPath)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTracing, err := setupTracing(ctx, cfg.Tracing)
	if err != nil {
		log.Fatalf("inferouted: tracing: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = shutdownTracing(ctx)
	}()
	if cfg.Tracing.OTLPEndpoint != "" {
		log.Printf("inferouted: exporting traces (sample ratio %.2f)", *cfg.Tracing.SampleRatio)
	}

	disc := newDiscoverer()
	specs := disc.expand(ctx, cfg.Backends)
	pool, err := buildPool(ctx, cfg, specs, nil)
	if err != nil {
		log.Fatalf("inferouted: %v", err)
	}

	h := proxy.New(pool)
	h.SetAliases(cfg.ModelAliases)
	h.SetFallbacks(cfg.ModelFallbacks)
	h.MaxBodyBytes = cfg.MaxRequestBodyBytes
	h.SetMaxBufferedBytes(cfg.MaxBufferedBodyBytes)
	h.SetMaxConcurrent(cfg.MaxConcurrentRequests, cfg.QueueSize, time.Duration(cfg.QueueTimeout))
	h.SetMaxConcurrentPerCaller(cfg.MaxConcurrentPerCaller)
	h.SetProxyPaths(cfg.ProxyPaths)
	trusted := cfg.TrustedProxies
	h.CallerKey = func(r *http.Request) string { return ratelimit.CallerKey(r, trusted) }
	h.UpstreamTimeout = time.Duration(cfg.UpstreamTimeout)
	h.StreamIdleTimeout = time.Duration(cfg.StreamIdleTimeout)

	stopHealthChecks := watchHealth(ctx, pool, cfg)

	if cfg.Cache.Enabled {
		c := cache.New(cache.Config{
			Semantic:             cfg.Cache.Mode == "semantic",
			NuclaDBAddr:          cfg.Cache.NuclaDBAddr,
			NuclaDBAPIKey:        cfg.Cache.NuclaDBAPIKey,
			EmbeddingBackendAddr: cfg.Cache.EmbeddingBackendAddr,
			EmbeddingAPIKey:      cfg.Cache.EmbeddingAPIKey,
			EmbeddingModel:       cfg.Cache.EmbeddingModel,
			MaxDistance:          *cfg.Cache.MaxDistance,
			EncryptionKey:        cfg.Cache.EncryptionKey,
			TenantID:             cfg.Cache.TenantID,
			LookupTimeout:        time.Duration(cfg.Cache.LookupTimeout),
			TTL:                  time.Duration(cfg.Cache.TTL),
		})
		go c.EnsureTenantLoop(ctx, time.Second)
		if ttl := time.Duration(cfg.Cache.TTL); ttl > 0 {
			go c.SweepLoop(ctx, min(max(ttl/2, time.Minute), time.Hour))
		}
		h.Cache = c
		log.Printf("inferouted: %s cache enabled (max distance %.2f in semantic mode)", cfg.Cache.Mode, *cfg.Cache.MaxDistance)
	}

	h.StreamUsage = cfg.Usage.StreamUsage
	// The budget store and the rate limiter always exist, so a reload can
	// give a key its own budget or rate; callers without one pass through.
	{
		window := time.Duration(cfg.Usage.BudgetWindow)
		if cfg.Usage.RedisAddr != "" {
			b, err := usage.NewRedis(cfg.Usage.RedisAddr, window, time.Duration(cfg.RedisTimeout))
			if err != nil {
				log.Fatalf("inferouted: %v", err)
			}
			b.FailClosed = cfg.Usage.FailClosed
			h.Budget = b
		} else {
			h.Budget = usage.NewLocal(window)
		}
		h.BudgetTokens = cfg.Usage.BudgetTokens
		h.DefaultReserve = cfg.Usage.DefaultReserveTokens
		if cfg.Usage.BudgetTokens > 0 {
			log.Printf("inferouted: token budget of %d per caller every %s", cfg.Usage.BudgetTokens, window)
		}
	}

	var handler http.Handler = h
	{
		var def ratelimit.Rate
		if cfg.RateLimit.Enabled {
			def = ratelimit.Rate{RPS: cfg.RateLimit.RequestsPerSecond, Burst: cfg.RateLimit.Burst}
		}
		var limiter ratelimit.Allower
		if cfg.RateLimit.RedisAddr != "" {
			limiter, err = ratelimit.NewRedis(cfg.RateLimit.RedisAddr, time.Duration(cfg.RedisTimeout))
			if err != nil {
				log.Fatalf("inferouted: %v", err)
			}
		} else {
			limiter = ratelimit.New()
		}
		if cfg.RateLimit.Enabled {
			log.Printf("inferouted: rate limiting at %.1f req/s, burst %d (shared via redis: %t)", def.RPS, def.Burst, cfg.RateLimit.RedisAddr != "")
		}
		handler = ratelimit.MiddlewareBehind(limiter, def, cfg.TrustedProxies, h)
	}

	gate := apiauth.New(nil)
	gate.SetKeys(gateKeys(cfg))
	gate.ClientIP = func(r *http.Request) string { return ratelimit.ClientIP(r, trusted) }
	if gate.Required() {
		log.Printf("inferouted: API-key auth enabled (%d key(s))", len(cfg.APIKeys))
	}

	metrics.RegisterQueue(h.Queued)
	metrics.RegisterBackends(func() []metrics.BackendState {
		var out []metrics.BackendState
		for _, s := range h.CurrentPool().Snapshot() {
			out = append(out, metrics.BackendState{Name: s.Name, Up: s.Healthy, Inflight: s.Inflight, Latency: time.Duration(s.LatencyMS * float64(time.Millisecond))})
		}
		return out
	})

	a := &app{h: h, gate: gate, proxied: handler, disc: disc, specs: specs, reloads: make(chan chan error)}
	a.reloadedAt.Store(time.Now().Unix())
	a.cfg.Store(cfg)

	// A SIGHUP reloads backends, aliases, API keys and health settings from
	// configPath without a restart. Rate limit and cache settings are not
	// reloaded.
	// The same goroutine serves /admin/reload and re-resolves DNS-discovered
	// backends, so pool swaps never race.
	go a.run(ctx, *configPath, hup, time.Duration(cfg.DiscoveryInterval), &stopHealthChecks)
	if cfg.AdminKey != "" {
		log.Printf("inferouted: admin API enabled under /admin/")
	}

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		log.Fatalf("inferouted: %v", err)
	}
	if cfg.TLSCertFile != "" {
		cert, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			log.Fatalf("inferouted: loading TLS certificate: %v", err)
		}
		ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"}})
	}
	log.Printf("inferouted: listening on %s (tls %v), routing to %d backend(s)", ln.Addr(), cfg.TLSCertFile != "", len(cfg.Backends))
	srv := newServer(withRequestLog(withSecurityHeaders(withCORS(a.routes(), cfg.CORSOrigins)), cfg.TrustedProxies))

	// On SIGTERM /readyz fails first, and shutdown starts shutdown_drain_delay
	// later, so a load balancer stops sending traffic before the listener
	// closes.
	serveCtx, stopServing := context.WithCancel(context.Background())
	defer stopServing()
	go func() {
		<-ctx.Done()
		stop() // a second signal kills the process right away
		a.draining.Store(true)
		if d := time.Duration(cfg.ShutdownDrainDelay); d > 0 {
			log.Printf("inferouted: draining for %s before shutdown", d)
			time.Sleep(d)
		}
		stopServing()
	}()
	if err := serve(serveCtx, srv, ln, time.Duration(cfg.ShutdownTimeout), func(ctx context.Context) {
		h.Drain(ctx)
		if b, ok := h.Budget.(*usage.Redis); ok {
			if err := b.Flush(ctx); err != nil {
				log.Printf("inferouted: token counts not yet in redis are lost: %v", err)
			}
		}
	}); err != nil {
		log.Fatalf("inferouted: %v", err)
	}
	log.Printf("inferouted: stopped")
}

// withCORS lets browsers on allowed origins call the API. A "*" entry permits
// any origin; otherwise the Origin must be listed exactly. Non-browser clients
// send no Origin and are unaffected.
func withCORS(h http.Handler, allowed []string) http.Handler {
	allowAny := slices.Contains(allowed, "*")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		if origin == "" || !(allowAny || slices.Contains(allowed, origin)) {
			h.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Expose-Headers", "X-Inferoute-Cache, X-Inferoute-Backend, X-Inferoute-Fallback, X-Request-Id, Retry-After")
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.Header().Add("Vary", "Access-Control-Request-Headers")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", r.Header.Get("Access-Control-Request-Headers"))
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// gateKeys turns the configured keys into the gate's form.
func gateKeys(cfg *config.Config) []apiauth.Key {
	out := make([]apiauth.Key, len(cfg.APIKeys))
	for i, k := range cfg.APIKeys {
		p := apiauth.Policy{Name: k.Name, Models: k.Models, BudgetTokens: k.BudgetTokens, MaxConcurrent: k.MaxConcurrent, Priority: k.Priority}
		if k.RateLimit != nil {
			p.RPS, p.Burst = k.RateLimit.RequestsPerSecond, k.RateLimit.Burst
		}
		out[i] = apiauth.Key{Token: k.Key, Policy: p}
	}
	return out
}
