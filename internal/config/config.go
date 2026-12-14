// Package config loads inferoute's JSON configuration file: the set of
// inference backends to route to and how often to health-check them.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	urlpath "path"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Backend struct {
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	Models []string `json:"models"`
	// PathPrefix is prepended to the client's request path before
	// forwarding, for backends that mount their API under a path (e.g.
	// Groq's OpenAI-compatible endpoint lives under /openai).
	PathPrefix string `json:"path_prefix"`
	// APIKey, if set, is sent as "Authorization: Bearer <APIKey>" to this
	// backend, overriding whatever the client sent — for backends that need
	// a credential the caller shouldn't have to know (e.g. gatewaying a
	// hosted provider behind a gateway that itself holds the key).
	APIKey string `json:"api_key"`
	// Weight biases the "weighted" load-balancing strategy toward beefier
	// backends. Ignored by the other strategies. Missing or <=0 means 1.
	Weight int `json:"weight"`
	// MaxConcurrent caps requests in flight to this backend; when it is full
	// the request goes to another one. 0 means no cap.
	MaxConcurrent int `json:"max_concurrent"`
	// Discover "dns" makes the URL's host stand for every address it
	// resolves to (a Kubernetes headless Service, say): one backend per
	// address, re-resolved every discovery_interval. http only.
	Discover string `json:"discover"`
	// HealthCheckPath, if set, replaces the global health_check_path for
	// this backend, for fleets that mix servers with different health
	// routes (vLLM answers /v1/models, Groq /openai/v1/models).
	HealthCheckPath string `json:"health_check_path"`
}

// Tracing configures OpenTelemetry trace export.
type Tracing struct {
	// OTLPEndpoint is an OTLP/HTTP collector, e.g. http://collector:4318.
	// Empty turns tracing off.
	OTLPEndpoint string `json:"otlp_endpoint"`
	// Headers go with every export, for collectors that need a key.
	Headers map[string]string `json:"headers"`
	// SampleRatio is the share of new traces kept; a trace the client
	// started keeps the client's decision. Unset means 1.
	SampleRatio *float64 `json:"sample_ratio"`
	ServiceName string   `json:"service_name"`
}

// Duration is a time.Duration written in config as a string such as "10s".
type Duration time.Duration

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duration must be a string like \"10s\": %w", err)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

func (d Duration) String() string { return time.Duration(d).String() }

// APIKey is one accepted bearer token and the limits that apply to it. In
// JSON it is either the key as a string or an object. Zero limits fall back
// to the gateway-wide settings.
type APIKey struct {
	Key string `json:"key"`
	// Name labels the key in metrics and logs instead of its fingerprint.
	Name string `json:"name"`
	// Models, when set, are the only models this key may use, matched after
	// model_aliases are applied.
	Models []string `json:"models"`
	// RateLimit overrides rate_limit's requests_per_second and burst.
	RateLimit *KeyRate `json:"rate_limit"`
	// BudgetTokens overrides usage.budget_tokens.
	BudgetTokens int64 `json:"budget_tokens"`
	// MaxConcurrent overrides max_concurrent_per_caller.
	MaxConcurrent int `json:"max_concurrent"`
	// Priority orders this key's requests in the admission queue; higher
	// goes first. Default 0.
	Priority int `json:"priority"`
}

type KeyRate struct {
	RequestsPerSecond float64 `json:"requests_per_second"`
	Burst             int     `json:"burst"`
}

func (k *APIKey) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*k = APIKey{Key: s}
		return nil
	}
	type plain APIKey // without this method, so decoding does not recurse
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode((*plain)(k))
}

// Keys returns the bare key strings.
func (c *Config) Keys() []string {
	out := make([]string, len(c.APIKeys))
	for i, k := range c.APIKeys {
		out[i] = k.Key
	}
	return out
}

