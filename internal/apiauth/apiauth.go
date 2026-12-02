// Package apiauth gates the proxy behind a fixed allowlist of API keys.
// It is deliberately not a user system: when no keys are configured every
// request passes, matching inferoute's default of being an open proxy.
package apiauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/apierr"
	"github.com/Rakshit-gen/inferoute/internal/metrics"
)

// Gate holds the current allowlist. It is safe for concurrent use and its
// key set can be swapped at runtime (SIGHUP reload).
type Gate struct {
	keys atomic.Pointer[[]entry]
	// ClientIP, if set, identifies clients so repeated bad keys from one
	// address are refused with 429 for a while.
	ClientIP func(*http.Request) string

	mu       sync.Mutex
	failures map[string]*failureCount
}

type failureCount struct {
	n     int
	reset time.Time
}

// After maxFailures bad keys from one address within failureWindow, that
// address gets 429 until the window ends.
const (
	maxFailures   = 20
	failureWindow = time.Minute
	maxTracked    = 100_000 // addresses tracked before the table is reset
)

// Policy is what one key may do. Zero fields mean the gateway-wide setting.
type Policy struct {
	Name          string
	Models        []string // allowed models after aliasing; empty allows all
	RPS           float64
	Burst         int
	BudgetTokens  int64
	MaxConcurrent int
	Priority      int
}

// AllowsModel reports whether the policy permits model.
func (p *Policy) AllowsModel(model string) bool {
	return p == nil || len(p.Models) == 0 || slices.Contains(p.Models, model)
}

// Key is an accepted token and its policy.
type Key struct {
	Token  string
	Policy Policy
}

type entry struct {
	hash   [sha256.Size]byte
	policy *Policy
}

func New(keys []string) *Gate {
	g := &Gate{}
	g.Set(keys)
	return g
}

// Set replaces the allowlist with keys that carry no policy of their own.
func (g *Gate) Set(keys []string) {
	ks := make([]Key, len(keys))
	for i, k := range keys {
		ks[i] = Key{Token: k}
	}
	g.SetKeys(ks)
}

// SetKeys replaces the allowlist and its policies.
func (g *Gate) SetKeys(keys []Key) {
	entries := make([]entry, len(keys))
	for i, k := range keys {
		p := k.Policy
		entries[i] = entry{hash: sha256.Sum256([]byte(k.Token)), policy: &p}
	}
	g.keys.Store(&entries)
}

// Required reports whether any key is configured (i.e. auth is enforced).
func (g *Gate) Required() bool { return len(*g.keys.Load()) > 0 }

// Allowed reports whether presented matches a configured key. With no keys
// configured, everything is allowed.
func (g *Gate) Allowed(presented string) bool {
	ok, _ := g.match(presented)
	return ok
}

// match returns whether presented is accepted and, if it matched a key, that
// key's policy.
func (g *Gate) match(presented string) (bool, *Policy) {
	keys := *g.keys.Load()
	if len(keys) == 0 {
		return true, nil
	}
	if presented == "" {
		return false, nil
	}
	sum := sha256.Sum256([]byte(presented))
	found := -1
	for i := range keys {
		// Compare every key (no early return) so timing reveals nothing
		// about which key matched.
		eq := subtle.ConstantTimeCompare(keys[i].hash[:], sum[:])
		found = subtle.ConstantTimeSelect(eq, i, found)
	}
	if found < 0 {
		return false, nil
	}
	return true, keys[found].policy
}

type identityKey struct{}
type policyKey struct{}

// PolicyOf returns the policy of the key this request was authenticated
// with, or nil.
func PolicyOf(ctx context.Context) *Policy {
	p, _ := ctx.Value(policyKey{}).(*Policy)
	return p
}

// WithPolicy records the caller's policy on ctx.
func WithPolicy(ctx context.Context, p *Policy) context.Context {
	return context.WithValue(ctx, policyKey{}, p)
}

// Fingerprint returns a stable one-way identifier for a credential, safe to
// use in logs, cache scopes, and Redis keys.
func Fingerprint(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:16])
}

// Identity returns the fingerprint of the key this request was authenticated
// with, or "" when the gate did not verify one.
func Identity(ctx context.Context) string {
	id, _ := ctx.Value(identityKey{}).(string)
	return id
}

// WithIdentity records a verified caller on ctx.
func WithIdentity(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// Middleware rejects requests whose bearer token is not in the allowlist
// with 401. An accepted key is removed from the request, so it never reaches
// a backend, and replaced by its fingerprint in the context. It is a
// pass-through when no keys are configured.
func (g *Gate) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearer(r)
		ok, policy := g.match(token)
		if !ok {
			// Only bad keys are refused this way. Many callers can share an
			// address (a NAT, a load balancer), and refusing good keys too
			// would let anyone there lock all of them out.
			if g.ClientIP != nil {
				ip := g.ClientIP(r)
				if g.blocked(ip) {
					metrics.Rejected.WithLabelValues("auth_failures").Inc()
					w.Header().Set("Retry-After", strconv.Itoa(int(failureWindow.Seconds())))
					apierr.Write(w, http.StatusTooManyRequests, apierr.RateLimit, "too_many_auth_failures", "too many invalid API keys from this address")
					return
				}
				g.fail(ip)
			}
			metrics.Rejected.WithLabelValues("unauthorized").Inc()
			w.Header().Set("WWW-Authenticate", "Bearer")
			apierr.Write(w, http.StatusUnauthorized, apierr.Authentication, "invalid_api_key", "a valid API key is required")
			return
		}
		if g.Required() {
			r = r.WithContext(WithPolicy(WithIdentity(r.Context(), Fingerprint(token)), policy))
			r.Header.Del("Authorization")
		}
		next.ServeHTTP(w, r)
	})
}

func (g *Gate) blocked(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.failures[ip]
	return f != nil && f.n >= maxFailures && time.Now().Before(f.reset)
}

func (g *Gate) fail(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if g.failures == nil || len(g.failures) >= maxTracked {
		g.failures = map[string]*failureCount{}
	}
	f := g.failures[ip]
	if f == nil || now.After(f.reset) {
		f = &failureCount{reset: now.Add(failureWindow)}
		g.failures[ip] = f
	}
	f.n++
}

// Bearer returns the request's bearer token, or "".
func Bearer(r *http.Request) string { return bearer(r) }

func bearer(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}
