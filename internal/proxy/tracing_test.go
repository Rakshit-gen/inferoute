package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Rakshit-gen/inferoute/internal/config"
)

const clientTraceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

// recordSpans installs a tracer provider that keeps spans in memory, the way
// inferouted does when an OTLP endpoint is configured.
func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	rec := tracetest.NewSpanRecorder()
	prevTP, prevProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTracerProvider(prevTP); otel.SetTextMapPropagator(prevProp) })
	return rec
}

func TestTraceparentPassesThroughWhenTracingIsOff(t *testing.T) {
	got := make(chan string, 1)
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) { got <- r.Header.Get("Traceparent") })
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))
	post(h, modelBody, "Traceparent", clientTraceparent)
	if tp := <-got; tp != clientTraceparent {
		t.Fatalf("backend saw %q", tp)
	}
}

func TestEachBackendAttemptIsASpanInTheClientsTrace(t *testing.T) {
	rec := recordSpans(t)
	got := make(chan string, 1)
	url := upstream(t, func(w http.ResponseWriter, r *http.Request) {
		got <- r.Header.Get("Traceparent")
		w.Write([]byte(`{"usage":{"prompt_tokens":3,"completion_tokens":2}}`))
	})
	h := New(testPool(t, config.Backend{Name: "a", URL: url, Models: []string{"m"}}))

	// inferouted's request log starts the server span from the client's
	// header; do the same here.
	req := func() *http.Request {
		r, _ := http.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(modelBody))
		r.Header.Set("Traceparent", clientTraceparent)
		ctx := otel.GetTextMapPropagator().Extract(context.Background(), propagation.HeaderCarrier(r.Header))
		ctx, _ = otel.Tracer("test").Start(ctx, "server")
		return r.WithContext(ctx)
	}()
	serve(h, req)

	spans := rec.Ended()
	if len(spans) != 1 {
		t.Fatalf("%d spans ended, want the one backend attempt", len(spans))
	}
	s := spans[0]
	if s.Name() != "chat m" || s.SpanContext().TraceID().String() != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("span %q in trace %s", s.Name(), s.SpanContext().TraceID())
	}
	tp := <-got
	if !strings.Contains(tp, "4bf92f3577b34da6a3ce929d0e0e4736") || !strings.Contains(tp, s.SpanContext().SpanID().String()) {
		t.Fatalf("backend saw %q, want the attempt span %s as parent", tp, s.SpanContext().SpanID())
	}
	attrs := map[string]string{}
	for _, kv := range s.Attributes() {
		attrs[string(kv.Key)] = kv.Value.Emit()
	}
	if attrs["inferoute.backend"] != "a" || attrs["http.response.status_code"] != "200" {
		t.Fatalf("attributes %v", attrs)
	}
}

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}
