package main

import (
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/backend"
	"github.com/Rakshit-gen/inferoute/internal/config"
	"github.com/Rakshit-gen/inferoute/internal/proxy"
)

// The latency benchmark puts the strategies in front of four mock engines
// where one is degraded: it takes four times as long per request, the way a
// throttled GPU or a noisy neighbour would. Each engine runs latSlots
// requests at once and queues the rest, so sending it work it cannot keep up
// with shows as queueing delay.
const (
	latSlots    = 8
	latService  = 40 * time.Millisecond
	latDegraded = 4
)

func latencyBench(conns int, warmup, dur time.Duration) {
	var urls []string
	for i := range 4 {
		service := latService
		if i == 0 {
			service *= latDegraded
		}
		slots := make(chan struct{}, latSlots)
		mux := http.NewServeMux()
		mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			slots <- struct{}{}
			time.Sleep(service)
			<-slots
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
		})
		urls = append(urls, serve(mux))
	}

	fmt.Printf("4 backends, %d slots each, %v per request; backend 0 is %dx slower. %d connections, %v per strategy.\n\n",
		latSlots, latService, latDegraded, conns, dur)
	fmt.Println("| Strategy | Requests/sec | p50 | p90 | p99 | Sent to the slow backend |")
	fmt.Println("|---|---|---|---|---|---|")
	for _, strategy := range []string{backend.RoundRobin, backend.LeastPending, backend.LeastLatency} {
		var specs []config.Backend
		for i, u := range urls {
			specs = append(specs, config.Backend{Name: fmt.Sprintf("b%d", i), URL: trimPath(u), Models: []string{"llama3"}})
		}
		pool, err := backend.NewPool(specs, strategy)
		must("pool", err)
		var slow requestCounter
		gw := serve(proxyMux(slow.wrap(proxy.New(pool))))
		client := newClient(conns)
		res := run(strategy, client, gw, nil, conns, warmup, dur)
		fmt.Printf("| `%s` | %.0f | %s | %s | %s | %.1f%% |\n", strategy, res.rps, d(res.p50), d(res.p90), d(res.p99), slow.share())
	}
}

func trimPath(u string) string { return u[:len(u)-len("/v1/chat/completions")] }

// requestCounter counts responses and how many came from backend b0.
type requestCounter struct{ total, slow atomic.Int64 }

func (c *requestCounter) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		c.total.Add(1)
		if w.Header().Get("X-Inferoute-Backend") == "b0" {
			c.slow.Add(1)
		}
	})
}

func (c *requestCounter) share() float64 {
	if t := c.total.Load(); t > 0 {
		return 100 * float64(c.slow.Load()) / float64(t)
	}
	return 0
}
