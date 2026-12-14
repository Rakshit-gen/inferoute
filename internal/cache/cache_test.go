package cache

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeNuclaDB is just enough of the NuclaDB REST API for the cache: an
// in-memory store whose search honours equality filters and returns every
// match at a distance the test chooses.
type fakeNuclaDB struct {
	mu        sync.Mutex
	stored    map[string]map[string]string // id -> metadata
	nextScore float32                      // distance reported by /v1/search
	auth      string                       // last Authorization header seen
	noTenant  bool                         // the store lost its tenant, as after a restart on empty disk
}

func newFakeNuclaDB() *fakeNuclaDB { return &fakeNuclaDB{stored: map[string]map[string]string{}} }

func (f *fakeNuclaDB) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/tenants", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.noTenant = false
		f.mu.Unlock()
	})
	mux.HandleFunc("POST /v1/vectors", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		lost := f.noTenant
		f.mu.Unlock()
		if lost {
			http.Error(w, `{"code":"NOT_FOUND","error":"tenant not found"}`, http.StatusNotFound)
			return
		}
		var body struct {
			ID       string            `json:"id"`
			Metadata map[string]string `json:"metadata"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.stored[body.ID], f.auth = body.Metadata, r.Header.Get("Authorization")
		f.mu.Unlock()
	})
	mux.HandleFunc("GET /v1/vectors/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		md, ok := f.stored[r.PathValue("id")]
		f.mu.Unlock()
		if !ok {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"vector": map[string]any{"metadata": md}})
	})
	mux.HandleFunc("POST /v1/search", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Filters map[string]string `json:"filters"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		matches := []map[string]any{}
	entries:
		for _, md := range f.stored {
			for k, v := range body.Filters {
				if md[k] != v {
					continue entries
				}
			}
			matches = append(matches, map[string]any{"score": f.nextScore, "metadata": md})
		}
		json.NewEncoder(w).Encode(map[string]any{"matches": matches})
	})
	mux.HandleFunc("POST /v1/vectors:delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Where []struct{ Key, Op, Value string } `json:"where"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		cutoff, _ := strconv.ParseInt(body.Where[0].Value, 10, 64)
		f.mu.Lock()
		n := 0
		for id, md := range f.stored {
			if at, _ := strconv.ParseInt(md[body.Where[0].Key], 10, 64); at < cutoff {
				delete(f.stored, id)
				n++
			}
		}
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"deleted": n})
	})
	return mux
}

