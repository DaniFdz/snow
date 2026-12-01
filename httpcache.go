package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const defaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

type HTTPClient struct {
	http       *http.Client
	cacheDir   string
	noCache    bool
	minSpacing time.Duration
	mu         sync.Mutex
	lastReq    map[string]time.Time
}

func NewHTTPClient(noCache bool) *HTTPClient {
	cacheDir := ""
	if base, err := os.UserCacheDir(); err == nil {
		cacheDir = filepath.Join(base, "snow")
	}
	return &HTTPClient{
		http:       &http.Client{Timeout: 45 * time.Second},
		cacheDir:   cacheDir,
		noCache:    noCache,
		minSpacing: 350 * time.Millisecond,
		lastReq:    make(map[string]time.Time),
	}
}

type cacheEntry struct {
	FetchedAt time.Time `json:"fetched_at"`
	Body      []byte    `json:"body"`
}

func (c *HTTPClient) cachePath(rawURL string, headers map[string]string) string {
	var b strings.Builder
	b.WriteString(rawURL)
	if len(headers) > 0 {
		keys := make([]string, 0, len(headers))
		for k := range headers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteByte('|')
			b.WriteString(strings.ToLower(k))
			b.WriteByte('=')
			b.WriteString(headers[k])
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return filepath.Join(c.cacheDir, hex.EncodeToString(sum[:])+".json")
}

func (c *HTTPClient) waitForHost(ctx context.Context, host string) error {
	spacing := c.minSpacing
	if strings.Contains(host, "project-osrm.org") {
		spacing = 1050 * time.Millisecond
	}
	if spacing <= 0 {
		return nil
	}

	c.mu.Lock()
	next := c.lastReq[host].Add(spacing)
	now := time.Now()
	var wait time.Duration
	if next.After(now) {
		wait = next.Sub(now)
		c.lastReq[host] = next
	} else {
		c.lastReq[host] = now
	}
	c.mu.Unlock()

	if wait <= 0 {
		return nil
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *HTTPClient) Get(ctx context.Context, rawURL string, headers map[string]string, ttl time.Duration) ([]byte, error) {
	p := ""
	if !c.noCache && c.cacheDir != "" && ttl > 0 {
		p = c.cachePath(rawURL, headers)
		if raw, err := os.ReadFile(p); err == nil {
			var entry cacheEntry
			if json.Unmarshal(raw, &entry) == nil && time.Since(entry.FetchedAt) < ttl {
				return entry.Body, nil
			}
		}
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if err := c.waitForHost(ctx, u.Hostname()); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,es;q=0.8")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var apiErr struct {
			Reason string `json:"reason"`
		}
		if json.Unmarshal(body, &apiErr) == nil && apiErr.Reason != "" {
			return nil, fmt.Errorf("HTTP %d for %s: %s", resp.StatusCode, u.Hostname()+u.Path, apiErr.Reason)
		}
		return nil, fmt.Errorf("HTTP %d for %s", resp.StatusCode, u.Hostname()+u.Path)
	}

	if p != "" {
		if err := os.MkdirAll(c.cacheDir, 0o755); err == nil {
			if encoded, err := json.Marshal(cacheEntry{FetchedAt: time.Now(), Body: body}); err == nil {
				tmp := fmt.Sprintf("%s.%d.tmp", p, time.Now().UnixNano())
				if os.WriteFile(tmp, encoded, 0o644) == nil {
					_ = os.Rename(tmp, p)
				}
			}
		}
	}
	return body, nil
}
