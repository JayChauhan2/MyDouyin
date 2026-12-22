package companiond

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"douyin/internal/companion"
	"douyin/internal/fq"
	livepkg "douyin/internal/live"
	"douyin/internal/plugin"
	"douyin/internal/tvbox"
	"douyin/internal/xm"
)

const (
	companionBackupFormat  = "mydouyin-companion-backup"
	pcSettingsBackupFormat = "mydouyin-settings"
	backupFormatVersion    = 1
	maxBackupImportBytes   = 24 << 20 // 24 MiB
)

// BackupArchive is the JSON archive produced by GET /admin/api/backup/export
// and accepted by POST /admin/api/backup/import (which also accepts desktop
// "mydouyin-settings" envelopes).
type BackupArchive struct {
	Format          string                     `json:"format"`
	Version         int                        `json:"version"`
	ExportedAt      time.Time                  `json:"exportedAt"`
	Platform        string                     `json:"platform"`
	AppVersion      string                     `json:"appVersion"`
	Settings        json.RawMessage            `json:"settings,omitempty"`
	TVBoxState      json.RawMessage            `json:"tvboxState,omitempty"`
	LiveFollows     json.RawMessage            `json:"liveFollows,omitempty"`
	FanqieShelf     json.RawMessage            `json:"fanqieShelf,omitempty"`
	FanqieSources   json.RawMessage            `json:"fanqieSources,omitempty"`
	XimalayaSubs    json.RawMessage            `json:"ximalayaSubs,omitempty"`
	PluginsIndex    []string                   `json:"pluginsIndex,omitempty"`
	PluginHistories map[string]json.RawMessage `json:"pluginHistories,omitempty"`
	PluginSessions  map[string]json.RawMessage `json:"pluginSessions,omitempty"`
	PluginSecrets   map[string]json.RawMessage `json:"pluginSecrets,omitempty"`
	PluginOrigins   map[string]json.RawMessage `json:"pluginOrigins,omitempty"`
	PluginKV        map[string]json.RawMessage `json:"pluginKV,omitempty"`
}

type settingsBackupEnvelope struct {
	Format     string          `json:"format"`
	Version    int             `json:"version"`
	ExportedAt time.Time       `json:"exportedAt"`
	Platform   string          `json:"platform"`
	AppVersion string          `json:"appVersion"`
	Settings   json.RawMessage `json:"settings"`
}

func (s *Server) douyinDir() string {
	return filepath.Join(s.dataDir, "Douyin")
}

func (s *Server) handleBackupExport(w http.ResponseWriter, _ *http.Request) {
	now := time.Now().UTC()
	archive, err := s.buildBackupArchive(now)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	raw, err := json.MarshalIndent(archive, "", "  ")
	if err != nil {
		writeAdminError(w, http.StatusInternalServerError, "序列化备份失败："+err.Error())
		return
	}
	filename := "mydouyin-companion-backup-" + now.Local().Format("20060102-1504") + ".json"
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleBackupImport(w http.ResponseWriter, r *http.Request) {
	if r.Body == nil {
		writeAdminError(w, http.StatusBadRequest, "缺少备份内容")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBackupImportBytes+1))
	if err != nil {
		writeAdminError(w, http.StatusBadRequest, "读取备份失败："+err.Error())
		return
	}
	if len(raw) > maxBackupImportBytes {
		writeAdminError(w, http.StatusRequestEntityTooLarge, "备份文件过大（最大 24 MiB）")
		return
	}
	archive, err := parseBackupArchive(raw)
	if err != nil {
		writeAdminError(w, http.StatusBadRequest, err.Error())
		return
	}
	restored, err := s.applyBackupArchive(archive)
	if err != nil {
		writeAdminErr(w, err)
		return
	}
	writeAdminJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"restored":   restored,
		"exportedAt": archive.ExportedAt,
		"platform":   archive.Platform,
	})
}

