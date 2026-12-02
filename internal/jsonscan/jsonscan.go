// Package jsonscan walks valid JSON without decoding it. Request bodies can
// be many megabytes and mostly pass through untouched, and decoding one into
// Go values can take a hundred times its size. Everything returned here is a
// slice of the input.
//
// encoding/json also matches field names case-insensitively and keeps the
// last of several, which another parser may not. Callers here see each field
// as written and can refuse what would be read two ways.
package jsonscan

import (
	"encoding/json"
	"errors"
	"iter"
)

// Field is one member of an object.
type Field struct {
	Name  string // decoded
	Key   []byte // as written, quotes included
	Value []byte
}

// maxFields bounds an object's members. No real request has near as many.
const maxFields = 1024

var (
	ErrNotObject = errors.New("not a JSON object")
	ErrTooMany   = errors.New("too many fields")
)

// Object returns the members of b, which must be one valid JSON object, in
// the order written.
func Object(b []byte) ([]Field, error) {
	if !json.Valid(b) {
		return nil, ErrNotObject
	}
	i := space(b, 0)
	if b[i] != '{' {
		return nil, ErrNotObject
	}
	var out []Field
	for i = space(b, i+1); b[i] != '}'; {
		if len(out) == maxFields {
			return nil, ErrTooMany
		}
		end := skip(b, i)
		f := Field{Key: b[i:end]}
		if err := json.Unmarshal(f.Key, &f.Name); err != nil {
			return nil, err
		}
		i = space(b, end)
		i = space(b, i+1) // the colon
		end = skip(b, i)
		f.Value = b[i:end]
		out = append(out, f)
		if i = space(b, end); b[i] == ',' {
			i = space(b, i+1)
		}
	}
	return out, nil
}

// Array yields the elements of b, which must be valid JSON. Anything but an
// array yields nothing.
func Array(b []byte) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		i := space(b, 0)
		if i >= len(b) || b[i] != '[' {
			return
		}
		for i = space(b, i+1); b[i] != ']'; {
			end := skip(b, i)
			if !yield(b[i:end]) {
				return
			}
			if i = space(b, end); b[i] == ',' {
				i = space(b, i+1)
			}
		}
	}
}

// space returns the index of the first byte at or after i that is not white
// space.
func space(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

// skip returns the index just past the value starting at i.
func skip(b []byte, i int) int {
	depth := 0
	for ; i < len(b); i++ {
		switch b[i] {
		case '"':
			for i++; b[i] != '"'; i++ {
				if b[i] == '\\' {
					i++
				}
			}
		case '{', '[':
			depth++
			continue
		case '}', ']':
			depth--
		case ' ', '\t', '\n', '\r', ',', ':':
			continue
		default: // a number or a literal
			for i+1 < len(b) && !ends(b[i+1]) {
				i++
			}
		}
		if depth == 0 {
			return i + 1
		}
	}
	return i
}

func ends(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', ',', ':', '}', ']':
		return true
	}
	return false
}
