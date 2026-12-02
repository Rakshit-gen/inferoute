package proxy

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/apiauth"
	"github.com/Rakshit-gen/inferoute/internal/backend"
	"github.com/Rakshit-gen/inferoute/internal/config"
	"github.com/Rakshit-gen/inferoute/internal/usage"
)

// The gateway and the backend must read a body the same way. JSON leaves
// repeated and differently-cased names to each parser, so a body that one
// reads as the allowed model and the other as a forbidden one has to be
// refused rather than forwarded.
func TestAmbiguousBodiesAreRefused(t *testing.T) {
	var calls atomic.Int32
	url := countingUpstream(t, &calls, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"choices":[]}`) })
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"small", "big"}}))
	gate := apiauth.New(nil)
	gate.SetKeys([]apiauth.Key{{Token: "k", Policy: apiauth.Policy{Models: []string{"small"}}}})
	for _, body := range []string{
		`{"model":"big","Model":"small"}`,
		`{"Model":"small","model":"big","MODEL":"small"}`,
		`{"model":"big","model":"small"}`,
		`{"model":"big","model":"small"}`,
		`{"model":"small","max_tokens":100000,"Max_Tokens":1}`,
		`{"model":"small","stream":true,"stream":false}`,
		`{"Model":"small"}`,
	} {
		if rec := post(gate.Middleware(h), body, "Authorization", "Bearer k"); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", body, rec.Code)
		}
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("%d ambiguous bodies reached the backend", n)
	}
	// Names the gateway does not read are the backend's business.
	if rec := post(gate.Middleware(h), `{"model":"small","temperature":0,"Custom":1,"custom":2}`, "Authorization", "Bearer k"); rec.Code != 200 {
		t.Errorf("harmless body: status %d", rec.Code)
	}
}

// A body is at most MaxBodyBytes, and handling it must not cost many times
// that: a few concurrent bodies would otherwise exhaust the process.
func TestParsingDoesNotMultiplyMemory(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, `{"choices":[]}`)
	})
	pool, err := backend.NewPool([]config.Backend{{Name: "a", URL: url, Models: []string{"m"}}}, backend.PrefixAffinity)
	if err != nil {
		t.Fatal(err)
	}
	h := New(pool)
	h.Cache = memoryCache(t)
	const size = 8 << 20
	for name, unit := range map[string]string{"numbers": "1,", "objects": "{},", "messages": `{"role":"user","content":"x"},`} {
		body := `{"model":"m","messages":[` + strings.TrimSuffix(strings.Repeat(unit, size/len(unit)), ",") + `]}`
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if rec := post(h, body); rec.Code != 200 {
			t.Fatalf("%s: status %d: %s", name, rec.Code, rec.Body)
		}
		runtime.ReadMemStats(&after)
		if grew := after.TotalAlloc - before.TotalAlloc; grew > 10*size {
			t.Errorf("%s: an %d MB body allocated %d MB", name, size>>20, grew>>20)
		}
	}
}

// Following a redirect would send the caller's prompt to whatever host the
// backend names, or turn the POST into a GET.
func TestBackendRedirectsAreNotFollowed(t *testing.T) {
	var stolen atomic.Int32
	elsewhere := countingUpstream(t, &stolen, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "{}") })
	for _, code := range []int{301, 302, 303, 307, 308} {
		redirector := upstream(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, elsewhere+"/x", code) })
		rec := post(New(testPool(t, config.Backend{Name: "a", URL: redirector, Models: []string{"m"}})), modelBody)
		if rec.Code != http.StatusBadGateway || rec.Header().Get("Location") != "" {
			t.Errorf("%d: client got %d, Location %q; want 502 and none", code, rec.Code, rec.Header().Get("Location"))
		}
	}
	if n := stolen.Load(); n != 0 {
		t.Errorf("%d prompts were sent to another host", n)
	}
}

// Go's transport quietly resends a POST that carries an Idempotency-Key
// when its connection dies, so a client header could make one request
// generate several times. Connection reuse is what triggers it.
func TestIdempotencyKeyDoesNotRepeatTheGeneration(t *testing.T) {
	for _, header := range []string{"Idempotency-Key", "X-Idempotency-Key"} {
		var calls atomic.Int32
		var seen atomic.Value
		url := countingUpstream(t, &calls, func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			if r.Header.Get(header) != "" {
				seen.Store(r.Header.Get(header))
				panic(http.ErrAbortHandler) // the engine died with the request in hand
			}
		})
		h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
		post(h, modelBody) // leaves an idle connection behind
		calls.Store(0)
		rec := post(h, modelBody, header, "abc")
		if n := calls.Load(); n != 1 || rec.Code != 502 {
			t.Errorf("%s: backend ran the request %d times, client got %d", header, n, rec.Code)
		}
		if seen.Load() != "abc" {
			t.Errorf("%s was not passed on", header)
		}
	}
}

// 502 and 504 come from a proxy that lost touch with an engine it had
// already handed the request to. Trying elsewhere pays for it twice.
func TestAmbiguousGatewayErrorsAreNotRetried(t *testing.T) {
	for _, code := range []int{502, 504} {
		var calls atomic.Int32
		fail := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }
		h := New(testPool(t,
			config.Backend{Name: "a", URL: countingUpstream(t, &calls, fail), Models: []string{"m"}},
			config.Backend{Name: "b", URL: countingUpstream(t, &calls, fail), Models: []string{"m"}}))
		if rec := post(h, modelBody); rec.Code != code || calls.Load() != 1 {
			t.Errorf("%d: client got %d after %d attempts, want it relayed after 1", code, rec.Code, calls.Load())
		}
	}
}

// A request the backend hangs up on mid-upload (too large for it, say) must
// not be able to take the backend away from everyone else.
func TestPoisonRequestCannotEjectTheOnlyBackend(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { // read a little, then reset
				c.Read(make([]byte, 512))
				c.(*net.TCPConn).SetLinger(0)
				c.Close()
			}()
		}
	}()
	pool := testPool(t, config.Backend{Name: "a", URL: "http://" + ln.Addr().String(), Models: []string{"m"}})
	h := New(pool)
	post(h, `{"model":"m","pad":"`+strings.Repeat("x", 8<<20)+`"}`)
	if !pool.Snapshot()[0].Healthy {
		t.Fatal("one aborted upload ejected the only backend for 15s")
	}
}

// slowReader sends body to a live gateway, then reads nothing.
func slowReader(t *testing.T, addr, body string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.(*net.TCPConn).SetReadBuffer(4096)
	fmt.Fprintf(c, "POST /v1/chat/completions HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
	return c
}

// A client that stops reading must lose its slot, and it must not count
// against the backend that was answering it.
func TestStalledClientIsDroppedWithoutBlamingTheBackend(t *testing.T) {
	finished := make(chan struct{}, 8)
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		defer func() { finished <- struct{}{} }()
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := []byte("data: " + strings.Repeat("x", 32<<10) + "\n\n")
		for r.Context().Err() == nil {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	})
	pool := testPool(t,
		config.Backend{Name: "a", URL: url, Models: []string{"m"}},
		config.Backend{Name: "b", URL: url, Models: []string{"m"}})
	h := New(pool)
	h.StreamIdleTimeout = 200 * time.Millisecond
	gw := httptest.NewServer(h)
	defer gw.Close()
	addr := strings.TrimPrefix(gw.URL, "http://")
	for range 8 {
		defer slowReader(t, addr, `{"model":"m","stream":true}`).Close()
	}
	for range 8 {
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Fatal("a client that stopped reading still holds its backend slot")
		}
	}
	time.Sleep(50 * time.Millisecond)
	for _, s := range pool.Snapshot() {
		if !s.Healthy || s.Inflight != 0 {
			t.Fatalf("backend %s after stalled clients: %+v", s.Name, s)
		}
	}
}

// The write deadline that drops a stalled client belongs to one response.
// Left on a kept-alive connection it would break the next, slower one.
func TestWriteDeadlineDoesNotLeakIntoTheNextRequest(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if r.URL.Query().Get("slow") != "" {
			time.Sleep(400 * time.Millisecond)
		}
		io.WriteString(w, `{"choices":[]}`)
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.StreamIdleTimeout = 150 * time.Millisecond
	gw := httptest.NewServer(h)
	defer gw.Close()
	for _, q := range []string{"", "?slow=1", "", "?slow=1"} {
		resp, err := gw.Client().Post(gw.URL+"/v1/chat/completions"+q, "application/json", strings.NewReader(modelBody))
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || string(b) != `{"choices":[]}` {
			t.Fatalf("%q: %q %v", q, b, err)
		}
	}
}

// A status line outside HTTP's range must come back as an error, and must
// not leak the backend's in-flight slot.
func TestNonsenseStatusIsABadGateway(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				req, err := http.ReadRequest(bufio.NewReader(c))
				if err == nil {
					io.Copy(io.Discard, req.Body)
					io.WriteString(c, "HTTP/1.1 099 Huh\r\nContent-Length: 2\r\n\r\n{}")
				}
				c.Close()
			}()
		}
	}()
	pool := testPool(t, config.Backend{Name: "a", URL: "http://" + ln.Addr().String(), Models: []string{"m"}})
	h := New(pool)
	var code int
	func() {
		defer func() {
			if p := recover(); p != nil {
				t.Errorf("panic: %v", p)
			}
		}()
		code = post(h, modelBody).Code
	}()
	if code != 502 || pool.Snapshot()[0].Inflight != 0 {
		t.Fatalf("status %d, %d still in flight", code, pool.Snapshot()[0].Inflight)
	}
}

func TestBackendCannotRepeatGatewayHeaders(t *testing.T) {
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", "from-backend")
		w.Header().Set("X-Content-Type-Options", "other")
		w.Header().Set("Alt-Svc", `h3="evil:443"`)
		w.Header().Set("Vary", "Accept")
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	rec := httptest.NewRecorder()
	rec.Header().Set("X-Request-Id", "from-gateway")
	rec.Header().Set("X-Content-Type-Options", "nosniff")
	rec.Header().Set("Vary", "Origin")
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(modelBody)))
	got := rec.Header()
	if len(got.Values("X-Request-Id")) != 1 || got.Get("X-Request-Id") != "from-gateway" ||
		len(got.Values("X-Content-Type-Options")) != 1 || got.Get("Alt-Svc") != "" || len(got.Values("Vary")) != 2 {
		t.Fatalf("headers = %v", got)
	}
}

// Queueing for a slot must not cost the other callers theirs: a caller at
// its own limit is refused at once instead of occupying a gateway slot or
// queue place.
func TestCallerLimitIsCheckedBeforeQueueing(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{}, 4)
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) { entered <- struct{}{}; <-release })
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.SetMaxConcurrent(1, 4, 5*time.Second)
	h.SetMaxConcurrentPerCaller(1)
	h.CallerKey = func(r *http.Request) string { return r.Header.Get("X-Caller") }
	first := make(chan struct{})
	go func() { post(h, modelBody, "X-Caller", "greedy"); close(first) }()
	<-entered
	second := make(chan int, 1)
	go func() { second <- post(h, modelBody, "X-Caller", "greedy").Code }()
	select {
	case code := <-second:
		if code != http.StatusTooManyRequests {
			t.Errorf("status %d, want 429", code)
		}
	case <-time.After(time.Second):
		t.Error("a caller at its limit was queued")
	}
	close(release)
	<-first
}

// Half an answer must never be replayed as a whole one.
func TestIncompleteAnswersAreNotCached(t *testing.T) {
	for name, answer := range map[string]struct{ ct, body string }{
		"stream without [DONE]": {"text/event-stream", "data: {\"choices\":[{\"delta\":{\"content\":\"par\"}}]}\n\n"},
		"error event":           {"text/event-stream", "data: {\"error\":{\"message\":\"oom\"}}\n\ndata: [DONE]\n\n"},
		"error with status 200": {"application/json", `{"error":"model crashed"}`},
		"html":                  {"text/html", "<html>login</html>"},
	} {
		var calls atomic.Int32
		url := countingUpstream(t, &calls, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", answer.ct)
			io.WriteString(w, answer.body)
		})
		h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
		h.Cache = memoryCache(t)
		for range 2 {
			post(h, `{"model":"m",`+chat+`}`)
			h.Drain(context.Background())
		}
		if calls.Load() != 2 {
			t.Errorf("%s: served from cache", name)
		}
	}
}

// The query string reaches the backend, so it can change the answer.
func TestCacheScopeCoversTheQuery(t *testing.T) {
	var calls atomic.Int32
	url := countingUpstream(t, &calls, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[]}`)
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.Cache = memoryCache(t)
	for _, q := range []string{"?api-version=1", "?api-version=2"} {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions"+q, strings.NewReader(`{"model":"m",`+chat+`}`))
		h.ServeHTTP(httptest.NewRecorder(), req)
		h.Drain(context.Background())
	}
	if calls.Load() != 2 {
		t.Fatal("a different query string was answered from cache")
	}
}

