package proxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/Rakshit-gen/inferoute/internal/backend"
	"github.com/Rakshit-gen/inferoute/internal/jsonscan"
	"github.com/Rakshit-gen/inferoute/internal/usage"
)

// bodyBudget bounds the request bodies held in memory at once, across all
// requests. A body is held until its request ends, since a failed attempt
// may have to send it again.
type bodyBudget struct {
	max  int64 // 0 means no limit
	held atomic.Int64
}

var errTooManyBodies = errors.New("too many request bodies in memory")

// read reads r whole. release must be called once the body is done with,
// also after an error.
func (b *bodyBudget) read(r io.Reader, sizeHint int64) (body []byte, release func(), err error) {
	var total int64
	release = func() { b.held.Add(-total) }
	body = make([]byte, 0, min(max(sizeHint+1, 512), 64<<10))
	for {
		if len(body) == cap(body) {
			// Never grow on the client's word alone: a hint is only believed
			// up to twice what has really arrived.
			grown := 2 * cap(body)
			if hint := int(sizeHint) + 1; hint > cap(body) {
				grown = min(grown, hint)
			}
			body = slices.Grow(body, grown-len(body))
		}
		n, err := r.Read(body[len(body):cap(body)])
		body = body[:len(body)+n]
		total += int64(n)
		if held := b.held.Add(int64(n)); b.max > 0 && held > b.max {
			return nil, release, errTooManyBodies
		}
		if err == io.EOF {
			return body, release, nil
		}
		if err != nil {
			return nil, release, err
		}
	}
}

// request is what the gateway reads from a body. Everything else is passed
// on as the client wrote it.
type request struct {
	fields   []jsonscan.Field
	edited   bool
	model    string
	messages []byte
	stream   bool
}

// knownFields are the names the gateway acts on. Spelled in another case
// they would be read by some backends and not by others.
var knownFields = []string{
	"model", "messages", "prompt", "input", "max_tokens", "max_completion_tokens", "n", "best_of",
	"stream", "stream_options", "tools", "tool_choice", "functions",
}

// parseRequest reads the fields the gateway needs. It refuses a body that
// two JSON parsers could read differently, because the gateway's checks
// (which model, how many tokens) are only worth something if the backend
// sees what was checked.
func parseRequest(body []byte) (*request, error) {
	fields, err := jsonscan.Object(body)
	if errors.Is(err, jsonscan.ErrTooMany) {
		return nil, errors.New("request body has too many fields")
	}
	if err != nil {
		return nil, errors.New(`request body must be JSON with a "model" field`)
	}
	q := &request{fields: fields}
	seen := make(map[string]bool, len(fields))
	for _, f := range fields {
		if seen[f.Name] {
			return nil, fmt.Errorf("request body has %s more than once", strconv.Quote(f.Name))
		}
		seen[f.Name] = true
		for _, k := range knownFields {
			if f.Name != k && strings.EqualFold(f.Name, k) {
				return nil, fmt.Errorf("request body has %s; it must be spelled %s", strconv.Quote(f.Name), strconv.Quote(k))
			}
		}
	}
	if json.Unmarshal(q.get("model"), &q.model) != nil || q.model == "" {
		return nil, errors.New(`request body must be JSON with a "model" field`)
	}
	if v := q.get("stream"); v != nil && json.Unmarshal(v, &q.stream) != nil {
		return nil, errors.New(`"stream" must be true or false`)
	}
	for _, name := range []string{"max_tokens", "max_completion_tokens", "n", "best_of"} {
		if _, _, err := q.count(name); err != nil {
			return nil, err
		}
	}
	q.messages = q.get("messages")
	return q, nil
}

// get returns a field's value, or nil when it is absent or null.
func (q *request) get(name string) []byte {
	for _, f := range q.fields {
		if f.Name == name && string(f.Value) != "null" {
			return f.Value
		}
	}
	return nil
}

// set replaces or adds a field.
func (q *request) set(name string, value []byte) {
	q.edited = true
	for i := range q.fields {
		if q.fields[i].Name == name {
			q.fields[i].Value = value
			return
		}
	}
	q.fields = append(q.fields, jsonscan.Field{Name: name, Key: []byte(strconv.Quote(name)), Value: value})
}

func (q *request) setModel(model string) {
	v, _ := json.Marshal(model)
	q.set("model", v)
}

// bytes returns the body to send: the client's own unless a field changed.
func (q *request) bytes(original []byte) []byte {
	if !q.edited {
		return original
	}
	return object(q.fields)
}

func object(fields []jsonscan.Field) []byte {
	size := 2
	for _, f := range fields {
		size += len(f.Key) + len(f.Value) + 2
	}
	out := append(make([]byte, 0, size), '{')
	for i, f := range fields {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(append(append(out, f.Key...), ':'), f.Value...)
	}
	return append(out, '}')
}

// askForUsage sets stream_options.include_usage, keeping other options.
func (q *request) askForUsage() {
	opts, _ := jsonscan.Object(q.get("stream_options"))
	// Other spellings go too, so that no parser finds a second answer.
	opts = slices.DeleteFunc(opts, func(f jsonscan.Field) bool { return strings.EqualFold(f.Name, "include_usage") })
	opts = append(opts, jsonscan.Field{Key: []byte(`"include_usage"`), Value: []byte("true")})
	q.set("stream_options", object(opts))
}

// maxCount is larger than any real token count. Anything above is clamped
// to it, so sums and products of counts cannot overflow.
const maxCount = 1 << 40

