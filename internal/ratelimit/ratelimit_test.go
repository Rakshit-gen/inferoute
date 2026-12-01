package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/apiauth"
)

func TestMiddlewareAllowsThenRejectsBurst(t *testing.T) {
	// 1 req/s refill, burst of 2
	handler := Middleware(New(), Rate{1, 2}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		r.Header.Set("Authorization", "Bearer key-a")
		return r
	}

	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req())
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200 within burst, got %d", i, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req())
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after burst exhausted, got %d", rec.Code)
	}
}

func TestMiddlewareIsolatesKeys(t *testing.T) {
	keys := []string{"key-a", "key-b", "key-c"}
	handler := apiauth.New(keys).Middleware(Middleware(New(), Rate{1, 1}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	for _, key := range keys {
		r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		r.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("key %s: expected fresh limiter to allow first request, got %d", key, rec.Code)
		}
	}
}

func TestRejectionCarriesRetryAfter(t *testing.T) {
	h := Middleware(New(), Rate{0.1, 1}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	h.ServeHTTP(httptest.NewRecorder(), req)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "10" {
		t.Fatalf("status = %d, Retry-After = %q", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestUnverifiedTokensShareTheIPBucket(t *testing.T) {
	h := Middleware(New(), Rate{1, 1}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for i, token := range []string{"Bearer a", "Bearer b"} {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		req.Header.Set("Authorization", token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if i == 1 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("rotating an unverified token bypassed the limit: %d", rec.Code)
		}
	}
}

func TestIPBucket(t *testing.T) {
	if a, b := ipBucket("2001:db8:1:2::1"), ipBucket("2001:db8:1:2:ffff::9"); a != b {
		t.Fatalf("same /64 got different buckets: %s, %s", a, b)
	}
	if ipBucket("2001:db8:1:2::1") == ipBucket("2001:db8:1:3::1") {
		t.Fatal("different /64s must not share a bucket")
	}
	if got := ipBucket("::ffff:192.0.2.1"); got != "192.0.2.1" {
		t.Fatalf("mapped IPv4 = %q", got)
	}
}

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	for _, tt := range []struct{ remote, xff, want string }{
		{"203.0.113.9:1", "1.1.1.1", "203.0.113.9"},              // untrusted peer: header ignored
		{"10.0.0.1:1", "198.51.100.7", "198.51.100.7"},           // one proxy
		{"10.0.0.1:1", "1.1.1.1, 198.51.100.7", "198.51.100.7"},  // forged left entry ignored
		{"10.0.0.1:1", "198.51.100.7, 10.0.0.2", "198.51.100.7"}, // proxy chain
		{"10.0.0.1:1", "garbage", "10.0.0.1"},                    // unusable header
	} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr = tt.remote
		r.Header.Set("X-Forwarded-For", tt.xff)
		if got := ClientIP(r, trusted); got != tt.want {
			t.Errorf("remote %s xff %q: got %s, want %s", tt.remote, tt.xff, got, tt.want)
		}
	}
}

func TestSweepRemovesOnlyRefilledBuckets(t *testing.T) {
	l := New()
	l.Allow("k", 1, 10)
	l.sweep(time.Now().Add(5 * time.Second))
	if len(l.limiters) != 1 {
		t.Fatal("a bucket still refilling must be kept")
	}
	l.sweep(time.Now().Add(11 * time.Second))
	if len(l.limiters) != 0 {
		t.Fatal("a refilled bucket must be removed")
	}
}

func TestKeyPolicyOverridesTheDefaultRate(t *testing.T) {
	gate := apiauth.New(nil)
	gate.SetKeys([]apiauth.Key{
		{Token: "plain"},
		{Token: "batch", Policy: apiauth.Policy{RPS: 1, Burst: 3}},
	})
	h := gate.Middleware(Middleware(New(), Rate{1, 1}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})))
	allowed := func(key string) (n int) {
		for range 5 {
			r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			r.Header.Set("Authorization", "Bearer "+key)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code == http.StatusOK {
				n++
			}
		}
		return n
	}
	if got := allowed("plain"); got != 1 {
		t.Fatalf("default key got %d of 5 through, want burst 1", got)
	}
	if got := allowed("batch"); got != 3 {
		t.Fatalf("key with its own rate got %d of 5 through, want burst 3", got)
	}
}

func TestZeroDefaultLeavesKeysWithoutARateUnlimited(t *testing.T) {
	h := Middleware(New(), Rate{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for range 50 {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("got %d with no default rate", rec.Code)
		}
	}
}
