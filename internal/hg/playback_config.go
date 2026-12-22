package hg

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"douyin/internal/hg/hgsign"
	"douyin/internal/netproxy"
)

const (
	DefaultPlaybackConfigURL       = "https://mydouyin.pages.dev/mydouyin/hg-playback.json"
	DefaultPlaybackConfigPublicKey = "B7L0fiMl3NgA3GUVbRP8BQpLcQ2dQRgQYgwPjEd2164="

	playbackConfigFile          = "hg-playback-config.json"
	playbackConfigMaxBytes      = 64 << 10
	playbackConfigPeriodicTTL   = 6 * time.Hour
	playbackConfigForceCooldown = 2 * time.Minute
	playbackConfigFetchTimeout  = 4 * time.Second

	playbackConfigSchemaVersion = 1
	defaultV5PlayerPath         = "/novel/player/multi_video_model/player/v1"
	defaultV5Path               = "/novel/player/multi_video_model/v1/"
	defaultVideoTabPath         = "/reading/bookapi/video_tab/multi_video_model/v1/"
	defaultLegacyPath           = "/novel/player/video_model/v1/"
	defaultPlaybackFlagsHex     = "0000"
	defaultPlaybackStatus       = int64(369)
	defaultPlaybackVersionCode  = "74332"
	defaultPlaybackVersionName  = "7.4.3.32"
	defaultPlaybackDeviceLevel  = 1
)

type PlaybackRoute string

const (
	RouteV5Player PlaybackRoute = "v5_player"
	RouteV5       PlaybackRoute = "v5"
	RouteVideoTab PlaybackRoute = "video_tab"
	RouteLegacy   PlaybackRoute = "legacy"
)

type PlaybackConfig struct {
	SchemaVersion int             `json:"schema_version"`
	Revision      int             `json:"revision"`
	UpdatedAt     string          `json:"updated_at,omitempty"`
	Routes        []PlaybackRoute `json:"routes"`
	V5PlayerPath  string          `json:"v5_player_path,omitempty"`
	V5Path        string          `json:"v5_path,omitempty"`
	VideoTabPath  string          `json:"video_tab_path,omitempty"`
	LegacyPath    string          `json:"legacy_path,omitempty"`
	FlagsHex      string          `json:"flags_hex,omitempty"`
	Status        *int64          `json:"status,omitempty"`
	VersionCode   string          `json:"version_code,omitempty"`
	VersionName   string          `json:"version_name,omitempty"`
	DeviceLevel   *int            `json:"device_level,omitempty"`
}

type SignedPlaybackConfig struct {
	Payload   string `json:"payload"`   // base64.StdEncoding of raw JSON PlaybackConfig bytes
	Signature string `json:"signature"` // base64.StdEncoding of 64-byte Ed25519 signature over raw payload bytes
}

func ptr[T any](v T) *T {
	return &v
}

// DefaultPlaybackConfig returns the built-in playback parameters used when no
// signed remote or cached override is active.
func DefaultPlaybackConfig() PlaybackConfig {
	return PlaybackConfig{
		SchemaVersion: playbackConfigSchemaVersion,
		Revision:      2,
		Routes:        []PlaybackRoute{RouteV5Player, RouteV5, RouteVideoTab, RouteLegacy},
		V5PlayerPath:  defaultV5PlayerPath,
		V5Path:        defaultV5Path,
		VideoTabPath:  defaultVideoTabPath,
		LegacyPath:    defaultLegacyPath,
		FlagsHex:      defaultPlaybackFlagsHex,
		Status:        ptr(defaultPlaybackStatus),
		VersionCode:   defaultPlaybackVersionCode,
		VersionName:   defaultPlaybackVersionName,
		DeviceLevel:   ptr(defaultPlaybackDeviceLevel),
	}
}