func fakeEmbedder(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"embedding": []float32{0.1, 0.2, 0.3}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// testCache returns a cache over a fake NuclaDB and embedder.
func testCache(t *testing.T, cfg Config) (*Cache, *fakeNuclaDB) {
	db := newFakeNuclaDB()
	srv := httptest.NewServer(db.handler())
	t.Cleanup(srv.Close)
	cfg.NuclaDBAddr, cfg.EmbeddingBackendAddr, cfg.EmbeddingModel, cfg.TenantID = srv.URL, fakeEmbedder(t).URL, "e", "t"
	if cfg.MaxDistance == 0 {
		cfg.MaxDistance = 0.1
	}
	return New(cfg), db
}

func key(msgs ...string) Key {
	var m []Message
	for i, s := range msgs {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		m = append(m, Message{Role: role, Content: s})
	}
	return NewKey(m)
}

func store(t *testing.T, c *Cache, scope string, k Key, body, ct string) {
	t.Helper()
	if err := c.Store(context.Background(), scope, k, nil, []byte(body), ct); err != nil {
		t.Fatalf("Store: %v", err)
	}
}

func lookup(t *testing.T, c *Cache, k Key) Result {
	t.Helper()
	r, err := c.Lookup(context.Background(), "s", k)
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	return r
}

func TestStoreThenLookupHit(t *testing.T) {
	for _, semantic := range []bool{false, true} {
		c, db := testCache(t, Config{Semantic: semantic})
		db.nextScore = 0.01
		store(t, c, "s", key("what is go"), `{"answer":"a language"}`, "application/json")
		store(t, c, "s", key("stream me"), "data: chunk-0\n\n", "text/event-stream")
		if r := lookup(t, c, key("what is go")); !r.Hit || string(r.Body) != `{"answer":"a language"}` || r.ContentType != "application/json" {
			t.Fatalf("semantic=%v: %+v", semantic, r)
		}
		if r := lookup(t, c, key("stream me")); !r.Hit || r.ContentType != "text/event-stream" {
			t.Fatalf("semantic=%v streaming: %+v", semantic, r)
		}
	}
}

// Exact mode never serves a different prompt, however close its embedding.
func TestExactModeNeedsIdenticalMessages(t *testing.T) {
	c, db := testCache(t, Config{})
	db.nextScore = 0 // every vector looks identical
	store(t, c, "s", key("What is 2+2?"), "4", "application/json")
	if lookup(t, c, key("What is 2+3?")).Hit {
		t.Fatal("a different prompt was served from cache")
	}
}

// In semantic mode earlier turns may differ, but the question being asked
// may not.
func TestSemanticModeNeedsSameLastUserMessage(t *testing.T) {
	c, db := testCache(t, Config{Semantic: true})
	db.nextScore = 0
	store(t, c, "s", key("hi", "hello", "What is 2+2?"), "4", "application/json")
	if lookup(t, c, key("What is 2+3?")).Hit {
		t.Fatal("a different question was served from cache")
	}
	if !lookup(t, c, key("hey", "hello", "What is 2+2?")).Hit {
		t.Fatal("same question with reworded history missed")
	}
}

func TestLookupMissBeyondMaxDistance(t *testing.T) {
	c, db := testCache(t, Config{Semantic: true, MaxDistance: 0.05})
	store(t, c, "s", key("q"), `{"a":1}`, "application/json")
	db.nextScore = 1.2
	if lookup(t, c, key("q")).Hit {
		t.Fatal("expected miss beyond max distance")
	}
}

// Messages whose joined text is the same are still different requests.
func TestKeyIsUnambiguous(t *testing.T) {
	a := NewKey([]Message{{Role: "user", Content: "a\nuser: b"}})
	b := NewKey([]Message{{Role: "user", Content: "a"}, {Role: "user", Content: "b"}})
	if a.text != b.text {
		t.Fatalf("test premise: joined text differs: %q vs %q", a.text, b.text)
	}
	if a.exact == b.exact {
		t.Fatal("different conversations share a cache key")
	}
}

func TestEntriesHoldNoPlaintextPrompt(t *testing.T) {
	c, db := testCache(t, Config{EncryptionKey: "k1", NuclaDBAPIKey: "db-secret"})
	store(t, c, "s", key("my secret question"), "my secret answer", "application/json")
	for _, md := range db.stored {
		for k, v := range md {
			if strings.Contains(v, "secret") {
				t.Fatalf("metadata %s holds plaintext: %q", k, v)
			}
		}
	}
	if db.auth != "Bearer db-secret" {
		t.Fatalf("NuclaDB saw Authorization %q", db.auth)
	}
	if r := lookup(t, c, key("my secret question")); string(r.Body) != "my secret answer" {
		t.Fatalf("sealed entry did not open: %+v", r)
	}
	other := New(Config{NuclaDBAddr: c.cfg.NuclaDBAddr, TenantID: "t", EncryptionKey: "k2"})
	if lookup(t, other, key("my secret question")).Hit {
		t.Fatal("an entry opened under the wrong key")
	}
}

func TestSweepDeletesExpiredEntries(t *testing.T) {
	c, db := testCache(t, Config{TTL: time.Hour})
	store(t, c, "s", key("old"), "a", "application/json")
	store(t, c, "s", key("new"), "b", "application/json")
	for _, md := range db.stored {
		if md["key"] == key("old").exact {
			md["stored_at"] = strconv.FormatInt(time.Now().Add(-2*time.Hour).Unix(), 10)
		}
	}
	if n, err := c.Sweep(context.Background()); err != nil || n != 1 || len(db.stored) != 1 {
		t.Fatalf("swept %d (%v), %d left", n, err, len(db.stored))
	}
}

func TestPromptTextJoinsMessages(t *testing.T) {
	got := PromptText([]Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}})
	want := "user: hi\nassistant: hello"
	if got != want {
		t.Fatalf("PromptText = %q, want %q", got, want)
	}
}