type RateLimit struct {
	Enabled           bool    `json:"enabled"`
	RequestsPerSecond float64 `json:"requests_per_second"`
	Burst             int     `json:"burst"`
	// RedisAddr, if set, shares rate-limit state across gateway instances via
	// Redis instead of the default in-process (single-instance) limiter.
	RedisAddr string `json:"redis_addr"`
}

type Cache struct {
	Enabled bool `json:"enabled"`
	// Mode is "exact" (the default: only identical messages hit) or
	// "semantic" (earlier turns may be worded differently, within
	// MaxDistance, but the last user message must be identical).
	Mode                 string `json:"mode"`
	NuclaDBAddr          string `json:"nucladb_addr"`
	NuclaDBAPIKey        string `json:"nucladb_api_key"`
	EmbeddingBackendAddr string `json:"embedding_backend_addr"`
	EmbeddingAPIKey      string `json:"embedding_api_key"`
	EmbeddingModel       string `json:"embedding_model"`
	// MaxDistance is the cosine distance a semantic match may be from the
	// request. Unset means 0.05; 0 means identical embeddings only.
	MaxDistance *float32 `json:"max_distance"`
	TenantID    string   `json:"tenant_id"`
	// EncryptionKey, if set, encrypts stored responses (AES-GCM, a key
	// derived per scope). Prompts are never stored, only hashes of them.
	EncryptionKey string `json:"encryption_key"`
	// AllowWithoutAPIKeys enables the cache on a gateway with no api_keys.
	// Entries are then scoped per client address.
	AllowWithoutAPIKeys bool `json:"allow_without_api_keys"`
	// AllowPlaintext permits http:// to NuclaDB and the embedder on hosts
	// other than loopback, sending cached responses and keys unencrypted.
	AllowPlaintext bool `json:"allow_plaintext"`
	// LookupTimeout bounds the embed and search done before each request.
	LookupTimeout Duration `json:"lookup_timeout"`
	// TTL is how long an entry may be served. 0s keeps entries indefinitely.
	TTL Duration `json:"ttl"`
}

// Usage configures token metering and per-caller token budgets.
type Usage struct {
	// StreamUsage adds stream_options.include_usage to streaming requests so
	// their token use is reported. Always on while a budget is set.
	StreamUsage bool `json:"stream_usage"`
	// BudgetTokens is how many tokens (prompt + completion) each caller may
	// use per BudgetWindow. 0 means no budget.
	BudgetTokens int64    `json:"budget_tokens"`
	BudgetWindow Duration `json:"budget_window"`
	// RedisAddr shares budgets across gateway instances. Empty counts per
	// instance.
	RedisAddr string `json:"redis_addr"`
	// FailClosed refuses requests with 503 while RedisAddr is unreachable,
	// instead of counting per instance until it is back.
	FailClosed bool `json:"fail_closed"`
	// DefaultReserveTokens is the completion tokens reserved for a request
	// that sets no max_tokens. Defaults to 1024.
	DefaultReserveTokens int64 `json:"default_reserve_tokens"`
}

