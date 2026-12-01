package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const adminKey = "admin-key-0123456789"

func send(h http.Handler, method, path string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func adminApp(t *testing.T) *app {
	a := testApp(t, "client-key")
	cfg := *a.cfg.Load()
	cfg.AdminKey = adminKey
	a.cfg.Store(&cfg)
	return a
}

func TestAdminIsOffWithoutAKey(t *testing.T) {
	if rec := send(testApp(t).routes(), http.MethodGet, "/admin/state"); rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestAdminNeedsTheAdminKey(t *testing.T) {
	h := adminApp(t).routes()
	for _, auth := range []string{"", "Bearer client-key", "Bearer " + adminKey + "x"} {
		if rec := send(h, http.MethodGet, "/admin/state", "Authorization", auth); rec.Code != http.StatusUnauthorized {
			t.Errorf("%q: status %d", auth, rec.Code)
		}
	}
	if rec := send(h, http.MethodGet, "/admin/state", "Authorization", "Bearer "+adminKey); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"backends"`) {
		t.Fatalf("state: %d %s", rec.Code, rec.Body)
	}
}

func TestDrainTakesABackendOutOfRotation(t *testing.T) {
	a := adminApp(t)
	h := a.routes()
	auth := []string{"Authorization", "Bearer " + adminKey}
	if rec := send(h, http.MethodPost, "/admin/backends/a/drain", auth...); rec.Code != 200 {
		t.Fatalf("drain: %d %s", rec.Code, rec.Body)
	}
	if s := a.h.CurrentPool().Snapshot()[0]; !s.Drained || s.Healthy {
		t.Fatalf("after drain: %+v", s)
	}
	// The only backend is drained, so a request has nowhere to go.
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"m"}`))
	req.Header.Set("Authorization", "Bearer client-key")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("request to a drained backend: %d", rec.Code)
	}
	if rec := send(h, http.MethodPost, "/admin/backends/a/undrain", auth...); rec.Code != 200 || a.h.CurrentPool().Snapshot()[0].Drained {
		t.Fatalf("undrain: %d", rec.Code)
	}
	if rec := send(h, http.MethodPost, "/admin/backends/nope/drain", auth...); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown backend: %d", rec.Code)
	}
}

func TestDrainSurvivesReloadAndAdminReloadWorks(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer up.Close()
	path := filepath.Join(t.TempDir(), "c.json")
	write := func(lb string) {
		body := `{"admin_key":"` + adminKey + `","load_balancing":"` + lb + `","health_check_path":"/","backends":[{"name":"a","url":"` + up.URL + `","models":["m"]}]}`
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("round_robin")
	a := adminApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := context.CancelFunc(func() {})
	if err := a.reload(ctx, path, &stop); err != nil {
		t.Fatal(err)
	}
	go a.run(ctx, path, nil, time.Hour, &stop)

	h := a.routes()
	auth := []string{"Authorization", "Bearer " + adminKey}
	send(h, http.MethodPost, "/admin/backends/a/drain", auth...)
	write("least_latency")
	if rec := send(h, http.MethodPost, "/admin/reload", auth...); rec.Code != 200 {
		t.Fatalf("reload: %d %s", rec.Code, rec.Body)
	}
	if a.cfg.Load().LoadBalancing != "least_latency" {
		t.Fatal("admin reload did not apply the file")
	}
	if !a.h.CurrentPool().Snapshot()[0].Drained {
		t.Fatal("a reload undrained the backend")
	}
	if err := os.WriteFile(path, []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := send(h, http.MethodPost, "/admin/reload", auth...); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad file: %d", rec.Code)
	}
}
