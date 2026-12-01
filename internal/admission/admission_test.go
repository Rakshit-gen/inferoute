package admission

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// queued starts an Acquire for caller in the background and waits until it
// is in the queue. The result arrives on the returned channel.
func queued(t *testing.T, q *Queue, hold chan struct{}, caller string, priority int) <-chan error {
	t.Helper()
	before := q.Waiting()
	got := make(chan error, 1)
	go func() {
		release, err := q.Acquire(context.Background(), caller, priority)
		if err == nil {
			defer release()
		}
		got <- err
		if err == nil {
			<-hold
		}
	}()
	for q.Waiting() == before {
		time.Sleep(time.Millisecond)
	}
	return got
}

func TestFreeSlotIsTakenAtOnce(t *testing.T) {
	q := New(2, 0, time.Second)
	r1, err1 := q.Acquire(context.Background(), "a", 0)
	r2, err2 := q.Acquire(context.Background(), "a", 0)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if _, err := q.Acquire(context.Background(), "a", 0); !errors.Is(err, ErrFull) {
		t.Fatalf("third with no queue: %v, want ErrFull", err)
	}
	r1()
	if r, err := q.Acquire(context.Background(), "a", 0); err != nil {
		t.Fatal(err)
	} else {
		r()
	}
	r2()
}

// order runs the waiters the queue picks one at a time and records who got
// each slot.
func order(t *testing.T, hold chan struct{}, release func(), waiters map[string]<-chan error, n int) []string {
	t.Helper()
	var got []string
	for range n {
		release()
		deadline := time.After(time.Second)
	find:
		for {
			for name, ch := range waiters {
				select {
				case err := <-ch:
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					got = append(got, name)
					delete(waiters, name)
					break find
				default:
				}
			}
			select {
			case <-deadline:
				t.Fatal("no waiter got the slot")
			default:
				time.Sleep(time.Millisecond)
			}
		}
		// The winner holds the slot until the next round frees it.
		release = func() { hold <- struct{}{} }
	}
	return got
}

func TestCallersTakeTurns(t *testing.T) {
	hold := make(chan struct{})
	q := New(1, 10, time.Second)
	first, _ := q.Acquire(context.Background(), "x", 0)
	waiters := map[string]<-chan error{
		"greedy1": queued(t, q, hold, "greedy", 0),
		"greedy2": queued(t, q, hold, "greedy", 0),
		"greedy3": queued(t, q, hold, "greedy", 0),
		"polite":  queued(t, q, hold, "polite", 0),
	}
	got := order(t, hold, first, waiters, 4)
	if got[0] != "greedy1" || got[1] != "polite" {
		t.Fatalf("order %v: polite should go second, not wait behind all of greedy", got)
	}
	close(hold)
}

func TestHigherPriorityGoesFirst(t *testing.T) {
	hold := make(chan struct{})
	q := New(1, 10, time.Second)
	first, _ := q.Acquire(context.Background(), "x", 0)
	waiters := map[string]<-chan error{
		"low":  queued(t, q, hold, "a", -1),
		"mid":  queued(t, q, hold, "b", 0),
		"high": queued(t, q, hold, "c", 5),
	}
	got := order(t, hold, first, waiters, 3)
	if got[0] != "high" || got[1] != "mid" || got[2] != "low" {
		t.Fatalf("order %v", got)
	}
	close(hold)
}

func TestFullQueueShedsTheLowestPriority(t *testing.T) {
	hold := make(chan struct{})
	q := New(1, 2, time.Second)
	first, _ := q.Acquire(context.Background(), "x", 0)
	low := queued(t, q, hold, "batch", -1)
	queued(t, q, hold, "user", 0)
	if _, err := q.Acquire(context.Background(), "batch", -1); !errors.Is(err, ErrFull) {
		t.Fatalf("no lower priority to shed: %v, want ErrFull", err)
	}
	// The queue stays at 2 while vip replaces batch, so wait on batch.
	high := make(chan error, 1)
	go func() {
		release, err := q.Acquire(context.Background(), "vip", 1)
		if err == nil {
			defer release()
		}
		high <- err
	}()
	if err := <-low; !errors.Is(err, ErrShed) {
		t.Fatalf("lowest waiter: %v, want ErrShed", err)
	}
	if q.Waiting() != 2 {
		t.Fatalf("waiting = %d, want 2", q.Waiting())
	}
	first()
	if err := <-high; err != nil {
		t.Fatal(err)
	}
	close(hold)
}

func TestWaitIsBounded(t *testing.T) {
	q := New(1, 5, 30*time.Millisecond)
	r, _ := q.Acquire(context.Background(), "x", 0)
	start := time.Now()
	if _, err := q.Acquire(context.Background(), "y", 0); !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	if time.Since(start) < 30*time.Millisecond {
		t.Fatal("returned before the wait limit")
	}
	if q.Waiting() != 0 {
		t.Fatal("a timed-out waiter must leave the queue")
	}
	r()
	if r, err := q.Acquire(context.Background(), "y", 0); err != nil {
		t.Fatal("slot leaked:", err)
	} else {
		r()
	}
}

func TestCancelledWaiterLeavesAndOthersStillRun(t *testing.T) {
	hold := make(chan struct{})
	q := New(1, 5, time.Second)
	first, _ := q.Acquire(context.Background(), "x", 0)
	ctx, cancel := context.WithCancel(context.Background())
	gone := make(chan error, 1)
	go func() {
		_, err := q.Acquire(ctx, "same", 0)
		gone <- err
	}()
	for q.Waiting() == 0 {
		time.Sleep(time.Millisecond)
	}
	later := queued(t, q, hold, "same", 0)
	cancel()
	if err := <-gone; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	first()
	select {
	case err := <-later:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("the caller's other waiter was orphaned when its oldest left")
	}
	close(hold)
}

func TestSlotsAreNeverOverGranted(t *testing.T) {
	const slots = 4
	q := New(slots, 1000, 5*time.Second)
	var mu sync.Mutex
	inUse, peak := 0, 0
	var wg sync.WaitGroup
	for i := range 400 {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(i%7)*time.Millisecond+time.Millisecond)
			defer cancel()
			release, err := q.Acquire(ctx, string(rune('a'+i%5)), i%3)
			if err != nil {
				return
			}
			mu.Lock()
			inUse++
			peak = max(peak, inUse)
			mu.Unlock()
			time.Sleep(100 * time.Microsecond)
			mu.Lock()
			inUse--
			mu.Unlock()
			release()
		})
	}
	wg.Wait()
	if peak > slots {
		t.Fatalf("peak %d in use, slots %d", peak, slots)
	}
	if q.Waiting() != 0 || q.used != 0 {
		t.Fatalf("left behind: waiting %d, used %d", q.Waiting(), q.used)
	}
}