func clonePlaybackConfig(c PlaybackConfig) PlaybackConfig {
	cp := c
	if c.Routes != nil {
		cp.Routes = slices.Clone(c.Routes)
	}
	if c.Status != nil {
		cp.Status = ptr(*c.Status)
	}
	if c.DeviceLevel != nil {
		cp.DeviceLevel = ptr(*c.DeviceLevel)
	}
	return cp
}

func (c PlaybackConfig) resolvedRoutes() []PlaybackRoute {
	if len(c.Routes) == 0 {
		return DefaultPlaybackConfig().Routes
	}
	return c.Routes
}

// Equal reports whether c and other have the same effective playback parameters.
func (c PlaybackConfig) Equal(other PlaybackConfig) bool {
	return slices.Equal(c.resolvedRoutes(), other.resolvedRoutes()) &&
		c.PathFor(RouteV5Player) == other.PathFor(RouteV5Player) &&
		c.PathFor(RouteV5) == other.PathFor(RouteV5) &&
		c.PathFor(RouteVideoTab) == other.PathFor(RouteVideoTab) &&
		c.PathFor(RouteLegacy) == other.PathFor(RouteLegacy) &&
		c.Flags() == other.Flags() &&
		c.StatusValue() == other.StatusValue() &&
		cmp.Or(c.VersionCode, defaultPlaybackVersionCode) == cmp.Or(other.VersionCode, defaultPlaybackVersionCode) &&
		cmp.Or(c.VersionName, defaultPlaybackVersionName) == cmp.Or(other.VersionName, defaultPlaybackVersionName) &&
		c.DeviceLevelValue() == other.DeviceLevelValue()
}

// Flags decodes FlagsHex (2-byte or 8-byte hex) into the 8-byte x-medusa field 10 buffer.
func (c PlaybackConfig) Flags() [8]byte {
	var out [8]byte
	if c.FlagsHex == "" {
		return out
	}
	b, err := hex.DecodeString(c.FlagsHex)
	if err != nil || (len(b) != 2 && len(b) != 8) {
		return out
	}
	copy(out[:], b)
	return out
}

func (c PlaybackConfig) StatusValue() int64 {
	if c.Status != nil {
		return *c.Status
	}
	return defaultPlaybackStatus
}

func (c PlaybackConfig) DeviceLevelValue() int {
	if c.DeviceLevel != nil {
		return *c.DeviceLevel
	}
	return defaultPlaybackDeviceLevel
}

func (c PlaybackConfig) PathFor(route PlaybackRoute) string {
	switch route {
	case RouteV5Player:
		return cmp.Or(c.V5PlayerPath, defaultV5PlayerPath)
	case RouteV5:
		return cmp.Or(c.V5Path, defaultV5Path)
	case RouteVideoTab:
		return cmp.Or(c.VideoTabPath, defaultVideoTabPath)
	case RouteLegacy:
		return cmp.Or(c.LegacyPath, defaultLegacyPath)
	default:
		return ""
	}
}

func (c PlaybackConfig) SignProfile() hgsign.SignProfile {
	status := c.StatusValue()
	return hgsign.SignProfile{
		Flags:  c.Flags(),
		Status: &status,
	}
}

func ParseEd25519PublicKey(b64 string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return nil, fmt.Errorf("hg: decode ed25519 public key: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("hg: invalid ed25519 public key size %d", len(raw))
	}
	return ed25519.PublicKey(raw), nil
}

func ParseEd25519PrivateKey(b64 string) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return nil, fmt.Errorf("hg: decode ed25519 private key: %w", err)
	}
	if len(raw) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("hg: invalid ed25519 private key size %d", len(raw))
	}
	return ed25519.PrivateKey(raw), nil
}

