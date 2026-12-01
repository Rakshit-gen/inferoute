// Package admission limits how many requests the gateway handles at once
// and queues the rest instead of refusing them outright.
//
// When every slot is taken a request waits, up to a queue size and a wait
// limit. A freed slot goes to the highest priority waiting, and within one
// priority callers take turns, so a caller with hundreds of queued requests
// cannot starve one with a single request. A full queue makes room for a
// higher-priority arrival by shedding the newest of its lowest-priority
// waiters.
package admission

import (
	"context"
	"errors"
	"sync"
	"time"
)

var (
	// ErrFull means the queue had no room.
	ErrFull = errors.New("admission queue is full")
	// ErrTimeout means the request waited the whole limit without a slot.
	ErrTimeout = errors.New("timed out waiting for a slot")
	// ErrShed means a higher-priority request took this one's queue place.
	ErrShed = errors.New("shed for a higher-priority request")
)

// Queue hands out a fixed number of slots.
type Queue struct {
	slots   int
	size    int
	maxWait time.Duration

	mu      sync.Mutex
	used    int
	waiting int
	levels  map[int]*level
}

type level struct {
	callers map[string][]*waiter
	turn    []string // callers with waiters, in the order they get slots
}

type waiter struct {
	caller   string
	priority int
	ready    chan error // receives nil when granted, or ErrShed
	done     bool       // granted or shed; guarded by Queue.mu
}

// New returns a queue with slots concurrent slots, room for size waiters,
// each waiting at most maxWait. size 0 refuses at once when slots are full.
func New(slots, size int, maxWait time.Duration) *Queue {
	return &Queue{slots: slots, size: size, maxWait: maxWait, levels: map[int]*level{}}
}

// Waiting is how many requests are queued.
func (q *Queue) Waiting() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.waiting
}

// Acquire takes a slot for caller, waiting if none is free. On success
// call release exactly once when the request is done.
func (q *Queue) Acquire(ctx context.Context, caller string, priority int) (release func(), err error) {
	q.mu.Lock()
	if q.used < q.slots && q.waiting == 0 {
		q.used++
		q.mu.Unlock()
		return q.release, nil
	}
	if q.waiting >= q.size && !q.shedBelow(priority) {
		q.mu.Unlock()
		return nil, ErrFull
	}
	w := &waiter{caller: caller, priority: priority, ready: make(chan error, 1)}
	q.push(w)
	q.mu.Unlock()

	timer := time.NewTimer(q.maxWait)
	defer timer.Stop()
	select {
	case err := <-w.ready:
		if err != nil {
			return nil, err
		}
		return q.release, nil
	case <-timer.C:
		err = ErrTimeout
	case <-ctx.Done():
		err = ctx.Err()
	}
	q.mu.Lock()
	if !w.done {
		q.remove(w)
		q.mu.Unlock()
		return nil, err
	}
	q.mu.Unlock()
	// Granted or shed in the same instant: a granted slot is used.
	if shed := <-w.ready; shed != nil {
		return nil, shed
	}
	return q.release, nil
}

// release frees a slot, handing it straight to the next waiter if any.
func (q *Queue) release() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if w := q.next(); w != nil {
		w.done = true
		w.ready <- nil
		return
	}
	q.used--
}

func (q *Queue) push(w *waiter) {
	l := q.levels[w.priority]
	if l == nil {
		l = &level{callers: map[string][]*waiter{}}
		q.levels[w.priority] = l
	}
	if len(l.callers[w.caller]) == 0 {
		l.turn = append(l.turn, w.caller)
	}
	l.callers[w.caller] = append(l.callers[w.caller], w)
	q.waiting++
}

// next pops the waiter that gets the next slot: highest priority, then
// the caller whose turn it is, oldest request first.
func (q *Queue) next() *waiter {
	l, _ := q.extreme(true)
	if l == nil {
		return nil
	}
	caller := l.turn[0]
	w := l.callers[caller][0]
	q.drop(l, w.priority, caller, 0)
	if len(l.callers[caller]) > 0 {
		l.turn = append(l.turn[1:], caller) // back of the line for its next one
	}
	return w
}

// shedBelow sheds the newest waiter of the lowest priority if that is
// below priority, reporting whether it made room.
func (q *Queue) shedBelow(priority int) bool {
	l, p := q.extreme(false)
	if l == nil || p >= priority {
		return false
	}
	// The caller with the most waiting gives up its newest.
	var caller string
	for c, ws := range l.callers {
		if len(ws) > len(l.callers[caller]) {
			caller = c
		}
	}
	ws := l.callers[caller]
	w := ws[len(ws)-1]
	q.remove(w)
	w.done = true
	w.ready <- ErrShed
	return true
}

// extreme returns the highest (or lowest) priority level with waiters.
func (q *Queue) extreme(highest bool) (*level, int) {
	var best *level
	var bp int
	for p, l := range q.levels {
		if best == nil || (highest && p > bp) || (!highest && p < bp) {
			best, bp = l, p
		}
	}
	return best, bp
}

func (q *Queue) remove(w *waiter) {
	l := q.levels[w.priority]
	for i, x := range l.callers[w.caller] {
		if x == w {
			q.drop(l, w.priority, w.caller, i)
			return
		}
	}
}

// drop removes the i'th waiter of caller. A caller left with no waiters
// leaves the rotation; one that still has some keeps its place.
func (q *Queue) drop(l *level, priority int, caller string, i int) {
	ws := append(l.callers[caller][:i], l.callers[caller][i+1:]...)
	if len(ws) > 0 {
		l.callers[caller] = ws
	} else {
		delete(l.callers, caller)
		for j, c := range l.turn {
			if c == caller {
				l.turn = append(l.turn[:j], l.turn[j+1:]...)
				break
			}
		}
	}
	if len(l.callers) == 0 {
		delete(q.levels, priority)
	}
	q.waiting--
}
