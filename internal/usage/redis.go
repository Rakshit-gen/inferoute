package usage

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Redis is a Budget shared by every gateway instance pointed at the same
// Redis. While Redis is unreachable it either refuses requests (FailClosed)
// or counts per instance, starting from the last shared count it saw, and
// writes what it counted back into Redis once that recovers.
//
// A call that times out may or may not have run, so every reservation has an
// id and Redis keeps the open ones in a hash next to the count. Reserving
// the same id twice, or settling it twice, changes nothing the second time,
// which makes it safe to repeat any call whose answer was lost.
//
// A gateway that dies leaves its open reservations charged until the window
// ends: what those requests really used is unknown, and the reservation is
// the most it could have been.
type Redis struct {
	rdb     *redis.Client
	window  time.Duration
	timeout time.Duration
	// FailClosed refuses requests while Redis is unreachable instead of
	// falling back to per-instance counting.
	FailClosed bool

	local  *Local // last known shared counts, and the count during an outage
	outage *Outage

	flushMu sync.Mutex // one flush at a time

	mu sync.Mutex
	// ops are calls Redis has not confirmed, by reservation id.
	ops map[string]op
	// totals are tokens, per count key, of requests that started and ended
	// while Redis was down. It never heard of them, so they need no ids of
	// their own, and a long outage costs one entry per caller.
	totals map[string]int64
}

// op is what Redis still has to be told about one reservation.
type op struct {
	count   string // the count key it is charged to
	amount  int64
	settled bool
	used    int64 // with settled
	// tried means Redis may have seen it already.
	tried bool
	// reserved means Redis confirmed the reservation, so only the settling
	// is in doubt.
	reserved bool
}

// NewRedis connects to addr, either host:port or a redis:// or rediss:// URL.
func NewRedis(addr string, window, timeout time.Duration) (*Redis, error) {
	opts, err := RedisOptions(addr, "usage.redis_addr", timeout)
	if err != nil {
		return nil, err
	}
	r := &Redis{
		rdb: redis.NewClient(opts), window: window, timeout: opts.ReadTimeout,
		local: NewLocal(window), ops: map[string]op{}, totals: map[string]int64{},
	}
	r.outage = NewOutage("usage", func(ctx context.Context) error {
		if err := r.rdb.Ping(ctx).Err(); err != nil {
			return err
		}
		return r.Flush(ctx)
	})
	return r, nil
}

func (r *Redis) key(key string, window int64) string {
	return "inferoute:tokens:" + key + ":" + strconv.FormatInt(window, 10)
}

// ttl outlives the window, so a request that straddles a reset still finds
// its count.
func (r *Redis) ttl() int64 { return max(int64(2*r.window/time.Second), 1) }

// keysFor are the count and the hash of open reservations beside it.
func keysFor(count string) []string { return []string{count, count + ":open"} }

// reserveScript charges ARGV[2] tokens for reservation ARGV[1] unless the
// count has reached the limit ARGV[3] (0 means none) or the reservation is
// known already. It returns whether it was admitted, and the count.
var reserveScript = redis.NewScript(`
local used = tonumber(redis.call('GET', KEYS[1]) or '0')
local limit = tonumber(ARGV[3])
if limit > 0 and used >= limit then return {0, used} end
if redis.call('HSETNX', KEYS[2], ARGV[1], ARGV[2]) == 1 then
  used = redis.call('INCRBY', KEYS[1], ARGV[2])
end
redis.call('EXPIRE', KEYS[1], ARGV[4])
redis.call('EXPIRE', KEYS[2], ARGV[4])
return {1, used}
`)

// settleScript replaces reservation ARGV[1]'s charge with ARGV[2] tokens and
// returns the count. A settled reservation is removed, or with ARGV[4] left
// marked, so that a late copy of any earlier call finds it done. One that is
// missing was lost by Redis (and is charged in full) or, when ARGV[5] says
// this is a repeat, was settled by the first try.
var settleScript = redis.NewScript(`
local open = redis.call('HGET', KEYS[2], ARGV[1])
if open == 's' or (not open and ARGV[5] == '1') then
  return tonumber(redis.call('GET', KEYS[1]) or '0')
end
local used = redis.call('INCRBY', KEYS[1], string.format('%.0f', tonumber(ARGV[2]) - tonumber(open or '0')))
if ARGV[4] == '1' then
  redis.call('HSET', KEYS[2], ARGV[1], 's')
  redis.call('EXPIRE', KEYS[2], ARGV[3])
else
  redis.call('HDEL', KEYS[2], ARGV[1])
end
redis.call('EXPIRE', KEYS[1], ARGV[3])
return used
`)

