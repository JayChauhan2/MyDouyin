// Package companiond runs the headless pure-Go MyDouyin Companion Server and
// its separate LAN Admin REST API + WebUI listener for Linux/NAS deployments.
package companiond

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/companion"
	"douyin/internal/hub"
	"douyin/internal/netproxy"
	"douyin/internal/plugin"
	"douyin/internal/tvbox"
)

// Version is the companion daemon release version (overridable via ldflags or Config.Version).
var Version = "0.3.0"

const (
	// DefaultCompanionPort is the TCP port paired Android TV devices connect to.
	DefaultCompanionPort = companion.DefaultPort

	// DefaultAdminAddr is the separate HTTP bind address for the LAN Management WebUI & REST API.
	DefaultAdminAddr = "0.0.0.0:43221"

	// AdminCookieName is the HttpOnly session cookie set by POST /admin/api/login.
	AdminCookieName = "mydouyin_admin"

	adminTokenFileName = "admin-token"
)

var exportFilesByPart = map[string][]string{
	companion.PartConfig: {
		"Douyin/settings.json",
		"Douyin/live-follows.json",
		"Douyin/ximalaya-subs.json",
		"Douyin/fanqie/fanqie-shelf.json",
		"Douyin/tvbox/tvbox-state.json",
		"Douyin/tvbox/tvbox-favorites.json",
		"Douyin/tvbox/tvbox-history.json",
	},
	companion.PartSessions: {
		"Douyin/bilibili-session.json",
		"Douyin/bilibili-device.json",
		"Douyin/youtube-session.json",
		"Douyin/renren-session.json",
		"Douyin/hongguo-session.json",
		"Douyin/hongguo-device.json",
		"Douyin/ximalaya-session.json",
		"Douyin/huya-cookies.json",
		"Douyin/douyu-cookies.json",
		"Douyin/cookies.json",
		"Douyin/fanqie/fanqie-session.json",
		"TikTok/cookies.json",
	},
}

// Config configures a headless Companion Server instance.
type Config struct {
	// DataDir is the root state directory holding companion.json, admin-token,
	// hub.json, Douyin/*, and TikTok/*. Required.
	DataDir string

	// ServerName is the default display name advertised to Android TVs when
	// Douyin/settings.json does not yet override serverName.
	ServerName string

	// Version overrides the reported daemon version when non-empty.
	Version string

	// CompanionPort is the TCP port for Android TV pairing/sync (default 43220).
	CompanionPort int

	// EphemeralPort binds the companion server on an ephemeral OS-chosen port
	// instead of DefaultCompanionPort (used by isolated unit tests).
	EphemeralPort bool

	// AdminAddr is the bind address for the Admin WebUI and /admin/api/*
	// listener (default "0.0.0.0:43221"). Separate from CompanionPort.
	AdminAddr string

	// AdminToken sets the admin bearer/login token explicitly. When empty,
	// <DataDir>/admin-token is loaded or generated (32-char random hex, 0600).
	AdminToken string

	// WebUI serves GET / and non-/admin/, non-/healthz routes on the Admin
	// listener. When nil, a minimal built-in HTML status page is served.
	WebUI http.Handler

	// HTTPClient optionally overrides the outbound HTTP client used by platform
	// account QR/cookie verifiers (for unit tests).
	HTTPClient *http.Client

	// Plugins optionally injects a preconfigured plugin registry; when nil,
	// New creates one at DefaultPluginsDir(DataDir) with ProfileDir <DataDir>/Douyin.
	Plugins *plugin.Registry

	// Logger receives startup and operational log messages (defaults to log.Default()).
	Logger *log.Logger

	endpoints accountEndpoints
}

// Server owns both the Android TV companion listener (default :43220) and the
// separate Admin WebUI + REST API listener (default :43221).
type Server struct {
	cfg            Config
	dataDir        string
	version        string
	adminToken     string
	tokenGenerated bool
	log            *log.Logger

	proxy       *netproxy.Resolver
	httpClient  *http.Client
	settings    *settingsStore
	hubLog      *hub.Log
	plugins     *plugin.Registry
	ownsPlugins bool
	tvbox       *tvboxManager
	accounts    *accountManager
	comp        *companion.Server

	television *iptv
	adminLn    net.Listener
	adminSrv   *http.Server

	pairMu        sync.Mutex
	pairCode      string
	pairExpiresAt time.Time
	pairCreatedAt time.Time
}

