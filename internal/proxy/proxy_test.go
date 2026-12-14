package proxy

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/Rakshit-gen/inferoute/internal/apiauth"
	"github.com/Rakshit-gen/inferoute/internal/backend"
	"github.com/Rakshit-gen/inferoute/internal/cache"
	"github.com/Rakshit-gen/inferoute/internal/config"
	"github.com/Rakshit-gen/inferoute/internal/metrics"
	"github.com/Rakshit-gen/inferoute/internal/usage"
)

func TestServeHTTPRoutesToCorrectBackend(t *testing.T) {
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"hi from good"}}]}`)
	}))
	defer good.Close()

	pool, err := backend.NewPool([]config.Backend{
		{Name: "good", URL: good.URL, Models: []string{"llama3"}},
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"llama3"}`))
	rec := httptest.NewRecorder()
	New(pool).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "hi from good") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
	if got := rec.Header().Get("X-Inferoute-Backend"); got != "good" {
		t.Fatalf("X-Inferoute-Backend = %q, want %q", got, "good")
	}
}

func TestServeHTTPFailsOverToHealthyBackend(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer down.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer up.Close()

	pool, err := backend.NewPool([]config.Backend{
		{Name: "down", URL: down.URL, Models: []string{"llama3"}},
		{Name: "up", URL: up.URL, Models: []string{"llama3"}},
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"llama3"}`))
	rec := httptest.NewRecorder()
	New(pool).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("expected failover to succeed, got status %d body %s", rec.Code, rec.Body.String())
	}
}

// The proxy funnels every request for a model at a few backends. If it
// falls back to http.DefaultTransport (2 idle conns per host) that becomes
// connection churn under load, so New must install a transport with a real
// idle pool.
func TestNewUsesPooledTransport(t *testing.T) {
	pool, err := backend.NewPool([]config.Backend{{Name: "b", URL: "http://127.0.0.1:1", Models: []string{"llama3"}}})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	tr, ok := New(pool).Client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport, got %T", New(pool).Client.Transport)
	}
	if tr.MaxIdleConnsPerHost <= http.DefaultTransport.(*http.Transport).MaxIdleConnsPerHost {
		t.Fatalf("MaxIdleConnsPerHost %d is no better than the default", tr.MaxIdleConnsPerHost)
	}
}

func TestServeHTTPStreamsResponse(t *testing.T) {
	sse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		for i := 0; i < 3; i++ {
			fmt.Fprintf(w, "data: chunk-%d\n\n", i)
			flusher.Flush()
		}
	}))
	defer sse.Close()

	pool, err := backend.NewPool([]config.Backend{
		{Name: "sse", URL: sse.URL, Models: []string{"llama3"}},
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"llama3"}`))
	rec := httptest.NewRecorder()
	New(pool).ServeHTTP(rec, req)

	scanner := bufio.NewScanner(io.NopCloser(strings.NewReader(rec.Body.String())))
	var chunks int
	for scanner.Scan() {
		if strings.HasPrefix(scanner.Text(), "data: chunk-") {
			chunks++
		}
	}
	if chunks != 3 {
		t.Fatalf("expected 3 SSE chunks, got %d (body: %s)", chunks, rec.Body.String())
	}
}