func TestParseMessages(t *testing.T) {
	for name, tt := range map[string]struct {
		raw  string
		ok   bool
		text string
	}{
		"string":      {`[{"role":"user","content":"hi"}]`, true, "hi"},
		"text parts":  {`[{"role":"user","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}]`, true, "a\nb"},
		"image":       {`[{"role":"user","content":[{"type":"image_url","image_url":{"url":"x"}}]}]`, false, ""},
		"tool call":   {`[{"role":"assistant","content":null,"tool_calls":[{"id":"1"}]}]`, false, ""},
		"tool result": {`[{"role":"tool","tool_call_id":"1","content":"r"}]`, false, ""},
		"empty":       {`[]`, false, ""},
		"not array":   {`"x"`, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			msgs, ok := ParseMessages(json.RawMessage(tt.raw))
			if ok != tt.ok || (ok && msgs[0].Content != tt.text) {
				t.Fatalf("msgs = %+v, ok = %v", msgs, ok)
			}
		})
	}
}

func TestLookupIgnoresOtherScopes(t *testing.T) {
	for _, semantic := range []bool{false, true} {
		c, _ := testCache(t, Config{Semantic: semantic})
		store(t, c, "other", key("q"), "a", "application/json")
		if lookup(t, c, key("q")).Hit {
			t.Fatalf("semantic=%v: an entry from another scope hit", semantic)
		}
	}
}

func TestLookupTimesOut(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer slow.Close()
	c := New(Config{NuclaDBAddr: slow.URL, EmbeddingBackendAddr: slow.URL, EmbeddingModel: "e", LookupTimeout: 30 * time.Millisecond})
	start := time.Now()
	if _, err := c.Lookup(context.Background(), "s", key("q")); err == nil || time.Since(start) > time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
}

func TestFailureBypassesCache(t *testing.T) {
	calls := 0
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(500)
	}))
	defer down.Close()
	c := New(Config{NuclaDBAddr: down.URL, EmbeddingBackendAddr: down.URL, EmbeddingModel: "e"})
	c.Lookup(context.Background(), "s", key("q"))
	if _, err := c.Lookup(context.Background(), "s", key("q")); !errors.Is(err, ErrUnavailable) || calls != 1 {
		t.Fatalf("err = %v, calls = %d", err, calls)
	}
}

func TestExpired(t *testing.T) {
	c := New(Config{TTL: time.Hour})
	now := time.Now().Unix()
	if c.expired(strconv.FormatInt(now, 10)) {
		t.Fatal("a fresh entry must not be expired")
	}
	if !c.expired(strconv.FormatInt(now-7200, 10)) || !c.expired("") {
		t.Fatal("old or undated entries must be expired")
	}
	if New(Config{}).expired("") {
		t.Fatal("without a TTL nothing expires")
	}
}

func TestEnsureTenantLoopRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	New(Config{NuclaDBAddr: srv.URL, TenantID: "t"}).EnsureTenantLoop(context.Background(), time.Millisecond)
	if calls.Load() != 2 {
		t.Fatalf("calls = %d", calls.Load())
	}
}

// A store that comes back without the tenant (restarted on an empty disk)
// must not leave the cache off until the gateway restarts.
func TestStoreRecreatesLostTenant(t *testing.T) {
	c, db := testCache(t, Config{})
	db.noTenant = true
	store(t, c, "s", key("what is go"), "a language", "application/json")
	if !lookup(t, c, key("what is go")).Hit {
		t.Fatal("entry stored after recreating the tenant was not served")
	}
}