func (r *Redis) Reserve(key string, n, limit int64) (Reservation, bool, error) {
	if limit <= 0 {
		return Reservation{}, false, nil
	}
	w := windowOf(time.Now(), r.window)
	res := Reservation{key: key, window: w, amount: clamp(n, limit), id: strconv.FormatUint(rand.Uint64(), 36)}
	count := r.key(key, w)
	tried := false
	if !r.outage.Down() {
		tried = true
		ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
		defer cancel()
		got, err := reserveScript.Run(ctx, r.rdb, keysFor(count), res.id, res.amount, limit, r.ttl()).Int64Slice()
		if err == nil && len(got) == 2 {
			r.local.set(key, w, got[1])
			return res, got[0] == 1, nil
		}
		r.outage.Failed(err)
	}
	ok := false
	if !r.FailClosed {
		_, ok, _ = r.local.Reserve(key, res.amount, limit)
	}
	res.replayed = true
	switch {
	case ok:
		r.remember(res.id, op{count: count, amount: res.amount, tried: tried})
	case tried: // refused, but Redis may have charged it
		r.remember(res.id, op{count: count, amount: res.amount, tried: true, settled: true})
	}
	if r.FailClosed {
		return Reservation{}, false, ErrUnavailable
	}
	return res, ok, nil
}

func (r *Redis) Settle(res Reservation, used int64) {
	used = clamp(used, maxCharge)
	count := r.key(res.key, res.window)
	r.mu.Lock()
	if o, ok := r.ops[res.id]; ok {
		// Redis has not confirmed the reservation yet, so this goes after it.
		if o.tried {
			o.settled, o.used = true, used
			r.ops[res.id] = o
		} else {
			delete(r.ops, res.id)
			if used != 0 {
				r.totals[count] += used
			}
		}
		r.mu.Unlock()
		r.local.add(res.key, res.window, used-res.amount)
		r.deliver()
		return
	}
	r.mu.Unlock()

	o := op{count: count, amount: res.amount, settled: true, used: used, reserved: true}
	if !r.outage.Down() {
		ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
		defer cancel()
		total, err := settleScript.Run(ctx, r.rdb, keysFor(count), res.id, used, r.ttl(), flag(res.replayed), 0).Int64()
		if err == nil {
			r.local.set(res.key, res.window, total)
			return
		}
		o.tried = true
		r.outage.Failed(err)
	}
	r.local.add(res.key, res.window, used-res.amount)
	r.remember(res.id, o)
}

func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (r *Redis) remember(id string, o op) {
	r.mu.Lock()
	r.ops[id] = o
	r.mu.Unlock()
	r.deliver()
}

// deliver flushes in the background when Redis is up. During an outage the
// probe flushes instead.
func (r *Redis) deliver() {
	if r.outage.Down() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := r.Flush(ctx); err != nil {
			r.outage.Failed(err)
		}
	}()
}

// flushBatch is how many ops go to Redis in one round trip.
const flushBatch = 500

// Flush tells Redis everything it has not confirmed. What fails is kept for
// the next flush.
func (r *Redis) Flush(ctx context.Context) error {
	r.flushMu.Lock()
	defer r.flushMu.Unlock()

	r.mu.Lock()
	for count, used := range r.totals {
		r.ops[strconv.FormatUint(rand.Uint64(), 36)] = op{count: count, settled: true, used: used}
	}
	clear(r.totals)
	ids := make([]string, 0, len(r.ops))
	for id := range r.ops {
		ids = append(ids, id)
	}
	r.mu.Unlock()

	for len(ids) > 0 {
		batch := ids[:min(flushBatch, len(ids))]
		ids = ids[len(batch):]
		if err := r.flushSome(ctx, batch); err != nil {
			return err
		}
	}
	return nil
}

func (r *Redis) flushSome(ctx context.Context, ids []string) error {
	pipe := r.rdb.Pipeline()
	sent := make([]op, len(ids))
	cmds := make([]*redis.Cmd, len(ids))
	r.mu.Lock()
	for i, id := range ids {
		o, ok := r.ops[id]
		if !ok {
			continue // settled without Redis since the list was made
		}
		sent[i] = o
		if o.settled {
			repeat := flag(o.reserved && o.tried)
			cmds[i] = settleScript.Eval(ctx, pipe, keysFor(o.count), id, o.used, r.ttl(), 1, repeat)
		} else {
			cmds[i] = reserveScript.Eval(ctx, pipe, keysFor(o.count), id, o.amount, 0, r.ttl())
		}
		o.tried = true
		r.ops[id] = o
	}
	r.mu.Unlock()
	if pipe.Len() == 0 {
		return nil
	}
	_, err := pipe.Exec(ctx)

	r.mu.Lock()
	defer r.mu.Unlock()
	for i, id := range ids {
		if cmds[i] == nil || cmds[i].Err() != nil {
			continue
		}
		if o := r.ops[id]; o.settled && !sent[i].settled {
			// Settled while its reservation was on the way: deliver that next.
			o.tried, o.reserved = false, true
			r.ops[id] = o
			continue
		}
		delete(r.ops, id)
	}
	if err != nil {
		log.Printf("inferoute: writing back tokens counted during the redis outage: %v", err)
	}
	return err
}

func (r *Redis) Used(key string) int64 {
	if !r.outage.Down() {
		ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
		defer cancel()
		n, err := r.rdb.Get(ctx, r.key(key, windowOf(time.Now(), r.window))).Int64()
		if err == nil || errors.Is(err, redis.Nil) {
			return n
		}
		r.outage.Failed(err)
	}
	return r.local.Used(key)
}

func (r *Redis) Resets() time.Time { return windowEnd(time.Now(), r.window) }
