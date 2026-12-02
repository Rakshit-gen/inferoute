package proxy

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Rakshit-gen/inferoute/internal/backend"
	"github.com/Rakshit-gen/inferoute/internal/config"
)

// benchProxy drives a handler over real loopback sockets, so connection
// handling and flushing are part of what is measured.
func benchProxy(b *testing.B, strategy, body string, answer http.HandlerFunc, setup func(*Handler)) {
	be := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		answer(w, r)
	}))
	defer be.Close()
	pool, err := backend.NewPool([]config.Backend{{Name: "b", URL: be.URL, Models: []string{"m"}}}, strategy)
	if err != nil {
		b.Fatal(err)
	}
	h := New(pool)
	if setup != nil {
		setup(h)
	}
	gw := httptest.NewServer(h)
	defer gw.Close()
	client := gw.Client()
	client.Transport.(*http.Transport).MaxIdleConnsPerHost = 64
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			resp, err := client.Post(gw.URL+"/v1/chat/completions", "application/json", bytes.NewReader([]byte(body)))
			if err != nil {
				b.Error(err)
				return
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 {
				b.Errorf("status %d", resp.StatusCode)
				return
			}
		}
	})
}

func jsonAnswer(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"x","choices":[{"message":{"content":"hello there"}}],"usage":{"prompt_tokens":9,"completion_tokens":2}}`)
}

func streamAnswer(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	for i := range 200 {
		fmt.Fprintf(w, "data: {\"id\":\"x\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"tok%d \"}}]}\n\n", i)
		w.(http.Flusher).Flush()
	}
	io.WriteString(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":9,\"completion_tokens\":200}}\n\ndata: [DONE]\n\n")
}

func conversation(turns, chars int) string {
	var sb strings.Builder
	sb.WriteString(`{"model":"m","messages":[{"role":"system","content":"be brief"}`)
	for i := range turns {
		fmt.Fprintf(&sb, `,{"role":"user","content":"%d %s"},{"role":"assistant","content":"%s"}`, i, strings.Repeat("q ", chars/2), strings.Repeat("a ", chars/2))
	}
	sb.WriteString(`,{"role":"user","content":"go on"}]}`)
	return sb.String()
}

func BenchmarkSmallChat(b *testing.B) {
	benchProxy(b, backend.RoundRobin, `{"model":"m","messages":[{"role":"user","content":"hi"}]}`, jsonAnswer, nil)
}

// A 100 KB conversation through an alias and prefix affinity: the parsing
// and rewriting path.
func BenchmarkLongChatAliasAffinity(b *testing.B) {
	body := strings.Replace(conversation(50, 1000), `"model":"m"`, `"model":"alias"`, 1)
	benchProxy(b, backend.PrefixAffinity, body, jsonAnswer, func(h *Handler) { h.SetAliases(map[string]string{"alias": "m"}) })
}

func BenchmarkStream200Chunks(b *testing.B) {
	benchProxy(b, backend.RoundRobin, `{"model":"m","stream":true,"messages":[{"role":"user","content":"hi"}]}`, streamAnswer, nil)
}
