package core

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/netproxy"
)

// Mobile/TV self-update reads mobile-latest.json first (independent of
// desktop releases) and falls back to legacy SHA256SUMS +
// update-linux-amd64.json when mobile-latest.json is unavailable.
// The core fetches them, not the app: its TLS and CA bundle work on API 22
// boxes, it goes through the TV's proxy, and a reset connection to R2 is
// retried on GitHub (netproxy.WithReleaseMirror).

// releaseBase is where the release files are; tests point it elsewhere.
var releaseBase = "https://mydouyin.pages.dev/mydouyin/"

var updateProxy netproxy.Resolver

var updateClient = &http.Client{Transport: netproxy.WithReleaseMirror(netproxy.NewTransport(updateProxy.Proxy))}

// TVUpdate is GET /api/v1/update: the newest release, and the APK that
// upgrades this install in place.
type TVUpdate struct {
	Current string `json:"current"` // the running version, 0.2.90
	Latest  string `json:"latest"`  // the newest released version
	Newer   bool   `json:"newer"`
	Notes   string `json:"notes"`
	Asset   string `json:"asset"` // "" when the release has no APK this box runs
}

// TVDownload is /api/v1/update/download: the APK being fetched, or the
// checked file ready to install.
type TVDownload struct {
	State string `json:"state"` // "", "downloading", "ready" or "failed"
	Asset string `json:"asset"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Path  string `json:"path"` // the APK, once its SHA-256 matched
	Error string `json:"error"`
}

const (
	dlDownloading = "downloading"
	dlReady       = "ready"
	dlFailed      = "failed"
)

type tvUpdater struct {
	mu     sync.Mutex
	sums   map[string]string // asset -> lowercase SHA-256 from the last check
	dl     TVDownload
	cancel context.CancelFunc
	gen    int // the current download's; an older one's goroutine leaves dl alone
}

type mobileManifest struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	Assets  map[string]struct {
		SHA256 string `json:"sha256"`
	} `json:"assets"`
}

// legacyBuild is the Android 5.1 package (#144), a separate app id: it
// updates only from the api22 APKs, or the update would install a second app.
func legacyBuild(appVersion string) bool { return strings.HasSuffix(appVersion, "-api22") }

func tvPrefix(legacy bool) string {
	if legacy {
		return "mydouyin-tv-api22-"
	}
	return "mydouyin-tv-"
}

// parseVersion reads 0.2.91 from 0.2.91, v0.2.91, 0.2.91-tv or 0.2.91-tv-api22.
func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	s, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimSpace(s), "v"), "-")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// compareVersions orders two versions by number, so 0.2.100 is after 0.2.99.
func compareVersions(a, b string) int {
	va, _ := parseVersion(a)
	vb, _ := parseVersion(b)
	for i := range va {
		if va[i] != vb[i] {
			if va[i] < vb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// latestTVVersion is the newest version among the variant's APK names, as
// mydouyin-tv-0.2.91-arm64-v8a.apk gives 0.2.91.
func latestTVVersion(sums map[string]string, legacy bool) string {
	prefix, latest := tvPrefix(legacy), ""
	for name := range sums {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok || !strings.HasSuffix(name, ".apk") {
			continue
		}
		ver, _, _ := strings.Cut(rest, "-")
		if _, ok := parseVersion(ver); ok && (latest == "" || compareVersions(ver, latest) > 0) {
			latest = ver
		}
	}
	return latest
}

// pickTVAsset picks the APK for the device's ABIs (Build.SUPPORTED_ABIS,
// preferred first; a 64-bit chip on a 32-bit system lists armeabi-v7a only),
// else the universal one.
func pickTVAsset(sums map[string]string, version string, legacy bool, abis []string) string {
	base := tvPrefix(legacy) + version + "-"
	for _, abi := range abis {
		if abi != "arm64-v8a" && abi != "armeabi-v7a" {
			continue
		}
		if _, ok := sums[base+abi+".apk"]; ok {
			return base + abi + ".apk"
		}
	}
	if _, ok := sums[base+"universal.apk"]; ok {
		return base + "universal.apk"
	}
	return ""
}

// parseSums reads sha256sum's "<hex>  <name>" lines.
func parseSums(r io.Reader) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && len(f[0]) == 64 {
			out[strings.TrimPrefix(f[1], "*")] = strings.ToLower(f[0])
		}
	}
	return out
}

func releaseGet(ctx context.Context, name string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseBase+name, nil)
	if err != nil {
		return nil, err
	}
	resp, err := updateClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s：HTTP %d", name, resp.StatusCode)
	}
	return resp, nil
}

func normalizeSHA256(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) != 64 {
		return "", false
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", false
	}
	return s, true
}

// fetchMobileManifest reads mobile-latest.json when published. Any fetch
// error, non-200 status, malformed JSON, or empty valid asset set returns
// ok=false so checkUpdate falls back to SHA256SUMS + update-linux-amd64.json,
// unless err reports that every release mirror was unreachable.
func fetchMobileManifest(ctx context.Context) (sums map[string]string, notes string, ok bool, err error) {
	resp, err := releaseGet(ctx, "mobile-latest.json")
	if err != nil {
		log.Printf("core: update check: mobile-latest.json: %v", err) // #945: the reason the fallback hides
		return nil, "", false, err
	}
	defer resp.Body.Close()
	var m mobileManifest
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m) != nil {
		return nil, "", false, nil
	}
	sums = make(map[string]string, len(m.Assets))
	for name, a := range m.Assets {
		if name == "" || strings.Contains(name, "/") {
			continue
		}
		if sum, valid := normalizeSHA256(a.SHA256); valid {
			sums[name] = sum
		}
	}
	if len(sums) == 0 {
		return nil, "", false, nil
	}
	return sums, strings.TrimSpace(m.Notes), true, nil
}

// checkUpdate is GET /api/v1/update?abis=arm64-v8a,armeabi-v7a.
func (c *Core) checkUpdate(r *http.Request) (any, error) {
	_ = updateProxy.Set(c.env.settings.Get().ProxyURL)
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	legacy := legacyBuild(c.cfg.AppVersion)
	current, _, _ := strings.Cut(c.cfg.AppVersion, "-")

	mobileCtx, mobileCancel := context.WithTimeout(ctx, 15*time.Second)
	sums, notes, fromMobileManifest, mobileErr := fetchMobileManifest(mobileCtx)
	mobileCancel()

	if !fromMobileManifest && netproxy.IsAllMirrorsUnreachable(mobileErr) {
		return nil, ErrUpstream(fmt.Errorf("连不上更新服务器：%s", netproxy.FormatReleaseError(mobileErr)))
	}

	latest := ""
	if fromMobileManifest {
		latest = latestTVVersion(sums, legacy)
		if latest == "" {
			fromMobileManifest = false
		}
	}
	if !fromMobileManifest {
		resp, err := releaseGet(ctx, "SHA256SUMS")
		if err != nil {
			log.Printf("core: update check: SHA256SUMS: %v", err)
			return nil, ErrUpstream(fmt.Errorf("连不上更新服务器：%s", netproxy.FormatReleaseError(err)))
		}
		sums = parseSums(resp.Body)
		resp.Body.Close()
		latest = latestTVVersion(sums, legacy)
	}

	if latest == "" {
		return nil, ErrUpstream(errors.New("最新的发布里没有电视版安装包"))
	}
	out := TVUpdate{Current: current, Latest: latest, Newer: compareVersions(latest, current) > 0}
	if out.Newer {
		var abis []string
		for _, a := range strings.Split(r.URL.Query().Get("abis"), ",") {
			if a = strings.TrimSpace(a); a != "" {
				abis = append(abis, a)
			}
		}
		out.Asset = pickTVAsset(sums, latest, legacy, abis)
		if fromMobileManifest {
			out.Notes = notes
		} else {
			notesCtx, notesCancel := context.WithTimeout(r.Context(), 12*time.Second)
			out.Notes = releaseNotes(notesCtx, latest)
			notesCancel()
		}
	}
	c.update.mu.Lock()
	c.update.sums = sums
	c.update.mu.Unlock()
	return out, nil
}

// releaseNotes are the release's notes, from a desktop update manifest of
// the same version; none when it cannot be read.
func releaseNotes(ctx context.Context, version string) string {
	resp, err := releaseGet(ctx, "update-linux-amd64.json")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var m struct{ Version, Notes string }
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m) != nil || compareVersions(m.Version, version) != 0 {
		return ""
	}
	return strings.TrimSpace(m.Notes)
}

func (c *Core) updateDir() string { return filepath.Join(c.env.cacheDir, "update") }

// downloadStatus is GET /api/v1/update/download.
func (c *Core) downloadStatus(*http.Request) (any, error) {
	c.update.mu.Lock()
	defer c.update.mu.Unlock()
	return c.update.dl, nil
}

// startDownload is POST /api/v1/update/download {asset}: one APK the last
// check named, fetched in the background; asking again while it runs
// answers how far it got.
func (c *Core) startDownload(r *http.Request) (any, error) {
	var body struct {
		Asset string `json:"asset"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	u := &c.update
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.dl.State == dlDownloading {
		return u.dl, nil
	}
	sum := u.sums[body.Asset]
	if sum == "" || !strings.HasPrefix(body.Asset, "mydouyin-tv-") {
		return nil, errBadRequest("先检查更新")
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.gen++
	gen := u.gen
	u.cancel = cancel
	u.dl = TVDownload{State: dlDownloading, Asset: body.Asset}
	go func() {
		defer cancel()
		dir := filepath.Join(c.updateDir(), strconv.Itoa(gen))
		path, err := downloadAPK(ctx, c.updateDir(), dir, body.Asset, sum, func(done, total int64) {
			u.mu.Lock()
			if u.gen == gen {
				u.dl.Done, u.dl.Total = done, total
			}
			u.mu.Unlock()
		})
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.gen != gen {
			return
		}
		switch {
		case ctx.Err() != nil:
			u.dl = TVDownload{}
		case err != nil:
			u.dl.State, u.dl.Error = dlFailed, err.Error()
		default:
			u.dl.State, u.dl.Path, u.dl.Total = dlReady, path, u.dl.Done
		}
	}()
	return u.dl, nil
}

// cancelDownload is DELETE /api/v1/update/download.
func (c *Core) cancelDownload(*http.Request) (any, error) {
	u := &c.update
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.cancel != nil {
		u.cancel()
	}
	u.gen++
	u.dl = TVDownload{}
	return u.dl, nil
}

// downloadAPK fetches asset into dir as a .part file, checks its SHA-256 and
// renames it, so dir never holds a cut-off APK. It first clears root, where
// earlier updates left their APKs.
func downloadAPK(ctx context.Context, root, dir, asset, sum string, progress func(done, total int64)) (string, error) {
	_ = os.RemoveAll(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	resp, err := releaseGet(ctx, asset)
	if err != nil {
		return "", fmt.Errorf("下载失败：%s", netproxy.FormatReleaseError(err))
	}
	defer resp.Body.Close()
	part := filepath.Join(dir, asset+".part")
	f, err := os.Create(part)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	w := &progressWriter{total: resp.ContentLength, report: progress}
	_, err = io.Copy(io.MultiWriter(f, h, w), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(part)
		return "", fmt.Errorf("下载中断：%w", err)
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		os.Remove(part)
		return "", errors.New("安装包校验失败（SHA-256 不符），请重试")
	}
	final := filepath.Join(dir, asset)
	if err := os.Rename(part, final); err != nil {
		return "", err
	}
	return final, nil
}

type progressWriter struct {
	done, total int64
	report      func(done, total int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	p.report(p.done, p.total)
	return len(b), nil
}