type Config struct {
	ListenAddr          string    `json:"listen_addr"`
	HealthCheckPath     string    `json:"health_check_path"`
	HealthCheckInterval Duration  `json:"health_check_interval"`
	HealthCheckTimeout  Duration  `json:"health_check_timeout"`
	Backends            []Backend `json:"backends"`
	RateLimit           RateLimit `json:"rate_limit"`
	Cache               Cache     `json:"cache"`
	Usage               Usage     `json:"usage"`
	// LoadBalancing picks which backend serves each request among the
	// healthy ones for a model: "round_robin" (default, even rotation),
	// "least_pending" (fewest in-flight requests), "weighted" (random,
	// biased by each backend's Weight), "prefix_affinity" (the same
	// conversation goes to the same backend, so its KV cache is reused), or
	// "least_latency" (lowest recent time to first byte times queue depth).
	LoadBalancing string `json:"load_balancing"`
	// ModelAliases maps a requested model name to the model name backends
	// actually serve, e.g. {"gpt-4": "llama3"} routes gpt-4 requests to
	// whatever backend lists "llama3".
	ModelAliases map[string]string `json:"model_aliases"`
	// ModelFallbacks maps a served model to others to use, in order, when
	// none of its backends is healthy. Reloaded on SIGHUP.
	ModelFallbacks map[string][]string `json:"model_fallbacks"`
	// CORSOrigins is the list of browser origins allowed to call the HTTP
	// API (the dashboard at web/, plus the playground's POST). A single "*"
	// entry allows any origin. Empty, the default, allows none.
	CORSOrigins []string `json:"cors_origins"`
	// APIKeys, when non-empty, is the allowlist of bearer tokens accepted on
	// /v1/ and /metrics; any other request gets 401. Each entry is a key
	// string, or an object that also sets that key's limits. Empty (the
	// default) leaves the proxy open. Reloaded on SIGHUP alongside backends.
	APIKeys []APIKey `json:"api_keys"`
	// ProxyPaths are the request paths forwarded to backends. Anything
	// else under /v1/ gets 404. Defaults to chat completions, completions
	// and embeddings.
	ProxyPaths []string `json:"proxy_paths"`
	// MaxRequestBodyBytes rejects larger request bodies with 413.
	MaxRequestBodyBytes int64 `json:"max_request_body_bytes"`
	// ShutdownDrainDelay is how long /readyz fails after SIGTERM before the
	// listener closes, so load balancers stop routing here first.
	ShutdownDrainDelay Duration `json:"shutdown_drain_delay"`
	// TLSCertFile and TLSKeyFile serve HTTPS directly when both are set.
	TLSCertFile string `json:"tls_cert_file"`
	TLSKeyFile  string `json:"tls_key_file"`
	// ShutdownTimeout is how long running requests get to finish on SIGTERM.
	ShutdownTimeout Duration `json:"shutdown_timeout"`
	// MaxBufferedBodyBytes caps the request bodies held in memory at once,
	// in total. 0 means no limit.
	MaxBufferedBodyBytes int64 `json:"max_buffered_body_bytes"`
	// MaxConcurrentRequests caps requests handled at once. Beyond it
	// requests wait in a queue of QueueSize for up to QueueTimeout, then
	// get 503. 0 disables the limit.
	MaxConcurrentRequests int `json:"max_concurrent_requests"`
	// QueueSize is how many requests may wait for a slot. 0 refuses them
	// at once.
	QueueSize int `json:"queue_size"`
	// QueueTimeout is the longest a request waits for a slot.
	QueueTimeout Duration `json:"queue_timeout"`
	// AdminKey enables /admin/ (drain, reload, state) for callers that
	// send it as a bearer token. Empty leaves /admin/ off. It is separate
	// from api_keys so client keys cannot drain backends.
	AdminKey string  `json:"admin_key"`
	Tracing  Tracing `json:"tracing"`
	// DiscoveryInterval is how often DNS-discovered backends are
	// re-resolved.
	DiscoveryInterval Duration `json:"discovery_interval"`
	// MaxConcurrentPerCaller caps requests in flight for one caller (API
	// key, or client IP without keys); more get 429. 0 disables the cap.
	MaxConcurrentPerCaller int `json:"max_concurrent_per_caller"`
	// RedisTimeout bounds each Redis call made for rate limits and budgets.
	// Defaults to 250ms.
	RedisTimeout Duration `json:"redis_timeout"`
	// UpstreamTimeout limits the wait for a backend's response headers, which
	// for a non-streaming request means the whole generation.
	UpstreamTimeout Duration `json:"upstream_timeout"`
	// StreamIdleTimeout limits the gap between chunks of a response.
	StreamIdleTimeout Duration `json:"stream_idle_timeout"`
	// TrustedProxies lists the CIDR ranges of load balancers in front of the
	// gateway. Only requests arriving from them have X-Forwarded-For believed.
	TrustedProxies []netip.Prefix `json:"trusted_proxies"`
}

// checkHTTPURL requires an absolute http(s) URL. Its errors never quote the
// URL, which may contain credentials.
func checkHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("not a valid URL")
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("must look like http://host:port")
	}
	return nil
}