func TestServeHTTPRejectsMissingModel(t *testing.T) {
	pool, _ := backend.NewPool([]config.Backend{
		{Name: "a", URL: "http://unused", Models: []string{"llama3"}},
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	New(pool).ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing model, got %d", rec.Code)
	}
}

func TestServeHTTPAppliesPathPrefixAndAPIKey(t *testing.T) {
	var gotPath, gotAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	pool, err := backend.NewPool([]config.Backend{
		{Name: "b", URL: upstream.URL, Models: []string{"llama3"}, PathPrefix: "/openai", APIKey: "server-side-key"},
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"llama3"}`))
	req.Header.Set("Authorization", "Bearer client-supplied-key")
	rec := httptest.NewRecorder()
	New(pool).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if gotPath != "/openai/v1/chat/completions" {
		t.Fatalf("expected path prefix applied, got %q", gotPath)
	}
	if gotAuth != "Bearer server-side-key" {
		t.Fatalf("expected backend's own api_key to override the client's, got %q", gotAuth)
	}
}

func TestServeHTTPResolvesModelAlias(t *testing.T) {
	var gotModel string
	backendSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		gotModel = body.Model
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer backendSrv.Close()

	pool, err := backend.NewPool([]config.Backend{
		{Name: "b", URL: backendSrv.URL, Models: []string{"llama3"}},
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}

	h := New(pool)
	h.SetAliases(map[string]string{"gpt-4": "llama3"})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-4"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if gotModel != "llama3" {
		t.Fatalf("expected the backend to see the resolved model name %q, got %q", "llama3", gotModel)
	}
}

func TestServeHTTPCachesStreamingResponse(t *testing.T) {
	calls := 0
	sse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: [DONE]\n\n")
		flusher.Flush()
	}))
	defer sse.Close()

	fakeEmbed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"embedding":[0.1,0.2,0.3]}`)
	}))
	defer fakeEmbed.Close()

	var mu sync.Mutex
	stored := map[string]map[string]string{}
	fakeNuclaDB := http.NewServeMux()
	fakeNuclaDB.HandleFunc("POST /v1/vectors", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID       string            `json:"id"`
			Metadata map[string]string `json:"metadata"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		stored[body.ID] = body.Metadata
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	})
	fakeNuclaDB.HandleFunc("GET /v1/vectors/{id}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		md, ok := stored[r.PathValue("id")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"vector": map[string]any{"metadata": md}})
	})
	fakeNuclaDB.HandleFunc("POST /v1/search", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if len(stored) == 0 {
			json.NewEncoder(w).Encode(map[string]any{"matches": []any{}})
			return
		}
		var last map[string]string
		for _, v := range stored {
			last = v
		}
		json.NewEncoder(w).Encode(map[string]any{
			"matches": []map[string]any{{"score": float32(0.0), "metadata": last}},
		})
	})
	nucladb := httptest.NewServer(fakeNuclaDB)
	defer nucladb.Close()

	pool, err := backend.NewPool([]config.Backend{
		{Name: "sse", URL: sse.URL, Models: []string{"llama3"}},
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}

	h := New(pool)
	h.Cache = cache.New(cache.Config{
		NuclaDBAddr: nucladb.URL, EmbeddingBackendAddr: fakeEmbed.URL,
		EmbeddingModel: "test-embed", MaxDistance: 0.05, TenantID: "t1",
	})

	body := `{"model":"llama3","stream":true,"messages":[{"role":"user","content":"hi"}]}`

	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body)))
	if rec1.Code != http.StatusOK || !strings.Contains(rec1.Body.String(), `"content":"hello"`) {
		t.Fatalf("first request: status = %d, body = %s", rec1.Code, rec1.Body.String())
	}

	// The store happens async; poll briefly for it to land.
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(stored)
		mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	n := len(stored)
	mu.Unlock()
	if n == 0 {
		t.Fatal("expected the streamed response to be stored in the cache")
	}

	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body)))
	if rec2.Code != http.StatusOK {
		t.Fatalf("second request: status = %d, body = %s", rec2.Code, rec2.Body.String())
	}
	if rec2.Header().Get("X-Inferoute-Cache") != "hit" {
		t.Fatalf("expected second request to be a cache hit, headers = %v", rec2.Header())
	}
	if rec2.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("expected cached streaming response to keep its content type, got %q", rec2.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec2.Body.String(), `"content":"hello"`) {
		t.Fatalf("unexpected cached body: %s", rec2.Body.String())
	}
	if calls != 1 {
		t.Fatalf("expected exactly 1 backend call (second served from cache), got %d", calls)
	}
}

func testPool(t *testing.T, specs ...config.Backend) *backend.Pool {
	t.Helper()
	p, err := backend.NewPool(specs)
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	return p
}

func upstream(t *testing.T, fn http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(fn)
	t.Cleanup(srv.Close)
	return srv.URL
}

func post(h http.Handler, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const modelBody = `{"model":"m"}`

func TestRejectsNonPOST(t *testing.T) {
	h := New(testPool(t, config.Backend{Name: "a", URL: "http://a", Models: []string{"m"}}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/chat/completions", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
		t.Fatalf("status = %d, headers = %v", rec.Code, rec.Header())
	}
}

func TestErrorsAreJSON(t *testing.T) {
	h := New(testPool(t, config.Backend{Name: "a", URL: "http://a", Models: []string{"m"}}))
	rec := post(h, `not json`)
	var got struct {
		Error struct{ Message, Type string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Error.Type != "invalid_request_error" {
		t.Fatalf("body = %s, err = %v", rec.Body, err)
	}
}

func TestRejectsOversizedBody(t *testing.T) {
	h := New(testPool(t, config.Backend{Name: "a", URL: "http://a", Models: []string{"m"}}))
	h.MaxBodyBytes = 8
	if rec := post(h, modelBody); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestForwardsMultimodalMessages(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"ok":true}`) })
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	body := `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"what is this"},{"type":"image_url","image_url":{"url":"data:x"}}]}]}`
	if rec := post(h, body); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
}