// New initializes state under cfg.DataDir without opening network listeners yet.
func New(cfg Config) (*Server, error) {
	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		return nil, errors.New("companiond: DataDir is required")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("companiond: create data dir: %w", err)
	}

	logger := cfg.Logger
	if logger == nil {
		logger = log.Default()
	}
	ver := strings.TrimSpace(cfg.Version)
	if ver == "" {
		ver = Version
	}
	defName := strings.TrimSpace(cfg.ServerName)
	if defName == "" {
		if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
			defName = strings.TrimSpace(host)
		} else {
			defName = "MyDouyin Companion"
		}
	}

	token, generated, err := resolveAdminToken(dataDir, cfg.AdminToken)
	if err != nil {
		return nil, err
	}

	tv, err := newIPTV(dataDir)
	if err != nil {
		return nil, err
	}
	settingsPath := filepath.Join(dataDir, "Douyin", "settings.json")
	settings, err := openSettingsStore(settingsPath, defName)
	if err != nil {
		return nil, fmt.Errorf("companiond: load settings: %w", err)
	}

	proxyResolver := &netproxy.Resolver{}
	if rawProxy := settings.ProxyURL(); rawProxy != "" {
		_ = proxyResolver.Set(rawProxy)
		_ = netproxy.SetRuntimeSystemProxy(rawProxy)
	}

	hubLog, err := hub.OpenLog(filepath.Join(dataDir, "hub.json"))
	if err != nil {
		return nil, fmt.Errorf("companiond: open hub log: %w", err)
	}

	outboundHTTP := cfg.HTTPClient
	if outboundHTTP == nil {
		outboundHTTP = &http.Client{
			Transport: netproxy.NewTransport(proxyResolver.Proxy),
			Timeout:   20 * time.Second,
		}
	}

	reg := cfg.Plugins
	ownsPlugins := false
	if reg == nil {
		reg, err = plugin.NewRegistry(plugin.RegistryOptions{
			PluginsDir: plugin.DefaultPluginsDir(dataDir),
			ProfileDir: filepath.Join(dataDir, "Douyin"),
			ProxyURL:   settings.ProxyURL(),
		})
		if err != nil {
			return nil, fmt.Errorf("companiond: open plugin registry: %w", err)
		}
		ownsPlugins = true
	}

	tvb := newTVBoxManager(dataDir, settings.ProxyURL())
	accts := newAccountManagerWithPlugins(dataDir, outboundHTTP, cfg.endpoints, reg)

	tv.ctx, tv.cancel = context.WithCancel(context.Background())
	s := &Server{
		television:     tv,
		cfg:            cfg,
		dataDir:        dataDir,
		version:        ver,
		adminToken:     token,
		tokenGenerated: generated,
		log:            logger,
		proxy:          proxyResolver,
		httpClient:     outboundHTTP,
		settings:       settings,
		hubLog:         hubLog,
		plugins:        reg,
		ownsPlugins:    ownsPlugins,
		tvbox:          tvb,
		accounts:       accts,
	}
	s.syncPluginSources()
	return s, nil
}

func resolveAdminToken(dataDir, explicit string) (token string, generated bool, err error) {
	if tok := strings.TrimSpace(explicit); tok != "" {
		return tok, false, nil
	}
	tokenPath := filepath.Join(dataDir, adminTokenFileName)
	if raw, rerr := os.ReadFile(tokenPath); rerr == nil {
		if tok := strings.TrimSpace(string(raw)); tok != "" {
			return tok, false, nil
		}
	} else if !errors.Is(rerr, os.ErrNotExist) {
		return "", false, fmt.Errorf("companiond: read admin token: %w", rerr)
	}

	// 16 crypto-random bytes -> 32 lowercase hex characters.
	tok := cryptoRandHex(16)
	if err := writeAtomic0600(tokenPath, []byte(tok+"\n")); err != nil {
		return "", false, fmt.Errorf("companiond: save admin token: %w", err)
	}
	return tok, true, nil
}

