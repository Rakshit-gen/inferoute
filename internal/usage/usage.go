// Package usage reads the token counts backends report in OpenAI-compatible
// responses and keeps per-caller token budgets over fixed time windows.
package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Rakshit-gen/inferoute/internal/metrics"
)

// Tokens is what one response consumed.
type Tokens struct {
	Prompt, Completion int64
}

// maxMetered bounds what a Meter holds: a whole non-streaming body, or one
// line of a stream. Larger ones go unmetered.
const maxMetered = 1 << 20

// Meter finds the "usage" object in a response as it passes through. For an
// SSE stream it reads line by line and keeps only the current line, since
// usage arrives in the final chunk; for anything else it keeps the body.
type Meter struct {
	sse      bool
	buf      []byte
	overflow bool // the current line (or body) passed maxMetered
	tokens   Tokens
	found    bool
	// text counts the characters of generated text seen so far, for an
	// estimate when no usage arrives (a stream cut off before its end).
	text int64
}

// NewMeter returns a Meter for a response with the given Content-Type.
func NewMeter(contentType string) *Meter {
	return &Meter{sse: strings.HasPrefix(contentType, "text/event-stream")}
}

func (m *Meter) Write(p []byte) {
	if !m.sse {
		if !m.overflow && len(m.buf)+len(p) <= maxMetered {
			m.buf = append(m.buf, p...)
		} else {
			m.overflow, m.buf = true, nil
		}
		return
	}
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		chunk := p
		if i >= 0 {
			chunk = p[:i]
		}
		if !m.overflow && len(m.buf)+len(chunk) <= maxMetered {
			m.buf = append(m.buf, chunk...)
		} else {
			m.overflow, m.buf = true, m.buf[:0]
		}
		if i < 0 {
			return
		}
		if !m.overflow {
			m.line(m.buf)
		}
		m.buf, m.overflow, p = m.buf[:0], false, p[i+1:]
	}
}

// line handles one SSE line.
func (m *Meter) line(l []byte) {
	data, ok := bytes.CutPrefix(l, []byte("data:"))
	if !ok {
		return
	}
	if bytes.Contains(data, []byte(`"usage"`)) {
		m.parse(data)
	}
	m.countText(data)
}

// generated is the text-bearing part of a chat or completion response or
// chunk.
type generated struct {
	Choices []struct {
		Text    string  `json:"text"`
		Delta   message `json:"delta"`
		Message message `json:"message"`
	} `json:"choices"`
}