// SignPlaybackConfig normalizes and validates cfg, marshals it to JSON, signs
// the raw payload bytes with priv, and returns indented SignedPlaybackConfig JSON.
func SignPlaybackConfig(cfg PlaybackConfig, priv ed25519.PrivateKey) ([]byte, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("hg: invalid ed25519 private key size %d", len(priv))
	}
	normalized := clonePlaybackConfig(cfg)
	if normalized.SchemaVersion == 0 {
		normalized.SchemaVersion = playbackConfigSchemaVersion
	}
	normalized.UpdatedAt = strings.TrimSpace(normalized.UpdatedAt)
	if err := validatePlaybackConfig(normalized); err != nil {
		return nil, err
	}
	if normalized.FlagsHex != "" {
		normalized.FlagsHex = strings.ToLower(normalized.FlagsHex)
	}

	payloadBytes, err := json.Marshal(normalized)
	if err != nil {
		return nil, err
	}
	sig := ed25519.Sign(priv, payloadBytes)
	env := SignedPlaybackConfig{
		Payload:   base64.StdEncoding.EncodeToString(payloadBytes),
		Signature: base64.StdEncoding.EncodeToString(sig),
	}
	out, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// VerifyPlaybackConfig verifies the Ed25519 signature over the exact decoded
// payload bytes, validates every field at the boundary, and merges defaults
// for any omitted optional fields.
func VerifyPlaybackConfig(raw []byte, pub ed25519.PublicKey) (PlaybackConfig, error) {
	if len(pub) != ed25519.PublicKeySize {
		return PlaybackConfig{}, fmt.Errorf("hg: invalid ed25519 public key size %d", len(pub))
	}
	if len(raw) == 0 {
		return PlaybackConfig{}, errors.New("hg: empty playback config")
	}
	if len(raw) > playbackConfigMaxBytes {
		return PlaybackConfig{}, fmt.Errorf("hg: playback config exceeds %d bytes", playbackConfigMaxBytes)
	}

	var env SignedPlaybackConfig
	if err := json.Unmarshal(raw, &env); err != nil {
		return PlaybackConfig{}, fmt.Errorf("hg: decode signed playback config: %w", err)
	}
	if env.Payload == "" || env.Signature == "" {
		return PlaybackConfig{}, errors.New("hg: signed playback config missing payload or signature")
	}
	payloadBytes, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil || len(payloadBytes) == 0 {
		return PlaybackConfig{}, errors.New("hg: invalid playback config payload encoding")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return PlaybackConfig{}, errors.New("hg: invalid playback config signature encoding")
	}
	if !ed25519.Verify(pub, payloadBytes, sigBytes) {
		return PlaybackConfig{}, errors.New("hg: invalid playback config signature")
	}

	var cfg PlaybackConfig
	if err := json.Unmarshal(payloadBytes, &cfg); err != nil {
		return PlaybackConfig{}, fmt.Errorf("hg: decode playback config payload: %w", err)
	}
	if err := validatePlaybackConfig(cfg); err != nil {
		return PlaybackConfig{}, err
	}
	return mergePlaybackConfigDefaults(cfg), nil
}