func TestUnknownModelIs404(t *testing.T) {
	h := New(testPool(t, config.Backend{Name: "a", URL: "http://a", Models: []string{"m"}}))
	if rec := post(h, `{"model":"other"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestUnknownModelDoesNotCreateMetricSeries(t *testing.T) {
	h := New(testPool(t, config.Backend{Name: "a", URL: "http://a", Models: []string{"m"}}))
	post(h, `{"model":"attacker-chosen-name"}`)
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range families {
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetValue() == "attacker-chosen-name" {
					t.Fatalf("%s recorded a client-chosen label", f.GetName())
				}
			}
		}
	}
}

func TestUpstreamHeadersDropHopByHop(t *testing.T) {
	in := http.Header{"Connection": {"close, X-Private"}, "X-Private": {"1"}, "Proxy-Authorization": {"p"}, "X-Keep": {"1"}}
	out := upstreamHeaders(in)
	if out.Get("X-Private") != "" || out.Get("Proxy-Authorization") != "" || out.Get("Connection") != "" || out.Get("X-Keep") != "1" {
		t.Fatalf("headers = %v", out)
	}
}

func TestUpstreamHeadersDropCookies(t *testing.T) {
	out := upstreamHeaders(http.Header{"Cookie": {"s=1"}, "Content-Type": {"application/x-www-form-urlencoded"}})
	if out.Get("Cookie") != "" || out.Get("Content-Type") != "application/json" {
		t.Fatalf("headers = %v", out)
	}
}

func TestBackendCannotSetGatewayHeaders(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Set-Cookie", "a=b")
		w.Header().Set("X-Inferoute-Cache", "hit")
		w.Header().Set("X-Other", "kept")
	})
	rec := post(New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}})), modelBody)
	h := rec.Header()
	if h.Get("Access-Control-Allow-Origin") != "" || h.Get("Set-Cookie") != "" || h.Get("X-Inferoute-Cache") != "" || h.Get("X-Other") != "kept" {
		t.Fatalf("headers = %v", h)
	}
}

func TestKeepsBackendBasePath(t *testing.T) {
	var got string
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) { got = r.URL.Path })
	post(New(testPool(t, config.Backend{Name: "a", URL: url + "/base", PathPrefix: "/openai", Models: []string{"m"}})), modelBody)
	if got != "/base/openai/v1/chat/completions" {
		t.Fatalf("path = %q", got)
	}
}

func TestClientDisconnectLeavesBackendHealthy(t *testing.T) {
	calls := 0
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) { calls++ })
	pool := testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(modelBody)).WithContext(ctx)
	New(pool).ServeHTTP(httptest.NewRecorder(), req)
	if !pool.Snapshot()[0].Healthy || calls != 0 {
		t.Fatalf("healthy = %v, calls = %d", pool.Snapshot()[0].Healthy, calls)
	}
}

func TestEachBackendTriedOnce(t *testing.T) {
	calls := 0
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(500) })
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	post(h, modelBody)
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestSingle5xxKeepsBackendInRotation(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	pool := testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}})
	post(New(pool), modelBody)
	if !pool.Snapshot()[0].Healthy {
		t.Fatal("one 5xx must not eject the backend")
	}
}

func Test429FailsOverWithoutEjecting(t *testing.T) {
	a := upstream(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) })
	b := upstream(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") })
	pool := testPool(t, config.Backend{Name: "a", URL: a, Models: []string{"m"}}, config.Backend{Name: "b", URL: b, Models: []string{"m"}})
	h := New(pool)
	for i := 0; i < 4; i++ {
		if rec := post(h, modelBody); rec.Code != 200 {
			t.Fatalf("status = %d", rec.Code)
		}
	}
	for _, s := range pool.Snapshot() {
		if !s.Healthy {
			t.Fatalf("%s was ejected by 429s", s.Name)
		}
	}
}

func TestRelaysLastUpstreamError(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(503)
		fmt.Fprint(w, `{"error":"loading model"}`)
	})
	rec := post(New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}})), modelBody)
	if rec.Code != 503 || rec.Header().Get("Retry-After") != "7" || !strings.Contains(rec.Body.String(), "loading model") {
		t.Fatalf("status = %d, headers = %v, body = %s", rec.Code, rec.Header(), rec.Body)
	}
}

func TestNotImplementedIsNotRetried(t *testing.T) {
	calls := 0
	h1 := func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(501) }
	a, b := upstream(t, h1), upstream(t, h1)
	if rec := post(New(testPool(t, config.Backend{Name: "a", URL: a, Models: []string{"m"}}, config.Backend{Name: "b", URL: b, Models: []string{"m"}})), modelBody); rec.Code != 501 || calls != 1 {
		t.Fatalf("status = %d, calls = %d", rec.Code, calls)
	}
}

// countingUpstream counts the requests it receives and handles them with fn.
func countingUpstream(t *testing.T, n *atomic.Int32, fn http.HandlerFunc) string {
	return upstream(t, func(w http.ResponseWriter, r *http.Request) { n.Add(1); fn(w, r) })
}

// A generation slower than upstream_timeout is the request's doing, not the
// backend's: it must not be retried (paying for it again) or eject anything.
func TestSlowGenerationIsNotRetriedOrEjected(t *testing.T) {
	var calls atomic.Int32
	slow := func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}
	pool := testPool(t,
		config.Backend{Name: "a", URL: countingUpstream(t, &calls, slow), Models: []string{"m"}},
		config.Backend{Name: "b", URL: countingUpstream(t, &calls, slow), Models: []string{"m"}},
		config.Backend{Name: "c", URL: countingUpstream(t, &calls, slow), Models: []string{"m"}})
	h := New(pool)
	h.UpstreamTimeout = 50 * time.Millisecond
	if rec := post(h, modelBody); rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504", rec.Code)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d generations started, want 1", n)
	}
	for _, s := range pool.Snapshot() {
		if !s.Healthy {
			t.Fatalf("backend %s ejected by a slow request", s.Name)
		}
	}
}

// A 500 means the engine ran the request; retrying it elsewhere pays twice,
// and a request that always fails must not be able to eject the fleet.
func TestServerErrorIsRelayedNotRetried(t *testing.T) {
	var calls atomic.Int32
	fail := func(w http.ResponseWriter, r *http.Request) { http.Error(w, `{"error":"boom"}`, 500) }
	pool := testPool(t,
		config.Backend{Name: "a", URL: countingUpstream(t, &calls, fail), Models: []string{"m"}},
		config.Backend{Name: "b", URL: countingUpstream(t, &calls, fail), Models: []string{"m"}},
		config.Backend{Name: "c", URL: countingUpstream(t, &calls, fail), Models: []string{"m"}})
	h := New(pool)
	for i := 0; i < 100; i++ {
		if rec := post(h, modelBody); rec.Code != 500 {
			t.Fatalf("status = %d, want the backend's 500", rec.Code)
		}
	}
	if n := calls.Load(); n != 100 {
		t.Fatalf("%d backend calls for 100 requests, want 100", n)
	}
	healthy := 0
	for _, s := range pool.Snapshot() {
		if s.Healthy {
			healthy++
		}
	}
	if healthy < 2 {
		t.Fatalf("only %d of 3 backends left healthy", healthy)
	}
}

// Busy backends (503) are retried, but retries stay a bounded share of
// traffic so a fleet that is failing everything isn't hit three times over.
func TestRetriesStayWithinBudget(t *testing.T) {
	var calls atomic.Int32
	busy := func(w http.ResponseWriter, r *http.Request) { http.Error(w, "busy", http.StatusServiceUnavailable) }
	h := New(testPool(t,
		config.Backend{Name: "a", URL: countingUpstream(t, &calls, busy), Models: []string{"m"}},
		config.Backend{Name: "b", URL: countingUpstream(t, &calls, busy), Models: []string{"m"}},
		config.Backend{Name: "c", URL: countingUpstream(t, &calls, busy), Models: []string{"m"}}))
	const requests = 500
	for i := 0; i < requests; i++ {
		post(h, modelBody)
	}
	retries := int(calls.Load()) - requests
	if limit := requests/5 + retryBurst; retries > limit {
		t.Fatalf("%d retries for %d requests, want at most %d", retries, requests, limit)
	}
}

func TestLongActiveStreamOutlivesTimeouts(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 5; i++ {
			fmt.Fprint(w, "x")
			w.(http.Flusher).Flush()
			time.Sleep(30 * time.Millisecond)
		}
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.UpstreamTimeout, h.StreamIdleTimeout = 100*time.Millisecond, 100*time.Millisecond
	if rec := post(h, modelBody); rec.Body.String() != "xxxxx" {
		t.Fatalf("body = %q", rec.Body)
	}
}

func TestBrokenStreamAbortsClientConnection(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "partial")
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
	gw := httptest.NewServer(New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}})))
	defer gw.Close()
	resp, err := http.Post(gw.URL+"/v1/chat/completions", "application/json", strings.NewReader(modelBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Fatal("the client must see the truncated response as an error")
	}
}

func TestShedsLoadAtCapacity(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) { close(entered); <-release })
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.SetMaxConcurrent(1, 0, 0)
	done := make(chan struct{})
	go func() { post(h, modelBody); close(done) }()
	<-entered
	rec := post(h, modelBody)
	close(release)
	<-done
	if rec.Code != 503 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("status = %d", rec.Code)
	}
}

// memoryCache is an in-memory NuclaDB and embedder where every vector is
// identical, so only the cache's own scoping can keep entries apart.
func memoryCache(t *testing.T) *cache.Cache {
	t.Helper()
	var mu sync.Mutex
	stored := map[string]map[string]string{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/embeddings", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"embedding":[1,0]}`)
	})
	mux.HandleFunc("POST /v1/vectors", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID       string            `json:"id"`
			Metadata map[string]string `json:"metadata"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		stored[body.ID] = body.Metadata
	})
	mux.HandleFunc("GET /v1/vectors/{id}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		md, ok := stored[r.PathValue("id")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"vector": map[string]any{"metadata": md}})
	})
	mux.HandleFunc("POST /v1/search", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		matches := []map[string]any{}
		for _, md := range stored {
			matches = append(matches, map[string]any{"score": 0, "metadata": md})
		}
		json.NewEncoder(w).Encode(map[string]any{"matches": matches})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return cache.New(cache.Config{NuclaDBAddr: srv.URL, EmbeddingBackendAddr: srv.URL, EmbeddingModel: "e", MaxDistance: 0.05, TenantID: "t"})
}

func cachedHandler(t *testing.T, models ...string) *Handler {
	t.Helper()
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[]}`)
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: models}))
	h.Cache = memoryCache(t)
	return h
}