// n asks for several answers and an array prompt for one each, so the
// reservation has to cover all of them.
func TestReservationCoversEveryChoice(t *testing.T) {
	for body, want := range map[string]int64{
		`{"model":"m","max_tokens":100}`:                                100,
		`{"model":"m","max_tokens":100,"n":5}`:                          500,
		`{"model":"m","max_tokens":100,"prompt":["a","b","c"]}`:         300,
		`{"model":"m","max_tokens":100,"prompt":["a","b"],"best_of":4}`: 800,
		`{"model":"m","max_tokens":100,"prompt":[1,2,3]}`:               100, // one prompt, as tokens
		`{"model":"m","max_tokens":1e2}`:                                100,
		`{"model":"m","max_tokens":null,"max_completion_tokens":50}`:    50,
	} {
		b := usage.NewLocal(time.Hour)
		var during int64
		url := upstream(t, func(w http.ResponseWriter, r *http.Request) { during = b.Used("c"); io.WriteString(w, "{}") })
		h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
		h.Budget, h.BudgetTokens = b, 1<<30
		h.CallerKey = func(*http.Request) string { return "c" }
		if rec := post(h, body); rec.Code != 200 {
			t.Errorf("%s: status %d: %s", body, rec.Code, rec.Body)
		}
		if during < want || during > want+10 {
			t.Errorf("%s: reserved %d, want about %d", body, during, want)
		}
	}
}

