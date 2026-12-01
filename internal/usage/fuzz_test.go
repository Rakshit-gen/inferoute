package usage

import "testing"

// A stream must meter the same however the network splits it.
func FuzzMeterSplitAnywhere(f *testing.F) {
	f.Add([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: {\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":3}}\n\ndata: [DONE]\n\n"), uint16(5), true)
	f.Add([]byte(`{"id":"x","choices":[{"message":{"content":"hello"}}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`), uint16(9), false)
	f.Add([]byte("data: {\"usage\": {\"prompt_tokens\": -4}}\n"), uint16(1), true)
	f.Fuzz(func(t *testing.T, body []byte, at uint16, sse bool) {
		ct := "application/json"
		if sse {
			ct = "text/event-stream"
		}
		whole := NewMeter(ct)
		whole.Write(body)
		wantTok, wantOK := whole.Tokens()
		wantEst := whole.CompletionEstimate()

		cut := int(at) % (len(body) + 1)
		split := NewMeter(ct)
		split.Write(body[:cut])
		split.Write(body[cut:])
		gotTok, gotOK := split.Tokens()
		if gotTok != wantTok || gotOK != wantOK || split.CompletionEstimate() != wantEst {
			t.Fatalf("split at %d: %v %v est %d, whole: %v %v est %d", cut, gotTok, gotOK, split.CompletionEstimate(), wantTok, wantOK, wantEst)
		}
		if wantTok.Prompt < 0 || wantTok.Completion < 0 {
			t.Fatalf("negative usage %v would refund budget", wantTok)
		}
	})
}