func validatePlaybackConfig(cfg PlaybackConfig) error {
	if cfg.SchemaVersion != playbackConfigSchemaVersion {
		return fmt.Errorf("hg: unsupported playback config schema_version %d", cfg.SchemaVersion)
	}
	if cfg.Revision < 0 {
		return fmt.Errorf("hg: invalid playback config revision %d", cfg.Revision)
	}
	if len(cfg.Routes) == 0 || len(cfg.Routes) > 6 {
		return fmt.Errorf("hg: invalid playback config routes count %d", len(cfg.Routes))
	}
	seen := make(map[PlaybackRoute]bool, len(cfg.Routes))
	for _, route := range cfg.Routes {
		switch route {
		case RouteV5Player, RouteV5, RouteVideoTab, RouteLegacy:
		default:
			return fmt.Errorf("hg: unknown playback route %q", route)
		}
		if seen[route] {
			return fmt.Errorf("hg: duplicate playback route %q", route)
		}
		seen[route] = true
	}

	for _, p := range []struct {
		name string
		val  string
	}{
		{"v5_player_path", cfg.V5PlayerPath},
		{"v5_path", cfg.V5Path},
		{"video_tab_path", cfg.VideoTabPath},
		{"legacy_path", cfg.LegacyPath},
	} {
		if err := validatePlaybackPath(p.name, p.val); err != nil {
			return err
		}
	}

	if cfg.FlagsHex != "" {
		b, err := hex.DecodeString(cfg.FlagsHex)
		if err != nil || (len(b) != 2 && len(b) != 8) {
			return fmt.Errorf("hg: invalid playback config flags_hex %q", cfg.FlagsHex)
		}
	}
	if cfg.Status != nil && (*cfg.Status < 0 || *cfg.Status > 100000) {
		return fmt.Errorf("hg: playback config status %d out of range", *cfg.Status)
	}
	if cfg.DeviceLevel != nil && (*cfg.DeviceLevel < 0 || *cfg.DeviceLevel > 10) {
		return fmt.Errorf("hg: playback config device_level %d out of range", *cfg.DeviceLevel)
	}
	if cfg.VersionCode != "" && !isASCIIDigits(cfg.VersionCode, 1, 10) {
		return fmt.Errorf("hg: invalid playback config version_code %q", cfg.VersionCode)
	}
	if cfg.VersionName != "" && !isVersionName(cfg.VersionName, 1, 20) {
		return fmt.Errorf("hg: invalid playback config version_name %q", cfg.VersionName)
	}
	return nil
}

func validatePlaybackPath(field, p string) error {
	if p == "" {
		return nil
	}
	if len(p) > 160 {
		return fmt.Errorf("hg: playback config %s exceeds max length", field)
	}
	if !strings.HasPrefix(p, "/novel/player/") && !strings.HasPrefix(p, "/reading/bookapi/") {
		return fmt.Errorf("hg: playback config %s has disallowed prefix", field)
	}
	if strings.Contains(p, "..") || strings.Contains(p, "://") || strings.ContainsAny(p, "?#\\") {
		return fmt.Errorf("hg: playback config %s contains disallowed sequence", field)
	}
	for _, r := range p {
		if unicode.IsSpace(r) || r < 0x20 || r == 0x7f {
			return fmt.Errorf("hg: playback config %s contains whitespace or control character", field)
		}
	}
	return nil
}

func isASCIIDigits(s string, minLen, maxLen int) bool {
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isVersionName(s string, minLen, maxLen int) bool {
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && c != '.' {
			return false
		}
	}
	return true
}

func mergePlaybackConfigDefaults(cfg PlaybackConfig) PlaybackConfig {
	def := DefaultPlaybackConfig()
	out := clonePlaybackConfig(cfg)
	if out.V5PlayerPath == "" {
		out.V5PlayerPath = def.V5PlayerPath
	}
	if out.V5Path == "" {
		out.V5Path = def.V5Path
	}
	if out.VideoTabPath == "" {
		out.VideoTabPath = def.VideoTabPath
	}
	if out.LegacyPath == "" {
		out.LegacyPath = def.LegacyPath
	}
	if out.FlagsHex == "" {
		out.FlagsHex = def.FlagsHex
	} else {
		out.FlagsHex = strings.ToLower(out.FlagsHex)
	}
	if out.Status == nil {
		out.Status = def.Status
	}
	if out.VersionCode == "" {
		out.VersionCode = def.VersionCode
	}
	if out.VersionName == "" {
		out.VersionName = def.VersionName
	}
	if out.DeviceLevel == nil {
		out.DeviceLevel = def.DeviceLevel
	}
	return out
}

// Upgrade only the signed copy of the original defaults, which omitted V5.
// Keep the signed payload intact for verification and disk caching.
func effectivePlaybackConfig(cfg PlaybackConfig) PlaybackConfig {
	if cfg.Revision == 1 && cfg.Equal(PlaybackConfig{Routes: []PlaybackRoute{RouteV5Player, RouteVideoTab, RouteLegacy}}) {
		return DefaultPlaybackConfig()
	}
	return cfg
}

