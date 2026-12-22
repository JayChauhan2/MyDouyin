// Package releasecheck reports available server releases without downloading binaries.
package releasecheck

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"

	"douyin/internal/netproxy"
)

type result struct {
	Current string `json:"current"`
	Latest  string `json:"latest"` // Empty when the feed is unavailable.
	Newer   bool   `json:"newer"`
	Notes   string `json:"notes,omitempty"`
}

const checkTimeout = 10 * time.Second

// New returns a handler with a cache scoped to one service and manifest.
func New(current, manifest string) http.HandlerFunc {
	client := &http.Client{Transport: netproxy.WithReleaseMirror(http.DefaultTransport), Timeout: checkTimeout}
	url := "https://mydouyin.pages.dev/mydouyin/" + manifest
	var mu sync.Mutex
	var checked time.Time
	var cached result
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		force := r.URL.Query().Get("force") == "1"
		mu.Lock()
		// Share in-flight checks, including concurrent manual refreshes.
		if !start.Before(checked) && (force || start.Sub(checked) >= 15*time.Minute) {
			cached = fetch(client, url, current)
			checked = time.Now()
		}
		out := cached
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(out)
	}
}

func fetch(client *http.Client, url, current string) result {
	out := result{Current: current}
	resp, err := client.Get(url)
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out
	}
	var m struct{ Version, Notes string }
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m) != nil {
		return out
	}
	latest := strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
	if !semver.IsValid("v" + latest) {
		return out
	}
	out.Latest = latest
	running := "v" + strings.TrimPrefix(current, "v")
	out.Newer = semver.IsValid(running) && semver.Compare("v"+latest, running) > 0
	if out.Newer {
		notes := []rune(strings.TrimSpace(m.Notes))
		if len(notes) > 240 {
			notes = append(notes[:240], '…')
		}
		out.Notes = string(notes)
	}
	return out
}
