package jsonscan

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestObjectKeepsOrderRepeatsAndBytes(t *testing.T) {
	fs, err := Object([]byte(` { "a" : 1.50 ,"A":[ 1, {"x":"}"} ],"a":"\"]" , "b": null} `))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range fs {
		got = append(got, f.Name+"="+string(f.Value))
	}
	want := `a=1.50|A=[ 1, {"x":"}"} ]|a="\"]"|b=null`
	if s := strings.Join(got, "|"); s != want {
		t.Fatalf("got  %s\nwant %s", s, want)
	}
}

func TestObjectRefusals(t *testing.T) {
	for _, s := range []string{"", " ", "[]", "1", `{"a":1`, `{"a":1}x`, "null"} {
		if _, err := Object([]byte(s)); err == nil {
			t.Errorf("%q: accepted", s)
		}
	}
	if _, err := Object([]byte("{" + strings.Repeat(`"a":1,`, maxFields) + `"b":1}`)); err != ErrTooMany {
		t.Errorf("err = %v", err)
	}
}

// The walker must split any valid document exactly where encoding/json does.
func FuzzAgainstEncodingJSON(f *testing.F) {
	for _, s := range []string{
		`{"model":"m","messages":[{"role":"user","content":"a\\\"b"}],"n":-1.5e+3}`,
		`{"a":{},"b":[],"c":[[],[{}]],"":""}`, `[1,"2",[3],{"4":5},null,true]`, `{"a":"\ud800"}`, ` [ ] `, `{}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if !json.Valid(b) {
			if _, err := Object(b); err == nil {
				t.Fatalf("%q: invalid JSON accepted", b)
			}
			return
		}
		var arr []json.RawMessage
		if json.Unmarshal(b, &arr) == nil && bytes.TrimSpace(b)[0] == '[' {
			var got [][]byte
			for e := range Array(b) {
				got = append(got, e)
			}
			if len(got) != len(arr) {
				t.Fatalf("%q: %d elements, want %d", b, len(got), len(arr))
			}
			for i := range arr {
				if !bytes.Equal(got[i], arr[i]) {
					t.Fatalf("%q: element %d is %q, want %q", b, i, got[i], arr[i])
				}
			}
		}
		var obj map[string]json.RawMessage
		isObject := json.Unmarshal(b, &obj) == nil && obj != nil
		fs, err := Object(b)
		if isObject != (err == nil) && err != ErrTooMany {
			t.Fatalf("%q: err = %v, object = %v", b, err, isObject)
		}
		last := map[string][]byte{}
		for _, f := range fs {
			last[f.Name] = f.Value
		}
		if err == nil && len(last) != len(obj) {
			t.Fatalf("%q: names %v, want %v", b, last, obj)
		}
		for k, v := range last {
			if !bytes.Equal(v, obj[k]) {
				t.Fatalf("%q: %q is %q, want %q", b, k, v, obj[k])
			}
		}
	})
}
