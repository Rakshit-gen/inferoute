// Package metrics holds the Prometheus collectors inferoute exposes on
// /metrics: request volume/latency by model and outcome, and cache hit
// rate.
package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	RequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "inferoute_requests_total",
		Help: "Total proxied requests by model, backend, and outcome.",
	}, []string{"model", "backend", "status"})

	RequestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "inferoute_request_duration_seconds",
		Help:    "End-to-end request latency by model, from receipt to fully written response.",
		Buckets: []float64{.05, .1, .25, .5, 1, 2.5, 5, 10, 20, 30, 60, 120, 300},
	}, []string{"model"})

	// TimeToFirstByte is the wait for the first body byte from a backend.
	// For a streamed completion that is the time to first token.
	TimeToFirstByte = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "inferoute_time_to_first_byte_seconds",
		Help:    "Time from sending a request to a backend until the first response body byte, by model, backend and whether the response streamed.",
		Buckets: []float64{.01, .025, .05, .1, .25, .5, 1, 2, 4, 8, 15, 30, 60},
	}, []string{"model", "backend", "stream"})

	StreamChunkGap = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "inferoute_stream_chunk_interval_seconds",
		Help:    "Gaps between consecutive chunks of a streamed response, roughly inter-token latency, by model.",
		Buckets: []float64{.005, .01, .02, .04, .08, .15, .3, .6, 1.2, 2.5},
	}, []string{"model"})

	OutputTokensPerSecond = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "inferoute_output_tokens_per_second",
		Help:    "Completion tokens per second of a metered streamed response, measured from its first byte, by model and backend.",
		Buckets: []float64{5, 10, 20, 40, 60, 80, 120, 160, 250, 400},
	}, []string{"model", "backend"})

	Failovers = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "inferoute_failovers_total",
		Help: "Failed attempts against a backend that led to a retry or an error.",
	}, []string{"backend"})

	Fallbacks = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "inferoute_model_fallbacks_total",
		Help: "Requests served by a fallback model because the requested one had no healthy backend.",
	}, []string{"from", "to"})
	QueueWait = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "inferoute_queue_wait_seconds",
		Help:    "Time admitted requests waited for a concurrency slot. Mostly 0 until max_concurrent_requests is reached.",
		Buckets: []float64{.001, .005, .025, .1, .25, .5, 1, 2.5, 5, 10, 30},
	})
	Rejected = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "inferoute_rejected_requests_total",
		Help: "Requests refused by the gateway, by reason: unauthorized, rate_limited, token_budget, model_not_allowed, overloaded (queue full or no queue), queue_timeout, or queue_shed.",
	}, []string{"reason"})

	CacheWrites = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "inferoute_cache_writes_total",
		Help: "Semantic cache writes by outcome: stored, error, or dropped.",
	}, []string{"outcome"})

	Tokens = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "inferoute_tokens_total",
		Help: "Tokens backends reported using, by model, backend, caller and type (prompt or completion). caller is the first 12 hex characters of the SHA-256 of the caller's API key, or anonymous.",
	}, []string{"model", "backend", "caller", "type"})

	Unmetered = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "inferoute_unmetered_responses_total",
		Help: "Responses charged against budgets by estimate because no usage was reported: reason is no_usage (the backend sent none), truncated (the stream was cut off, including by the client) or timeout.",
	}, []string{"model", "reason"})

	RedisFallback = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "inferoute_redis_fallback",
		Help: "1 while a Redis-backed component (rate_limit or usage) cannot reach Redis and is limiting per instance or failing closed.",
	}, []string{"component"})
	CacheLookups = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "inferoute_cache_lookups_total",
		Help: "Semantic cache lookups by outcome: hit, miss, error, or skipped.",
	}, []string{"outcome"})
)

// ObserveDuration records how long a request took for the given model.
func ObserveDuration(model string, start time.Time) {
	RequestDuration.WithLabelValues(model).Observe(time.Since(start).Seconds())
}

var (
	backendUpDesc = prometheus.NewDesc("inferoute_backend_up",
		"Whether the backend can currently take traffic (1) or not (0).", []string{"backend"}, nil)
	backendInflightDesc = prometheus.NewDesc("inferoute_backend_inflight_requests",
		"Requests currently being proxied to the backend.", []string{"backend"}, nil)
	backendLatencyDesc = prometheus.NewDesc("inferoute_backend_latency_estimate_seconds",
		"The backend's peak-EWMA time to first byte, which least_latency routes on.", []string{"backend"}, nil)
)

// BackendState is one backend as seen at scrape time.
type BackendState struct {
	Name     string
	Up       bool
	Inflight int64
	Latency  time.Duration
}

type backendCollector func() []BackendState

func (backendCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- backendUpDesc
	ch <- backendInflightDesc
	ch <- backendLatencyDesc
}

func (c backendCollector) Collect(ch chan<- prometheus.Metric) {
	for _, b := range c() {
		up := 0.0
		if b.Up {
			up = 1
		}
		ch <- prometheus.MustNewConstMetric(backendUpDesc, prometheus.GaugeValue, up, b.Name)
		ch <- prometheus.MustNewConstMetric(backendInflightDesc, prometheus.GaugeValue, float64(b.Inflight), b.Name)
		ch <- prometheus.MustNewConstMetric(backendLatencyDesc, prometheus.GaugeValue, b.Latency.Seconds(), b.Name)
	}
}

// RegisterBackends exports the states returned by fn on every scrape.
func RegisterBackends(fn func() []BackendState) { prometheus.MustRegister(backendCollector(fn)) }

// RegisterQueue exports fn, the number of requests waiting for a slot.
func RegisterQueue(fn func() int) {
	prometheus.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "inferoute_queue_waiting",
		Help: "Requests waiting for a concurrency slot.",
	}, func() float64 { return float64(fn()) }))
}