// count reads a whole number field. Backends accept 10, 10.0 and often "10".
func (q *request) count(name string) (n int64, ok bool, err error) {
	v := q.get(name)
	if v == nil {
		return 0, false, nil
	}
	f, err := strconv.ParseFloat(string(bytes.Trim(v, `"`)), 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false, fmt.Errorf("%s must be a number", strconv.Quote(name))
	}
	return int64(min(max(f, 0), maxCount)), true, nil
}

// promptEstimate guesses the prompt's tokens from its size.
func (q *request) promptEstimate() int64 {
	return usage.EstimateTokens(int64(len(q.messages) + len(q.get("prompt")) + len(q.get("input"))))
}

// completionLimit is the most completion tokens the request can generate,
// taking defaultMax as the limit for a request that sets none. n and best_of
// generate that many answers, and a list of prompts an answer for each.
func (q *request) completionLimit(path string, defaultMax int64) int64 {
	if operation(path) == "embeddings" {
		return 0
	}
	limit, ok, _ := q.count("max_completion_tokens")
	if !ok {
		if limit, ok, _ = q.count("max_tokens"); !ok {
			limit = defaultMax
		}
	}
	n, _, _ := q.count("n")
	bestOf, _, _ := q.count("best_of")
	prompts := 0
	for p := range jsonscan.Array(q.get("prompt")) {
		if p[0] != '"' && p[0] != '[' {
			break // the elements are tokens: it is a single prompt
		}
		prompts++
	}
	total := float64(limit) * float64(max(n, bestOf, 1)) * float64(max(prompts, 1))
	return int64(min(total, maxCount))
}

// usesTools reports whether a request offers the model tools or functions.
// Its answer is an action to take, not a fact to reuse, so it is not cached.
func (q *request) usesTools() bool {
	for _, name := range []string{"tools", "tool_choice", "functions"} {
		if v := q.get(name); v != nil && string(v) != "[]" {
			return true
		}
	}
	return false
}

// parameters is every field but the messages in one canonical order, each
// value in one canonical spelling, so equal requests written differently
// ("a/b" and "a\/b", keys in another order) share a cache scope.
func (q *request) parameters() string {
	fs := slices.DeleteFunc(slices.Clone(q.fields), func(f jsonscan.Field) bool { return f.Name == "messages" })
	slices.SortFunc(fs, func(a, b jsonscan.Field) int { return strings.Compare(a.Name, b.Name) })
	var out bytes.Buffer
	for _, f := range fs {
		key, _ := json.Marshal(f.Name)
		out.Write(key)
		out.WriteByte(':')
		out.Write(canonicalJSON(f.Value))
		out.WriteByte(',')
	}
	return out.String()
}

// canonicalJSON re-encodes v with sorted object keys and Go's string
// escaping. Numbers keep their exact text: 1 and 1.0 stay apart, so two
// large seeds can never round to the same float.
func canonicalJSON(v []byte) []byte {
	d := json.NewDecoder(bytes.NewReader(v))
	d.UseNumber()
	var x any
	if err := d.Decode(&x); err != nil {
		var out bytes.Buffer
		_ = json.Compact(&out, v)
		return out.Bytes()
	}
	b, _ := json.Marshal(x)
	return b
}

// maxPrefixes bounds how many messages are hashed for prefix affinity.
// Longer conversations are told apart by their first maxPrefixes messages.
const maxPrefixes = 1024

// messagePrefixes hashes every prefix of a messages array, and returns the
// index of the first user message: the end of the conversation's opening,
// which every later turn shares.
func messagePrefixes(raw []byte) (prefixes []uint64, anchor int) {
	anchor = -1
	var parts [][]byte
	for m := range jsonscan.Array(raw) {
		if len(parts) == maxPrefixes {
			break
		}
		if anchor < 0 && isUser(m) {
			anchor = len(parts)
		}
		parts = append(parts, m)
	}
	if len(parts) == 0 {
		return nil, 0
	}
	return backend.HashPrefixes(parts), max(anchor, 0)
}

func isUser(message []byte) bool {
	fields, _ := jsonscan.Object(message)
	return slices.ContainsFunc(fields, func(f jsonscan.Field) bool { return f.Name == "role" && string(f.Value) == `"user"` })
}

// replayable reports whether a 200 response is a whole answer, safe to serve
// again. A stream has to have reached its end marker, and some servers
// report errors inside a successful response.
func replayable(contentType string, body []byte) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	switch strings.TrimSpace(mediaType) {
	case "text/event-stream":
		done := false
		for line := range bytes.Lines(body) {
			data, ok := bytes.CutPrefix(line, []byte("data:"))
			if !ok {
				continue
			}
			data = bytes.TrimSpace(data)
			if string(data) == "[DONE]" {
				done = true
			} else if !answers(data) {
				return false
			}
		}
		return done
	case "application/json":
		return answers(body)
	}
	return false
}

// answers reports whether one JSON response or chunk is part of an answer
// and not an error.
func answers(b []byte) bool {
	fields, err := jsonscan.Object(b)
	if err != nil {
		return false
	}
	choices := false
	for _, f := range fields {
		if f.Name == "error" && string(f.Value) != "null" {
			return false
		}
		choices = choices || f.Name == "choices" && f.Value[0] == '['
	}
	return choices
}

// noRedirects stops a client from following redirects. A backend that
// redirects would otherwise choose where a caller's prompt goes next.
func noRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
