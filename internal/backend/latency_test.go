package backend

import (
	"testing"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/config"
)

func TestPeakEWMARisesAtOnceAndFallsSlowly(t *testing.T) {
	var e peakEWMA
	now := time.Now().UnixNano()
	e.observe(100*time.Millisecond, now)
	e.observe(time.Second, now+int64(time.Millisecond))
	if got := e.value(); got != float64(time.Second) {
		t.Fatalf("after a spike ewma = %v, want 1s at once", time.Duration(got))
	}
	e.observe(100*time.Millisecond, now+int64(time.Second))
	got := time.Duration(e.value())
	if got < 800*time.Millisecond || got >= time.Second {
		t.Fatalf("one fast sample 1s later moved ewma to %v, want a small step down from 1s", got)
	}
	e.observe(100*time.Millisecond, now+int64(time.Minute))
	if got := time.Duration(e.value()); got > 110*time.Millisecond {
		t.Fatalf("a minute later ewma = %v, want close to 100ms", got)
	}
}

func TestLeastLatencyAvoidsTheSlowBackend(t *testing.T) {
	p := mustPool(t, []config.Backend{
		{Name: "fast", URL: "http://a", Models: []string{"m"}},
		{Name: "slow", URL: "http://b", Models: []string{"m"}},
	}, LeastLatency)
	fast, slow := p.all[0], p.all[1]
	fast.ObserveLatency(50 * time.Millisecond)
	slow.ObserveLatency(500 * time.Millisecond)

	counts := map[string]int{}
	for range 200 {
		b, release, err := p.Next("m")
		if err != nil {
			t.Fatal(err)
		}
		counts[b.Name]++
		release()
	}
	if counts["slow"] != 0 {
		t.Fatalf("idle pool with a 10x slower backend sent it %d of 200", counts["slow"])
	}

	// Queue depth counts too: 15 requests waiting on the fast one cost more
	// than an idle slow one.
	fast.inflight.Store(15)
	b, release, _ := p.Next("m")
	release()
	if b != slow {
		t.Fatalf("picked %s, want slow once fast has a 15-deep queue", b.Name)
	}
}

func TestLeastLatencyProbesANewBackendOneRequestAtATime(t *testing.T) {
	p := mustPool(t, []config.Backend{
		{Name: "old", URL: "http://a", Models: []string{"m"}},
		{Name: "new", URL: "http://b", Models: []string{"m"}},
	}, LeastLatency)
	old, fresh := p.all[0], p.all[1]
	old.ObserveLatency(100 * time.Millisecond)

	b, _, _ := p.Next("m") // keep it in flight
	if b != fresh {
		t.Fatalf("first pick = %s, want the unmeasured backend while it is idle", b.Name)
	}
	for range 20 {
		b, release, _ := p.Next("m")
		release()
		if b == fresh {
			t.Fatal("an unmeasured backend got a second request before answering the first")
		}
	}
}

func TestLeastLatencySkipsUnhealthy(t *testing.T) {
	p := mustPool(t, []config.Backend{
		{Name: "a", URL: "http://a", Models: []string{"m"}},
		{Name: "b", URL: "http://b", Models: []string{"m"}},
	}, LeastLatency)
	p.all[0].ObserveLatency(time.Millisecond)
	p.all[1].ObserveLatency(time.Second)
	p.MarkUnhealthy(p.all[0])
	for range 20 {
		b, release, err := p.Next("m")
		if err != nil || b.Name != "b" {
			t.Fatalf("got %v, %v; want b", b, err)
		}
		release()
	}
}