const chat = `"messages":[{"role":"user","content":"hi"}]`

func TestCacheIsScopedToModelAndParameters(t *testing.T) {
	h := cachedHandler(t, "m", "n")
	post(h, `{"model":"m",`+chat+`}`)
	h.Drain(context.Background())
	for _, body := range []string{
		`{"model":"n",` + chat + `}`,
		`{"model":"m","temperature":1,` + chat + `}`,
		`{"model":"m","stream":true,` + chat + `}`,
	} {
		if rec := post(h, body); rec.Header().Get("X-Inferoute-Cache") == "hit" {
			t.Fatalf("%s must not hit another request's entry", body)
		}
	}
	h.Drain(context.Background())
	if rec := post(h, `{"model":"m",`+chat+`}`); rec.Header().Get("X-Inferoute-Cache") != "hit" {
		t.Fatal("an identical request should hit")
	}
}

func TestCacheIsPrivatePerCaller(t *testing.T) {
	h := cachedHandler(t, "m")
	gate := apiauth.New([]string{"key-a", "key-b"}).Middleware(h)
	body := `{"model":"m",` + chat + `}`
	post(gate, body, "Authorization", "Bearer key-a")
	h.Drain(context.Background())
	if rec := post(gate, body, "Authorization", "Bearer key-b"); rec.Header().Get("X-Inferoute-Cache") == "hit" {
		t.Fatal("one key must not read another key's cached response")
	}
	if rec := post(gate, body, "Authorization", "Bearer key-a"); rec.Header().Get("X-Inferoute-Cache") != "hit" {
		t.Fatal("the same key should hit")
	}
}