// Start binds both the companion listener (and UDP discovery responder) and the
// separate Admin HTTP listener.
func (s *Server) Start() error {
	compSrv, err := s.startCompanionServer()
	if err != nil {
		return err
	}
	s.comp = compSrv

	adminAddr := strings.TrimSpace(s.cfg.AdminAddr)
	if adminAddr == "" {
		adminAddr = DefaultAdminAddr
	}
	ln, err := net.Listen("tcp", adminAddr)
	if err != nil {
		s.comp.Close()
		s.comp = nil
		return fmt.Errorf("companiond: listen admin %s: %w", adminAddr, err)
	}
	s.adminLn = ln
	s.adminSrv = &http.Server{
		Handler:           s.AdminHandler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if serr := s.adminSrv.Serve(ln); serr != nil && !errors.Is(serr, http.ErrServerClosed) {
			s.log.Printf("companiond: admin http stopped: %v", serr)
		}
	}()

	if s.tokenGenerated {
		s.log.Printf("companiond: generated new admin token (saved to %s): %s", filepath.Join(s.dataDir, adminTokenFileName), s.adminToken)
	} else if strings.TrimSpace(s.cfg.AdminToken) == "" {
		s.log.Printf("companiond: loaded admin token from %s: %s", filepath.Join(s.dataDir, adminTokenFileName), s.adminToken)
	}
	s.log.Printf("companiond: companion sync listening on :%d (UDP discovery :%d), admin WebUI/API listening on http://%s",
		s.comp.Port(), companion.DiscoveryPort, s.AdminAddr())
	return nil
}

func (s *Server) startCompanionServer() (*companion.Server, error) {
	handlers := companion.Handlers{
		Export:    s.exportCompanionFiles,
		History:   s.hubLog,
		EngineURL: s.tvbox.EngineURL,
	}
	serverName := s.settings.ServerName()

	if s.cfg.EphemeralPort {
		var lastErr error
		for range 5 {
			port, err := pickFreeTCPPort()
			if err != nil {
				return nil, err
			}
			srv := companion.NewServer(companion.ServerConfig{
				StateDir: s.dataDir,
				Name:     serverName,
				Port:     port,
			}, handlers)
			if err := srv.Start(); err == nil {
				return srv, nil
			} else {
				lastErr = err
			}
		}
		return nil, fmt.Errorf("companiond: bind ephemeral companion port: %w", lastErr)
	}

	port := s.cfg.CompanionPort
	if port <= 0 {
		port = DefaultCompanionPort
	}
	if s.AdminPortConflict(port) {
		return nil, fmt.Errorf("companiond: companion port %d conflicts with admin listener %s", port, s.cfg.AdminAddr)
	}
	srv := companion.NewServer(companion.ServerConfig{
		StateDir: s.dataDir,
		Name:     serverName,
		Port:     port,
	}, handlers)
	if err := srv.Start(); err != nil {
		return nil, fmt.Errorf("companiond: start companion server on :%d: %w", port, err)
	}
	return srv, nil
}

// AdminPortConflict reports whether port matches the configured AdminAddr port.
func (s *Server) AdminPortConflict(companionPort int) bool {
	if companionPort <= 0 {
		return false
	}
	adminAddr := strings.TrimSpace(s.cfg.AdminAddr)
	if adminAddr == "" {
		adminAddr = DefaultAdminAddr
	}
	_, pStr, err := net.SplitHostPort(adminAddr)
	if err != nil {
		return false
	}
	adminPort, err := strconv.Atoi(pStr)
	return err == nil && adminPort > 0 && adminPort == companionPort
}

func pickFreeTCPPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

