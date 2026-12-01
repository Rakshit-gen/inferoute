//go:build e2e

// The e2e test builds the real binary and drives it the way an operator
// would: a config file, signals and the admin API over a real socket.
// Run it with: go test -tags e2e -run E2E ./cmd/inferouted
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	e2eClientKey = "e2e-client-key-0001"
	e2eAdminKey  = "e2e-admin-key-0000001"
)

// fakeBackend answers chat completions as name. With slow set it streams
// five chunks 200ms apart.
func fakeBackend(t *testing.T, name string, slow bool) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			return // health checks
		}
		if !slow {
			fmt.Fprintf(w, `{"id":"x","choices":[{"message":{"content":%q}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`, name)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for i := range 5 {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"%d\"}}]}\n\n", i)
			w.(http.Flusher).Flush()
			time.Sleep(200 * time.Millisecond)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func writeConfig(t *testing.T, path, addr string, backends ...string) {
	cfg := fmt.Sprintf(`{
  "listen_addr": %q,
  "health_check_path": "/",
  "health_check_interval": "200ms",
  "shutdown_drain_delay": "0s",
  "shutdown_timeout": "10s",
  "api_keys": [%q],
  "admin_key": %q,
  "backends": [%s]
}`, addr, e2eClientKey, e2eAdminKey, strings.Join(backends, ","))
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

func backendJSON(name, url, model string) string {
	return fmt.Sprintf(`{"name":%q,"url":%q,"models":[%q]}`, name, url, model)
}

type gateway struct {
	t    *testing.T
	base string
	cmd  *exec.Cmd
	logs *syncBuffer
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func (g *gateway) do(method, path, key, body string) (*http.Response, string) {
	g.t.Helper()
	req, _ := http.NewRequest(method, g.base+path, strings.NewReader(body))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatalf("%s %s: %v\nlogs:\n%s", method, path, err, g.logs)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(b)
}

func (g *gateway) chat(model string) (*http.Response, string) {
	return g.do(http.MethodPost, "/v1/chat/completions", e2eClientKey, `{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`)
}

// eventually retries check until it passes or 5s pass.
func (g *gateway) eventually(what string, check func() bool) {
	g.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if check() {
			return
		}
	}
	g.t.Fatalf("timed out waiting for %s\nlogs:\n%s", what, g.logs)
}

func TestE2E(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "inferouted")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	a, slow, b := fakeBackend(t, "a", false), fakeBackend(t, "slow", true), fakeBackend(t, "b", false)
	cfgPath := filepath.Join(dir, "config.json")
	writeConfig(t, cfgPath, addr, backendJSON("a", a, "m"), backendJSON("slow", slow, "s"))

	g := &gateway{t: t, base: "http://" + addr, logs: &syncBuffer{}}
	g.cmd = exec.Command(bin, "-config", cfgPath)
	g.cmd.Stdout, g.cmd.Stderr = g.logs, g.logs
	if err := g.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- g.cmd.Wait() }()
	t.Cleanup(func() {
		if g.cmd.ProcessState == nil {
			g.cmd.Process.Kill()
			<-exited
		}
	})

	g.eventually("/readyz", func() bool {
		resp, err := http.Get(g.base + "/readyz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 200
	})

	t.Run("routes and authenticates", func(t *testing.T) {
		if resp, body := g.chat("m"); resp.StatusCode != 200 || resp.Header.Get("X-Inferoute-Backend") != "a" {
			t.Fatalf("%d via %q: %s", resp.StatusCode, resp.Header.Get("X-Inferoute-Backend"), body)
		}
		if resp, _ := g.do(http.MethodPost, "/v1/chat/completions", "", `{"model":"m"}`); resp.StatusCode != 401 {
			t.Fatalf("no key: %d", resp.StatusCode)
		}
		if resp, _ := g.do(http.MethodGet, "/admin/state", e2eClientKey, ""); resp.StatusCode != 401 {
			t.Fatalf("client key on /admin: %d", resp.StatusCode)
		}
	})

	t.Run("admin drain and undrain", func(t *testing.T) {
		if resp, body := g.do(http.MethodPost, "/admin/backends/a/drain", e2eAdminKey, ""); resp.StatusCode != 200 {
			t.Fatalf("drain: %d %s", resp.StatusCode, body)
		}
		if resp, _ := g.chat("m"); resp.StatusCode != 503 {
			t.Fatalf("drained backend still served: %d", resp.StatusCode)
		}
		g.do(http.MethodPost, "/admin/backends/a/undrain", e2eAdminKey, "")
		if resp, body := g.chat("m"); resp.StatusCode != 200 {
			t.Fatalf("after undrain: %d %s", resp.StatusCode, body)
		}
	})

	t.Run("SIGHUP reloads the config", func(t *testing.T) {
		writeConfig(t, cfgPath, addr, backendJSON("a", a, "m"), backendJSON("slow", slow, "s"), backendJSON("b", b, "m2"))
		g.cmd.Process.Signal(syscall.SIGHUP)
		g.eventually("model m2 after SIGHUP", func() bool {
			resp, _ := g.chat("m2")
			return resp.StatusCode == 200 && resp.Header.Get("X-Inferoute-Backend") == "b"
		})
	})

	t.Run("a broken config is refused and the old one kept", func(t *testing.T) {
		os.WriteFile(cfgPath, []byte(`{"backends": [`), 0o600)
		if resp, body := g.do(http.MethodPost, "/admin/reload", e2eAdminKey, ""); resp.StatusCode != 422 {
			t.Fatalf("reload of a broken file: %d %s", resp.StatusCode, body)
		}
		if resp, _ := g.chat("m2"); resp.StatusCode != 200 {
			t.Fatalf("old config lost: %d", resp.StatusCode)
		}
	})

	t.Run("SIGTERM lets an open stream finish", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodPost, g.base+"/v1/chat/completions", strings.NewReader(`{"model":"s","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Authorization", "Bearer "+e2eClientKey)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("stream: %v %v", err, resp)
		}
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Scan() // the first chunk is through; now stop the gateway
		g.cmd.Process.Signal(syscall.SIGTERM)
		var done bool
		for sc.Scan() {
			done = done || sc.Text() == "data: [DONE]"
		}
		if !done {
			t.Fatalf("stream cut short by shutdown\nlogs:\n%s", g.logs)
		}
		select {
		case err := <-exited:
			if err != nil {
				t.Fatalf("exit: %v\nlogs:\n%s", err, g.logs)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("did not exit after SIGTERM")
		}
	})
}