func TestToolRequestsAreNotCached(t *testing.T) {
	h := cachedHandler(t, "m")
	body := `{"model":"m","tools":[{"type":"function","function":{"name":"refund"}}],` + chat + `}`
	post(h, body)
	h.Drain(context.Background())
	if rec := post(h, body); rec.Header().Get("X-Inferoute-Cache") == "hit" {
		t.Fatal("a tool-calling request was answered from cache")
	}
}

func TestAnonymousCallersDoNotShareCache(t *testing.T) {
	h := cachedHandler(t, "m")
	h.CallerKey = func(r *http.Request) string { return r.Header.Get("X-Ip") }
	body := `{"model":"m",` + chat + `}`
	post(h, body, "X-Ip", "10.0.0.1")
	h.Drain(context.Background())
	if rec := post(h, body, "X-Ip", "10.0.0.2"); rec.Header().Get("X-Inferoute-Cache") == "hit" {
		t.Fatal("one anonymous client read another's cached response")
	}
}

func TestReplaysGetFreshIDs(t *testing.T) {
	for _, body := range []string{
		`{"id":"chatcmpl-1","created":1,"choices":[]}`,
		"data: {\"id\":\"chatcmpl-1\",\"created\":1}\n\ndata: [DONE]\n\n",
	} {
		got := string(freshIDs([]byte(body)))
		if strings.Contains(got, "chatcmpl-1") || strings.Contains(got, `"created":1,`) || strings.Contains(got, `"created":1}`) {
			t.Fatalf("ids not replaced: %s", got)
		}
		if strings.HasPrefix(body, "data:") && (!strings.HasSuffix(got, "data: [DONE]\n\n") || strings.Count(got, "\n\n") != 2) {
			t.Fatalf("SSE framing changed: %q", got)
		}
	}
}

func TestNoStoreBypassesCache(t *testing.T) {
	h := cachedHandler(t, "m")
	body := `{"model":"m",` + chat + `}`
	post(h, body)
	h.Drain(context.Background())
	if rec := post(h, body, "Cache-Control", "no-store"); rec.Header().Get("X-Inferoute-Cache") == "hit" {
		t.Fatal("no-store must skip the cache")
	}
}

func TestMessagePrefixesMatchAcrossTurns(t *testing.T) {
	turn1, a1 := messagePrefixes(json.RawMessage(`[{"role":"system","content":"be brief"},{"role":"user","content":"hi"}]`))
	turn2, a2 := messagePrefixes(json.RawMessage(`[{"role":"system","content":"be brief"},{"role":"user","content":"hi"},{"role":"assistant","content":"hello"},{"role":"user","content":"more"}]`))
	if len(turn1) != 2 || len(turn2) != 4 || turn1[1] != turn2[1] {
		t.Fatalf("turn 2 does not extend turn 1: %v %v", turn1, turn2)
	}
	if a1 != 1 || a2 != 1 || turn1[a1] != turn2[a2] {
		t.Fatalf("anchors %d, %d do not cover the same opening", a1, a2)
	}
	if p, _ := messagePrefixes(json.RawMessage(`"not a list"`)); p != nil {
		t.Fatal("non-list messages produced prefixes")
	}
}

func TestPrefixAffinityKeepsConversationOnOneBackend(t *testing.T) {
	var backends []config.Backend
	for _, name := range []string{"a", "b", "c"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{}`) }))
		defer srv.Close()
		backends = append(backends, config.Backend{Name: name, URL: srv.URL, Models: []string{"llama3"}})
	}
	pool, err := backend.NewPool(backends, backend.PrefixAffinity)
	if err != nil {
		t.Fatal(err)
	}
	h := New(pool)
	served := func(msgs string) string {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"llama3","messages":`+msgs+`}`))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Header().Get("X-Inferoute-Backend")
	}
	for c := range 20 {
		first := fmt.Sprintf(`{"role":"user","content":"conversation %d"}`, c)
		want := served("[" + first + "]")
		got := served("[" + first + `,{"role":"assistant","content":"ok"},{"role":"user","content":"next"}]`)
		if got != want {
			t.Fatalf("conversation %d: turn 1 on %s, turn 2 on %s", c, want, got)
		}
	}
}

func TestMetersTokensAndEnforcesBudget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "identity" {
			t.Errorf("budgeted request may come back compressed: Accept-Encoding %q", r.Header.Get("Accept-Encoding"))
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[],"usage":{"prompt_tokens":40,"completion_tokens":20}}`)
	}))
	defer srv.Close()
	pool, _ := backend.NewPool([]config.Backend{{Name: "metered", URL: srv.URL, Models: []string{"budget-model"}}})
	h := New(pool)
	h.Budget, h.BudgetTokens = usage.NewLocal(time.Hour), 100
	h.CallerKey = func(r *http.Request) string { return r.Header.Get("X-Caller") }

	send := func(caller string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"budget-model"}`))
		req.Header.Set("X-Caller", caller)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for i := range 2 { // 60 tokens each: the second crosses the budget but was allowed to start
		if rec := send("alice"); rec.Code != http.StatusOK {
			t.Fatalf("request %d: status %d", i, rec.Code)
		}
	}
	rec := send("alice")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("over-budget caller got %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if send("bob").Code != http.StatusOK {
		t.Fatal("one caller's spending blocked another")
	}
	// Three requests succeeded at 40 prompt tokens each.
	if got := testutil.ToFloat64(metrics.Tokens.WithLabelValues("budget-model", "metered", "anonymous", "prompt")); got != 120 {
		t.Fatalf("prompt tokens metric = %v, want 120", got)
	}
}

