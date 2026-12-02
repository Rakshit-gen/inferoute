package usage

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Rakshit-gen/inferoute/internal/metrics"
)

// redisRetryAfter is how often an unreachable Redis is tried again.
const redisRetryAfter = time.Second

// DefaultRedisTimeout bounds each Redis call.
const DefaultRedisTimeout = 250 * time.Millisecond

// RedisOptions parses addr, either host:port or a redis:// or rediss:// URL,
// into client options with timeout applied to every call. field names the
// config field in errors.
func RedisOptions(addr, field string, timeout time.Duration) (*redis.Options, error) {
	opts := &redis.Options{Addr: addr}
	if strings.Contains(addr, "://") {
		var err error
		if opts, err = redis.ParseURL(addr); err != nil {
			// The parser's error can quote the URL, which holds the password.
			return nil, errors.New(field + " is not a valid redis URL")
		}
	}
	if timeout <= 0 {
		timeout = DefaultRedisTimeout
	}
	opts.DialTimeout, opts.ReadTimeout, opts.WriteTimeout = timeout, timeout, timeout
	opts.MaxRetries = -1  // the fallback is the retry
	opts.MinIdleConns = 2 // a cold dial is what usually blows the timeout
	return opts, nil
}

// Outage remembers whether Redis is reachable for one component. After a
// failed call nothing uses Redis until a single background probe succeeds,
// so requests do not each wait out a timeout to learn what is already known.
type Outage struct {
	component string
	probe     func(context.Context) error
	down      atomic.Bool
}

// NewOutage returns an Outage whose probe must succeed for Redis to be used
// again after a failure. component labels the metric and the log lines.
func NewOutage(component string, probe func(context.Context) error) *Outage {
	metrics.RedisFallback.WithLabelValues(component).Set(0)
	return &Outage{component: component, probe: probe}
}

// Down reports whether Redis should be left alone for now.
func (o *Outage) Down() bool { return o.down.Load() }

// Failed records a failed call and starts probing.
func (o *Outage) Failed(err error) {
	if o.down.Swap(true) {
		return
	}
	log.Printf("inferoute: redis %s unavailable: %v", o.component, err)
	metrics.RedisFallback.WithLabelValues(o.component).Set(1)
	go func() {
		for {
			time.Sleep(redisRetryAfter)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := o.probe(ctx)
			cancel()
			if err != nil {
				continue
			}
			metrics.RedisFallback.WithLabelValues(o.component).Set(0)
			log.Printf("inferoute: redis %s recovered", o.component)
			o.down.Store(false)
			// Once more, now that callers use Redis again: work a caller
			// put aside after the probe above looked has no one else to
			// deliver it.
			ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
			err = o.probe(ctx)
			cancel()
			if err != nil {
				o.Failed(err)
			}
			return
		}
	}()
}
