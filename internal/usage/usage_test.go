package usage

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestMeterReadsJSONBody(t *testing.T) {
	m := NewMeter("application/json")
	body := `{"choices":[{"message":{"content":"hi"}}],` + "\n" + `"usage":{"prompt_tokens":12,"completion_tokens":30,"total_tokens":42}}`
	m.Write([]byte(body[:20]))
	m.Write([]byte(body[20:]))
	got, ok := m.Tokens()
	if !ok || got != (Tokens{12, 30}) {
		t.Fatalf("got %+v %v", got, ok)
	}
}

func TestMeterReadsFinalSSEChunkAcrossWrites(t *testing.T) {
	stream := "data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}],\"usage\":null}\n\n" +
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":3}}\n\n" +
		"data: [DONE]\n\n"
	for _, size := range []int{1, 3, 17, len(stream)} {
		m := NewMeter("text/event-stream; charset=utf-8")
		for i := 0; i < len(stream); i += size {
			m.Write([]byte(stream[i:min(i+size, len(stream))]))
		}
		if got, ok := m.Tokens(); !ok || got != (Tokens{7, 3}) {
			t.Fatalf("write size %d: got %+v %v", size, got, ok)
		}
	}
}

func TestMeterWithoutUsage(t *testing.T) {
	for _, ct := range []string{"application/json", "text/event-stream"} {
		m := NewMeter(ct)
		m.Write([]byte("data: {\"choices\":[],\"usage\":null}\n\n"))
		if _, ok := m.Tokens(); ok {
			t.Fatalf("%s: found usage that was not reported", ct)
		}
	}
}

func TestMeterGivesUpOnOversizedBody(t *testing.T) {
	m := NewMeter("application/json")
	m.Write([]byte(`{"usage":{"prompt_tokens":1,"completion_tokens":1},"pad":"`))
	m.Write([]byte(strings.Repeat("x", maxMetered)))
	m.Write([]byte(`"}`))
	if _, ok := m.Tokens(); ok {
		t.Fatal("oversized body was metered")
	}
	if len(m.buf) != 0 {
		t.Fatal("oversized body is still held")
	}
}

// spend charges n tokens to key as one finished request.
func spend(t *testing.T, b Budget, key string, n int64) {
	t.Helper()
	r, ok, err := b.Reserve(key, 1, 1<<62)
	if !ok || err != nil {
		t.Fatalf("reserve: ok=%v err=%v", ok, err)
	}
	b.Settle(r, n)
}

func TestLocalBudgetCountsPerKeyAndRolls(t *testing.T) {
	b := NewLocal(time.Hour)
	spend(t, b, "a", 10)
	spend(t, b, "a", 5)
	spend(t, b, "b", 1)
	if b.Used("a") != 15 || b.Used("b") != 1 || b.Used("c") != 0 {
		t.Fatalf("used a=%d b=%d c=%d", b.Used("a"), b.Used("b"), b.Used("c"))
	}
	b.current-- // pretend the counts belong to the previous window
	if b.Used("a") != 0 {
		t.Fatal("counts survived into a new window")
	}
	if r := b.Resets(); !r.After(time.Now()) || time.Until(r) > time.Hour {
		t.Fatalf("reset time %v is not within the current hour window", r)
	}
}

// Reservations are checked and taken atomically, so 100 concurrent requests
// overshoot a budget by at most one reservation.
func TestConcurrentReservationsBoundOvershoot(t *testing.T) {
	for name, b := range budgets(t) {
		t.Run(name, func(t *testing.T) {
			key := "overshoot-" + time.Now().Format(time.RFC3339Nano)
			var wg sync.WaitGroup
			var admitted atomic.Int64
			for i := 0; i < 100; i++ {
				wg.Go(func() {
					if _, ok, _ := b.Reserve(key, 1500, 3000); ok {
						admitted.Add(1)
					}
				})
			}
			wg.Wait()
			if n := admitted.Load(); n != 2 {
				t.Fatalf("%d requests admitted against a 3000 budget at 1500 each, want 2", n)
			}
		})
	}
}

func TestSettleReplacesReservation(t *testing.T) {
	for name, b := range budgets(t) {
		t.Run(name, func(t *testing.T) {
			key := "settle-" + time.Now().Format(time.RFC3339Nano)
			r, ok, _ := b.Reserve(key, 1000, 5000)
			if !ok || b.Used(key) != 1000 {
				t.Fatalf("reservation not charged: used %d", b.Used(key))
			}
			b.Settle(r, 40)
			if got := b.Used(key); got != 40 {
				t.Fatalf("used %d after settling at 40", got)
			}
		})
	}
}