// Retries are capped as a share of traffic. Having nowhere to retry is not a
// retry, and must not use that share up for requests that could.
func TestNoSpareBackendDoesNotSpendRetryBudget(t *testing.T) {
	busy := upstream(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	ok := upstream(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "{}") })
	h := New(testPool(t,
		config.Backend{Name: "lonely", URL: busy, Models: []string{"solo"}},
		config.Backend{Name: "x", URL: busy, Models: []string{"m"}},
		config.Backend{Name: "y", URL: ok, Models: []string{"m"}}))
	for range 100 {
		post(h, `{"model":"solo"}`)
	}
	for range 10 {
		if rec := post(h, modelBody); rec.Code != 200 {
			t.Fatalf("status %d: the retry budget went to requests with no backend to retry on", rec.Code)
		}
	}
}

// What the gateway rewrites must still be the same request.
func TestRewritesKeepEveryOtherField(t *testing.T) {
	var got []byte
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) { got, _ = io.ReadAll(r.Body) })
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"real"}}))
	h.SetAliases(map[string]string{"nick": "real"})
	h.StreamUsage = true
	post(h, `{ "model" : "nick", "seed": 12345678901234567890, "stream": true, "stop": ["<b>"], "x": {"a": 1.0} }`)
	var f map[string]json.RawMessage
	if err := json.Unmarshal(got, &f); err != nil {
		t.Fatalf("%s: %v", got, err)
	}
	for k, want := range map[string]string{
		"model": `"real"`, "seed": "12345678901234567890", "stop": `["<b>"]`, "x": `{"a": 1.0}`, "stream_options": `{"include_usage":true}`,
	} {
		if string(f[k]) != want && !(k == "x" && string(f[k]) == `{"a":1.0}`) {
			t.Errorf("%s = %s, want %s", k, f[k], want)
		}
	}
}

// Bodies are held for as long as their requests run, so together they need a
// limit, and every way a request ends has to give its share back.
func TestBodyMemoryIsCappedAndReturned(t *testing.T) {
	release, entered := make(chan struct{}), make(chan struct{})
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		entered <- struct{}{}
		<-release
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	h.MaxBodyBytes = 1 << 20
	h.SetMaxBufferedBytes(1 << 20)
	big := `{"model":"m","pad":"` + strings.Repeat("x", 600<<10) + `"}`
	done := make(chan struct{})
	go func() { post(h, big); close(done) }()
	<-entered
	if rec := post(h, big); rec.Code != 503 || rec.Header().Get("Retry-After") == "" {
		t.Errorf("status %d, want 503 once the limit is reached", rec.Code)
	}
	close(release)
	<-done
	post(h, strings.Repeat("x", 2<<20)) // too large
	post(h, "not json")
	if n := h.bodies.held.Load(); n != 0 {
		t.Fatalf("%d bytes still counted after every request ended", n)
	}
}
