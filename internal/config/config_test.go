package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// load writes body to a temp file and loads it.
func load(t *testing.T, body string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

const oneBackend = `"backends":[{"name":"a","url":"http://a:1","models":["m"]}]`

func wantErr(t *testing.T, body, substr string) {
	t.Helper()
	_, err := load(t, body)
	if err == nil || !strings.Contains(err.Error(), substr) {
		t.Fatalf("Load error = %v, want one containing %q", err, substr)
	}
}

func TestDefaults(t *testing.T) {
	cfg, err := load(t, `{`+oneBackend+`}`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":8081" || cfg.HealthCheckPath != "/" || cfg.LoadBalancing != "round_robin" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if time.Duration(cfg.HealthCheckInterval) != 10*time.Second {
		t.Fatalf("HealthCheckInterval = %v", cfg.HealthCheckInterval)
	}
}

func TestRejectsUnknownField(t *testing.T) {
	wantErr(t, `{"api_key":["k"],`+oneBackend+`}`, "api_key")
}

func TestRejectsTrailingData(t *testing.T) {
	wantErr(t, `{`+oneBackend+`} {}`, "unexpected data")
}

func TestBackendErrorOmitsAPIKey(t *testing.T) {
	_, err := load(t, `{"backends":[{"name":"a","api_key":"sk-secret"}]}`)
	if err == nil || strings.Contains(err.Error(), "sk-secret") {
		t.Fatalf("error must exist and omit the key, got %v", err)
	}
}

func TestRejectsEmptyAPIKey(t *testing.T) {
	wantErr(t, `{"api_keys":[""],`+oneBackend+`}`, "api_keys[0]")
}

func TestExpandsSecretsFromEnv(t *testing.T) {
	t.Setenv("GW_KEY", "sk-env")
	t.Setenv("UP_KEY", "up-env")
	cfg, err := load(t, `{"api_keys":["${GW_KEY}"],"backends":[{"name":"a","url":"http://a:1","models":["m"],"api_key":"${UP_KEY}"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKeys[0].Key != "sk-env" || cfg.Backends[0].APIKey != "up-env" {
		t.Fatalf("secrets not expanded: %+v", cfg)
	}
}

func TestUnsetSecretIsAnError(t *testing.T) {
	wantErr(t, `{"api_keys":["${INFEROUTE_TEST_UNSET}"],`+oneBackend+`}`, "INFEROUTE_TEST_UNSET")
}

func TestRejectsBadBackendFields(t *testing.T) {
	for name, b := range map[string]string{
		"no scheme":  `{"name":"a","url":"localhost:11434","models":["m"]}`,
		"ftp":        `{"name":"a","url":"ftp://h","models":["m"]}`,
		"prefix":     `{"name":"a","url":"http://h","models":["m"],"path_prefix":"openai"}`,
		"neg weight": `{"name":"a","url":"http://h","models":["m"],"weight":-1}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load(t, `{"backends":[`+b+`]}`); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestRejectsDuplicateBackendName(t *testing.T) {
	wantErr(t, `{"backends":[{"name":"a","url":"http://x","models":["m"]},{"name":"a","url":"http://y","models":["n"]}]}`, "two different urls")
}

func TestRejectsBadHealthCheck(t *testing.T) {
	wantErr(t, `{"health_check_interval":"0s",`+oneBackend+`}`, "health_check_interval")
	wantErr(t, `{"health_check_path":"healthz",`+oneBackend+`}`, "health_check_path")
}

func TestRejectsBadListenAddr(t *testing.T) {
	wantErr(t, `{"listen_addr":"8081",`+oneBackend+`}`, "listen_addr")
}

func TestRejectsBadRateLimit(t *testing.T) {
	wantErr(t, `{"rate_limit":{"enabled":true},`+oneBackend+`}`, "requests_per_second")
	wantErr(t, `{"rate_limit":{"enabled":true,"requests_per_second":1,"burst":-1},`+oneBackend+`}`, "burst")
}

func TestRejectsBadCache(t *testing.T) {
	ok := `"enabled":true,"nucladb_addr":"https://n","embedding_backend_addr":"http://localhost:1","embedding_model":"m"`
	keys := `"api_keys":["k"],`
	wantErr(t, `{`+keys+`"cache":{"enabled":true,"nucladb_addr":"n:1","embedding_backend_addr":"http://localhost:1","embedding_model":"m"},`+oneBackend+`}`, "nucladb_addr")
	wantErr(t, `{`+keys+`"cache":{`+ok+`,"max_distance":3},`+oneBackend+`}`, "max_distance")
	wantErr(t, `{`+keys+`"cache":{`+ok+`,"mode":"fuzzy"},`+oneBackend+`}`, "cache.mode")
	wantErr(t, `{`+keys+`"cache":{"enabled":true,"nucladb_addr":"http://nucladb:8080","embedding_backend_addr":"http://localhost:1","embedding_model":"m"},`+oneBackend+`}`, "allow_plaintext")
	wantErr(t, `{"cache":{`+ok+`},`+oneBackend+`}`, "api_keys")
}

func TestCacheDefaults(t *testing.T) {
	cfg, err := load(t, `{"api_keys":["k"],"cache":{"enabled":true,"nucladb_addr":"http://127.0.0.1:1","embedding_backend_addr":"http://localhost:1","embedding_model":"m","max_distance":0},`+oneBackend+`}`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Cache.Mode != "exact" || *cfg.Cache.MaxDistance != 0 {
		t.Fatalf("mode %q, max_distance %v: an explicit 0 must stay 0", cfg.Cache.Mode, *cfg.Cache.MaxDistance)
	}
}

func TestRejectsDanglingAlias(t *testing.T) {
	wantErr(t, `{"model_aliases":{"gpt-4":"nope"},`+oneBackend+`}`, "no backend serves")
}

func TestParsesTrustedProxies(t *testing.T) {
	cfg, err := load(t, `{"trusted_proxies":["10.0.0.0/8"],`+oneBackend+`}`)
	if err != nil || len(cfg.TrustedProxies) != 1 {
		t.Fatalf("cfg = %+v, err = %v", cfg, err)
	}
	if _, err := load(t, `{"trusted_proxies":["nope"],`+oneBackend+`}`); err == nil {
		t.Fatal("expected an invalid CIDR to be rejected")
	}
}

func TestRejectsBadHealthTimeout(t *testing.T) {
	wantErr(t, `{"health_check_timeout":"0s",`+oneBackend+`}`, "health_check_timeout")
}

func TestNoCORSOriginsByDefault(t *testing.T) {
	cfg, err := load(t, `{`+oneBackend+`}`)
	if err != nil || len(cfg.CORSOrigins) != 0 {
		t.Fatalf("origins = %v, err = %v", cfg.CORSOrigins, err)
	}
}

func TestUsageConfig(t *testing.T) {
	cfg, err := load(t, `{"load_balancing":"prefix_affinity","usage":{"budget_tokens":5000},`+oneBackend+`}`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Usage.BudgetTokens != 5000 || time.Duration(cfg.Usage.BudgetWindow) != 24*time.Hour {
		t.Fatalf("usage = %+v", cfg.Usage)
	}
	wantErr(t, `{"usage":{"budget_tokens":-1},`+oneBackend+`}`, "budget_tokens")
	wantErr(t, `{"usage":{"budget_window":"0s"},`+oneBackend+`}`, "budget_window")
}

func TestAPIKeysTakeStringsOrObjects(t *testing.T) {
	t.Setenv("BATCH_KEY", "sk-batch")
	cfg, err := load(t, `{"api_keys":["sk-plain",{"key":"${BATCH_KEY}","name":"batch","models":["m"],
		"rate_limit":{"requests_per_second":2,"burst":4},"budget_tokens":1000,"max_concurrent":3,"priority":-1}],
		"backends":[{"name":"a","url":"http://a:1","models":["m"]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKeys[0].Key != "sk-plain" || cfg.APIKeys[0].Name != "" {
		t.Fatalf("plain key = %+v", cfg.APIKeys[0])
	}
	k := cfg.APIKeys[1]
	if k.Key != "sk-batch" || k.Name != "batch" || k.RateLimit.Burst != 4 || k.BudgetTokens != 1000 || k.MaxConcurrent != 3 || k.Priority != -1 {
		t.Fatalf("object key = %+v", k)
	}
}

func TestAPIKeyObjectsAreValidated(t *testing.T) {
	back := `"backends":[{"name":"a","url":"http://a:1","models":["m"]}]`
	for name, keys := range map[string]string{
		"unknown field":   `[{"key":"k","budget":5}]`,
		"duplicate name":  `[{"key":"k1","name":"x"},{"key":"k2","name":"x"}]`,
		"unserved model":  `[{"key":"k","models":["nope"]}]`,
		"zero rate":       `[{"key":"k","rate_limit":{"requests_per_second":0,"burst":1}}]`,
		"negative budget": `[{"key":"k","budget_tokens":-1}]`,
		"missing key":     `[{"name":"x"}]`,
	} {
		if _, err := load(t, `{"api_keys":`+keys+`,`+back+`}`); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestModelFallbacksMustBeServed(t *testing.T) {
	back := `"backends":[{"name":"a","url":"http://a:1","models":["big","small"]}]`
	if _, err := load(t, `{"model_fallbacks":{"big":["small"]},`+back+`}`); err != nil {
		t.Fatal(err)
	}
	for _, fb := range []string{`{"big":["nope"]}`, `{"nope":["small"]}`, `{"big":["big"]}`} {
		if _, err := load(t, `{"model_fallbacks":`+fb+`,`+back+`}`); err == nil {
			t.Errorf("%s accepted", fb)
		}
	}
}

func TestDiscoverNeedsAnHTTPHostName(t *testing.T) {
	for url, ok := range map[string]bool{"http://vllm.svc:8000": true, "https://vllm.svc": false, "http://10.0.0.1:8000": false} {
		_, err := load(t, `{"backends":[{"name":"a","url":"`+url+`","models":["m"],"discover":"dns"}]}`)
		if (err == nil) != ok {
			t.Errorf("%s: err = %v", url, err)
		}
	}
	if _, err := load(t, `{"backends":[{"name":"a","url":"http://a:1","models":["m"],"discover":"consul"}]}`); err == nil {
		t.Error("unknown discover accepted")
	}
}

func TestAdminKeyRules(t *testing.T) {
	back := `"backends":[{"name":"a","url":"http://a:1","models":["m"]}]`
	for body, ok := range map[string]bool{
		`{"admin_key":"0123456789abcdef",` + back + `}`:                                 true,
		`{"admin_key":"short",` + back + `}`:                                            false,
		`{"admin_key":"0123456789abcdef","api_keys":["0123456789abcdef"],` + back + `}`: false,
	} {
		if _, err := load(t, body); (err == nil) != ok {
			t.Errorf("%s: err = %v", body, err)
		}
	}
}