func parseBackupArchive(raw []byte) (BackupArchive, error) {
	var ar BackupArchive
	if err := json.Unmarshal(raw, &ar); err != nil {
		return BackupArchive{}, errors.New("备份 JSON 格式无效：" + err.Error())
	}
	if ar.Format != companionBackupFormat && ar.Format != pcSettingsBackupFormat {
		return BackupArchive{}, errors.New("这不是有效的 MyDouyin 备份文件")
	}
	if ar.Version < 1 {
		return BackupArchive{}, errors.New("备份版本无效")
	}
	if ar.Version > backupFormatVersion {
		return BackupArchive{}, errors.New("备份来自更新版本的 MyDouyin，请先升级伴侣服务")
	}
	return ar, nil
}

func (s *Server) settingsEnvelopeJSON(now time.Time) ([]byte, error) {
	settingsRaw, err := s.settings.ExportBackupSettings()
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(settingsBackupEnvelope{
		Format:     pcSettingsBackupFormat,
		Version:    backupFormatVersion,
		ExportedAt: now.UTC(),
		Platform:   runtime.GOOS + "/" + runtime.GOARCH,
		AppVersion: s.version,
		Settings:   settingsRaw,
	}, "", "  ")
}

func parseSettingsEnvelope(raw []byte) (settingsBackupEnvelope, error) {
	var env settingsBackupEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || (env.Format != pcSettingsBackupFormat && env.Format != companionBackupFormat) || env.Version < 1 {
		return settingsBackupEnvelope{}, errors.New("云端备份文件不是有效的 MyDouyin 设置格式")
	}
	if env.Version > backupFormatVersion {
		return settingsBackupEnvelope{}, errors.New("云端备份来自更新版本的 MyDouyin，请先升级后再恢复")
	}
	if len(bytes.TrimSpace(env.Settings)) == 0 || string(bytes.TrimSpace(env.Settings)) == "null" {
		return settingsBackupEnvelope{}, errors.New("云端备份中的设置内容为空")
	}
	return env, nil
}

func (s *Server) buildBackupArchive(now time.Time) (BackupArchive, error) {
	settingsRaw, err := s.settings.ExportBackupSettings()
	if err != nil {
		return BackupArchive{}, err
	}
	ar := BackupArchive{
		Format:     companionBackupFormat,
		Version:    backupFormatVersion,
		ExportedAt: now.UTC(),
		Platform:   runtime.GOOS + "/" + runtime.GOARCH,
		AppVersion: s.version,
		Settings:   settingsRaw,
	}

	if tvRaw, err := s.tvboxStateBackupPayload(); err != nil {
		return BackupArchive{}, err
	} else if len(tvRaw) > 0 {
		ar.TVBoxState = json.RawMessage(tvRaw)
	}

	if liveRaw, err := s.liveFollowsBackupPayload(); err != nil {
		return BackupArchive{}, err
	} else if len(liveRaw) > 0 {
		ar.LiveFollows = json.RawMessage(liveRaw)
	}

	shelfRaw, sourcesRaw, err := s.fanqieBackupPayloads()
	if err != nil {
		return BackupArchive{}, err
	}
	if len(shelfRaw) > 0 {
		ar.FanqieShelf = json.RawMessage(shelfRaw)
	}
	if len(sourcesRaw) > 0 {
		ar.FanqieSources = json.RawMessage(sourcesRaw)
	}

	if xmRaw, err := s.ximalayaBackupPayload(); err != nil {
		return BackupArchive{}, err
	} else if len(xmRaw) > 0 {
		ar.XimalayaSubs = json.RawMessage(xmRaw)
	}

	idx, hists, sess, err := s.pluginBackupPayloads()
	if err != nil {
		return BackupArchive{}, err
	}
	secrets, origins, kvs, err := s.pluginExtraStatePayloads()
	if err != nil {
		return BackupArchive{}, err
	}
	for id := range secrets {
		if !slices.Contains(idx, id) {
			idx = append(idx, id)
		}
	}
	for id := range origins {
		if !slices.Contains(idx, id) {
			idx = append(idx, id)
		}
	}
	for id := range kvs {
		if !slices.Contains(idx, id) {
			idx = append(idx, id)
		}
	}
	slices.Sort(idx)
	if len(idx) > 0 {
		ar.PluginsIndex = idx
	}
	if len(hists) > 0 {
		ar.PluginHistories = make(map[string]json.RawMessage, len(hists))
		for id, b := range hists {
			ar.PluginHistories[id] = json.RawMessage(b)
		}
	}
	if len(sess) > 0 {
		ar.PluginSessions = make(map[string]json.RawMessage, len(sess))
		for id, b := range sess {
			ar.PluginSessions[id] = json.RawMessage(b)
		}
	}
	if len(secrets) > 0 {
		ar.PluginSecrets = make(map[string]json.RawMessage, len(secrets))
		for id, b := range secrets {
			ar.PluginSecrets[id] = json.RawMessage(b)
		}
	}
	if len(origins) > 0 {
		ar.PluginOrigins = make(map[string]json.RawMessage, len(origins))
		for id, b := range origins {
			ar.PluginOrigins[id] = json.RawMessage(b)
		}
	}
	if len(kvs) > 0 {
		ar.PluginKV = make(map[string]json.RawMessage, len(kvs))
		for id, b := range kvs {
			ar.PluginKV[id] = json.RawMessage(b)
		}
	}
	return ar, nil
}