// secureOrLocal reports whether raw is https, or http to a loopback host.
func secureOrLocal(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	host := u.Hostname()
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || (err == nil && ip.IsLoopback())
}

var envRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// expandSecret replaces each ${VAR} in s with that environment variable.
func expandSecret(s string) (string, error) {
	var missing string
	out := envRef.ReplaceAllStringFunc(s, func(ref string) string {
		name := envRef.FindStringSubmatch(ref)[1]
		v, ok := os.LookupEnv(name)
		if !ok || v == "" {
			missing = name
		}
		return v
	})
	if missing != "" {
		return "", fmt.Errorf("environment variable %s is not set", missing)
	}
	// Secrets read from files and Kubernetes often end in a newline, which no
	// header can carry and no client will send.
	return strings.TrimSpace(out), nil
}

// expandSecrets resolves ${VAR} in the fields that hold credentials.
func (c *Config) expandSecrets() (err error) {
	for i := range c.Backends {
		if c.Backends[i].APIKey, err = expandSecret(c.Backends[i].APIKey); err != nil {
			return fmt.Errorf("backend %s api_key: %w", c.Backends[i].Name, err)
		}
	}
	for i := range c.APIKeys {
		if c.APIKeys[i].Key, err = expandSecret(c.APIKeys[i].Key); err != nil {
			return fmt.Errorf("api_keys[%d]: %w", i, err)
		}
	}
	for k, v := range c.Tracing.Headers {
		if c.Tracing.Headers[k], err = expandSecret(v); err != nil {
			return fmt.Errorf("tracing.headers[%s]: %w", k, err)
		}
	}
	if c.AdminKey, err = expandSecret(c.AdminKey); err != nil {
		return fmt.Errorf("admin_key: %w", err)
	}
	if c.RateLimit.RedisAddr, err = expandSecret(c.RateLimit.RedisAddr); err != nil {
		return fmt.Errorf("rate_limit.redis_addr: %w", err)
	}
	if c.Usage.RedisAddr, err = expandSecret(c.Usage.RedisAddr); err != nil {
		return fmt.Errorf("usage.redis_addr: %w", err)
	}
	for field, v := range map[string]*string{
		"nucladb_api_key": &c.Cache.NuclaDBAPIKey, "embedding_api_key": &c.Cache.EmbeddingAPIKey, "encryption_key": &c.Cache.EncryptionKey,
	} {
		if *v, err = expandSecret(*v); err != nil {
			return fmt.Errorf("cache.%s: %w", field, err)
		}
	}
	return nil
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config %s: %w", path, err)
	}

	cfg := &Config{
		HealthCheckInterval:   Duration(10 * time.Second),
		HealthCheckTimeout:    Duration(2 * time.Second),
		Cache:                 Cache{TTL: Duration(24 * time.Hour)},
		Usage:                 Usage{BudgetWindow: Duration(24 * time.Hour), DefaultReserveTokens: 1024},
		RedisTimeout:          Duration(250 * time.Millisecond),
		MaxRequestBodyBytes:   16 << 20,
		MaxConcurrentRequests: 1024,
		MaxBufferedBodyBytes:  512 << 20,
		QueueTimeout:          Duration(10 * time.Second),
		DiscoveryInterval:     Duration(10 * time.Second),
		ShutdownTimeout:       Duration(30 * time.Second),
		UpstreamTimeout:       Duration(5 * time.Minute),
		StreamIdleTimeout:     Duration(2 * time.Minute),
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(cfg); err != nil {
		return nil, fmt.Errorf("parsing config %s: %w", path, err)
	}
	if dec.More() {
		return nil, fmt.Errorf("parsing config %s: unexpected data after the JSON object", path)
	}
	if err := cfg.expandSecrets(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if cfg.LoadBalancing == "" {
		cfg.LoadBalancing = "round_robin"
	}
	switch cfg.LoadBalancing {
	case "round_robin", "least_pending", "weighted", "prefix_affinity", "least_latency":
	default:
		return nil, fmt.Errorf("config %s: unknown load_balancing %q (want round_robin, least_pending, weighted, prefix_affinity, or least_latency)", path, cfg.LoadBalancing)
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":8081"
	}
	if _, _, err := net.SplitHostPort(cfg.ListenAddr); err != nil {
		return nil, fmt.Errorf("config %s: listen_addr: %w", path, err)
	}
	if cfg.HealthCheckPath == "" {
		cfg.HealthCheckPath = "/"
	}
	if cfg.UpstreamTimeout <= 0 || cfg.StreamIdleTimeout <= 0 {
		return nil, fmt.Errorf("config %s: upstream_timeout and stream_idle_timeout must be positive", path)
	}
	if cfg.ShutdownTimeout <= 0 {
		return nil, fmt.Errorf("config %s: shutdown_timeout must be positive", path)
	}
	if cfg.Tracing.OTLPEndpoint != "" {
		if err := checkHTTPURL(cfg.Tracing.OTLPEndpoint); err != nil {
			return nil, fmt.Errorf("config %s: tracing.otlp_endpoint: %w", path, err)
		}
	}
	if cfg.Tracing.SampleRatio == nil {
		one := 1.0
		cfg.Tracing.SampleRatio = &one
	}
	if r := *cfg.Tracing.SampleRatio; r < 0 || r > 1 {
		return nil, fmt.Errorf("config %s: tracing.sample_ratio must be between 0 and 1", path)
	}
	if cfg.Tracing.ServiceName == "" {
		cfg.Tracing.ServiceName = "inferoute"
	}
	if cfg.AdminKey != "" && len(cfg.AdminKey) < 16 {
		return nil, fmt.Errorf("config %s: admin_key must be at least 16 characters", path)
	}
	if slices.ContainsFunc(cfg.APIKeys, func(k APIKey) bool { return cfg.AdminKey != "" && k.Key == cfg.AdminKey }) {
		return nil, fmt.Errorf("config %s: admin_key must not also be an api_keys entry", path)
	}
	if cfg.DiscoveryInterval <= 0 {
		return nil, fmt.Errorf("config %s: discovery_interval must be positive", path)
	}
	if cfg.QueueSize < 0 || cfg.QueueTimeout <= 0 {
		return nil, fmt.Errorf("config %s: queue_size must not be negative and queue_timeout must be positive", path)
	}
	if cfg.MaxBufferedBodyBytes != 0 && cfg.MaxBufferedBodyBytes < cfg.MaxRequestBodyBytes {
		return nil, fmt.Errorf("config %s: max_buffered_body_bytes must be 0 (no limit) or at least max_request_body_bytes", path)
	}
	if cfg.MaxConcurrentRequests < 0 || cfg.MaxConcurrentPerCaller < 0 {
		return nil, fmt.Errorf("config %s: max_concurrent_requests and max_concurrent_per_caller must not be negative", path)
	}
	if (cfg.TLSCertFile == "") != (cfg.TLSKeyFile == "") {
		return nil, fmt.Errorf("config %s: tls_cert_file and tls_key_file must be set together", path)
	}
	if cfg.ShutdownDrainDelay < 0 {
		return nil, fmt.Errorf("config %s: shutdown_drain_delay must not be negative", path)
	}
	if cfg.ProxyPaths == nil {
		cfg.ProxyPaths = []string{"/v1/chat/completions", "/v1/completions", "/v1/embeddings"}
	}
	for _, p := range cfg.ProxyPaths {
		if !strings.HasPrefix(p, "/v1/") || strings.Contains(p, "..") || strings.Contains(p, "//") || p != urlpath.Clean(p) {
			return nil, fmt.Errorf("config %s: proxy_paths: %q must be a clean path under /v1/", path, p)
		}
	}
	if cfg.RedisTimeout <= 0 {
		return nil, fmt.Errorf("config %s: redis_timeout must be positive", path)
	}
	if cfg.MaxRequestBodyBytes <= 0 {
		return nil, fmt.Errorf("config %s: max_request_body_bytes must be positive", path)
	}
	if cfg.HealthCheckInterval <= 0 {
		return nil, fmt.Errorf("config %s: health_check_interval must be positive", path)
	}
	if cfg.HealthCheckTimeout <= 0 {
		return nil, fmt.Errorf("config %s: health_check_timeout must be positive", path)
	}
	if !strings.HasPrefix(cfg.HealthCheckPath, "/") {
		return nil, fmt.Errorf("config %s: health_check_path must start with /", path)
	}
	if len(cfg.Backends) == 0 {
		return nil, fmt.Errorf("config %s: no backends configured", path)
	}
	urlByName := make(map[string]string, len(cfg.Backends))
	for i, b := range cfg.Backends {
		if b.HealthCheckPath != "" && !strings.HasPrefix(b.HealthCheckPath, "/") {
			return nil, fmt.Errorf("config %s: backend %s: health_check_path must start with /", path, b.Name)
		}
		if prev, ok := urlByName[b.Name]; ok && prev != b.URL {
			return nil, fmt.Errorf("config %s: backend name %q is used for two different urls", path, b.Name)
		}
		urlByName[b.Name] = b.URL
		if b.Name == "" || b.URL == "" || len(b.Models) == 0 {
			return nil, fmt.Errorf("config %s: backends[%d] missing name, url, or models", path, i)
		}
		if err := checkHTTPURL(b.URL); err != nil {
			return nil, fmt.Errorf("config %s: backend %s url: %w", path, b.Name, err)
		}
		if b.PathPrefix != "" && !strings.HasPrefix(b.PathPrefix, "/") {
			return nil, fmt.Errorf("config %s: backend %s path_prefix must start with /", path, b.Name)
		}
		if b.Weight < 0 {
			return nil, fmt.Errorf("config %s: backend %s weight must not be negative", path, b.Name)
		}
		if b.MaxConcurrent < 0 {
			return nil, fmt.Errorf("config %s: backend %s max_concurrent must not be negative", path, b.Name)
		}
		switch b.Discover {
		case "":
		case "dns":
			// An address in place of the name would fail TLS checks, and
			// a literal IP has nothing to discover.
			u, _ := url.Parse(b.URL)
			if _, err := netip.ParseAddr(u.Hostname()); u.Scheme != "http" || err == nil {
				return nil, fmt.Errorf("config %s: backend %s: discover \"dns\" needs an http:// URL with a host name", path, b.Name)
			}
		default:
			return nil, fmt.Errorf("config %s: backend %s: unknown discover %q (want \"dns\")", path, b.Name, b.Discover)
		}
	}

	names := map[string]bool{}
	for i, k := range cfg.APIKeys {
		where := fmt.Sprintf("api_keys[%d]", i)
		if k.Name != "" {
			where = fmt.Sprintf("api_keys[%d] (%s)", i, k.Name)
			if names[k.Name] {
				return nil, fmt.Errorf("config %s: %s: name is used by another key", path, where)
			}
			names[k.Name] = true
		}
		switch {
		case strings.TrimSpace(k.Key) == "":
			return nil, fmt.Errorf("config %s: %s: key is empty", path, where)
		case k.BudgetTokens < 0, k.MaxConcurrent < 0:
			return nil, fmt.Errorf("config %s: %s: limits must not be negative", path, where)
		case k.RateLimit != nil && (k.RateLimit.RequestsPerSecond <= 0 || k.RateLimit.Burst < 1):
			return nil, fmt.Errorf("config %s: %s: rate_limit needs requests_per_second > 0 and burst >= 1", path, where)
		}
	}

	served := make(map[string]bool)
	for _, b := range cfg.Backends {
		for _, m := range b.Models {
			served[m] = true
		}
	}
	for alias, target := range cfg.ModelAliases {
		if !served[target] {
			return nil, fmt.Errorf("config %s: model_aliases[%q] points at %q, which no backend serves", path, alias, target)
		}
	}
	for model, fbs := range cfg.ModelFallbacks {
		if !served[model] {
			return nil, fmt.Errorf("config %s: model_fallbacks has %q, which no backend serves (use the served name, not an alias)", path, model)
		}
		for _, fb := range fbs {
			if !served[fb] || fb == model {
				return nil, fmt.Errorf("config %s: model_fallbacks[%q] lists %q, which must be a different model a backend serves", path, model, fb)
			}
		}
	}
	for i, k := range cfg.APIKeys {
		for _, m := range k.Models {
			if !served[m] {
				return nil, fmt.Errorf("config %s: api_keys[%d] allows model %q, which no backend serves (list the served name, not an alias)", path, i, m)
			}
		}
	}

	if cfg.RateLimit.Enabled {
		if cfg.RateLimit.RequestsPerSecond <= 0 {
			return nil, fmt.Errorf("config %s: rate_limit.requests_per_second must be positive", path)
		}
		if cfg.RateLimit.Burst < 0 {
			return nil, fmt.Errorf("config %s: rate_limit.burst must not be negative", path)
		}
		if cfg.RateLimit.Burst == 0 {
			cfg.RateLimit.Burst = 1
		}
	}
	if cfg.Usage.BudgetTokens < 0 {
		return nil, fmt.Errorf("config %s: usage.budget_tokens must not be negative", path)
	}
	if cfg.Usage.DefaultReserveTokens < 0 {
		return nil, fmt.Errorf("config %s: usage.default_reserve_tokens must not be negative", path)
	}
	if cfg.Usage.BudgetWindow < Duration(time.Second) {
		return nil, fmt.Errorf("config %s: usage.budget_window must be at least 1s", path)
	}
	if cfg.Cache.Enabled {
		if cfg.Cache.NuclaDBAddr == "" || cfg.Cache.EmbeddingBackendAddr == "" || cfg.Cache.EmbeddingModel == "" {
			return nil, fmt.Errorf("config %s: cache.enabled requires nucladb_addr, embedding_backend_addr, and embedding_model", path)
		}
		for field, addr := range map[string]string{
			"nucladb_addr":           cfg.Cache.NuclaDBAddr,
			"embedding_backend_addr": cfg.Cache.EmbeddingBackendAddr,
		} {
			if err := checkHTTPURL(addr); err != nil {
				return nil, fmt.Errorf("config %s: cache.%s: %w", path, field, err)
			}
			if !cfg.Cache.AllowPlaintext && !secureOrLocal(addr) {
				return nil, fmt.Errorf("config %s: cache.%s uses http:// to a remote host; use https:// or set cache.allow_plaintext", path, field)
			}
		}
		if len(cfg.APIKeys) == 0 && !cfg.Cache.AllowWithoutAPIKeys {
			return nil, fmt.Errorf("config %s: cache.enabled needs api_keys, so cached answers belong to a caller; set cache.allow_without_api_keys to scope them per client address instead", path)
		}
		switch cfg.Cache.Mode {
		case "":
			cfg.Cache.Mode = "exact"
		case "exact", "semantic":
		default:
			return nil, fmt.Errorf("config %s: cache.mode must be exact or semantic", path)
		}
		if cfg.Cache.MaxDistance == nil {
			d := float32(0.05)
			cfg.Cache.MaxDistance = &d
		}
		// Cosine distance runs from 0 (identical) to 2 (opposite).
		if *cfg.Cache.MaxDistance < 0 || *cfg.Cache.MaxDistance > 2 {
			return nil, fmt.Errorf("config %s: cache.max_distance must be between 0 and 2", path)
		}
		if cfg.Cache.TTL < 0 || cfg.Cache.LookupTimeout < 0 {
			return nil, fmt.Errorf("config %s: cache.ttl and cache.lookup_timeout must not be negative", path)
		}
		if cfg.Cache.TenantID == "" {
			cfg.Cache.TenantID = "inferoute-cache"
		}
	}
	return cfg, nil
}
