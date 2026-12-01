package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/apierr"
)

// adminRoutes serves /admin/ for callers presenting key. With no key it
// serves nothing, so the routes do not exist.
func (a *app) adminRoutes(key string) http.Handler {
	if key == "" {
		return http.NotFoundHandler()
	}
	mux := http.NewServeMux()
	want := sha256.Sum256([]byte(key))
	mux.HandleFunc("GET /admin/state", a.adminState)
	mux.HandleFunc("POST /admin/backends/{name}/drain", func(w http.ResponseWriter, r *http.Request) { a.adminDrain(w, r, true) })
	mux.HandleFunc("POST /admin/backends/{name}/undrain", func(w http.ResponseWriter, r *http.Request) { a.adminDrain(w, r, false) })
	mux.HandleFunc("POST /admin/reload", a.adminReload)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		got := sha256.Sum256([]byte(token))
		if !ok || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			apierr.Write(w, http.StatusUnauthorized, apierr.Authentication, "invalid_admin_key", "this route needs the admin key")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (a *app) adminState(w http.ResponseWriter, r *http.Request) {
	cfg := a.cfg.Load()
	writeJSON(w, map[string]any{
		"backends":       a.h.CurrentPool().Snapshot(),
		"queued":         a.h.Queued(),
		"load_balancing": cfg.LoadBalancing,
		"draining":       a.draining.Load(),
		"reloaded_at":    time.Unix(a.reloadedAt.Load(), 0).UTC().Format(time.RFC3339),
		"version":        version,
	})
}

func (a *app) adminDrain(w http.ResponseWriter, r *http.Request, drain bool) {
	matched := a.h.CurrentPool().SetDrained(r.PathValue("name"), drain)
	if len(matched) == 0 {
		apierr.Write(w, http.StatusNotFound, apierr.InvalidRequest, "backend_not_found", "no backend has that name")
		return
	}
	writeJSON(w, map[string]any{"backends": matched, "drained": drain})
}

// adminReload asks the reload goroutine to reload and waits for the result.
func (a *app) adminReload(w http.ResponseWriter, r *http.Request) {
	done := make(chan error, 1)
	select {
	case a.reloads <- done:
	case <-r.Context().Done():
		return
	}
	select {
	case err := <-done:
		if err != nil {
			apierr.Write(w, http.StatusUnprocessableEntity, apierr.InvalidRequest, "reload_failed", err.Error())
			return
		}
		writeJSON(w, map[string]any{"reloaded": true})
	case <-r.Context().Done():
	}
}

// run applies reloads (SIGHUP or /admin/reload) and DNS refreshes, one at a
// time, until ctx ends.
func (a *app) run(ctx context.Context, path string, hup <-chan os.Signal, interval time.Duration, stopHealth *context.CancelFunc) {
	refresh := time.NewTicker(interval)
	defer refresh.Stop()
	reload := func() error {
		err := a.reload(ctx, path, stopHealth)
		if err != nil {
			log.Printf("inferouted: reload: %v (keeping current config)", err)
		} else {
			log.Printf("inferouted: reloaded config from %s", path)
		}
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-refresh.C:
			a.rediscover(ctx, stopHealth)
		case <-hup:
			reload()
		case done := <-a.reloads:
			done <- reload()
		}
	}
}