func (s *Server) applyBackupArchive(ar BackupArchive) ([]string, error) {
	var restored []string

	if len(bytes.TrimSpace(ar.Settings)) > 0 && string(bytes.TrimSpace(ar.Settings)) != "null" {
		if _, err := s.settings.MergeBackupSettings(ar.Settings); err != nil {
			return nil, err
		}
		restored = append(restored, "settings")
	}

	if len(bytes.TrimSpace(ar.TVBoxState)) > 0 && string(bytes.TrimSpace(ar.TVBoxState)) != "null" {
		if err := s.restoreTVBoxStateBackup(ar.TVBoxState); err != nil {
			return nil, err
		}
		restored = append(restored, "tvbox")
	}

	if len(bytes.TrimSpace(ar.LiveFollows)) > 0 && string(bytes.TrimSpace(ar.LiveFollows)) != "null" {
		if err := s.restoreLiveFollowsBackup(ar.LiveFollows); err != nil {
			return nil, err
		}
		restored = append(restored, "liveFollows")
	}

	if len(bytes.TrimSpace(ar.FanqieShelf)) > 0 || len(bytes.TrimSpace(ar.FanqieSources)) > 0 {
		if err := s.restoreFanqieBackup(ar.FanqieShelf, ar.FanqieSources); err != nil {
			return nil, err
		}
		if len(bytes.TrimSpace(ar.FanqieShelf)) > 0 {
			restored = append(restored, "fanqieShelf")
		}
		if len(bytes.TrimSpace(ar.FanqieSources)) > 0 {
			restored = append(restored, "fanqieSources")
		}
	}

	if len(bytes.TrimSpace(ar.XimalayaSubs)) > 0 && string(bytes.TrimSpace(ar.XimalayaSubs)) != "null" {
		if err := s.restoreXimalayaBackup(ar.XimalayaSubs); err != nil {
			return nil, err
		}
		restored = append(restored, "ximalayaSubs")
	}

	for id, payload := range ar.PluginHistories {
		if len(bytes.TrimSpace(payload)) == 0 {
			continue
		}
		if err := s.restorePluginHistoryBackup(id, payload); err != nil {
			return nil, err
		}
		restored = append(restored, "pluginHistory:"+id)
	}

	for id, payload := range ar.PluginSessions {
		if len(bytes.TrimSpace(payload)) == 0 {
			continue
		}
		if err := s.restorePluginSessionBackup(id, payload); err != nil {
			return nil, err
		}
		restored = append(restored, "pluginSession:"+id)
	}

	for id, payload := range ar.PluginSecrets {
		if len(bytes.TrimSpace(payload)) == 0 {
			continue
		}
		if err := s.restorePluginStateFileBackup(id, "-secrets.json", payload, true); err != nil {
			return nil, err
		}
		restored = append(restored, "pluginSecrets:"+id)
	}

	for id, payload := range ar.PluginOrigins {
		if len(bytes.TrimSpace(payload)) == 0 {
			continue
		}
		if err := s.restorePluginStateFileBackup(id, "-origins.json", payload, false); err != nil {
			return nil, err
		}
		restored = append(restored, "pluginOrigins:"+id)
	}

	for id, payload := range ar.PluginKV {
		if len(bytes.TrimSpace(payload)) == 0 {
			continue
		}
		if err := s.restorePluginStateFileBackup(id, "-kv.json", payload, false); err != nil {
			return nil, err
		}
		restored = append(restored, "pluginKV:"+id)
	}

	slices.Sort(restored)
	return restored, nil
}

