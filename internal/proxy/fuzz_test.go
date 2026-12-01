package proxy

import (
	"bytes"
	"encoding/json"
	"testing"
)

// freshIDs may only rewrite id and created: line breaks, lines that are not
// JSON objects with an id, and every other field must survive.
func FuzzFreshIDs(f *testing.F) {
	f.Add([]byte("data: {\"id\":\"a\",\"created\":1,\"choices\":[]}\n\ndata: [DONE]\n\n"))
	f.Add([]byte("{\"id\":\"a\",\"object\":\"chat.completion\"}"))
	f.Add([]byte("data: {\"id\":1}\r\n: keepalive\n"))
	f.Fuzz(func(t *testing.T, body []byte) {
		out := freshIDs(body)
		if !bytes.HasPrefix(body, []byte("data:")) {
			if !idOnly(body, out) {
				t.Fatalf("%q became %q", body, out)
			}
			return
		}
		in, got := bytes.SplitAfter(body, []byte("\n")), bytes.SplitAfter(out, []byte("\n"))
		if len(in) != len(got) {
			t.Fatalf("%d lines became %d", len(in), len(got))
		}
		for i := range in {
			a, _ := bytes.CutPrefix(in[i], []byte("data: "))
			b, _ := bytes.CutPrefix(got[i], []byte("data: "))
			if !idOnly(a, b) {
				t.Fatalf("line %q became %q", in[i], got[i])
			}
		}
	})
}

// idOnly reports whether b is a, unchanged, or the same JSON object with only
// id and created replaced.
func idOnly(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	// Whitespace around the object must come through byte for byte.
	ta, tb := bytes.TrimSpace(a), bytes.TrimSpace(b)
	la, lb := bytes.Index(a, ta), bytes.Index(b, tb)
	if !bytes.Equal(a[:la], b[:lb]) || !bytes.Equal(a[la+len(ta):], b[lb+len(tb):]) {
		return false
	}
	a, b = ta, tb
	var x, y map[string]json.RawMessage
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil || len(x) != len(y) {
		return false
	}
	for k, v := range x {
		if k == "id" || k == "created" {
			continue
		}
		var p, q any
		if json.Unmarshal(v, &p) != nil || json.Unmarshal(y[k], &q) != nil {
			return false
		}
		pb, _ := json.Marshal(p)
		qb, _ := json.Marshal(q)
		if !bytes.Equal(pb, qb) {
			return false
		}
	}
	return true
}
