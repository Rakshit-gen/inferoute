// Package ratelimit provides an HTTP middleware that token-bucket limits
// requests per API key (falling back to remote IP when no key is present).
package ratelimit

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/Rakshit-gen/inferoute/internal/apiauth"
	"github.com/Rakshit-gen/inferoute/internal/apierr"
	"github.com/Rakshit-gen/inferoute/internal/metrics"
)

// Allower reports whether the caller identified by key may proceed. New
// gives an in-process (single-instance) implementation; NewRedis gives one
// that shares state across gateway instances.
type Allower interface {
	// Allow takes a token from key's bucket, which refills at rps and holds
	// burst. A key whose rate changes keeps its bucket at the new rate.
	Allow(key string, rps float64, burst int) bool
}

// Rate is a token-bucket setting.
type Rate struct {
	RPS   float64
	Burst int
}

// tokenInterval is the time one token takes to refill.
func tokenInterval(requestsPerSecond float64) time.Duration {
	return time.Duration(float64(time.Second) / requestsPerSecond)
}

// sweepInterval is how often idle limiters are reclaimed.
const sweepInterval = time.Minute

type entry struct {
	limiter *rate.Limiter
	seen    time.Time
	refill  time.Duration // time to refill the whole bucket
}

// Limiter is the in-process Allower.
type Limiter struct {
	mu       sync.Mutex
	limiters map[string]*entry
}

func New() *Limiter {
	l := &Limiter{limiters: make(map[string]*entry)}
	go l.sweepLoop()
	return l
}

func (l *Limiter) Allow(key string, rps float64, burst int) bool {
	now := time.Now()
	l.mu.Lock()
	e, ok := l.limiters[key]
	if !ok {
		e = &entry{limiter: rate.NewLimiter(rate.Limit(rps), burst)}
		l.limiters[key] = e
	} else if e.limiter.Limit() != rate.Limit(rps) || e.limiter.Burst() != burst {
		e.limiter.SetLimitAt(now, rate.Limit(rps))
		e.limiter.SetBurstAt(now, burst)
	}
	e.seen = now
	e.refill = time.Duration(burst) * tokenInterval(rps)
	rl := e.limiter
	l.mu.Unlock()
	return rl.AllowN(now, 1)
}

func (l *Limiter) sweepLoop() {
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()
	for now := range ticker.C {
		l.sweep(now)
	}
}

// sweep removes limiters idle long enough to have refilled completely: a
// full bucket behaves exactly like a newly created one.
func (l *Limiter) sweep(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, e := range l.limiters {
		if e.seen.Before(now.Add(-e.refill)) {
			delete(l.limiters, key)
		}
	}
}

// Middleware rejects requests over the per-key rate with 429. Callers the
// API-key gate verified are limited per key; everyone else per remote IP.
// def applies to callers whose key sets no rate of its own; a zero def
// leaves them unlimited.
func Middleware(l Allower, def Rate, next http.Handler) http.Handler {
	return MiddlewareBehind(l, def, nil, next)
}

// MiddlewareBehind is Middleware for a gateway running behind the proxies in
// trusted, whose X-Forwarded-For entries it believes.
func MiddlewareBehind(l Allower, def Rate, trusted []netip.Prefix, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rt := def
		if p := apiauth.PolicyOf(r.Context()); p != nil && p.RPS > 0 {
			rt = Rate{p.RPS, p.Burst}
		}
		if rt.RPS > 0 && !l.Allow(CallerKey(r, trusted), rt.RPS, max(rt.Burst, 1)) {
			metrics.Rejected.WithLabelValues("rate_limited").Inc()
			secs := int(math.Ceil(tokenInterval(rt.RPS).Seconds()))
			w.Header().Set("Retry-After", strconv.Itoa(max(secs, 1)))
			apierr.Write(w, http.StatusTooManyRequests, apierr.RateLimit, "rate_limit_exceeded", "rate limit exceeded")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// CallerKey identifies who a request counts against: the API key the gate
// verified, or else the client's IP (IPv6 grouped by /64).
func CallerKey(r *http.Request, trusted []netip.Prefix) string {
	if id := apiauth.Identity(r.Context()); id != "" {
		return "key:" + id
	}
	return "ip:" + ipBucket(ClientIP(r, trusted))
}

// ClientIP returns the caller's address. When the peer is a trusted proxy it
// walks X-Forwarded-For from the right and returns the first address that is
// not itself trusted; entries further left are client-supplied and ignored.
func ClientIP(r *http.Request, trusted []netip.Prefix) string {
	client := remoteIP(r)
	isTrusted := func(ip string) bool {
		addr, err := netip.ParseAddr(ip)
		if err != nil {
			return false
		}
		addr = addr.Unmap().WithZone("")
		for _, p := range trusted {
			if p.Contains(addr) {
				return true
			}
		}
		return false
	}
	if !isTrusted(client) {
		return client
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop := strings.TrimSpace(hops[i])
		if _, err := netip.ParseAddr(hop); err != nil {
			break
		}
		client = hop
		if !isTrusted(hop) {
			break
		}
	}
	return client
}

func remoteIP(r *http.Request) string {
	if ip, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return ip
	}
	return r.RemoteAddr
}

// ipBucket groups IPv6 addresses by /64, the usual single-customer allocation.
func ipBucket(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is6() {
		if p, err := addr.Prefix(64); err == nil {
			return p.String()
		}
	}
	return addr.String()
}