func TestStreamUsageIsRequestedWithoutDroppingOptions(t *testing.T) {
	var seen map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&seen)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	pool, _ := backend.NewPool([]config.Backend{{Name: "s", URL: srv.URL, Models: []string{"stream-model"}}})
	h := New(pool)
	h.StreamUsage = true
	body := `{"model":"stream-model","stream":true,"stream_options":{"continuous_usage_stats":false}}`
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body)))

	opts, _ := seen["stream_options"].(map[string]any)
	if opts["include_usage"] != true || opts["continuous_usage_stats"] != false {
		t.Fatalf("backend got stream_options %v", seen["stream_options"])
	}
	if got := testutil.ToFloat64(metrics.Tokens.WithLabelValues("stream-model", "s", "anonymous", "completion")); got != 2 {
		t.Fatalf("completion tokens metric = %v, want 2", got)
	}
}

// A stream cut off before its usage chunk (by the backend or the client)
// is still charged: the prompt plus the text that was sent.
func TestTruncatedStreamIsChargedAnEstimate(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for range 10 {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"abcdefgh"}}]}`+"\n\n")
		}
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler) // drop the connection before any usage
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	b := usage.NewLocal(time.Hour)
	h.Budget, h.BudgetTokens = b, 1<<40
	h.CallerKey = func(*http.Request) string { return "c" }
	func() {
		defer func() { recover() }() // the gateway aborts the client too
		post(h, `{"model":"m","stream":true}`)
	}()
	if got := b.Used("c"); got < 20 {
		t.Fatalf("charged %d tokens for 80 streamed characters, want at least 20", got)
	}
}

func TestPerCallerConcurrencyCap(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Caller") == "greedy" {
			close(entered)
			<-release
		}
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.SetMaxConcurrentPerCaller(1)
	h.CallerKey = func(r *http.Request) string { return r.Header.Get("X-Caller") }
	done := make(chan struct{})
	go func() { post(h, modelBody, "X-Caller", "greedy"); close(done) }()
	<-entered
	second := post(h, modelBody, "X-Caller", "greedy")
	other := post(h, modelBody, "X-Caller", "polite")
	close(release)
	<-done
	if second.Code != http.StatusTooManyRequests || other.Code != http.StatusOK {
		t.Fatalf("greedy second request %d, other caller %d", second.Code, other.Code)
	}
}

func TestOnlyListedPathsAreForwarded(t *testing.T) {
	var calls atomic.Int32
	url := countingUpstream(t, &calls, func(w http.ResponseWriter, r *http.Request) {})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.SetProxyPaths([]string{"/v1/chat/completions"})
	for _, target := range []string{"/v1/files", "/v1/chat%2Fcompletions", "/v1/chat/completions/../../admin"} {
		req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(modelBody))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", target, rec.Code)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("%d requests reached the backend", calls.Load())
	}
	if rec := post(h, modelBody); rec.Code != http.StatusOK {
		t.Fatalf("listed path: status %d", rec.Code)
	}
}

func TestLatencyIsMeasuredFromTheFirstByte(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(60 * time.Millisecond)
		fmt.Fprint(w, `{"choices":[]}`)
	}))
	defer slow.Close()
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer failing.Close()

	pool, _ := backend.NewPool([]config.Backend{
		{Name: "slow", URL: slow.URL, Models: []string{"m"}},
		{Name: "failing", URL: failing.URL, Models: []string{"x"}},
	}, backend.LeastLatency)
	h := New(pool)
	for _, model := range []string{"m", "x"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`"}`)))
	}
	snap := pool.Snapshot()
	if snap[0].LatencyMS < 60 {
		t.Fatalf("slow backend latency = %vms, want at least 60", snap[0].LatencyMS)
	}
	if snap[1].LatencyMS != 0 {
		t.Fatalf("a 500 counted as a latency sample (%vms); fast errors must not look fast", snap[1].LatencyMS)
	}
}

// withKeys puts h behind a gate holding keys, as inferouted does.
func withKeys(h *Handler, keys ...apiauth.Key) http.Handler {
	gate := apiauth.New(nil)
	gate.SetKeys(keys)
	h.CallerKey = func(r *http.Request) string { return "key:" + apiauth.Identity(r.Context()) }
	return gate.Middleware(h)
}