func (s *Server) tvboxStateBackupPayload() ([]byte, error) {
	if s.tvbox == nil {
		return nil, nil
	}
	st := s.tvbox.store.LoadState()
	hasContent := len(st.Subscriptions) > 0 || len(st.Libraries) > 0 || strings.TrimSpace(st.TMDBKey) != "" ||
		len(st.SearchHistory) > 0 || len(st.SkipRules) > 0 || len(st.PanCookies) > 0
	if !hasContent {
		return nil, nil
	}
	// Strip machine-local JVM engine paths before exporting.
	st.CompanionDir = ""
	st.CompanionJavaPath = ""
	st.CompanionURL = ""
	return json.MarshalIndent(st, "", "  ")
}

func (s *Server) restoreTVBoxStateBackup(payload []byte) error {
	var incoming tvbox.State
	if err := json.Unmarshal(payload, &incoming); err != nil {
		return errBadInput("tvbox 状态备份格式错误：" + err.Error())
	}
	cur := s.tvbox.store.LoadState()

	// Additive + LWW merge of subscriptions by URL (never wipe local sources).
	byURL := make(map[string]int, len(cur.Subscriptions))
	mergedSubs := make([]tvbox.Subscription, len(cur.Subscriptions))
	copy(mergedSubs, cur.Subscriptions)
	for i, sub := range mergedSubs {
		byURL[strings.TrimSpace(sub.URL)] = i
	}
	incomingActiveURL := ""
	for _, sub := range incoming.Subscriptions {
		u := strings.TrimSpace(sub.URL)
		if u == "" {
			continue
		}
		if sub.ID != "" && sub.ID == incoming.ActiveSubID {
			incomingActiveURL = u
		}
		if idx, exists := byURL[u]; exists {
			old := mergedSubs[idx]
			inTime := latestTime(sub.UpdatedAt, sub.AddedAt)
			oldTime := latestTime(old.UpdatedAt, old.AddedAt)
			if inTime.After(oldTime) {
				if strings.TrimSpace(sub.Name) != "" {
					old.Name = strings.TrimSpace(sub.Name)
				}
				if strings.TrimSpace(sub.UserAgent) != "" {
					old.UserAgent = strings.TrimSpace(sub.UserAgent)
				}
				old.UpdatedAt = inTime
				mergedSubs[idx] = old
			}
			continue
		}
		if sub.ID == "" {
			sub.ID = cryptoRandHex(8)
		}
		byURL[u] = len(mergedSubs)
		mergedSubs = append(mergedSubs, sub)
	}
	cur.Subscriptions = mergedSubs

	if cur.ActiveSubID == "" && incomingActiveURL != "" {
		if idx, ok := byURL[incomingActiveURL]; ok {
			cur.ActiveSubID = cur.Subscriptions[idx].ID
		}
	} else if cur.ActiveSubID == "" && len(cur.Subscriptions) > 0 {
		cur.ActiveSubID = cur.Subscriptions[0].ID
	}

	// Merge remote libraries additively by ID.
	seenLib := make(map[string]bool, len(cur.Libraries))
	for _, l := range cur.Libraries {
		seenLib[l.ID] = true
	}
	for _, l := range incoming.Libraries {
		if l.ID == "" || !seenLib[l.ID] {
			cur.Libraries = append(cur.Libraries, l)
			if l.ID != "" {
				seenLib[l.ID] = true
			}
		}
	}

	if k := strings.TrimSpace(incoming.TMDBKey); k != "" && strings.TrimSpace(cur.TMDBKey) == "" {
		cur.TMDBKey = k
	}
	if incoming.FilterAds != nil && cur.FilterAds == nil {
		v := *incoming.FilterAds
		cur.FilterAds = &v
	}
	if len(incoming.SearchHistory) > 0 {
		cur.SearchHistory = cleanStringList(append(append([]string{}, cur.SearchHistory...), incoming.SearchHistory...))
	}
	if len(incoming.SkipRules) > 0 {
		if cur.SkipRules == nil {
			cur.SkipRules = map[string]tvbox.SkipRule{}
		}
		for k, v := range incoming.SkipRules {
			if _, exists := cur.SkipRules[k]; !exists {
				cur.SkipRules[k] = v
			}
		}
	}
	if len(incoming.PanCookies) > 0 {
		if cur.PanCookies == nil {
			cur.PanCookies = map[string]string{}
		}
		for k, v := range incoming.PanCookies {
			if strings.TrimSpace(cur.PanCookies[k]) == "" && strings.TrimSpace(v) != "" {
				cur.PanCookies[k] = v
			}
		}
	}

	if err := s.tvbox.store.SaveState(cur); err != nil {
		return err
	}
	s.tvbox.ReloadFromDisk()
	return nil
}

func latestTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func localFileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (s *Server) liveFollowsPath() string {
	return filepath.Join(s.douyinDir(), "live-follows.json")
}

func (s *Server) liveFollowsBackupPayload() ([]byte, error) {
	path := s.liveFollowsPath()
	if !localFileExists(path) {
		return nil, nil
	}
	st, err := livepkg.NewFollowStore(path)
	if err != nil {
		return nil, err
	}
	if len(st.List()) == 0 && len(st.CustomGroups()) == 0 {
		return nil, nil
	}
	return st.ExportBackup()
}

func (s *Server) restoreLiveFollowsBackup(payload []byte) error {
	if len(bytes.TrimSpace(payload)) == 0 {
		return nil
	}
	path := s.liveFollowsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	st, err := livepkg.NewFollowStore(path)
	if err != nil {
		return err
	}
	_, err = st.ImportBackup(payload)
	return err
}

func (s *Server) fanqieDir() string {
	return filepath.Join(s.douyinDir(), "fanqie")
}

func (s *Server) fanqieBackupPayloads() (shelf, sources []byte, err error) {
	dir := s.fanqieDir()
	if localFileExists(filepath.Join(dir, "fanqie-shelf.json")) {
		st, err := fq.NewStore(dir, nil)
		if err != nil {
			return nil, nil, err
		}
		shelf, err = st.ExportJSON()
		if err != nil {
			return nil, nil, err
		}
	}
	if localFileExists(filepath.Join(dir, "fanqie-sources.json")) {
		ss, err := fq.NewSourceStore(dir)
		if err != nil {
			return nil, nil, err
		}
		sources, err = ss.ExportJSON()
		if err != nil {
			return nil, nil, err
		}
	}
	return shelf, sources, nil
}

func (s *Server) restoreFanqieBackup(shelf, sources []byte) error {
	dir := s.fanqieDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if len(bytes.TrimSpace(shelf)) > 0 {
		st, err := fq.NewStore(dir, nil)
		if err != nil {
			return err
		}
		if _, _, err := st.ImportJSON(shelf); err != nil {
			return errBadInput("番茄书架备份格式无效：" + err.Error())
		}
	}
	if len(bytes.TrimSpace(sources)) > 0 {
		ss, err := fq.NewSourceStore(dir)
		if err != nil {
			return err
		}
		if _, err := ss.ImportJSON(sources); err != nil {
			return errBadInput("番茄书源备份格式无效：" + err.Error())
		}
	}
	return nil
}

func (s *Server) ximalayaSubsPath() string {
	return filepath.Join(s.douyinDir(), "ximalaya-subs.json")
}

