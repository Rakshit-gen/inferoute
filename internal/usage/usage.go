// Package usage reads the token counts backends report in OpenAI-compatible
// responses and keeps per-caller token budgets over fixed time windows.
package usage

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// Tokens is what one response consumed.
type Tokens struct {
	Prompt, Completion int64
}

// maxMetered bounds what a Meter holds: a non-streaming body, or one line of
// a stream. Of a longer body it keeps the end, which is where servers put
// usage; a longer line is only counted.
const maxMetered = 1 << 20

// Meter finds the "usage" object in a response as it passes through. For an
// SSE stream it reads line by line and keeps only the current line, since
// usage arrives in the final chunk; for anything else it keeps the body.
type Meter struct {
	// UsageOnly skips counting generated text, which means decoding every
	// chunk, for callers that will not ask for CompletionEstimate.
	UsageOnly bool

	sse      bool
	buf      []byte
	overflow bool // the current line (or body) passed maxMetered
	tokens   Tokens
	found    bool
	// text counts the characters of generated text seen so far, for an
	// estimate when no usage arrives (a stream cut off before its end).
	// Text in a line or body too long to decode is counted by raw size, so
	// a huge response is never a free one.
	text int64
}

// NewMeter returns a Meter for a response with the given Content-Type.
func NewMeter(contentType string) *Meter {
	return &Meter{sse: strings.HasPrefix(contentType, "text/event-stream")}
}

func (m *Meter) Write(p []byte) {
	if !m.sse {
		if len(m.buf)+len(p) > maxMetered {
			if !m.overflow {
				m.overflow, m.text = true, int64(len(m.buf))
			}
			m.buf = append(m.buf[:0], m.buf[len(m.buf)-min(len(m.buf), maxMetered/2):]...)
			p = p[max(0, len(p)-maxMetered/2):]
		}
		if m.overflow {
			m.text += int64(len(p))
		}
		m.buf = append(m.buf, p...)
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
			m.text += int64(len(m.buf) + len(chunk))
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
	if !m.UsageOnly {
		m.countText(data)
	}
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
	Content    string `json:"content"`
	Reasoning  string `json:"reasoning_content"`
	Reasoning2 string `json:"reasoning"` // the name newer vLLM and Ollama use
	ToolCalls  []struct {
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
			m.text += int64(len(msg.Content) + len(msg.Reasoning) + len(msg.Reasoning2))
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

// parse decodes the object after the last "usage" key in b that has one,
// rather than the whole document. A quote inside a JSON string is always escaped, so the
// match is a real key; OpenAI-compatible servers put usage last.
func (m *Meter) parse(b []byte) {
	for {
		i := bytes.LastIndex(b, []byte(`"usage"`))
		if i < 0 {
			return
		}
		rest := bytes.TrimLeft(b[i+len(`"usage"`):], " \t\r\n")
		b = b[:i]
		rest, ok := bytes.CutPrefix(rest, []byte(":"))
		if !ok {
			continue // the string "usage" as a value
		}
		var u *struct {
			Prompt     int64 `json:"prompt_tokens"`
			Completion int64 `json:"completion_tokens"`
		}
		if json.NewDecoder(bytes.NewReader(rest)).Decode(&u) == nil && u != nil {
			// A negative count would refund budget; no real usage is negative.
			m.tokens, m.found = Tokens{clamp(u.Prompt, maxCharge), clamp(u.Completion, maxCharge)}, true
			return
		}
	}
}

// Tokens returns the usage the response reported, if it reported any.
func (m *Meter) Tokens() (Tokens, bool) {
	if !m.sse && len(m.buf) > 0 {
		m.parse(m.buf)
	}
	return m.tokens, m.found
}

// Budget counts the tokens each caller spends in fixed windows aligned to
// the Unix epoch, so every gateway instance agrees on when a window resets.
type Budget interface {
	// Reserve atomically checks that key has not used up limit in the
	// current window and, if so, charges n tokens up front, or limit if n is
	// larger. The request is settled later with Settle. ok is false when the
	// budget is spent; err is set when the budget could not be checked
	// (shared store down and failing closed).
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
	id     string // names the reservation in a shared store
	// replayed marks one whose Reserve got no answer from the store, so a
	// late copy of it may still arrive there.
	replayed bool
}

// maxCharge bounds one request's charge, so that no token count a client
// asks for or a backend reports can overflow the counter other requests
// share, or leave the range Lua's numbers are exact in.
const maxCharge = 1 << 40

// clamp keeps a charge between 0 and limit. Reserving more than the whole
// budget says nothing more than reserving all of it.
func clamp(n, limit int64) int64 { return max(0, min(n, limit, maxCharge)) }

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
	n = clamp(n, limit)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	if l.used[key] >= limit {
		return Reservation{}, false, nil
	}
	l.used[key] += n
	return Reservation{key: key, window: l.current, amount: n}, true, nil
}

func (l *Local) Settle(r Reservation, used int64) {
	l.add(r.key, r.window, clamp(used, maxCharge)-r.amount)
}

// add changes key's count in window w, if that window is still current.
func (l *Local) add(key string, w, delta int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	if w == l.current {
		l.used[key] = max(0, l.used[key]+delta)
	}
}

// set records what a shared store says key has used in window w.
func (l *Local) set(key string, w, used int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	if w == l.current {
		l.used[key] = used
	}
}

func (l *Local) Used(key string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	return l.used[key]
}

func (l *Local) Resets() time.Time { return windowEnd(time.Now(), l.window) }