func TestKeyModelAllowlistAppliesAfterAliases(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{}`) })
	h := New(testPool(t,
		config.Backend{Name: "small", URL: url, Models: []string{"llama-8b"}},
		config.Backend{Name: "big", URL: url, Models: []string{"llama-70b"}},
	))
	h.SetAliases(map[string]string{"cheap": "llama-8b", "sneaky": "llama-70b"})
	gw := withKeys(h, apiauth.Key{Token: "intern", Policy: apiauth.Policy{Models: []string{"llama-8b"}}})

	for model, want := range map[string]int{"llama-8b": 200, "cheap": 200, "llama-70b": 403, "sneaky": 403} {
		rec := post(gw, `{"model":"`+model+`"}`, "Authorization", "Bearer intern")
		if rec.Code != want {
			t.Errorf("%s: status %d, want %d (%s)", model, rec.Code, want, rec.Body)
		}
	}
}

func TestKeyBudgetOverridesTheDefault(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"usage":{"prompt_tokens":40,"completion_tokens":10}}`)
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.Budget, h.BudgetTokens, h.DefaultReserve = usage.NewLocal(time.Hour), 0, 1
	gw := withKeys(h,
		apiauth.Key{Token: "free"},
		apiauth.Key{Token: "capped", Policy: apiauth.Policy{Name: "capped", BudgetTokens: 60}},
	)
	named := metrics.Tokens.WithLabelValues("m", "a", "capped", "prompt")
	before := testutil.ToFloat64(named)
	for i := range 3 {
		if rec := post(gw, modelBody, "Authorization", "Bearer free"); rec.Code != 200 {
			t.Fatalf("key without a budget, request %d: %d", i, rec.Code)
		}
	}
	codes := []int{}
	for range 3 {
		codes = append(codes, post(gw, modelBody, "Authorization", "Bearer capped").Code)
	}
	// 50 tokens used after the first; the second still fits under 60 when
	// it starts, the third does not.
	if codes[0] != 200 || codes[1] != 200 || codes[2] != http.StatusTooManyRequests {
		t.Fatalf("capped key statuses %v, want [200 200 429]", codes)
	}
	if got := testutil.ToFloat64(named) - before; got != 80 {
		t.Fatalf("tokens under the key's name = %v, want 80", got)
	}
}

func TestKeyMaxConcurrentOverridesTheDefault(t *testing.T) {
	entered, release := make(chan struct{}, 4), make(chan struct{})
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.SetMaxConcurrentPerCaller(1)
	gw := withKeys(h, apiauth.Key{Token: "batch", Policy: apiauth.Policy{MaxConcurrent: 2}})

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { post(gw, modelBody, "Authorization", "Bearer batch") })
	}
	<-entered
	<-entered
	third := post(gw, modelBody, "Authorization", "Bearer batch")
	close(release)
	wg.Wait()
	if third.Code != http.StatusTooManyRequests {
		t.Fatalf("third concurrent request: %d, want 429 at the key's cap of 2", third.Code)
	}
}

func TestQueuedRequestRunsWhenASlotFrees(t *testing.T) {
	entered, release := make(chan struct{}, 2), make(chan struct{})
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.SetMaxConcurrent(1, 1, 5*time.Second)
	first := make(chan int)
	go func() { first <- post(h, modelBody).Code }()
	<-entered
	second := make(chan int)
	go func() { second <- post(h, modelBody).Code }()
	for h.Queued() == 0 {
		time.Sleep(time.Millisecond)
	}
	if third := post(h, modelBody); third.Code != http.StatusServiceUnavailable {
		t.Fatalf("third with the queue full: %d", third.Code)
	}
	release <- struct{}{} // first finishes, second takes its slot
	<-entered
	close(release)
	if a, b := <-first, <-second; a != 200 || b != 200 {
		t.Fatalf("first %d, second %d; the queued request should have run", a, b)
	}
}

func TestQueueGivesThePriorityKeyTheNextSlot(t *testing.T) {
	entered, release := make(chan string, 4), make(chan struct{})
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		entered <- r.Header.Get("X-Who")
		<-release
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.SetMaxConcurrent(1, 4, 5*time.Second)
	gw := withKeys(h,
		apiauth.Key{Token: "batch", Policy: apiauth.Policy{Priority: -1}},
		apiauth.Key{Token: "user"},
	)
	var wg sync.WaitGroup
	send := func(key string) {
		wg.Go(func() { post(gw, modelBody, "Authorization", "Bearer "+key, "X-Who", key) })
	}
	send("batch")
	<-entered
	send("batch")
	for h.Queued() < 1 {
		time.Sleep(time.Millisecond)
	}
	send("user")
	for h.Queued() < 2 {
		time.Sleep(time.Millisecond)
	}
	release <- struct{}{}
	if next := <-entered; next != "user" {
		t.Fatalf("next slot went to %q, want the user key", next)
	}
	close(release)
	wg.Wait()
}

// modelServer answers health checks with healthy, and echoes the model it
// was asked for.
func modelServer(t *testing.T, healthy bool) string {
	return upstream(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			if !healthy {
				w.WriteHeader(http.StatusInternalServerError)
			}
			return
		}
		var req struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		fmt.Fprintf(w, `{"model":%q}`, req.Model)
	})
}

