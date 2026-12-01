package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/config"
)

// fakeDNS answers from a map the test changes between calls.
func fakeDNS(d *discoverer, answers map[string][]string) {
	d.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, a := range answers[host] {
			out = append(out, netip.MustParseAddr(a))
		}
		if out == nil {
			return nil, errors.New("no such host")
		}
		return out, nil
	}
}

func names(specs []config.Backend) []string {
	var out []string
	for _, s := range specs {
		out = append(out, s.Name+"="+s.URL)
	}
	return out
}

func TestExpandMakesOneBackendPerAddress(t *testing.T) {
	d := newDiscoverer()
	answers := map[string][]string{"vllm.ns.svc": {"10.0.0.2", "10.0.0.1", "::ffff:10.0.0.1", "fd00::5"}}
	fakeDNS(d, answers)
	specs := []config.Backend{
		{Name: "vllm", URL: "http://vllm.ns.svc:8000", Models: []string{"m"}, Discover: "dns"},
		{Name: "static", URL: "http://other:1", Models: []string{"m"}},
	}
	got := names(d.expand(context.Background(), specs))
	want := []string{
		"vllm/10.0.0.1=http://10.0.0.1:8000",
		"vllm/10.0.0.2=http://10.0.0.2:8000",
		"vllm/fd00::5=http://[fd00::5]:8000",
		"static=http://other:1",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	// A failed lookup keeps the last answer.
	delete(answers, "vllm.ns.svc")
	if got := names(d.expand(context.Background(), specs)); len(got) != 4 {
		t.Fatalf("after a DNS failure: %v", got)
	}
}

func TestExpandKeepsTheHostnameUntilDNSAnswers(t *testing.T) {
	d := newDiscoverer()
	fakeDNS(d, nil)
	spec := config.Backend{Name: "vllm", URL: "http://vllm:8000", Models: []string{"m"}, Discover: "dns"}
	got := d.expand(context.Background(), []config.Backend{spec})
	if len(got) != 1 || got[0].URL != spec.URL {
		t.Fatalf("got %v", names(got))
	}
}

func TestRediscoverSwapsThePoolWhenAddressesChange(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer up.Close()
	u, _ := url.Parse(up.URL)

	a := testApp(t)
	cfg := *a.cfg.Load()
	cfg.Backends = []config.Backend{{Name: "svc", URL: "http://svc.test:" + u.Port(), Models: []string{"m"}, Discover: "dns"}}
	cfg.HealthCheckPath, cfg.HealthCheckInterval, cfg.HealthCheckTimeout = "/", config.Duration(time.Hour), config.Duration(time.Second)
	a.cfg.Store(&cfg)
	answers := map[string][]string{"svc.test": {"127.0.0.1"}}
	fakeDNS(a.disc, answers)
	stop := context.CancelFunc(func() {})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	a.rediscover(ctx, &stop)
	defer func() { stop() }()
	snap := a.h.CurrentPool().Snapshot()
	if len(snap) != 1 || snap[0].Name != "svc/127.0.0.1" || !snap[0].Healthy {
		t.Fatalf("after first lookup: %+v", snap)
	}
	before := a.h.CurrentPool()
	a.rediscover(ctx, &stop)
	if a.h.CurrentPool() != before {
		t.Fatal("unchanged DNS answer rebuilt the pool")
	}

	answers["svc.test"] = []string{"127.0.0.1", "::1"}
	a.rediscover(ctx, &stop)
	if snap := a.h.CurrentPool().Snapshot(); len(snap) != 2 {
		t.Fatalf("after a new address: %+v", snap)
	}
}
