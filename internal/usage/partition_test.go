package usage

import (
	"context"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// Link faults, as seen by a gateway talking to Redis through a faultyLink.
const (
	linkUp   = iota
	linkDown // connections are refused or cut
	linkMute // commands reach Redis and run, but the replies are lost
)

// faultyLink forwards TCP to a real Redis and can fail the way networks do.
type faultyLink struct {
	addr string
	mode atomic.Int32
	mu   sync.Mutex
	open map[net.Conn]bool
}

func newFaultyLink(t *testing.T) *faultyLink {
	t.Helper()
	if !redisUp(t) {
		t.Skip("no redis")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &faultyLink{addr: ln.Addr().String(), open: map[net.Conn]bool{}}
	t.Cleanup(func() { ln.Close(); l.cut() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go l.serve(c)
		}
	}()
	return l
}

func (l *faultyLink) serve(client net.Conn) {
	defer client.Close()
	if l.mode.Load() == linkDown {
		return
	}
	server, err := net.Dial("tcp", "localhost:6379")
	if err != nil {
		return
	}
	defer server.Close()
	l.mu.Lock()
	l.open[client] = true
	l.mu.Unlock()
	defer func() { l.mu.Lock(); delete(l.open, client); l.mu.Unlock() }()
	go func() { io.Copy(server, client); server.Close() }()
	buf := make([]byte, 32<<10)
	for {
		n, err := server.Read(buf)
		if n > 0 && l.mode.Load() == linkUp {
			if _, err := client.Write(buf[:n]); err != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (l *faultyLink) cut() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for c := range l.open {
		c.Close()
	}
}

func (l *faultyLink) set(mode int32) {
	l.mode.Store(mode)
	if mode == linkDown {
		l.cut()
	}
}

func replica(t *testing.T, addr string) *Redis {
	t.Helper()
	r, err := NewRedis(addr, time.Hour, 60*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func uniqueKey(name string) string { return fmt.Sprintf("%s-%d", name, rand.Uint64()) }

// truth reads a caller's count straight from Redis.
func truth(t *testing.T, r *Redis, key string) int64 {
	t.Helper()
	rdb := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	defer rdb.Close()
	n, err := rdb.Get(context.Background(), r.key(key, windowOf(time.Now(), r.window))).Int64()
	if err != nil && err != redis.Nil {
		t.Fatal(err)
	}
	return n
}

// settlesAt waits for Redis to hold want for key, poking r so recovery runs.
func settlesAt(t *testing.T, r *Redis, key string, want int64) {
	t.Helper()
	var got int64
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		r.Used("poke")
		if got = truth(t, r, key); got == want {
			// It must also stay there: a late replay would move it.
			time.Sleep(1200 * time.Millisecond)
			r.Used("poke")
			time.Sleep(100 * time.Millisecond)
			if got = truth(t, r, key); got == want {
				return
			}
		}
	}
	t.Fatalf("redis settled at %d for a caller that used %d", got, want)
}

// A reservation Redis applied but whose reply was lost must not be charged a
// second time when the outage is written back.
func TestLostReserveReplyIsNotChargedTwice(t *testing.T) {
	l := newFaultyLink(t)
	r, key := replica(t, l.addr), uniqueKey("lost-reserve")
	r.Used(key) // connect
	l.set(linkMute)
	res, ok, err := r.Reserve(key, 1000, 1<<40)
	if !ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	l.set(linkUp)
	r.Settle(res, 40)
	settlesAt(t, r, key, 40)
}

func TestLostSettleReplyIsNotAppliedTwice(t *testing.T) {
	l := newFaultyLink(t)
	r, key := replica(t, l.addr), uniqueKey("lost-settle")
	res, _, _ := r.Reserve(key, 1000, 1<<40)
	l.set(linkMute)
	r.Settle(res, 1700)
	l.set(linkUp)
	settlesAt(t, r, key, 1700)
}

// Failing closed, the caller got a 503, so a charge Redis applied anyway has
// to be taken back.
func TestFailClosedRefusalIsNotCharged(t *testing.T) {
	l := newFaultyLink(t)
	r, key := replica(t, l.addr), uniqueKey("fail-closed")
	r.FailClosed = true
	r.Used(key)
	l.set(linkMute)
	if _, ok, err := r.Reserve(key, 5000, 1<<40); ok || err == nil {
		t.Fatalf("ok=%v err=%v, want a refusal", ok, err)
	}
	l.set(linkUp)
	settlesAt(t, r, key, 0)
}

// Redis losing its data between Reserve and Settle (a restart without
// persistence, a failover to a lagging replica) must not leave the caller
// with a negative count, which is free budget.
func TestSettleAfterRedisLostTheReservation(t *testing.T) {
	if !redisUp(t) {
		t.Skip("no redis")
	}
	r, key := replica(t, "localhost:6379"), uniqueKey("data-loss")
	res, _, _ := r.Reserve(key, 1000, 1<<40)
	ctx := context.Background()
	for _, k := range r.rdb.Keys(ctx, "inferoute:tokens:"+key+"*").Val() {
		r.rdb.Del(ctx, k)
	}
	r.Settle(res, 40)
	if got := truth(t, r, key); got != 40 {
		t.Fatalf("redis has %d after settling 40 tokens, want 40", got)
	}
}

// A caller that has used up its shared budget must not get a fresh one on
// every replica because Redis went away.
func TestOutageDoesNotHandOutAFreshBudget(t *testing.T) {
	l := newFaultyLink(t)
	r, key := replica(t, l.addr), uniqueKey("fresh")
	res, _, _ := r.Reserve(key, 900, 1000)
	r.Settle(res, 1000)
	if _, ok, _ := r.Reserve(key, 1, 1000); ok {
		t.Fatal("budget is spent; the request should be refused")
	}
	l.set(linkDown)
	if _, ok, _ := r.Reserve(key, 1, 1000); ok {
		t.Fatal("a spent budget was handed out again because redis is down")
	}
}

// One caller asking for an absurd max_tokens must not push the shared
// counter into an integer overflow, which redis answers with an error that
// looks like an outage to every other caller.
func TestHugeReservationDoesNotTakeRedisDown(t *testing.T) {
	for name, b := range budgets(t) {
		t.Run(name, func(t *testing.T) {
			key := uniqueKey("huge")
			b.Reserve(key, 1, 1000)
			b.Reserve(key, math.MaxInt64, 1000)
			b.Reserve(key, math.MaxInt64, 1000)
			if got := b.Used(key); got < 0 || got > 2000 {
				t.Fatalf("count is %d after huge reservations against a budget of 1000", got)
			}
			if r, ok := b.(*Redis); ok && r.outage.Down() {
				t.Fatal("a huge reservation made the gateway think redis is down")
			}
		})
	}
}

// Property: whatever the network does, once it heals Redis holds exactly
// what the requests used, across several replicas.
func TestReplicasConvergeAfterFaults(t *testing.T) {
	const replicas, workers, callers = 3, 8, 4
	keys := make([]string, callers)
	want := make([]atomic.Int64, callers)
	for i := range keys {
		keys[i] = uniqueKey("converge")
	}
	links := make([]*faultyLink, replicas)
	rs := make([]*Redis, replicas)
	for i := range rs {
		links[i] = newFaultyLink(t)
		rs[i] = replica(t, links[i].addr)
	}
	stop := make(chan struct{})
	var chaos, load sync.WaitGroup
	for i := range links {
		chaos.Go(func() {
			for {
				select {
				case <-stop:
					links[i].set(linkUp)
					return
				case <-time.After(time.Duration(50+rand.IntN(400)) * time.Millisecond):
					links[i].set([]int32{linkUp, linkUp, linkDown, linkMute}[rand.IntN(4)])
				}
			}
		})
	}
	end := time.Now().Add(5 * time.Second)
	for i := range rs {
		for range workers {
			load.Go(func() {
				for time.Now().Before(end) {
					c := rand.IntN(callers)
					res, ok, err := rs[i].Reserve(keys[c], int64(rand.IntN(2000)), 1<<40)
					if !ok || err != nil {
						t.Errorf("ok=%v err=%v", ok, err)
						return
					}
					time.Sleep(time.Duration(rand.IntN(30)) * time.Millisecond)
					used := int64(rand.IntN(2000))
					rs[i].Settle(res, used)
					want[c].Add(used)
				}
			})
		}
	}
	load.Wait()
	close(stop)
	chaos.Wait()
	for deadline := time.Now().Add(8 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		off := ""
		for c := range keys {
			for _, r := range rs {
				r.Used(keys[c])
			}
			if got := truth(t, rs[0], keys[c]); got != want[c].Load() {
				off += fmt.Sprintf(" caller %d: redis %d, used %d;", c, got, want[c].Load())
			}
		}
		if off == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("counts never converged:%s", off)
		}
	}
}

// A gateway that dies mid-request leaves its reservation charged: what the
// request used is unknown, and handing the budget back would let a crash
// loop spend without limit.
func TestCrashedReplicaLeavesItsReservationCharged(t *testing.T) {
	if !redisUp(t) {
		t.Skip("no redis")
	}
	crashed, survivor, key := replica(t, "localhost:6379"), replica(t, "localhost:6379"), uniqueKey("crash")
	crashed.Reserve(key, 600, 1000)
	crashed.rdb.Close()
	if got := survivor.Used(key); got != 600 {
		t.Fatalf("survivor sees %d, want the 600 that were reserved", got)
	}
	res, ok, _ := survivor.Reserve(key, 600, 1000)
	survivor.Settle(res, 400)
	if _, again, _ := survivor.Reserve(key, 1, 1000); !ok || again {
		t.Fatalf("admitted %v then %v, want the last 400 tokens and no more", ok, again)
	}
}