func TestFallsBackWhenTheModelHasNoHealthyBackend(t *testing.T) {
	pool := testPool(t,
		config.Backend{Name: "big", URL: modelServer(t, false), Models: []string{"llama-70b"}},
		config.Backend{Name: "small", URL: modelServer(t, true), Models: []string{"llama-8b"}},
		config.Backend{Name: "tiny", URL: modelServer(t, true), Models: []string{"llama-1b"}},
	)
	pool.CheckAll(context.Background(), "/health")
	h := New(pool)
	h.SetFallbacks(map[string][]string{"llama-70b": {"llama-8b", "llama-1b"}})

	rec := post(h, `{"model":"llama-70b"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"llama-8b"`) || rec.Header().Get("X-Inferoute-Fallback") != "llama-70b -> llama-8b" {
		t.Fatalf("status %d, body %s, header %q", rec.Code, rec.Body, rec.Header().Get("X-Inferoute-Fallback"))
	}

	// A key that may not use the first fallback gets the next one.
	gw := withKeys(h, apiauth.Key{Token: "k", Policy: apiauth.Policy{Models: []string{"llama-70b", "llama-1b"}}})
	if rec := post(gw, `{"model":"llama-70b"}`, "Authorization", "Bearer k"); !strings.Contains(rec.Body.String(), `"llama-1b"`) {
		t.Fatalf("restricted key got %d %s", rec.Code, rec.Body)
	}
	// One with no allowed fallback gets the usual 503.
	gw = withKeys(h, apiauth.Key{Token: "k", Policy: apiauth.Policy{Models: []string{"llama-70b"}}})
	if rec := post(gw, `{"model":"llama-70b"}`, "Authorization", "Bearer k"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("key without fallbacks: %d %s", rec.Code, rec.Body)
	}
}

func TestNoFallbackWhileTheModelIsHealthy(t *testing.T) {
	pool := testPool(t,
		config.Backend{Name: "big", URL: modelServer(t, true), Models: []string{"llama-70b"}},
		config.Backend{Name: "small", URL: modelServer(t, true), Models: []string{"llama-8b"}},
	)
	pool.CheckAll(context.Background(), "/health")
	h := New(pool)
	h.SetFallbacks(map[string][]string{"llama-70b": {"llama-8b"}})
	if rec := post(h, `{"model":"llama-70b"}`); !strings.Contains(rec.Body.String(), `"llama-70b"`) || rec.Header().Get("X-Inferoute-Fallback") != "" {
		t.Fatalf("healthy model fell back: %s", rec.Body)
	}
}

// A CDN that cannot reach its origin (Cloudflare 530 here, as a stopped
// server behind Cloudflare answers) means the engine never saw the request:
// another backend gets it, the caller sees no HTML, and the backend is taken
// out like one that refused the connection, so model fallbacks can take over.
func TestCDNUnreachableOriginIsRetriedAndTakenOut(t *testing.T) {
	var calls atomic.Int32
	gone := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(530)
		io.WriteString(w, "<!doctype html><title>origin unreachable</title>")
	})
	pool := testPool(t,
		config.Backend{Name: "gone", URL: gone, Models: []string{"m", "solo"}},
		config.Backend{Name: "live", URL: modelServer(t, true), Models: []string{"m"}},
		config.Backend{Name: "small", URL: modelServer(t, true), Models: []string{"small"}},
	)
	h := New(pool)
	h.SetFallbacks(map[string][]string{"solo": {"small"}})

	// With another backend for the model, the caller never notices.
	for range 4 {
		if rec := post(h, `{"model":"m"}`); rec.Code != 200 || rec.Header().Get("X-Inferoute-Backend") != "live" {
			t.Fatalf("got %d from %q: %s", rec.Code, rec.Header().Get("X-Inferoute-Backend"), rec.Body)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("unreachable backend asked %d times, want 1 before it is taken out", n)
	}

	// With no other backend, the caller gets JSON, and the next request
	// goes to the fallback model while the backend is out.
	pool = testPool(t,
		config.Backend{Name: "gone", URL: gone, Models: []string{"solo"}},
		config.Backend{Name: "small", URL: modelServer(t, true), Models: []string{"small"}},
	)
	h = New(pool)
	h.SetFallbacks(map[string][]string{"solo": {"small"}})
	rec := post(h, `{"model":"solo"}`)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), `"upstream_unreachable"`) || strings.Contains(rec.Body.String(), "<") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if rec := post(h, `{"model":"solo"}`); rec.Code != 200 || rec.Header().Get("X-Inferoute-Fallback") != "solo -> small" {
		t.Fatalf("fallback: %d %q %s", rec.Code, rec.Header().Get("X-Inferoute-Fallback"), rec.Body)
	}
}

// Equal requests spelled differently share a cache scope; different values
// never do, including numbers a float64 would round together.
func TestCacheScopeIgnoresJSONSpelling(t *testing.T) {
	scope := func(body string) string {
		q, err := parseRequest([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return q.parameters()
	}
	same := [][2]string{
		{`{"model":"Qwen/Qwen3-0.6B"}`, `{"model":"Qwen\/Qwen3-0.6B"}`},
		{`{"model":"m","stop":["a"]}`, `{"model":"m","stop":["a"]}`},
		{`{"model":"m","response_format":{"type":"json_object","x":1}}`, `{"model":"m","response_format":{"x":1,"type":"json_object"}}`},
		{`{"model":"m","max_tokens":24}`, `{ "max_tokens" : 24 , "model" : "m" }`},
	}
	for _, p := range same {
		if scope(p[0]) != scope(p[1]) {
			t.Errorf("%s and %s should share a scope", p[0], p[1])
		}
	}
	different := [][2]string{
		{`{"model":"a/b"}`, `{"model":"a/c"}`},
		{`{"model":"m","seed":9007199254740993}`, `{"model":"m","seed":9007199254740992}`},
		{`{"model":"m","temperature":1}`, `{"model":"m","temperature":0.1}`},
	}
	for _, p := range different {
		if scope(p[0]) == scope(p[1]) {
			t.Errorf("%s and %s must not share a scope", p[0], p[1])
		}
	}
}