type message struct {
	Content   string `json:"content"`
	Reasoning string `json:"reasoning_content"`
	ToolCalls []struct {
		Function struct {
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

func (m *Meter) countText(data []byte) {
	var g generated
	if json.Unmarshal(data, &g) != nil {
		return
	}
	for _, c := range g.Choices {
		m.text += int64(len(c.Text))
		for _, msg := range []message{c.Delta, c.Message} {
			m.text += int64(len(msg.Content) + len(msg.Reasoning))
			for _, t := range msg.ToolCalls {
				m.text += int64(len(t.Function.Arguments))
			}
		}
	}
}

// EstimateTokens guesses tokens from characters, for requests whose real
// usage is unknown. About four characters per token holds for English
// text with common tokenizers; it is an estimate, never a measurement.
func EstimateTokens(chars int64) int64 { return (chars + 3) / 4 }

// CompletionEstimate is EstimateTokens of the generated text seen so far.
func (m *Meter) CompletionEstimate() int64 {
	if !m.sse && !m.overflow && len(m.buf) > 0 {
		m.countText(m.buf)
	}
	return EstimateTokens(m.text)
}

// parse decodes the object after the last "usage" key in b rather than the
// whole document. A quote inside a JSON string is always escaped, so the
// match is a real key; OpenAI-compatible servers put usage last.
func (m *Meter) parse(b []byte) {
	i := bytes.LastIndex(b, []byte(`"usage"`))
	if i < 0 {
		return
	}
	rest := bytes.TrimLeft(b[i+len(`"usage"`):], " \t\r\n")
	rest, ok := bytes.CutPrefix(rest, []byte(":"))
	if !ok {
		return
	}
	var u *struct {
		Prompt     int64 `json:"prompt_tokens"`
		Completion int64 `json:"completion_tokens"`
	}
	if json.NewDecoder(bytes.NewReader(rest)).Decode(&u) == nil && u != nil {
		// A negative count would refund budget; no real usage is negative.
		m.tokens, m.found = Tokens{max(0, u.Prompt), max(0, u.Completion)}, true
	}
}

// Tokens returns the usage the response reported, if it reported any.
func (m *Meter) Tokens() (Tokens, bool) {
	if !m.sse && !m.overflow && len(m.buf) > 0 {
		m.parse(m.buf)
	}
	return m.tokens, m.found
}

// Budget counts the tokens each caller spends in fixed windows aligned to
// the Unix epoch, so every gateway instance agrees on when a window resets.
type Budget interface {
	// Reserve atomically checks that key has not used up limit in the
	// current window and, if so, charges n tokens up front. The request is
	// settled later with Settle. ok is false when the budget is spent; err is
	// set when the budget could not be checked (shared store down and
	// failing closed).
	Reserve(key string, n, limit int64) (r Reservation, ok bool, err error)
	// Settle replaces a reservation's charge with what the request used.
	Settle(r Reservation, used int64)
	// Used returns what key has spent in the current window.
	Used(key string) int64
	// Resets returns when the current window ends.
	Resets() time.Time
}

// Reservation is a charge made before a request runs. It remembers its
// window, so a request that straddles a reset is settled where it was
// charged.
type Reservation struct {
	key    string
	window int64
	amount int64
}

// Amount is the number of tokens reserved.
func (r Reservation) Amount() int64 { return r.amount }

// ErrUnavailable is returned by Reserve when a shared budget cannot be
// reached and the gateway is configured to fail closed.
var ErrUnavailable = errors.New("token budget store unavailable")

func windowOf(t time.Time, window time.Duration) int64 { return t.UnixNano() / int64(window) }

func windowEnd(t time.Time, window time.Duration) time.Time {
	return time.Unix(0, (windowOf(t, window)+1)*int64(window))
}

// Local is a Budget for a single gateway instance.
type Local struct {
	window time.Duration

	mu      sync.Mutex
	current int64 // window index the counts belong to
	used    map[string]int64
}

func NewLocal(window time.Duration) *Local {
	return &Local{window: window, used: map[string]int64{}}
}

// roll forgets the previous window's counts once a new window starts.
func (l *Local) roll() {
	if w := windowOf(time.Now(), l.window); w != l.current {
		l.current, l.used = w, map[string]int64{}
	}
}

func (l *Local) Reserve(key string, n, limit int64) (Reservation, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	if l.used[key] >= limit {
		return Reservation{}, false, nil
	}
	l.used[key] += n
	return Reservation{key: key, window: l.current, amount: n}, true, nil
}

func (l *Local) Settle(r Reservation, used int64) { l.add(r.key, r.window, used-r.amount) }

// add changes key's count in window w, if that window is still current.
func (l *Local) add(key string, w, delta int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	if w == l.current {
		l.used[key] = max(0, l.used[key]+delta)
	}
}

func (l *Local) Used(key string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	return l.used[key]
}

func (l *Local) Resets() time.Time { return windowEnd(time.Now(), l.window) }

// Redis is a Budget shared by every gateway instance pointed at the same
// Redis. While Redis is unreachable it either refuses requests (FailClosed)
// or counts per instance, and writes what it counted back into Redis once
// it recovers.
type Redis struct {
	rdb    *redis.Client
	window time.Duration
	// FailClosed refuses requests while Redis is unreachable instead of
	// falling back to per-instance counting.
	FailClosed bool

	local     *Local
	downUntil atomic.Int64 // unix nanos before which Redis is not retried

	mu      sync.Mutex
	pending map[string]int64 // redis key -> tokens counted locally during an outage
}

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

// NewRedis connects to addr, either host:port or a redis:// or rediss:// URL.
func NewRedis(addr string, window, timeout time.Duration) (*Redis, error) {
	opts, err := RedisOptions(addr, "usage.redis_addr", timeout)
	if err != nil {
		return nil, err
	}
	metrics.RedisFallback.WithLabelValues("usage").Set(0)
	return &Redis{rdb: redis.NewClient(opts), window: window, local: NewLocal(window), pending: map[string]int64{}}, nil
}

func (r *Redis) key(key string, window int64) string {
	return "inferoute:tokens:" + key + ":" + strconv.FormatInt(window, 10)
}

// call runs f against Redis unless it recently failed, and reports whether
// it succeeded. The first success after an outage flushes what was counted
// locally meanwhile.
func (r *Redis) call(f func(ctx context.Context) error) bool {
	now := time.Now()
	wasDown := r.downUntil.Load()
	if now.UnixNano() < wasDown {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), r.rdb.Options().ReadTimeout)
	defer cancel()
	if err := f(ctx); err != nil && !errors.Is(err, redis.Nil) {
		if wasDown == 0 {
			log.Printf("inferoute: redis token budget unavailable: %v", err)
		}
		metrics.RedisFallback.WithLabelValues("usage").Set(1)
		r.downUntil.Store(now.Add(redisRetryAfter).UnixNano())
		return false
	}
	if wasDown != 0 && r.downUntil.CompareAndSwap(wasDown, 0) {
		metrics.RedisFallback.WithLabelValues("usage").Set(0)
		log.Printf("inferoute: redis token budget recovered")
		r.flush()
	}
	return true
}

// flush writes tokens counted during an outage into Redis.
func (r *Redis) flush() {
	r.mu.Lock()
	pending := r.pending
	r.pending = map[string]int64{}
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pipe := r.rdb.Pipeline()
	for k, n := range pending {
		pipe.IncrBy(ctx, k, n)
		pipe.Expire(ctx, k, 2*r.window)
	}
	if _, err := pipe.Exec(ctx); err != nil && len(pending) > 0 {
		log.Printf("inferoute: writing back tokens counted during the redis outage: %v", err)
		r.mu.Lock()
		for k, n := range pending {
			r.pending[k] += n
		}
		r.mu.Unlock()
	}
}

func (r *Redis) remember(key string, n int64) {
	r.mu.Lock()
	r.pending[key] += n
	r.mu.Unlock()
}

// reserveScript adds ARGV[1] to KEYS[1] unless it is already at ARGV[2],
// returning -1 when the budget is spent.
var reserveScript = redis.NewScript(`
local used = tonumber(redis.call('GET', KEYS[1]) or '0')
if used >= tonumber(ARGV[2]) then return -1 end
redis.call('INCRBY', KEYS[1], ARGV[1])
redis.call('EXPIRE', KEYS[1], ARGV[3])
return 1
`)

func (r *Redis) Reserve(key string, n, limit int64) (Reservation, bool, error) {
	w := windowOf(time.Now(), r.window)
	k := r.key(key, w)
	var got int
	if r.call(func(ctx context.Context) (err error) {
		got, err = reserveScript.Run(ctx, r.rdb, []string{k}, n, limit, int64(2*r.window/time.Second)).Int()
		return err
	}) {
		return Reservation{key: key, window: w, amount: n}, got == 1, nil
	}
	if r.FailClosed {
		return Reservation{}, false, ErrUnavailable
	}
	res, ok, _ := r.local.Reserve(key, n, limit)
	if ok {
		r.remember(k, n)
	}
	return res, ok, nil
}

func (r *Redis) Settle(res Reservation, used int64) {
	delta := used - res.amount
	if delta == 0 {
		return
	}
	k := r.key(res.key, res.window)
	if r.call(func(ctx context.Context) error {
		pipe := r.rdb.TxPipeline()
		pipe.IncrBy(ctx, k, delta)
		pipe.Expire(ctx, k, 2*r.window)
		_, err := pipe.Exec(ctx)
		return err
	}) {
		return
	}
	r.local.add(res.key, res.window, delta)
	r.remember(k, delta)
}

func (r *Redis) Used(key string) int64 {
	var n int64
	if r.call(func(ctx context.Context) error {
		v, err := r.rdb.Get(ctx, r.key(key, windowOf(time.Now(), r.window))).Int64()
		n = v
		return err
	}) {
		return n
	}
	return r.local.Used(key)
}

func (r *Redis) Resets() time.Time { return windowEnd(time.Now(), r.window) }
