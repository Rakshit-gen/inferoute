package cache

import "testing"

func FuzzParseMessages(f *testing.F) {
	f.Add([]byte(`[{"role":"user","content":"hi"}]`))
	f.Add([]byte(`[{"role":"user","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}]`))
	f.Add([]byte(`[{"role":"user","content":[{"type":"image_url"}]}]`))
	f.Add([]byte(`[{"role":"assistant","tool_calls":[{}]}]`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		msgs, ok := ParseMessages(raw)
		if ok && len(msgs) == 0 {
			t.Fatal("ok with no messages would cache an empty prompt")
		}
		if !ok && msgs != nil {
			t.Fatal("messages returned with ok false")
		}
	})
}