type playbackConfigStore struct {
	mu        sync.Mutex
	diskMu    sync.Mutex
	current   PlaybackConfig
	diskPath  string
	url       string
	pub       ed25519.PublicKey
	client    *http.Client
	now       func() time.Time
	lastFetch time.Time
	lastForce time.Time
	fetching  bool
	updateSeq uint64
}

func newPlaybackConfigStore(url, pubKeyB64, diskPath string, hc *http.Client) *playbackConfigStore {
	url = strings.TrimSpace(url)
	switch url {
	case "":
		url = DefaultPlaybackConfigURL
	case "-":
		url = ""
	}
	pubKeyB64 = strings.TrimSpace(pubKeyB64)
	if pubKeyB64 == "" {
		pubKeyB64 = DefaultPlaybackConfigPublicKey
	}
	pub, err := ParseEd25519PublicKey(pubKeyB64)
	if err != nil {
		pub = nil
	}
	if hc == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.DialContext = (&net.Dialer{
			Timeout:   playbackConfigFetchTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext
		tr.TLSHandshakeTimeout = playbackConfigFetchTimeout
		tr.ResponseHeaderTimeout = playbackConfigFetchTimeout
		hc = &http.Client{Timeout: playbackConfigFetchTimeout, Transport: tr}
	}
	diskPath = strings.TrimSpace(diskPath)

	s := &playbackConfigStore{
		current:  DefaultPlaybackConfig(),
		diskPath: diskPath,
		url:      url,
		pub:      pub,
		client:   hc,
		now:      time.Now,
	}
	if diskPath != "" && len(pub) == ed25519.PublicKeySize {
		if raw, err := readFileBounded(diskPath, playbackConfigMaxBytes+1); err == nil {
			if cfg, err := VerifyPlaybackConfig(raw, pub); err == nil {
				s.current = effectivePlaybackConfig(cfg)
			}
		}
	}
	return s
}

func (s *playbackConfigStore) enabled() bool {
	return s != nil && s.url != "" && len(s.pub) == ed25519.PublicKeySize
}

func (s *playbackConfigStore) Current() PlaybackConfig {
	if s == nil {
		return DefaultPlaybackConfig()
	}
	s.mu.Lock()
	cfg := clonePlaybackConfig(s.current)
	s.mu.Unlock()
	return cfg
}

func (s *playbackConfigStore) MaybeRefreshAsync() {
	if !s.enabled() {
		return
	}
	s.mu.Lock()
	now := s.now()
	if s.fetching || (!s.lastFetch.IsZero() && now.Sub(s.lastFetch) < playbackConfigPeriodicTTL) {
		s.mu.Unlock()
		return
	}
	s.fetching = true
	s.lastFetch = now
	startSeq := s.updateSeq
	s.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), playbackConfigFetchTimeout)
		defer cancel()
		cfg, raw, err := s.fetchAndVerify(ctx)

		var (
			shouldWrite bool
			seq         uint64
		)
		s.mu.Lock()
		s.fetching = false
		now := s.now()
		s.lastFetch = now
		if err != nil {
			// Avoid immediately stalling playback recovery on the same dead host.
			s.lastForce = now
		} else if s.updateSeq == startSeq {
			s.current = cfg
			s.updateSeq++
			seq = s.updateSeq
			shouldWrite = s.diskPath != ""
		}
		s.mu.Unlock()

		if shouldWrite {
			s.saveDisk(raw, seq)
		}
	}()
}