func (s *Server) ximalayaBackupPayload() ([]byte, error) {
	path := s.ximalayaSubsPath()
	if !localFileExists(path) {
		alt := filepath.Join(s.douyinDir(), "ximalaya", "ximalaya-subs.json")
		if localFileExists(alt) {
			path = alt
		} else {
			return nil, nil
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list []xm.Album
	if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 {
		return nil, nil
	}
	return json.MarshalIndent(list, "", "  ")
}

func (s *Server) restoreXimalayaBackup(payload []byte) error {
	if len(bytes.TrimSpace(payload)) == 0 {
		return nil
	}
	var incoming []xm.Album
	if err := json.Unmarshal(payload, &incoming); err != nil {
		return errBadInput("喜马拉雅订阅备份格式无效：" + err.Error())
	}
	path := s.ximalayaSubsPath()
	var existing []xm.Album
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &existing)
	}
	seen := make(map[string]int, len(existing)+len(incoming))
	merged := make([]xm.Album, 0, len(existing)+len(incoming))
	for _, al := range append(existing, incoming...) {
		id := strings.TrimSpace(al.ID)
		if id == "" {
			continue
		}
		al.ID = id
		al.CoverURL = xm.NormalizeImageURL(al.CoverURL)
		if idx, ok := seen[id]; ok {
			merged[idx] = mergeXMAlbum(merged[idx], al)
			continue
		}
		seen[id] = len(merged)
		merged = append(merged, al)
	}
	raw, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic0600(path, raw)
}

func mergeXMAlbum(cur, inc xm.Album) xm.Album {
	out := cur
	if strings.TrimSpace(out.Title) == "" {
		out.Title = inc.Title
	}
	if strings.TrimSpace(out.Author) == "" {
		out.Author = inc.Author
	}
	if strings.TrimSpace(out.CoverURL) == "" {
		out.CoverURL = inc.CoverURL
	}
	if strings.TrimSpace(out.Intro) == "" {
		out.Intro = inc.Intro
	}
	if inc.TrackCount > out.TrackCount {
		out.TrackCount = inc.TrackCount
	}
	if inc.PlayCount > out.PlayCount {
		out.PlayCount = inc.PlayCount
	}
	return out
}

func sanitizeBackupPluginID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return ""
	}
	return id
}

func (s *Server) pluginHistoryPath(id string) string {
	id = sanitizeBackupPluginID(id)
	if id == "" {
		return ""
	}
	if s.plugins != nil {
		if m, ok := s.plugins.Manifest(id); ok {
			return filepath.Join(s.douyinDir(), m.HistoryFileName())
		}
	}
	return filepath.Join(s.douyinDir(), id+"-history.json")
}

func (s *Server) pluginSessionPath(id string) string {
	id = sanitizeBackupPluginID(id)
	if id == "" {
		return ""
	}
	if s.plugins != nil {
		if m, ok := s.plugins.Manifest(id); ok {
			return filepath.Join(s.douyinDir(), m.SessionFileName())
		}
	}
	return filepath.Join(s.douyinDir(), id+"-session.json")
}

