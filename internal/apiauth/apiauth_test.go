package apiauth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGateAllowed(t *testing.T) {
	tests := []struct {
		name      string
		keys      []string
		presented string
		want      bool
	}{
		{"no keys configured allows anything", nil, "", true},
		{"no keys configured allows a random token", nil, "whatever", true},
		{"configured key matches", []string{"sk-a", "sk-b"}, "sk-b", true},
		{"unknown token rejected", []string{"sk-a"}, "sk-x", false},
		{"empty token rejected when keys configured", []string{"sk-a"}, "", false},
		{"prefix of a key rejected", []string{"sk-abcdef"}, "sk-abc", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := New(tt.keys).Allowed(tt.presented); got != tt.want {
				t.Fatalf("Allowed(%q) with keys %v = %v, want %v", tt.presented, tt.keys, got, tt.want)
			}
		})
	}
}

func TestGateMiddleware(t *testing.T) {
	g := New([]string{"sk-live-1"})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	h := g.Middleware(next)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing key: status = %d, want 401", rec.Code)
	}

	req.Header.Set("Authorization", "Bearer sk-live-1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if req.Header.Get("Authorization") != "" {
		t.Fatal("the gateway key must not stay on the forwarded request")
	}
	if rec.Code != http.StatusTeapot {
		t.Fatalf("valid key: status = %d, want 418 (passed through)", rec.Code)
	}

	// Reload to a new set; the old key stops working.
	g.Set([]string{"sk-live-2"})
	req.Header.Set("Authorization", "Bearer sk-live-1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("after reload: status = %d, want 401", rec.Code)
	}
}

func TestEmptyConfiguredKeyDoesNotMatchMissingToken(t *testing.T) {
	if New([]string{""}).Allowed("") {
		t.Fatal("an empty allowlist entry must not admit a request without a token")
	}
}

func TestBearerParsing(t *testing.T) {
	g := New([]string{"sk-1"})
	h := g.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for header, want := range map[string]int{
		"Bearer sk-1": http.StatusOK,
		"bearer sk-1": http.StatusOK,
		"sk-1":        http.StatusUnauthorized,
		"Basic sk-1":  http.StatusUnauthorized,
	} {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		req.Header.Set("Authorization", header)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Authorization %q: status = %d, want %d", header, rec.Code, want)
		}
	}
}

func TestUnauthorizedResponseShape(t *testing.T) {
	rec := httptest.NewRecorder()
	New([]string{"k"}).Middleware(http.NotFoundHandler()).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/x", nil))
	if rec.Header().Get("WWW-Authenticate") != "Bearer" || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("headers = %v", rec.Header())
	}
}

func TestIdentityReachesNextHandler(t *testing.T) {
	var got string
	h := New([]string{"sk-1"}).Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = Identity(r.Context())
	}))
	req := httptest.NewRequest(http.MethodPost, "/v1/x", nil)
	req.Header.Set("Authorization", "Bearer sk-1")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got != Fingerprint("sk-1") || got == "sk-1" {
		t.Fatalf("Identity = %q", got)
	}
}

func TestRepeatedBadKeysAreRefused(t *testing.T) {
	g := New([]string{"sk-1"})
	g.ClientIP = func(r *http.Request) string { return r.RemoteAddr }
	h := g.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	send := func(ip, key string) int {
		req := httptest.NewRequest(http.MethodPost, "/v1/x", nil)
		req.RemoteAddr = ip
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for range maxFailures {
		send("1.1.1.1", "guess")
	}
	if got := send("1.1.1.1", "guess"); got != http.StatusTooManyRequests {
		t.Fatalf("after %d bad keys: status %d, want 429", maxFailures, got)
	}
	if got := send("1.1.1.1", "sk-1"); got != http.StatusOK {
		t.Fatalf("a valid key was locked out by someone else's bad ones: status %d", got)
	}
	if got := send("2.2.2.2", "sk-1"); got != http.StatusOK {
		t.Fatalf("another address: status %d", got)
	}
}

func TestPolicyTravelsWithTheMatchedKey(t *testing.T) {
	g := New(nil)
	g.SetKeys([]Key{{Token: "a"}, {Token: "b", Policy: Policy{Name: "team-b", Models: []string{"m"}}}})
	var got *Policy
	h := g.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = PolicyOf(r.Context()) }))
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("Authorization", "Bearer b")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got == nil || got.Name != "team-b" || got.AllowsModel("other") || !got.AllowsModel("m") {
		t.Fatalf("policy = %+v", got)
	}
	var none *Policy
	if !none.AllowsModel("anything") {
		t.Fatal("no policy must allow every model")
	}
}
