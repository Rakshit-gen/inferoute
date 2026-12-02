package backend

import (
	"testing"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/config"
)

func three(t *testing.T, strategy string) *Pool {
	return mustPool(t, []config.Backend{
		{Name: "a", URL: "http://a", Models: []string{"m"}},
		{Name: "b", URL: "http://b", Models: []string{"m"}},
		{Name: "c", URL: "http://c", Models: []string{"m"}},
	}, strategy)
}

// When one backend is out, the others share its traffic evenly.
func TestSurvivorsShareEvenly(t *testing.T) {
	for _, strategy := range []string{RoundRobin, LeastPending} {
		p := three(t, strategy)
		p.all[0].healthy.Store(false)
		got := map[string]int{}
		for range 300 {
			b, release, err := p.Next("m")
			if err != nil {
				t.Fatal(err)
			}
			release()
			got[b.Name]++
		}
		if got["b"] != 150 || got["c"] != 150 {
			t.Errorf("%s: %v, want 150 each", strategy, got)
		}
	}
}

// A backend that was slow once must be tried again later, or it would stay
// idle for good while the others do its work.
func TestLeastLatencyRetriesARecoveredBackend(t *testing.T) {
	p := mustPool(t, []config.Backend{
		{Name: "steady", URL: "http://a", Models: []string{"m"}},
		{Name: "spiked", URL: "http://b", Models: []string{"m"}},
	}, LeastLatency)
	now := time.Now().UnixNano()
	p.all[0].latency.observe(50*time.Millisecond, now)
	p.all[1].latency.observe(5*time.Second, now-int64(time.Minute))
	b, _, _ := p.Next("m") // stays in flight
	if b.Name != "spiked" {
		t.Fatal("a minute after one spike the backend is still avoided")
	}
	for range 20 {
		if b, release, _ := p.Next("m"); b.Name == "spiked" {
			t.Fatal("more than one request went to find out")
		} else {
			release()
		}
	}
}

// Ejecting a model's only backend helps nobody, so it must be short.
func TestLastBackendReturnsQuickly(t *testing.T) {
	p := three(t, RoundRobin)
	for _, b := range p.all {
		p.MarkUnhealthy(b)
	}
	if p.HealthyFor("m") {
		t.Fatal("fallbacks need to see that the model is down")
	}
	back := time.Unix(0, p.all[2].ejectedUntil.Load())
	if d := time.Until(back); d > lastCooldown {
		t.Fatalf("the last backend is out for %s", d)
	}
}