func (s *playbackConfigStore) RefreshOnFailure(ctx context.Context) (cfg PlaybackConfig, changed bool) {
	if !s.enabled() {
		return s.Current(), false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return s.Current(), false
	}

	s.mu.Lock()
	now := s.now()
	if !s.lastForce.IsZero() && now.Sub(s.lastForce) < playbackConfigForceCooldown {
		prev := clonePlaybackConfig(s.current)
		s.mu.Unlock()
		return prev, false
	}
	s.lastForce = now
	s.mu.Unlock()

	fetchCtx, cancel := context.WithTimeout(ctx, playbackConfigFetchTimeout)
	defer cancel()
	newCfg, raw, err := s.fetchAndVerify(fetchCtx)
	if err != nil {
		return s.Current(), false
	}

	s.mu.Lock()
	oldCfg := s.current
	changed = !oldCfg.Equal(newCfg)
	s.current = newCfg
	s.lastFetch = s.now()
	s.updateSeq++
	seq := s.updateSeq
	shouldWrite := s.diskPath != ""
	out := clonePlaybackConfig(newCfg)
	s.mu.Unlock()

	if shouldWrite {
		s.saveDisk(raw, seq)
	}
	return out, changed
}

func (s *playbackConfigStore) RefreshNow(ctx context.Context) (PlaybackConfig, error) {
	if s == nil || s.url == "" {
		return PlaybackConfig{}, errors.New("hg: playback config remote fetch disabled")
	}
	if len(s.pub) != ed25519.PublicKeySize {
		return PlaybackConfig{}, errors.New("hg: invalid playback config public key")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	fetchCtx, cancel := context.WithTimeout(ctx, playbackConfigFetchTimeout)
	defer cancel()
	newCfg, raw, err := s.fetchAndVerify(fetchCtx)
	if err != nil {
		return PlaybackConfig{}, err
	}

	s.mu.Lock()
	s.current = newCfg
	s.lastFetch = s.now()
	s.updateSeq++
	seq := s.updateSeq
	shouldWrite := s.diskPath != ""
	out := clonePlaybackConfig(newCfg)
	s.mu.Unlock()

	if shouldWrite {
		s.saveDisk(raw, seq)
	}
	return out, nil
}

func (s *playbackConfigStore) fetchAndVerify(ctx context.Context) (PlaybackConfig, []byte, error) {
	urls := netproxy.ReleaseBaseURLs(s.url)
	if len(urls) == 0 {
		urls = []string{s.url}
	}
	var lastErr error
	for i, target := range urls {
		if ctx.Err() != nil {
			return PlaybackConfig{}, nil, ctx.Err()
		}
		attemptCtx := ctx
		var cancel context.CancelFunc
		if len(urls) > 1 {
			if deadline, ok := ctx.Deadline(); ok {
				if share := time.Until(deadline) / time.Duration(len(urls)-i); share > 0 {
					attemptCtx, cancel = context.WithTimeout(ctx, share)
				}
			}
		}
		cfg, raw, err := s.fetchAndVerifyURL(attemptCtx, target)
		if cancel != nil {
			cancel()
		}
		if err == nil {
			return cfg, raw, nil
		}
		lastErr = err
	}
	return PlaybackConfig{}, nil, lastErr
}

func (s *playbackConfigStore) fetchAndVerifyURL(ctx context.Context, target string) (PlaybackConfig, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return PlaybackConfig{}, nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Accept", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return PlaybackConfig{}, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return PlaybackConfig{}, nil, fmt.Errorf("hg: playback config HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, playbackConfigMaxBytes+1))
	if err != nil {
		return PlaybackConfig{}, nil, err
	}
	cfg, err := VerifyPlaybackConfig(raw, s.pub)
	if err != nil {
		return PlaybackConfig{}, nil, err
	}
	return effectivePlaybackConfig(cfg), raw, nil
}

func (s *playbackConfigStore) saveDisk(raw []byte, seq uint64) {
	s.diskMu.Lock()
	defer s.diskMu.Unlock()

	s.mu.Lock()
	current := s.updateSeq == seq
	diskPath := s.diskPath
	s.mu.Unlock()

	if !current || diskPath == "" {
		return
	}
	_ = writePlaybackConfigFile(diskPath, raw)
}

func readFileBounded(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxBytes))
}

func writePlaybackConfigFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".hg-playback-config-*")
	if err != nil {
		return err
	}
	tmpName := f.Name()
	defer os.Remove(tmpName)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