// budgets returns a local budget and, when Redis is reachable, a shared one.
func budgets(t *testing.T) map[string]Budget {
	out := map[string]Budget{"local": NewLocal(time.Hour)}
	if redisUp(t) {
		r, err := NewRedis("localhost:6379", time.Hour, 0)
		if err != nil {
			t.Fatal(err)
		}
		out["redis"] = r
	}
	return out
}

func redisUp(t *testing.T) bool {
	rdb := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	defer rdb.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Logf("no redis at localhost:6379, skipping its cases: %v", err)
		return false
	}
	return true
}

func TestRedisBudgetIsShared(t *testing.T) {
	if !redisUp(t) {
		t.Skip("no redis")
	}
	key := "test-" + time.Now().Format(time.RFC3339Nano)
	one, err := NewRedis("localhost:6379", time.Hour, 0)
	if err != nil {
		t.Fatal(err)
	}
	two, _ := NewRedis("redis://localhost:6379", time.Hour, 0)
	spend(t, one, key, 100)
	spend(t, two, key, 20)
	if got := one.Used(key); got != 120 {
		t.Fatalf("instances do not share the count: %d", got)
	}
}

func TestRedisBudgetFallsBackWhenDown(t *testing.T) {
	b, err := NewRedis("localhost:1", time.Hour, 0) // nothing listens there
	if err != nil {
		t.Fatal(err)
	}
	spend(t, b, "k", 9)
	if got := b.Used("k"); got != 9 {
		t.Fatalf("outage lost the count: %d", got)
	}
}

func TestRedisBudgetFailsClosed(t *testing.T) {
	b, _ := NewRedis("localhost:1", time.Hour, 0)
	b.FailClosed = true
	if _, ok, err := b.Reserve("k", 1, 100); ok || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ok=%v err=%v, want refusal with ErrUnavailable", ok, err)
	}
}

// Tokens counted per instance during an outage are written to Redis once it
// is back, so the shared count does not forget them.
func TestRedisOutageCountsAreWrittenBack(t *testing.T) {
	if !redisUp(t) {
		t.Skip("no redis")
	}
	key := "writeback-" + time.Now().Format(time.RFC3339Nano)
	b, _ := NewRedis("localhost:6379", time.Hour, 0)
	b.downUntil.Store(time.Now().Add(time.Hour).UnixNano()) // simulate an outage
	spend(t, b, key, 70)
	b.downUntil.Store(1) // the outage ended a while ago
	if got := b.Used(key); got != 0 {
		t.Fatalf("the first call after recovery reads %d, want the pre-flush 0", got)
	}
	if got := b.Used(key); got != 70 {
		t.Fatalf("after recovery redis has %d, want 70", got)
	}
}

func TestMeterNeverReportsNegativeUsage(t *testing.T) {
	m := NewMeter("application/json")
	m.Write([]byte(`{"usage":{"prompt_tokens":-5000,"completion_tokens":-1}}`))
	if got, ok := m.Tokens(); !ok || got != (Tokens{}) {
		t.Fatalf("got %+v %v, want zeros", got, ok)
	}
}

func TestMeterEstimatesStreamedText(t *testing.T) {
	m := NewMeter("text/event-stream")
	for i := 0; i < 10; i++ {
		m.Write([]byte(`data: {"choices":[{"delta":{"content":"abcdefgh"}}]}` + "\n\n"))
	}
	if got := m.CompletionEstimate(); got != 20 {
		t.Fatalf("estimate %d, want 20 (80 chars / 4)", got)
	}
}

func TestMeterIgnoresUsageInsideStrings(t *testing.T) {
	m := NewMeter("application/json")
	m.Write([]byte(`{"choices":[{"message":{"content":"the \"usage\": field"}}], "usage" : {"prompt_tokens":3,"completion_tokens":4}}`))
	if got, ok := m.Tokens(); !ok || got != (Tokens{3, 4}) {
		t.Fatalf("got %+v %v", got, ok)
	}
	m = NewMeter("application/json")
	m.Write([]byte(`{"choices":[{"message":{"content":"the \"usage\": {\"prompt_tokens\":9}"}}]}`))
	if _, ok := m.Tokens(); ok {
		t.Fatal("usage quoted in content was metered")
	}
}