func (s *Server) knownPluginIDs() []string {
	var ids []string
	if s.plugins != nil {
		for _, m := range s.plugins.Manifests() {
			if id := sanitizeBackupPluginID(m.ID); id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	for _, item := range plugin.SeedMarketItems() {
		if id := sanitizeBackupPluginID(item.ID); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (s *Server) pluginExtraStatePayloads() (secrets, origins, kvs map[string][]byte, err error) {
	secrets = map[string][]byte{}
	origins = map[string][]byte{}
	kvs = map[string][]byte{}
	readValidJSON := func(path string) ([]byte, error) {
		if !localFileExists(path) {
			return nil, nil
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil, rerr
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || string(trimmed) == "{}" || string(trimmed) == "[]" || string(trimmed) == "null" || !json.Valid(trimmed) {
			return nil, nil
		}
		return trimmed, nil
	}
	for _, id := range s.knownPluginIDs() {
		if b, rerr := readValidJSON(filepath.Join(s.douyinDir(), id+"-secrets.json")); rerr != nil {
			return nil, nil, nil, rerr
		} else if companion.HasPluginSecrets(b) {
			secrets[id] = b
		}
		if b, rerr := readValidJSON(filepath.Join(s.douyinDir(), id+"-origins.json")); rerr != nil {
			return nil, nil, nil, rerr
		} else if len(b) > 0 {
			origins[id] = b
		}
		if b, rerr := readValidJSON(filepath.Join(s.douyinDir(), id+"-kv.json")); rerr != nil {
			return nil, nil, nil, rerr
		} else if len(b) > 0 {
			kvs[id] = b
		}
	}
	return secrets, origins, kvs, nil
}

func (s *Server) pluginBackupPayloads() (indexIDs []string, histories map[string][]byte, sessions map[string][]byte, err error) {
	histories = map[string][]byte{}
	sessions = map[string][]byte{}
	for _, id := range s.knownPluginIDs() {
		if hp := s.pluginHistoryPath(id); localFileExists(hp) {
			st, herr := plugin.NewHistoryStore(hp)
			if herr != nil {
				return nil, nil, nil, herr
			}
			if list := st.List(); len(list) > 0 {
				raw, merr := json.MarshalIndent(list, "", "  ")
				if merr != nil {
					return nil, nil, nil, merr
				}
				histories[id] = raw
			}
		}
		if sp := s.pluginSessionPath(id); localFileExists(sp) {
			raw, serr := os.ReadFile(sp)
			if serr != nil {
				return nil, nil, nil, serr
			}
			trimmed := bytes.TrimSpace(raw)
			if len(trimmed) > 0 && string(trimmed) != "{}" && string(trimmed) != "null" && json.Valid(trimmed) {
				sessions[id] = trimmed
			}
		}
		if len(histories[id]) > 0 || len(sessions[id]) > 0 {
			indexIDs = append(indexIDs, id)
		}
	}
	slices.Sort(indexIDs)
	return indexIDs, histories, sessions, nil
}

func (s *Server) restorePluginHistoryBackup(id string, payload []byte) error {
	id = sanitizeBackupPluginID(id)
	if id == "" || len(bytes.TrimSpace(payload)) == 0 {
		return nil
	}
	var incoming []plugin.HistoryEntry
	if err := json.Unmarshal(payload, &incoming); err != nil {
		return errBadInput(fmt.Sprintf("插件 %s 历史备份格式无效：%v", id, err))
	}
	path := s.pluginHistoryPath(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	st, err := plugin.NewHistoryStore(path)
	if err != nil {
		return err
	}
	for _, e := range incoming {
		vid := strings.TrimSpace(e.VariantID)
		if vid == "" {
			continue
		}
		if cur, ok := st.Get(vid); ok && cur.UpdatedAt.After(e.UpdatedAt) {
			continue
		}
		st.Put(e)
	}
	return st.Flush()
}

func (s *Server) restorePluginSessionBackup(id string, payload []byte) error {
	id = sanitizeBackupPluginID(id)
	trimmed := bytes.TrimSpace(payload)
	if id == "" || len(trimmed) == 0 || string(trimmed) == "{}" || string(trimmed) == "null" {
		return nil
	}
	if !json.Valid(trimmed) {
		return errBadInput(fmt.Sprintf("插件 %s 会话备份不是合法 JSON", id))
	}
	dest := s.pluginSessionPath(id)
	if !companion.InspectPluginSession(id, trimmed).LoggedIn {
		if existing, err := os.ReadFile(dest); err == nil && companion.InspectPluginSession(id, existing).LoggedIn {
			return nil
		}
	}
	return writeAtomic0600(dest, trimmed)
}

func (s *Server) restorePluginStateFileBackup(id, suffix string, payload []byte, requireSecrets bool) error {
	id = sanitizeBackupPluginID(id)
	trimmed := bytes.TrimSpace(payload)
	if id == "" || len(trimmed) == 0 || string(trimmed) == "{}" || string(trimmed) == "[]" || string(trimmed) == "null" {
		return nil
	}
	if !json.Valid(trimmed) {
		return errBadInput(fmt.Sprintf("插件 %s 状态备份不是合法 JSON", id))
	}
	dest := filepath.Join(s.douyinDir(), id+suffix)
	if requireSecrets && !companion.HasPluginSecrets(trimmed) {
		if existing, err := os.ReadFile(dest); err == nil && companion.HasPluginSecrets(existing) {
			return nil
		}
		return nil
	}
	return writeAtomic0600(dest, trimmed)
}
