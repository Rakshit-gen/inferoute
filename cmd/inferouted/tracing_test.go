package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/Rakshit-gen/inferoute/internal/config"
)

func TestRequestSpanContinuesTheClientsTrace(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	prevTP, prevProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTracerProvider(prevTP); otel.SetTextMapPropagator(prevProp) })

	h := withRequestLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}), nil)
	for _, path := range []string{"/v1/chat/completions", "/healthz"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	spans := rec.Ended()
	if len(spans) != 1 {
		t.Fatalf("%d spans; health probes must not make one", len(spans))
	}
	s := spans[0]
	if s.SpanKind() != trace.SpanKindServer || s.Parent().SpanID().String() != "00f067aa0ba902b7" || s.Status().Code.String() != "Error" {
		t.Fatalf("kind %v parent %s status %v", s.SpanKind(), s.Parent().SpanID(), s.Status())
	}
}

func TestTracingIsOffWithoutAnEndpoint(t *testing.T) {
	one := 1.0
	shutdown, err := setupTracing(context.Background(), config.Tracing{SampleRatio: &one})
	if err != nil || shutdown(context.Background()) != nil {
		t.Fatal(err)
	}
	if _, ok := otel.GetTextMapPropagator().(propagation.TraceContext); ok {
		t.Fatal("no endpoint must leave traceparent to pass through untouched")
	}
}

func TestSpansReachTheCollector(t *testing.T) {
	got := make(chan *http.Request, 4)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got <- r }))
	defer collector.Close()
	prevTP, prevProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() { otel.SetTracerProvider(prevTP); otel.SetTextMapPropagator(prevProp) })

	one := 1.0
	shutdown, err := setupTracing(context.Background(), config.Tracing{
		OTLPEndpoint: collector.URL, SampleRatio: &one, ServiceName: "inferoute",
		Headers: map[string]string{"X-Collector-Key": "k"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, span := otel.Tracer("test").Start(context.Background(), "x")
	span.End()
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := <-got
	if r.URL.Path != "/v1/traces" || r.Header.Get("X-Collector-Key") != "k" || r.Header.Get("Content-Type") != "application/x-protobuf" {
		t.Fatalf("export went to %s with headers %v", r.URL.Path, r.Header)
	}
}
