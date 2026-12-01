package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/apiauth"
	"github.com/Rakshit-gen/inferoute/internal/backend"
	"github.com/Rakshit-gen/inferoute/internal/config"
	"github.com/Rakshit-gen/inferoute/internal/proxy"
	"github.com/Rakshit-gen/inferoute/internal/ratelimit"
	"github.com/Rakshit-gen/inferoute/internal/usage"
)

func testApp(t *testing.T, keys ...string) *app {
	t.Helper()
	cfg := &config.Config{
		LoadBalancing: "round_robin",
		Backends:      []config.Backend{{Name: "a", URL: "http://a:1", Models: []string{"m"}}},
	}
	for _, k := range keys {
		cfg.APIKeys = append(cfg.APIKeys, config.APIKey{Key: k})
	}
	pool, err := backend.NewPool(cfg.Backends)
	if err != nil {
		t.Fatal(err)
	}
	h := proxy.New(pool)
	a := &app{h: h, gate: apiauth.New(keys), proxied: h, disc: newDiscoverer(), specs: cfg.Backends, reloads: make(chan chan error)}
	a.cfg.Store(cfg)
	return a
}

func get(h http.Handler, path string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestIntrospectionRequiresKey(t *testing.T) {
	h := testApp(t, "k").routes()
	for _, path := range []string{"/v1/backends", "/v1/config", "/v1/models", "/metrics"} {
		if rec := get(h, path); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without a key: %d", path, rec.Code)
		}
		if rec := get(h, path, "Authorization", "Bearer k"); rec.Code != http.StatusOK {
			t.Errorf("%s with a key: %d", path, rec.Code)
		}
	}
	for _, path := range []string{"/healthz", "/docs"} {
		if rec := get(h, path); rec.Code != http.StatusOK {
			t.Errorf("%s must stay public: %d", path, rec.Code)
		}
	}
}

func TestServeWaitsForInFlightRequests(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	srv := newServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		time.Sleep(150 * time.Millisecond)
		io.WriteString(w, "finished")
	}))
	ctx, cancel := context.WithCancel(context.Background())
	drained := false
	result := make(chan error, 1)
	go func() { result <- serve(ctx, srv, ln, 5*time.Second, func(context.Context) { drained = true }) }()

	body := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			body <- err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()
	<-started
	cancel()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if got := <-body; got != "finished" || !drained {
		t.Fatalf("body = %q, drained = %v", got, drained)
	}
}

func TestServerHasSlowClientLimits(t *testing.T) {
	srv := newServer(http.NotFoundHandler())
	if srv.ReadHeaderTimeout == 0 || srv.IdleTimeout == 0 || srv.MaxHeaderBytes == 0 {
		t.Fatalf("missing limits: %+v", srv)
	}
	if srv.WriteTimeout != 0 || srv.ReadTimeout != 0 {
		t.Fatal("whole-request timeouts would cut off long generations")
	}
}

func TestReloadAppliesNewConfig(t *testing.T) {
	probed := make(chan string, 8)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case probed <- r.URL.Path:
		default:
		}
	}))
	defer up.Close()
	path := filepath.Join(t.TempDir(), "c.json")
	body := `{"health_check_path":"/ready","load_balancing":"weighted","api_keys":["new"],"backends":[{"name":"b","url":"` + up.URL + `","models":["n"]}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a := testApp(t, "old")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := context.CancelFunc(func() {})
	if err := a.reload(ctx, path, &stop); err != nil {
		t.Fatal(err)
	}
	defer stop()
	if got := <-probed; got != "/ready" {
		t.Fatalf("probe path = %q", got)
	}
	rec := get(a.routes(), "/v1/config", "Authorization", "Bearer new")
	var out struct {
		LoadBalancing string `json:"load_balancing"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.LoadBalancing != "weighted" {
		t.Fatalf("config = %s", rec.Body)
	}
}

func TestReloadKeepsRunningConfigOnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(path, []byte(`{`), 0o600)
	a := testApp(t, "k")
	stop := context.CancelFunc(func() { t.Fatal("health checks must keep running") })
	if err := a.reload(context.Background(), path, &stop); err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(get(a.routes(), "/v1/models", "Authorization", "Bearer k").Body.String(), `"m"`) {
		t.Fatal("the old pool must stay active")
	}
}

