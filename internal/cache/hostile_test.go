package cache

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Fields other than role and content reach the model too, so messages that
// differ in one must not share a key. The cache does not represent them, so
// it must decline.
func TestMessagesWithOtherFieldsAreNotCached(t *testing.T) {
	for _, raw := range []string{
		`[{"role":"user","name":"alice","content":"who am I?"}]`,
		`[{"role":"assistant","content":"a","reasoning_content":"b"},{"role":"user","content":"q"}]`,
		`[{"role":"assistant","content":"","function_call":{"name":"f"}},{"role":"user","content":"q"}]`,
		`[{"role":"assistant","content":"par","prefix":true}]`,
		`[{"role":"user","content":"a","Content":"b"}]`,
		`[{"role":"user","content":"a","content":"b"}]`,
		`[{"role":"user","content":[{"type":"text","text":"a","text":"b"}]}]`,
		`[{"role":"user"},7]`,
	} {
		if m, ok := ParseMessages([]byte(raw)); ok {
			t.Errorf("%s: cacheable as %+v", raw, m)
		}
	}
	if m, _ := ParseMessages([]byte(`[{"role":"user","content":[{"type":"text","text":"a"},{"type":"text","text":null}]}]`)); len(m) != 1 || m[0].Content != "a\n" {
		t.Errorf("a null text part read as %+v", m)
	}
	if _, ok := ParseMessages([]byte(`[{"role":"assistant","content":"a","tool_calls":null,"refusal":null}]`)); !ok {
		t.Error("null fields say nothing and should not prevent caching")
	}
}

// A cache that accepts connections and never answers costs LookupTimeout
// once, not once per request.
func TestHungCacheIsBypassed(t *testing.T) {
	var calls atomic.Int32
	hung := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer hung.Close()
	c := New(Config{NuclaDBAddr: hung.URL, EmbeddingBackendAddr: hung.URL, EmbeddingModel: "e", LookupTimeout: 30 * time.Millisecond})
	c.Lookup(context.Background(), "s", key("q"))
	if _, err := c.Lookup(context.Background(), "s", key("q")); !errors.Is(err, ErrUnavailable) || calls.Load() != 1 {
		t.Fatalf("err = %v after %d calls", err, calls.Load())
	}
}

func TestClientDisconnectDoesNotBypassTheCache(t *testing.T) {
	c, _ := testCache(t, Config{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Lookup(ctx, "s", key("q"))
	if _, err := c.Lookup(context.Background(), "s", key("q")); err != nil {
		t.Fatalf("one client leaving turned the cache off: %v", err)
	}
}

// Prompts go to the cache's embedder; a redirect must not move them.
func TestCacheDoesNotFollowRedirects(t *testing.T) {
	var leaked atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Add(1) }))
	defer elsewhere.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
	}))
	defer redirector.Close()
	c := New(Config{NuclaDBAddr: redirector.URL, EmbeddingBackendAddr: redirector.URL, EmbeddingModel: "e"})
	if err := c.Store(context.Background(), "s", key("q"), nil, []byte("r"), "x"); err == nil || leaked.Load() != 0 {
		t.Fatalf("err = %v, %d requests followed", err, leaked.Load())
	}
}

// With encryption on, whoever can write to the store must not be able to
// serve one prompt's answer for another, or revive an expired one.
func TestSealedEntriesCannotBeMovedOrRenewed(t *testing.T) {
	a, b := key("what is the dose?"), key("another question")
	for name, tamper := range map[string]func(md map[string]string){
		"moved to another prompt": func(md map[string]string) { md["key"], md["last"] = b.exact, b.last },
		"made to look fresh":      func(md map[string]string) { md["stored_at"] = "99999999999" },
		"content type changed":    func(md map[string]string) { md["content_type"] = "text/html" },
	} {
		c, db := testCache(t, Config{EncryptionKey: "a long enough passphrase", TTL: time.Hour})
		store(t, c, "s", a, "answer to a", "application/json")
		if !lookup(t, c, a).Hit {
			t.Fatal("untouched entry should hit")
		}
		want := a
		if name == "moved to another prompt" {
			want = b
		}
		db.mu.Lock()
		md := db.stored[idFor("s", a)]
		tamper(md)
		db.stored[idFor("s", want)] = md
		db.mu.Unlock()
		if lookup(t, c, want).Hit {
			t.Errorf("%s: served", name)
		}
	}
}

func FuzzDistinctMessagesHaveDistinctKeys(f *testing.F) {
	f.Add("user", "a", "user", "b")
	f.Add("user", "a\nuser: b", "user", "a")
	f.Fuzz(func(t *testing.T, r1, c1, r2, c2 string) {
		enc := func(r, c string) []byte {
			b, _ := json.Marshal([]Message{{r, c}})
			return b
		}
		m1, ok1 := ParseMessages(enc(r1, c1))
		m2, ok2 := ParseMessages(enc(r2, c2))
		if ok1 && ok2 && (NewKey(m1).exact == NewKey(m2).exact) != (m1[0] == m2[0]) {
			t.Fatalf("%+v and %+v", m1, m2)
		}
	})
}
