package main

import (
	"context"
	"log"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/config"
)

// discoverer expands backends with "discover": "dns" into one backend per
// address their host resolves to, such as the pods behind a Kubernetes
// headless Service. It is used from one goroutine at a time.
type discoverer struct {
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	last   map[string][]netip.Addr // per backend name: the last good answer
}

func newDiscoverer() *discoverer {
	return &discoverer{
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		last: map[string][]netip.Addr{},
	}
}

// expand returns specs with every DNS-discovered backend replaced by one
// per address, named "name/address". A lookup that fails or finds nothing
// keeps the previous answer, so a DNS blip does not empty the pool; with
// no previous answer the backend is kept as written and its host resolves
// when dialled.
func (d *discoverer) expand(ctx context.Context, specs []config.Backend) []config.Backend {
	out := make([]config.Backend, 0, len(specs))
	for _, s := range specs {
		if s.Discover != "dns" {
			out = append(out, s)
			continue
		}
		u, err := url.Parse(s.URL)
		if err != nil {
			out = append(out, s) // validated at load; unreachable
			continue
		}
		lctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		addrs, err := d.lookup(lctx, u.Hostname())
		cancel()
		if err == nil && len(addrs) > 0 {
			for i := range addrs {
				addrs[i] = addrs[i].Unmap()
			}
			slices.SortFunc(addrs, netip.Addr.Compare)
			d.last[s.Name] = slices.Compact(addrs)
		} else if d.last[s.Name] == nil {
			log.Printf("inferouted: backend %s: DNS lookup of %s found nothing yet (%v)", s.Name, u.Hostname(), err)
		}
		addrs = d.last[s.Name]
		if len(addrs) == 0 {
			out = append(out, s)
			continue
		}
		port := u.Port()
		if port == "" {
			port = "80"
		}
		for _, a := range addrs {
			b, v := s, *u
			v.Host = net.JoinHostPort(a.String(), port)
			b.Name, b.URL = s.Name+"/"+a.String(), v.String()
			out = append(out, b)
		}
	}
	return out
}

// rediscover re-resolves the running config's backends and swaps in a new
// pool when the set of addresses changed.
func (a *app) rediscover(ctx context.Context, stopHealth *context.CancelFunc) {
	cfg := a.cfg.Load()
	if !slices.ContainsFunc(cfg.Backends, func(b config.Backend) bool { return b.Discover == "dns" }) {
		return
	}
	specs := a.disc.expand(ctx, cfg.Backends)
	if slices.EqualFunc(specs, a.specs, func(x, y config.Backend) bool { return x.Name == y.Name && x.URL == y.URL }) {
		return
	}
	if err := a.swapPool(ctx, cfg, specs, stopHealth); err != nil {
		log.Printf("inferouted: applying DNS changes: %v", err)
		return
	}
	log.Printf("inferouted: DNS discovery now has %d backend(s)", len(specs))
}
