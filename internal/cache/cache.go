// Package cache caches chat responses in NuclaDB.
//
// In the default "exact" mode an entry is found by an id derived from the
// scope and the exact messages, so only an identical request in the same
// scope is ever served from cache; no embedding is needed to look one up.
// In "semantic" mode the prompt is embedded and the nearest entry in the
// same scope is served when it is within MaxDistance and its last user
// message is identical, so earlier turns may be worded differently but the
// question being answered may not.
//
// Entries never hold the prompt in plaintext, only hashes of it. With an
// EncryptionKey the stored response is sealed with AES-GCM under a key
// derived per scope.
//
// NuclaDB's cosine-metric "score" is a distance (1 - cosine similarity), not
// a similarity: 0 means identical, larger means further apart.
package cache

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Rakshit-gen/inferoute/internal/jsonscan"
)

type Config struct {
	// Semantic selects nearest-neighbour matching instead of exact matching.
	Semantic             bool
	NuclaDBAddr          string
	NuclaDBAPIKey        string // sent as a bearer token, if set
	EmbeddingBackendAddr string
	EmbeddingAPIKey      string // sent as a bearer token, if set
	EmbeddingModel       string
	MaxDistance          float32
	TenantID             string
	LookupTimeout        time.Duration // 0 means 2 seconds
	TTL                  time.Duration // 0 means entries never expire
	// EncryptionKey, if set, seals stored responses with AES-GCM.
	EncryptionKey string
}

type Cache struct {
	cfg       Config
	client    *http.Client
	downUntil atomic.Int64 // unix nanos; lookups are skipped before this
}

// ErrUnavailable is returned by Lookup while the cache is being bypassed
// after a failure.
var ErrUnavailable = errors.New("cache temporarily bypassed after a failure")

const (
	outageBackoff = 30 * time.Second
	maxErrorBody  = 4 << 10
	maxSearchBody = 8 << 20 // one entry of up to ~1 MiB, JSON-escaped and maybe sealed
)