func TestBackendsIsReadOnly(t *testing.T) {
	req := httptest.NewRequest(http.MethodDelete, "/v1/backends", nil)
	rec := httptest.NewRecorder()
	testApp(t).routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestReadyzTracksBackends(t *testing.T) {
	a := testApp(t)
	if rec := get(a.routes(), "/readyz"); rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	pool := a.h.CurrentPool()
	b, release, _ := pool.Next("m")
	release()
	pool.MarkUnhealthy(b)
	if rec := get(a.routes(), "/readyz"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestCORS(t *testing.T) {
	h := withCORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) }), []string{"https://ok.example"})
	do := func(method, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/v1/models", nil)
		req.Header.Set("Origin", origin)
		if method == http.MethodOptions {
			req.Header.Set("Access-Control-Request-Method", "POST")
			req.Header.Set("Access-Control-Request-Headers", "x-stainless-os")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := do(http.MethodOptions, "https://ok.example"); rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Headers") != "x-stainless-os" {
		t.Fatalf("preflight: %d %v", rec.Code, rec.Header())
	}
	if rec := do(http.MethodOptions, "https://evil.example"); rec.Code != http.StatusTeapot || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("foreign preflight: %d %v", rec.Code, rec.Header())
	}
}

func TestRequestIDs(t *testing.T) {
	var seen string
	h := withRequestLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = r.Header.Get("X-Request-Id") }), nil)
	if rec := get(h, "/docs", "X-Request-Id", "abc-1"); rec.Header().Get("X-Request-Id") != "abc-1" || seen != "abc-1" {
		t.Fatalf("id not preserved: %v, seen %q", rec.Header(), seen)
	}
	rec := get(h, "/docs", "X-Request-Id", "bad id\twith junk")
	if got := rec.Header().Get("X-Request-Id"); got == "" || strings.Contains(got, " ") || got != seen {
		t.Fatalf("id = %q, seen %q", got, seen)
	}
}

func TestUsageReportsCallersBudget(t *testing.T) {
	a := testApp(t, "secret")
	if rec := get(a.routes(), "/v1/usage", "Authorization", "Bearer secret"); rec.Code != http.StatusNotFound {
		t.Fatalf("without a budget: status %d", rec.Code)
	}
	a.h.Budget, a.h.BudgetTokens = usage.NewLocal(time.Hour), 1000
	a.h.CallerKey = func(r *http.Request) string { return ratelimit.CallerKey(r, nil) }
	r, _, _ := a.h.Budget.Reserve("key:"+apiauth.Fingerprint("secret"), 10, 1000)
	a.h.Budget.Settle(r, 250)

	rec := get(a.routes(), "/v1/usage", "Authorization", "Bearer secret")
	var got struct {
		Budget    int64  `json:"budget_tokens"`
		Used      int64  `json:"used_tokens"`
		Remaining int64  `json:"remaining"`
		ResetsAt  string `json:"resets_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Used != 250 || got.Remaining != 750 || got.Budget != 1000 {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if _, err := time.Parse(time.RFC3339, got.ResetsAt); err != nil {
		t.Fatalf("resets_at %q: %v", got.ResetsAt, err)
	}
}

func TestReadyzFailsWhileDraining(t *testing.T) {
	a := testApp(t)
	if rec := get(a.routes(), "/readyz"); rec.Code != http.StatusOK {
		t.Fatalf("before SIGTERM: %d", rec.Code)
	}
	a.draining.Store(true)
	if rec := get(a.routes(), "/readyz"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("while draining: %d", rec.Code)
	}
}

func TestModelsListOnlyWhatTheKeyMayUse(t *testing.T) {
	a := testApp(t)
	a.h.SetPool(testPoolOf(t, "small", "big"))
	a.h.SetAliases(map[string]string{"cheap": "small", "best": "big"})
	a.gate.SetKeys([]apiauth.Key{{Token: "all"}, {Token: "intern", Policy: apiauth.Policy{Models: []string{"small"}}}})
	h := a.routes()
	body := get(h, "/v1/models", "Authorization", "Bearer intern").Body.String()
	if !strings.Contains(body, `"small"`) || !strings.Contains(body, `"cheap"`) || strings.Contains(body, `"big"`) || strings.Contains(body, `"best"`) {
		t.Fatalf("restricted key sees %s", body)
	}
	if body := get(h, "/v1/models", "Authorization", "Bearer all").Body.String(); !strings.Contains(body, `"best"`) {
		t.Fatalf("unrestricted key sees %s", body)
	}
}

func testPoolOf(t *testing.T, models ...string) *backend.Pool {
	t.Helper()
	var specs []config.Backend
	for _, m := range models {
		specs = append(specs, config.Backend{Name: m, URL: "http://" + m + ":1", Models: []string{m}})
	}
	p, err := backend.NewPool(specs)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