// Close shuts down the Admin HTTP server, Companion server, TVBox JVM engine,
// and flushes the watch history log to disk.
func (s *Server) Close() error {
	if s.television != nil {
		s.television.close()
	}
	var firstErr error
	if s.adminSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := s.adminSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) && firstErr == nil {
			firstErr = err
		}
		cancel()
		_ = s.adminSrv.Close()
	}
	if s.comp != nil {
		s.comp.Close()
	}
	if s.tvbox != nil {
		s.tvbox.Close()
	}
	if s.plugins != nil {
		if err := s.plugins.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.hubLog != nil {
		if err := s.hubLog.Flush(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Plugins returns the daemon's dynamic plugin registry.
func (s *Server) Plugins() *plugin.Registry {
	return s.plugins
}

func (s *Server) syncPluginSources() {
	if s.plugins == nil {
		return
	}
	for _, m := range s.plugins.Manifests() {
		hub.RegisterSource(hub.Source(m.ID), m.Label)
	}
}

// CompanionPort returns the live TCP port of the Android TV companion server.
func (s *Server) CompanionPort() int {
	if s.comp == nil {
		return 0
	}
	return s.comp.Port()
}

// AdminAddr returns the live bound address ("ip:port") of the Admin listener.
func (s *Server) AdminAddr() string {
	if s.adminLn == nil {
		return ""
	}
	return s.adminLn.Addr().String()
}

// AdminURL returns the base http://host:port URL for the Admin listener.
func (s *Server) AdminURL() string {
	addr := s.AdminAddr()
	if addr == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(addr)
	if err == nil && (host == "" || host == "0.0.0.0" || host == "::") {
		return "http://127.0.0.1:" + port
	}
	return "http://" + addr
}

// AdminToken returns the active admin authentication token.
func (s *Server) AdminToken() string {
	return s.adminToken
}

// Hub returns the daemon's watch history log backed by <DataDir>/hub.json.
func (s *Server) Hub() *hub.Log {
	return s.hubLog
}

// NewPairCode generates a fresh 6-digit pairing code valid for companion.CodeTTL.
func (s *Server) NewPairCode() (string, time.Time) {
	if s.comp == nil {
		return "", time.Time{}
	}
	now := time.Now()
	code, exp := s.comp.NewCode()
	s.pairMu.Lock()
	s.pairCode = code
	s.pairExpiresAt = exp
	s.pairCreatedAt = now
	s.pairMu.Unlock()
	return code, exp
}

func (s *Server) activePairCode() (string, string) {
	s.pairMu.Lock()
	code := s.pairCode
	exp := s.pairExpiresAt
	created := s.pairCreatedAt
	s.pairMu.Unlock()

	if code == "" || !time.Now().Before(exp) {
		return "", ""
	}
	if s.comp != nil {
		for _, dev := range s.comp.Devices() {
			if !created.IsZero() && dev.PairedAt.After(created) {
				s.pairMu.Lock()
				if s.pairCode == code {
					s.pairCode = ""
					s.pairExpiresAt = time.Time{}
				}
				s.pairMu.Unlock()
				return "", ""
			}
		}
	}
	return code, exp.UTC().Format(time.RFC3339)
}

func (s *Server) capabilities() []string {
	return []string{
		companion.CapHandoff,
		companion.CapExport,
		companion.CapHistory,
		companion.CapTVEngine,
	}
}

func (s *Server) exportCompanionFiles(_ context.Context, parts []string) (companion.Export, error) {
	var out companion.Export
	seen := map[string]struct{}{}
	addRelFile := func(part, rel string) {
		if _, dup := seen[rel]; dup {
			return
		}
		if part == companion.PartSessions && !s.accounts.IsSessionExportable(rel) {
			return
		}
		raw, err := os.ReadFile(filepath.Join(s.dataDir, filepath.FromSlash(rel)))
		if err != nil || len(raw) == 0 {
			return
		}
		if rel == "Douyin/tvbox/tvbox-state.json" {
			state, extra, err := tvbox.PortableState(filepath.Join(s.dataDir, "Douyin", "tvbox"), raw)
			if err != nil {
				return
			}
			raw = state
			for _, f := range extra {
				out.Files = append(out.Files, companion.File{Path: "Douyin/tvbox/" + f.Path, Data: f.Data})
			}
		}
		seen[rel] = struct{}{}
		out.Files = append(out.Files, companion.File{
			Path: rel,
			Data: raw,
		})
	}
	for _, part := range parts {
		for _, rel := range exportFilesByPart[part] {
			addRelFile(part, rel)
		}
		switch part {
		case companion.PartSessions:
			if s.accounts != nil {
				for _, spec := range s.accounts.allPlatformSpecs() {
					if spec.isPlugin {
						addRelFile(part, spec.relSessionPath)
					}
				}
			}
			for _, id := range s.knownPluginIDs() {
				addRelFile(part, "Douyin/"+id+"-secrets.json")
			}
		case companion.PartConfig:
			for _, id := range s.knownPluginIDs() {
				addRelFile(part, "Douyin/"+id+"-history.json")
				addRelFile(part, "Douyin/"+id+"-origins.json")
				addRelFile(part, "Douyin/"+id+"-kv.json")
			}
			if s.plugins == nil {
				continue
			}
			if bundles, err := s.plugins.ExportExternal(); err == nil {
				for _, b := range bundles {
					id := strings.TrimSpace(b.ID)
					if id == "" || len(b.ManifestJSON) == 0 {
						continue
					}
					mrel := "Douyin/plugins/" + id + "/manifest.json"
					if _, dup := seen[mrel]; !dup {
						seen[mrel] = struct{}{}
						out.Files = append(out.Files, companion.File{Path: mrel, Data: b.ManifestJSON})
					}
					for name, content := range b.Files {
						clean := filepath.ToSlash(filepath.Clean(name))
						if strings.HasPrefix(clean, "..") || strings.HasPrefix(clean, "/") || len(content) == 0 {
							continue
						}
						frel := "Douyin/plugins/" + id + "/" + clean
						if _, dup := seen[frel]; !dup {
							seen[frel] = struct{}{}
							out.Files = append(out.Files, companion.File{Path: frel, Data: content})
						}
					}
				}
			}
		}
	}
	return out, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