func New(cfg Config) *Cache {
	cfg.NuclaDBAddr = strings.TrimRight(cfg.NuclaDBAddr, "/")
	cfg.EmbeddingBackendAddr = strings.TrimRight(cfg.EmbeddingBackendAddr, "/")
	if cfg.LookupTimeout <= 0 {
		cfg.LookupTimeout = 2 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 64 // every request goes to the same host or two
	return &Cache{cfg: cfg, client: &http.Client{
		Timeout: 30 * time.Second, Transport: transport,
		// A redirect would hand prompts, keys and answers to another host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// EnsureTenant creates the cache's NuclaDB tenant. It's safe to call every
// startup: an "already exists" error from NuclaDB is not surfaced.
func (c *Cache) EnsureTenant(ctx context.Context) error {
	body, _ := json.Marshal(map[string]string{"tenant_id": c.cfg.TenantID})
	resp, err := c.nucla(ctx, http.MethodPost, "/v1/tenants", body)
	if err != nil {
		return fmt.Errorf("creating cache tenant: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		// NuclaDB reports an existing tenant as 400 InvalidArgument, not 409,
		// so "already exists" is the only reliable signal to ignore here.
		if resp.StatusCode == http.StatusConflict || strings.Contains(string(b), "already exists") {
			return nil
		}
		return fmt.Errorf("creating cache tenant: %s: %s", resp.Status, b)
	}
	return nil
}

// Scope derives the partition a request's entries live in. Only requests
// with the same scope may share a cached response.
func Scope(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// Key identifies a request's messages.
type Key struct {
	exact string // hash of the canonical JSON of every message
	last  string // hash of the last user message
	text  string // what gets embedded in semantic mode
}

// NewKey builds the key for messages. The exact form is their canonical
// JSON, so no two different conversations share it.
func NewKey(messages []Message) Key {
	canonical, _ := json.Marshal(messages)
	var last string
	for _, m := range messages {
		if m.Role == "user" {
			last = m.Content
		}
	}
	return Key{exact: hash(string(canonical)), last: hash(last), text: PromptText(messages)}
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Result is the outcome of a Lookup.
type Result struct {
	Hit         bool
	Body        []byte
	ContentType string    // text/event-stream for a streamed response
	Vector      []float32 // the prompt's embedding in semantic mode, reusable by Store
}

// EnsureTenantLoop retries EnsureTenant with backoff until it succeeds or ctx
// ends.
func (c *Cache) EnsureTenantLoop(ctx context.Context, retry time.Duration) {
	for {
		err := c.EnsureTenant(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		log.Printf("inferoute: cache tenant setup: %v (retrying in %s)", err, retry)
		select {
		case <-time.After(retry):
		case <-ctx.Done():
			return
		}
		retry = min(retry*2, time.Minute)
	}
}

// Lookup returns the entry for key in scope, if there is a live one.
func (c *Cache) Lookup(ctx context.Context, scope string, key Key) (Result, error) {
	if time.Now().UnixNano() < c.downUntil.Load() {
		return Result{}, ErrUnavailable
	}
	lctx, cancel := context.WithTimeout(ctx, c.cfg.LookupTimeout)
	defer cancel()
	var res Result
	var err error
	if c.cfg.Semantic {
		res, err = c.nearest(lctx, scope, key)
	} else {
		res, err = c.exact(lctx, scope, key)
	}
	// Running out of LookupTimeout is the cache's doing; only the caller
	// leaving (ctx, not lctx) is not.
	if err != nil && ctx.Err() == nil {
		c.downUntil.Store(time.Now().Add(outageBackoff).UnixNano())
	}
	return res, err
}

type entry struct {
	Score    float32           `json:"score"`
	Metadata map[string]string `json:"metadata"`
}

// exact fetches the entry by id.
func (c *Cache) exact(ctx context.Context, scope string, key Key) (Result, error) {
	path := "/v1/vectors/" + idFor(scope, key) + "?tenant_id=" + url.QueryEscape(c.cfg.TenantID)
	resp, err := c.nucla(ctx, http.MethodGet, path, nil)
	if err != nil {
		return Result{}, fmt.Errorf("reading cache: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Result{}, nil
	}
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return Result{}, fmt.Errorf("reading cache: %s: %s", resp.Status, b)
	}
	var out struct {
		Vector entry `json:"vector"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSearchBody)).Decode(&out); err != nil {
		return Result{}, fmt.Errorf("decoding cache entry: %w", err)
	}
	// The id is 64 bits of a hash, so the full key is checked too.
	if out.Vector.Metadata["key"] != key.exact {
		return Result{}, nil
	}
	return c.serve(scope, out.Vector.Metadata), nil
}

// nearest embeds the prompt and searches the scope for an entry with the
// same last user message.
func (c *Cache) nearest(ctx context.Context, scope string, key Key) (Result, error) {
	vec, err := c.embed(ctx, key.text)
	if err != nil {
		return Result{}, fmt.Errorf("embedding for cache lookup: %w", err)
	}
	maxScore := c.cfg.MaxDistance
	reqBody, _ := json.Marshal(map[string]any{
		"query": vec, "top_k": 1, "tenant_id": c.cfg.TenantID, "max_score": maxScore,
		"filters": map[string]string{"scope": scope, "last": key.last},
	})
	resp, err := c.nucla(ctx, http.MethodPost, "/v1/search", reqBody)
	if err != nil {
		return Result{}, fmt.Errorf("searching cache: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return Result{}, fmt.Errorf("searching cache: %s: %s", resp.Status, b)
	}
	var result struct {
		Matches []entry `json:"matches"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxSearchBody)).Decode(&result); err != nil {
		return Result{}, fmt.Errorf("decoding cache search response: %w", err)
	}
	for _, m := range result.Matches {
		// Checked again here in case the store ignores a filter.
		if m.Score > maxScore || m.Metadata["scope"] != scope || m.Metadata["last"] != key.last {
			continue
		}
		res := c.serve(scope, m.Metadata)
		res.Vector = vec
		return res, nil
	}
	return Result{Vector: vec}, nil
}

// serve turns a stored entry into a hit, unless it expired or cannot be
// opened.
func (c *Cache) serve(scope string, md map[string]string) Result {
	if md["scope"] != scope || md["response"] == "" || c.expired(md["stored_at"]) {
		return Result{}
	}
	body := []byte(md["response"])
	if md["sealed"] == "1" {
		var err error
		if body, err = c.open(md); err != nil {
			return Result{} // sealed under another key, or tampered with
		}
	} else if c.cfg.EncryptionKey != "" {
		return Result{} // written before encryption was turned on
	}
	ct := md["content_type"]
	if ct == "" {
		ct = "application/json"
	}
	return Result{Hit: true, Body: body, ContentType: ct}
}

func (c *Cache) expired(storedAt string) bool {
	if c.cfg.TTL <= 0 {
		return false
	}
	unix, err := strconv.ParseInt(storedAt, 10, 64)
	return err != nil || time.Since(time.Unix(unix, 0)) > c.cfg.TTL
}

// Store saves response for key in scope. In semantic mode vec may carry the
// embedding from Lookup; nil computes it. In exact mode the vector only
// satisfies the store, which needs one, so it is still embedded.
func (c *Cache) Store(ctx context.Context, scope string, key Key, vec []float32, response []byte, contentType string) error {
	if vec == nil {
		var err error
		if vec, err = c.embed(ctx, key.text); err != nil {
			return fmt.Errorf("embedding for cache store: %w", err)
		}
	}
	md := map[string]string{
		"response": string(response), "content_type": contentType, "scope": scope,
		"key": key.exact, "last": key.last,
		"stored_at": strconv.FormatInt(time.Now().Unix(), 10),
	}
	if c.cfg.EncryptionKey != "" {
		md["response"], md["sealed"] = c.seal(md, response), "1"
	}
	reqBody, _ := json.Marshal(map[string]any{
		"id": idFor(scope, key), "values": vec, "tenant_id": c.cfg.TenantID, "metadata": md,
	})
	resp, err := c.nucla(ctx, http.MethodPost, "/v1/vectors", reqBody)
	if err == nil && resp.StatusCode == http.StatusNotFound {
		// The tenant is gone (the store restarted on an empty disk). It is
		// only created at startup, so recreate it here and try once more.
		resp.Body.Close()
		if err := c.EnsureTenant(ctx); err != nil {
			return fmt.Errorf("storing in cache: %w", err)
		}
		resp, err = c.nucla(ctx, http.MethodPost, "/v1/vectors", reqBody)
	}
	if err != nil {
		return fmt.Errorf("storing in cache: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return fmt.Errorf("storing in cache: %s: %s", resp.Status, b)
	}
	return nil
}

// Sweep deletes entries older than TTL, so the store does not grow with
// entries that can never be served. It does nothing without a TTL.
func (c *Cache) Sweep(ctx context.Context) (int, error) {
	if c.cfg.TTL <= 0 {
		return 0, nil
	}
	cutoff := time.Now().Add(-c.cfg.TTL).Unix()
	reqBody, _ := json.Marshal(map[string]any{
		"tenant_id": c.cfg.TenantID,
		"where":     []map[string]string{{"key": "stored_at", "op": "lt", "value": strconv.FormatInt(cutoff, 10)}},
	})
	resp, err := c.nucla(ctx, http.MethodPost, "/v1/vectors:delete", reqBody)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return 0, fmt.Errorf("%s: %s", resp.Status, b)
	}
	var out struct {
		Deleted json.Number `json:"deleted"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	n, _ := out.Deleted.Int64()
	return int(n), nil
}

// SweepLoop runs Sweep every interval until ctx ends.
func (c *Cache) SweepLoop(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := c.Sweep(ctx); err != nil {
				log.Printf("inferoute: cache sweep: %v", err)
			} else if n > 0 {
				log.Printf("inferoute: cache sweep removed %d expired entries", n)
			}
		}
	}
}

// idFor derives a NuclaDB vector id (a decimal uint64) from scope and key.
func idFor(scope string, key Key) string {
	sum := sha256.Sum256([]byte(scope + "\x00" + key.exact))
	return strconv.FormatUint(binary.BigEndian.Uint64(sum[:8]), 10)
}

// nucla sends a request to NuclaDB with the API key, if any.
func (c *Cache) nucla(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.NuclaDBAddr+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.NuclaDBAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.NuclaDBAPIKey)
	}
	return c.client.Do(req)
}

// scopeAEAD derives the AES key for one scope, so an entry cannot be opened
// under another scope even by someone who can rewrite metadata.
func (c *Cache) scopeAEAD(scope string) cipher.AEAD {
	key, _ := hkdf.Key(sha256.New, []byte(c.cfg.EncryptionKey), nil, "inferoute cache "+scope, 32)
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCM(block)
	return aead
}

// sealedFields is the metadata a sealed response is bound to: changing any
// of it in the store makes the entry unreadable.
func sealedFields(md map[string]string) []byte {
	b, _ := json.Marshal([]string{md["scope"], md["key"], md["last"], md["content_type"], md["stored_at"]})
	return b
}

func (c *Cache) seal(md map[string]string, plain []byte) string {
	aead := c.scopeAEAD(md["scope"])
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, plain, sealedFields(md)))
}

func (c *Cache) open(md map[string]string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(md["response"])
	aead := c.scopeAEAD(md["scope"])
	if err != nil || len(raw) < aead.NonceSize() {
		return nil, errors.New("malformed sealed entry")
	}
	return aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], sealedFields(md))
}

// embed calls an Ollama-compatible /api/embeddings endpoint.
func (c *Cache) embed(ctx context.Context, text string) ([]float32, error) {
	reqBody, _ := json.Marshal(map[string]string{"model": c.cfg.EmbeddingModel, "prompt": text})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.EmbeddingBackendAddr+"/api/embeddings", bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.EmbeddingAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.EmbeddingAPIKey)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, fmt.Errorf("%s: %s", resp.Status, b)
	}

	var out struct {
		Embedding []float32 `json:"embedding"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxErrorBody*64)).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Embedding) == 0 {
		return nil, fmt.Errorf("embedding backend returned an empty vector")
	}
	return out.Embedding, nil
}

// PromptText joins the content of chat messages into the text that gets
// embedded. It is ambiguous (content can contain "\nuser: "), so it is never
// used to tell requests apart.
func PromptText(messages []Message) string {
	parts := make([]string, 0, len(messages))
	for _, m := range messages {
		parts = append(parts, m.Role+": "+m.Content)
	}
	return strings.Join(parts, "\n")
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// maxMessages bounds the conversations worth caching, and the memory spent
// finding out.
const maxMessages = 1024

// ParseMessages decodes a chat "messages" array for caching; raw must be
// valid JSON. ok is false when any message is more than a role and text
// (images, names, tool calls): the key could not represent the rest, and a
// match would be wrong.
func ParseMessages(raw json.RawMessage) (messages []Message, ok bool) {
	if !json.Valid(raw) {
		return nil, false
	}
	for m := range jsonscan.Array(raw) {
		if len(messages) == maxMessages {
			return nil, false
		}
		role, content, ok := pair(m, "role", "content")
		if !ok {
			return nil, false
		}
		var msg Message
		if json.Unmarshal(role, &msg.Role) != nil {
			return nil, false
		}
		if msg.Content, ok = textContent(content); !ok {
			return nil, false
		}
		messages = append(messages, msg)
	}
	return messages, len(messages) > 0
}

// pair returns the values of fields a and b of an object that has no other
// non-null field and neither of them twice. A missing one is null.
func pair(obj []byte, a, b string) (va, vb []byte, ok bool) {
	fields, err := jsonscan.Object(obj)
	if err != nil {
		return nil, nil, false
	}
	for _, f := range fields {
		switch {
		case f.Name == a && va == nil:
			va = f.Value
		case f.Name == b && vb == nil:
			vb = f.Value
		case string(f.Value) != "null":
			return nil, nil, false
		}
	}
	null := []byte("null")
	if va == nil {
		va = null
	}
	if vb == nil {
		vb = null
	}
	return va, vb, true
}

// textContent accepts a string, null, or an array made up only of text parts.
func textContent(raw json.RawMessage) (string, bool) {
	var s string
	if raw[0] != '[' {
		err := json.Unmarshal(raw, &s)
		return s, err == nil
	}
	var texts []string
	for p := range jsonscan.Array(raw) {
		s = "" // decoding null leaves it as it was
		kind, text, ok := pair(p, "type", "text")
		if !ok || len(texts) == maxMessages || string(kind) != `"text"` || json.Unmarshal(text, &s) != nil {
			return "", false
		}
		texts = append(texts, s)
	}
	return strings.Join(texts, "\n"), true
}
