package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"douyin/internal/comic"
	"douyin/internal/dy"
	"douyin/internal/hub"
	"douyin/internal/netproxy"
	"douyin/internal/plugin"
)

const version = "tvcore-1"

const maxBody = 4 << 20

type endpoint func(*http.Request) (any, error)

// usingModes keeps the adapters a request uses alive until it finishes.
// The body is read first, so a slow upload does not hold up an import.
func (c *Core) usingModes(fn endpoint) endpoint {
	return func(r *http.Request) (any, error) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
		if err != nil {
			return nil, errBadRequest("请求没有传完：" + err.Error())
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		c.profileMu.RLock()
		defer c.profileMu.RUnlock()
		return fn(r)
	}
}

// routes is the API of contract §6.
func (c *Core) routes() http.Handler {
	mux := http.NewServeMux()
	h := func(pattern string, fn endpoint) {
		mux.HandleFunc(pattern, c.handle(fn))
	}
	mode := func(pattern string, fn endpoint) { h(pattern, c.usingModes(fn)) }
	h("GET /api/v1/health", c.health)
	h("GET /api/v1/diagnostics/events", c.getDiagnosticsEvents)
	h("POST /api/v1/diagnostics/snapshot", c.putDiagnosticsSnapshot)
	h("GET /api/v1/update", c.checkUpdate)
	h("GET /api/v1/update/download", c.downloadStatus)
	h("POST /api/v1/update/download", c.startDownload)
	h("DELETE /api/v1/update/download", c.cancelDownload)
	mode("GET /api/v1/modes", c.listModes)
	mux.HandleFunc("GET /api/v1/modes/{mode}/icon", c.modeIcon)
	mode("POST /api/v1/modes/{mode}/ai_search", c.modeAISearch)
	mode("GET /api/v1/modes/{mode}/settings", c.modePluginSettings)
	mode("POST /api/v1/modes/{mode}/settings/action", c.modePluginSettingAction)
	mode("GET /api/v1/plugins", c.listPlugins)
	h("POST /api/v1/plugins", c.installPlugin)
	h("GET /api/v1/plugins/market", c.listPluginMarket)
	h("POST /api/v1/plugins/market/{id}/install", c.installMarketPlugin)
	h("DELETE /api/v1/plugins/{id}", c.removePlugin)
	mode("POST /api/v1/plugins/{id}/verify", c.verifyPlugin)
	mux.HandleFunc("GET /api/v1/image", c.image)
	mode("GET /api/v1/modes/{mode}/channels", c.channels)
	mode("GET /api/v1/modes/{mode}/feed", c.feed)
	mode("GET /api/v1/modes/{mode}/detail", c.detail)
	mode("GET /api/v1/modes/{mode}/comments", c.comments)
	mode("POST /api/v1/modes/{mode}/comments", c.postComment)
	mode("POST /api/v1/modes/{mode}/comments/like", c.likeComment)
	mode("GET /api/v1/modes/{mode}/emotes", c.emotes)
	mode("GET /api/v1/modes/{mode}/folders", c.collectFolders)
	mode("POST /api/v1/modes/{mode}/folders", c.createCollectFolder)
	h("GET /api/v1/search", c.search)
	mode("GET /api/v1/search/suggest", c.suggest)
	h("DELETE /api/v1/search/recent", c.forgetSearch)
	mode("POST /api/v1/play", c.play)
	h("DELETE /api/v1/play/{id}", c.closePlay)
	h("POST /api/v1/play/progress", c.progress)
	mode("POST /api/v1/play/interact", c.interact)
	mode("GET /api/v1/danmaku", c.danmaku)
	mode("GET /api/v1/seek-preview", c.seekPreview)
	mux.HandleFunc("GET /api/v1/subtitle", c.subtitle)
	mux.HandleFunc("GET /api/v1/danmaku/ws", c.liveDanmaku)
	mode("POST /api/v1/live/comment", c.liveComment)
	mode("POST /api/v1/live/follows", c.liveFollow)
	mode("GET /api/v1/live/follows/backup", c.liveExportFollows)
	mode("POST /api/v1/live/follows/backup", c.liveImportFollows)
	h("GET /api/v1/downloads", c.listDownloads)
	h("POST /api/v1/downloads", c.addDownload)
	h("POST /api/v1/downloads/{jobId}/cancel", c.cancelDownloadJob)
	h("POST /api/v1/downloads/{jobId}/retry", c.retryDownload)
	h("DELETE /api/v1/downloads/{jobId}", c.deleteDownload)
	mux.HandleFunc("GET /api/v1/downloads/{jobId}/file", c.downloadFile)
	mux.HandleFunc("GET /api/v1/downloads/{jobId}/hls/{path...}", c.downloadHLS)
	mode("GET /api/v1/hub/history", c.history)
	mode("DELETE /api/v1/hub/history", c.deleteHistory)
	mode("GET /api/v1/tvbox/sources", c.tvSources)
	mode("POST /api/v1/tvbox/sources", c.tvAddSource)
	mode("DELETE /api/v1/tvbox/sources/{id}", c.tvRemoveSource)
	mode("POST /api/v1/tvbox/sources/{id}/activate", c.tvActivate)
	mode("GET /api/v1/tvbox/disk/list", c.tvDiskList)
	mode("GET /api/v1/tvbox/live/groups", c.tvLiveGroups)
	mode("GET /api/v1/fanqie/chapter", c.fqChapter)
	// Legacy pre-plugin weread routes: forward to the generic chapter endpoints
	// so older TV clients keep working once the weread plugin is installed.
	mux.HandleFunc("GET /api/v1/weread/chapter", c.handle(c.legacyWeReadChapter))
	mux.HandleFunc("POST /api/v1/weread/progress", c.handle(c.legacyWeReadProgress))
	mux.HandleFunc("GET /api/v1/modes/{mode}/chapter", c.handle(c.modeChapter))
	mux.HandleFunc("POST /api/v1/modes/{mode}/progress", c.handle(c.modeProgress))
	mode("GET /api/v1/modes/{mode}/comic/chapter", c.comicChapter)
	mode("POST /api/v1/modes/{mode}/comic/progress", c.comicProgress)
	mux.HandleFunc("GET /api/v1/modes/{mode}/comic/image", c.comicImage)
	mode("GET /api/v1/modes/{mode}/comic/sources", c.comicSources)
	mode("POST /api/v1/modes/{mode}/comic/repos", c.comicAddRepo)
	mode("POST /api/v1/modes/{mode}/comic/repos/refresh", c.comicRefreshRepo)
	mode("DELETE /api/v1/modes/{mode}/comic/repos", c.comicRemoveRepo)
	mode("POST /api/v1/modes/{mode}/comic/sources", c.comicInstallSource)
	mode("PUT /api/v1/modes/{mode}/comic/sources/{key}", c.comicUpdateSource)
	mode("DELETE /api/v1/modes/{mode}/comic/sources/{key}", c.comicRemoveSource)
	mode("POST /api/v1/modes/{mode}/comic/sources/{key}/auth", c.comicSourceAuth)
	mode("GET /api/v1/modes/{mode}/comic/categories", c.comicCategories)
	mode("GET /api/v1/modes/{mode}/comic/shelf", c.comicShelf)
	mode("POST /api/v1/modes/{mode}/comic/shelf", c.comicAddToShelf)
	mode("DELETE /api/v1/modes/{mode}/comic/shelf", c.comicRemoveFromShelf)
	mode("POST /api/v1/modes/{mode}/comic/shelf/check-updates", c.comicCheckShelfUpdates)
	mode("GET /api/v1/modes/{mode}/comic/prompts", c.comicPrompts)
	mode("POST /api/v1/modes/{mode}/comic/prompts/{id}", c.comicRespondPrompt)
	mode("POST /api/v1/fanqie/progress", c.fqProgress)
	mode("GET /api/v1/fanqie/audio/tones", c.fqAudioTones)
	mode("GET /api/v1/fanqie/audio/play", c.fqAudioPlay)
	mode("POST /api/v1/fanqie/audio/stream", c.fqAudioStream)
	mode("DELETE /api/v1/hongguo/reservations", c.hgDeleteReservation)
	mode("POST /api/v1/hongguo/sync", c.hgSync)
	mode("GET /api/v1/hongguo/backup", c.hgExportBackup)
	mode("POST /api/v1/hongguo/backup", c.hgImportBackup)
	mode("GET /api/v1/douyin/dms", c.dyDMInbox)
	mode("GET /api/v1/douyin/dms/{id}", c.dyDMThread)
	mode("GET /api/v1/douyin/share/friends", c.dyShareFriends)
	mode("POST /api/v1/douyin/share", c.dyShareToFriend)
	mux.HandleFunc("GET /api/v1/douyin/dms/video/{id}", c.dyDMVideo)
	mux.HandleFunc("GET /api/v1/douyin/dms/picture/{id}", c.dyDMPicture)
	mode("GET /api/v1/auth/status", c.authStatus)
	mode("POST /api/v1/auth/{mode}/qr/start", c.qrStart)
	mode("GET /api/v1/auth/{mode}/qr/poll", c.qrPoll)
	mode("POST /api/v1/auth/{mode}/import", c.authImport)
	mode("POST /api/v1/auth/{mode}/logout", c.logout)
	mode("POST /api/v1/auth/{mode}/verified", c.verified)
	mode("GET /api/v1/auth/{mode}/accounts", c.accounts)
	mode("POST /api/v1/auth/{mode}/accounts/{id}/switch", c.switchAccount)
	mode("DELETE /api/v1/auth/{mode}/accounts/{id}", c.removeAccount)
	h("GET /api/v1/settings", c.getSettings)
	mode("PUT /api/v1/settings", c.putSettings)
	h("POST /api/v1/native/proxy", c.nativeProxy)
	h("GET /api/v1/companion/discover", c.compDiscover)
	h("POST /api/v1/companion/pair", c.compPair)
	h("DELETE /api/v1/companion/pair", c.compUnpair)
	h("GET /api/v1/companion/status", c.compStatus)
	h("POST /api/v1/companion/sync", c.compSync)
	h("POST /api/v1/companion/activate", c.compActivate)
	h("DELETE /api/v1/companion/saved/{id}", c.compRemoveSaved)
	h("GET /api/v1/webdav", c.getWebDAV)
	h("PUT /api/v1/webdav", c.putWebDAV)
	h("POST /api/v1/webdav/test", c.webdavTest)
	h("POST /api/v1/webdav/upload", c.webdavUpload)
	h("POST /api/v1/webdav/restore", c.webdavRestore)
	mux.HandleFunc("GET /api/v1/events", c.ws(c.env.events.serve))
	mux.HandleFunc("GET /api/v1/native/bridge", c.ws(c.env.bridge.serve))
	return c.auth(mux)
}

func (c *Core) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !c.authorized(r) {
			writeError(w, &Error{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "token 无效", Action: ActionNone})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handle adapts a handler that returns a value or an error.
func (c *Core) handle(fn endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(r)
		if err != nil {
			e := asError(err)
			// A refused write or login is what a report needs (#864); polling GETs would bury it.
			// The message is the core's own answer: never the request's body.
			if r.Method != http.MethodGet {
				log.Printf("core: %s %s -> %d %s: %s", r.Method, r.URL.Path, e.Status, e.Code, e.Message)
				c.recordDiag(diagActionForPath(r.Method, r.URL.Path), e.Status, e.Code, e.Message)
			}
			writeError(w, e)
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, e *Error) {
	writeJSON(w, e.Status, map[string]*Error{"error": e})
}

func (c *Core) ws(serve func(context.Context, *websocket.Conn)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		serve(r.Context(), conn)
	}
}

func decodeBody(r *http.Request, v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(v); err != nil {
		return errBadRequest("请求格式不对：" + err.Error())
	}
	return nil
}

func (c *Core) pathMode(r *http.Request) (Mode, adapter, error) {
	m, ok := c.parseMode(r.PathValue("mode"))
	if !ok {
		return "", nil, errNotFound("未知模式：" + r.PathValue("mode"))
	}
	a, err := c.modeLocked(m)
	return m, a, err
}

func (c *Core) health(*http.Request) (any, error) {
	return map[string]any{
		"ok": true, "version": version, "remoteWebUrl": c.remoteWebURL(),
		"companionOnline": c.env.companion() != nil,
	}, nil
}

// modeInfo is m's card; its client tells whether it is signed in, so a mode
// neither built nor with a saved login answers from its static card only.
func (c *Core) modeInfo(ctx context.Context, m Mode) ModeInfo {
	info := c.modeMetaOf(m)
	a := c.signInMode(m)
	if a == nil {
		info.Ready = true
		if pm, ok := c.pluginManifest(m); ok {
			info.NeedsProxy = strings.EqualFold(strings.TrimSpace(pm.Network.ProxyPolicy), "proxy") && noOverseasProxy(c.env)
		} else {
			info.NeedsProxy = m == ModeYouTube || m == ModeTikTok
		}
		return info
	}
	live := a.Info(ctx)
	info.Ready, info.SignedIn, info.NeedsLogin, info.NeedsProxy = live.Ready, live.SignedIn, live.NeedsLogin, live.NeedsProxy
	return info
}

func (c *Core) listModes(r *http.Request) (any, error) {
	all := c.allModes()
	out := make([]ModeInfo, len(all))
	ctx := r.Context()
	var wg sync.WaitGroup
	wg.Add(len(all))
	for i, m := range all {
		go func(i int, m Mode) {
			defer wg.Done()
			out[i] = c.modeInfo(ctx, m)
		}(i, m)
	}
	wg.Wait()
	return map[string]any{"modes": out}, nil
}

func (c *Core) channels(r *http.Request) (any, error) {
	m, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	chs, err := a.Channels(r.Context())
	if err != nil {
		return nil, err
	}
	if m == ModeDouyin {
		// Every tab, hidden ones too, for 设置 to offer (#753).
		return map[string]any{"channels": chs, "all": dyChannels}, nil
	}
	return map[string]any{"channels": chs}, nil
}

func (c *Core) feed(r *http.Request) (any, error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	filter, _ := url.ParseQuery(q.Get("filter"))
	return a.Feed(r.Context(), FeedQuery{Channel: q.Get("channel"), Cursor: q.Get("cursor"), Filter: filter})
}

func (c *Core) detail(r *http.Request) (any, error) {
	m, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	dq := DetailQuery{
		ID:           q.Get("id"),
		SiteKey:      q.Get("siteKey"),
		EpisodesOnly: q.Get("episodesOnly") == "1",
		Refresh:      q.Get("refresh") == "1" || q.Get("refresh") == "true",
	}
	if dq.ID == "" {
		return nil, errBadRequest("缺少 id")
	}
	if x := q.Get("extra"); x != "" {
		if err := json.Unmarshal([]byte(x), &dq.Extra); err != nil {
			return nil, errBadRequest("extra 不是 JSON 对象")
		}
	}
	d, err := a.Detail(r.Context(), dq)
	if err != nil {
		return nil, err
	}
	c.fillResume(m, &d)
	return d, nil
}

// chapterServer is implemented by adapters serving long-form text chapters
// (fanqie/weread built-ins and reader-capable plugins).
type chapterServer interface {
	Chapter(ctx context.Context, bookID, itemID string) (ReadChapter, error)
	SaveProgress(ctx context.Context, p ReadProgress) error
}

// chapterRefresher is optionally implemented by chapterServer adapters that
// support forcing a live catalog refresh on chapter reads (?refresh=1).
type chapterRefresher interface {
	ChapterWithRefresh(ctx context.Context, bookID, itemID string, refresh bool) (ReadChapter, error)
}

// legacyWeReadChapter serves the pre-plugin /api/v1/weread/chapter route by
// forwarding to the weread mode's generic chapter handler.
func (c *Core) legacyWeReadChapter(r *http.Request) (any, error) {
	r2 := r.Clone(r.Context())
	*r2.URL = *r.URL
	r2.SetPathValue("mode", "weread")
	return c.modeChapter(r2)
}

func (c *Core) legacyWeReadProgress(r *http.Request) (any, error) {
	r2 := r.Clone(r.Context())
	*r2.URL = *r.URL
	r2.SetPathValue("mode", "weread")
	return c.modeProgress(r2)
}

// modeChapter serves GET /api/v1/modes/{mode}/chapter for any text mode.
func (c *Core) modeChapter(r *http.Request) (any, error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	cs, ok := a.(chapterServer)
	if !ok {
		return nil, ErrUnsupported("该模式不支持章节阅读")
	}
	q := r.URL.Query()
	if q.Get("refresh") == "1" || q.Get("refresh") == "true" {
		if cr, ok := a.(chapterRefresher); ok {
			return cr.ChapterWithRefresh(r.Context(), q.Get("book"), q.Get("item"), true)
		}
	}
	return cs.Chapter(r.Context(), q.Get("book"), q.Get("item"))
}

// modeProgress serves POST /api/v1/modes/{mode}/progress for text modes.
func (c *Core) modeProgress(r *http.Request) (any, error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	cs, ok := a.(chapterServer)
	if !ok {
		return nil, ErrUnsupported("该模式不支持章节阅读")
	}
	var p ReadProgress
	if err := decodeBody(r, &p); err != nil {
		return nil, err
	}
	if err := cs.SaveProgress(r.Context(), p); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

// resumeSec is where a video stopped at pos of dur seconds goes on from when opened again:
// from the start when it barely began (5s) or is played through (its last 5%, at least 5s).
func resumeSec(pos, dur int) int {
	if pos <= 5 || (dur > 0 && dur-pos <= max(5, dur/20)) {
		return 0
	}
	return pos
}

// fillResume puts the hub's record of the item into a detail the site
// gave no resume point for, unless that record starts over (resumeSec).
func (c *Core) fillResume(m Mode, d *Detail) {
	if d.ResumePositionSec > 0 || d.Card.ID == "" || (m == ModeHongguo && d.Card.Episode > 0) {
		return
	}
	it, ok := c.env.hub.Get(hubSource(m), d.Card.ID)
	if !ok {
		return
	}
	pos := resumeSec(int(it.Progress.Seconds()), int(it.Duration.Seconds()))
	if pos == 0 {
		return
	}
	d.ResumePositionSec = pos
	for _, rt := range d.Routes {
		for _, ep := range rt.Episodes {
			if (it.Ref != 0 && ep.Ref == it.Ref) || (it.Ref == 0 && it.Episode > 0 && ep.Index == it.Episode-1) {
				d.ResumeRouteID, d.ResumeEpisodeIndex = rt.ID, ep.Index
			}
		}
	}
}

func (c *Core) comments(r *http.Request) (any, error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	if q.Get("id") == "" {
		return nil, errBadRequest("缺少 id")
	}
	if replyID := strings.TrimSpace(q.Get("replyId")); replyID != "" {
		if replier, ok := a.(commentReplier); ok {
			return replier.CommentReplies(r.Context(), q.Get("id"), replyID, q.Get("cursor"))
		}
		return nil, ErrUnsupported("当前模式不支持展开二级回复")
	}
	return a.Comments(r.Context(), q.Get("id"), q.Get("cursor"))
}

func (c *Core) postComment(r *http.Request) (any, error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	var req CommentPostRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	req.ID, req.Text = strings.TrimSpace(req.ID), strings.TrimSpace(req.Text)
	if req.ID == "" {
		return nil, errBadRequest("缺少 id")
	}
	if req.Text == "" {
		return nil, errBadRequest("评论内容不能为空")
	}
	return a.PostComment(r.Context(), req)
}

func (c *Core) likeComment(r *http.Request) (any, error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	liker, ok := a.(commentLiker)
	if !ok {
		return nil, ErrUnsupported("当前模式不支持给评论点赞")
	}
	var req CommentLikeRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	req.ID, req.CommentID = strings.TrimSpace(req.ID), strings.TrimSpace(req.CommentID)
	if req.ID == "" || req.CommentID == "" {
		return nil, errBadRequest("缺少 id 或 commentId")
	}
	if err := liker.LikeComment(r.Context(), req); err != nil {
		return nil, err
	}
	return map[string]bool{"liked": req.Like}, nil
}

func (c *Core) emotes(r *http.Request) (any, error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	p, ok := a.(emoteProvider)
	if !ok {
		return nil, ErrUnsupported("当前模式没有表情面板")
	}
	pkgs, err := p.Emotes(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{"packages": pkgs}, nil
}

const searchTimeout = 12 * time.Second

func (c *Core) search(r *http.Request) (any, error) {
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	if text == "" {
		return nil, errBadRequest("缺少搜索词")
	}
	mode := q.Get("mode")
	targets := c.allModes()
	singleMode := false
	if mode != "" && mode != "all" {
		m, ok := c.parseMode(mode)
		if !ok {
			return nil, errNotFound("未知模式：" + mode)
		}
		targets = []Mode{m}
		singleMode = true
	}
	cursor := q.Get("cursor")
	filter, _ := url.ParseQuery(q.Get("filter"))
	if cursor == "" {
		c.env.hub.RecordSearch(text, c.searchSource(mode))
	}
	ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
	defer cancel()
	if singleMode {
		return map[string]any{"sections": c.searchModeMulti(ctx, targets[0], text, cursor, filter)}, nil
	}
	out := make([]SearchSection, len(targets))
	var wg sync.WaitGroup
	for i, m := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = c.searchMode(ctx, m, text, cursor, nil)
		}()
	}
	wg.Wait()
	return map[string]any{"sections": out}, nil
}

// searchSource is the hub's source for a search's mode; "all" keeps no
// mode, which the hub files under its first.
func (c *Core) searchSource(mode string) hub.Source {
	if m, ok := c.parseMode(mode); ok {
		return hubSource(m)
	}
	return ""
}

func (c *Core) searchModeMulti(ctx context.Context, m Mode, q, cursor string, filter url.Values) []SearchSection {
	label := c.modeMetaOf(m).Label
	c.profileMu.RLock()
	a, err := c.modeLocked(m)
	if err != nil {
		c.profileMu.RUnlock()
		return []SearchSection{{Source: m, Label: label, Items: []MediaCard{}, Error: err.Error()}}
	}
	ms, ok := a.(multiSearcher)
	if !ok {
		c.profileMu.RUnlock()
		return []SearchSection{c.searchMode(ctx, m, q, cursor, filter)}
	}
	type answer struct {
		sections []SearchSection
		err      error
	}
	got := make(chan answer, 1)
	go func() {
		defer c.profileMu.RUnlock() // Search can outlive the request timeout.
		secs, err := ms.SearchMulti(ctx, q, cursor)
		got <- answer{secs, err}
	}()
	select {
	case ans := <-got:
		if ans.err != nil {
			return []SearchSection{{Source: m, Label: label, Items: []MediaCard{}, Error: ans.err.Error(), ErrorCode: asError(ans.err).Code}}
		}
		if len(ans.sections) == 0 {
			return []SearchSection{{Source: m, Label: label, Items: []MediaCard{}}}
		}
		for i := range ans.sections {
			ans.sections[i].Source = m
			if ans.sections[i].Label == "" {
				ans.sections[i].Label = label
			}
			if ans.sections[i].Items == nil {
				ans.sections[i].Items = []MediaCard{}
			}
		}
		return ans.sections
	case <-ctx.Done(): // Douyin's searches take no context
		return []SearchSection{{Source: m, Label: label, Items: []MediaCard{}, Error: hub.ErrTimeout}}
	}
}

// filteredSearcher is an optional adapter capability for modes whose search
// takes filters: it offers them in SearchSection.Filters, and a search's
// filter query parameter, encoded as the feed's, picks among them.
type filteredSearcher interface {
	SearchFiltered(ctx context.Context, q, cursor string, filter url.Values) (SearchSection, error)
}

func (c *Core) searchMode(ctx context.Context, m Mode, q, cursor string, filter url.Values) SearchSection {
	sec := SearchSection{Source: m, Label: c.modeMetaOf(m).Label}
	c.profileMu.RLock()
	a, err := c.modeLocked(m)
	if err != nil {
		c.profileMu.RUnlock()
		sec.Error = err.Error()
		return sec
	}
	type answer struct {
		s   SearchSection
		err error
	}
	got := make(chan answer, 1)
	go func() {
		defer c.profileMu.RUnlock() // Search can outlive the request timeout.
		var s SearchSection
		var err error
		if fs, ok := a.(filteredSearcher); ok {
			s, err = fs.SearchFiltered(ctx, q, cursor, filter)
		} else {
			s, err = a.Search(ctx, q, cursor)
		}
		got <- answer{s, err}
	}()
	select {
	case ans := <-got:
		if ans.err != nil {
			sec.Error = ans.err.Error()
			sec.ErrorCode = asError(ans.err).Code
			return sec
		}
		sec.Items, sec.NextCursor = ans.s.Items, ans.s.NextCursor
		sec.LocalType3, sec.SkippedType3 = ans.s.LocalType3, ans.s.SkippedType3
		sec.Filters = ans.s.Filters
	case <-ctx.Done(): // Douyin's and TikTok's searches take no context
		sec.Error = hub.ErrTimeout
	}
	if sec.Items == nil {
		sec.Items = []MediaCard{}
	}
	return sec
}

func (c *Core) suggest(r *http.Request) (any, error) {
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	m, ok := c.parseMode(q.Get("mode"))
	if !ok {
		m = c.env.settings.Get().DefaultMode
	}
	out := map[string][]string{"suggestions": {}, "hot": {}, "recent": {}}
	for _, s := range c.env.hub.Searches(20) {
		out["recent"] = append(out["recent"], s.Text)
	}
	a, err := c.modeLocked(m)
	if err != nil {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if text != "" {
		if s, err := a.Suggest(ctx, text); err == nil && s != nil {
			out["suggestions"] = s
		}
	} else if h, err := a.Hot(ctx); err == nil && h != nil {
		out["hot"] = h
	}
	return out, nil
}

func (c *Core) forgetSearch(r *http.Request) (any, error) {
	c.env.hub.ForgetSearch(r.URL.Query().Get("q"))
	return map[string]bool{"ok": true}, nil
}

func (c *Core) play(r *http.Request) (any, error) {
	var req PlayRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	a, err := c.modeLocked(req.Source)
	if err != nil {
		return nil, err
	}
	scope := newScope(c.env)
	s, err := a.Play(r.Context(), scope, req)
	if err != nil {
		scope.release()
		return nil, err
	}
	if r.Context().Err() != nil {
		scope.release()
		return nil, r.Context().Err()
	}
	// Over the cap, ask again for the finest quality within it, before a byte
	// of the stream is read (#875). Should that fail, the first answer plays.
	if q := cappedQuality(s.Qualities, req.MaxHeight); q != "" && req.Quality == "" && !s.IsLive {
		capped := req
		capped.Quality = q
		next := newScope(c.env)
		if cs, err := a.Play(r.Context(), next, capped); err == nil && r.Context().Err() == nil {
			scope.release()
			scope, s = next, cs
		} else {
			next.release()
		}
	}
	if s.IsLive {
		scope.markLive()
	}
	s.SessionID, s.Source = scope.id, req.Source
	if s.ID == "" {
		s.ID = req.ID
	}
	if s.Headers == nil {
		s.Headers = map[string]string{}
	}
	c.addSession(scope, req.KeepLive)
	return s, nil
}

func (c *Core) closePlay(r *http.Request) (any, error) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		return nil, errBadRequest("缺少 session id")
	}
	c.closeSession(id)
	return map[string]bool{"ok": true}, nil
}

func (c *Core) sessionScope(id string) *PlayScope {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	c.mu.Lock()
	var found *PlayScope
	for _, s := range c.sessions {
		if s.id == id {
			found = s
			break
		}
	}
	c.mu.Unlock()
	if found == nil {
		return nil
	}
	found.mu.Lock()
	released := found.released
	found.mu.Unlock()
	if released {
		return nil
	}
	return found
}

func (c *Core) progress(r *http.Request) (any, error) {
	var p ProgressReport
	if err := decodeBody(r, &p); err != nil {
		return nil, err
	}
	if p.ID == "" {
		p.ID = p.Card.ID
	}
	if p.Source == "" {
		p.Source = p.Card.Source
	}
	if _, ok := c.parseMode(string(p.Source)); !ok || p.ID == "" {
		return nil, errBadRequest("缺少 source 或 id")
	}
	if c.env.hub.Paused() { // 无痕模式: neither the hub nor the site hears of the play (#1151)
		return map[string]bool{"ok": true}, nil
	}
	it := hub.Item{
		Source: hubSource(p.Source), ID: p.ID, Episode: p.EpisodeIndex + 1, Ref: p.Ref,
		Title: p.Card.Title, Author: p.Card.Author, UID: p.Card.AuthorID, Cover: rawCover(p.Card.Cover),
		Live: p.Card.IsLive, Duration: time.Duration(p.DurationSec) * time.Second,
		Progress: time.Duration(p.PositionSec) * time.Second, WatchedAt: time.Now(),
	}
	c.profileMu.RLock()
	var loadedAdapter adapter
	if l := c.lazyModeOf(p.Source); l != nil {
		loadedAdapter = l.loaded()
	}
	// A companion can record hub history without ever opening a player.
	// Don't fetch a catalog for those sessionless, episode-less entries.
	if p.Source == ModeHongguo && (p.SessionID != "" || p.EpisodeID != "" || loadedAdapter != nil) {
		h, err := c.hongguo()
		if err == nil {
			err = h.report(r.Context(), p, true)
		}
		if err != nil {
			c.profileMu.RUnlock()
			return nil, err
		}
		it.TotalEpisodes = p.Card.TotalEpisodes
		loadedAdapter = nil // Already recorded locally and queued for upload.
	}
	c.env.hub.Record(it)
	if loadedAdapter != nil {
		c.reportInOrder(loadedAdapter, p)
	} else {
		c.profileMu.RUnlock()
	}
	c.comp.historyChanged()
	return map[string]bool{"ok": true}, nil
}

// reportInOrder hands p to a in the background, after the mode's reports
// before it. It releases the profileMu read lock the caller holds. The 15 s
// count from now, so a stuck site holds the lock no longer than one report's.
func (c *Core) reportInOrder(a adapter, p ProgressReport) {
	done := make(chan struct{})
	c.reportMu.Lock()
	prev := c.reportTail[p.Source]
	if c.reportTail == nil {
		c.reportTail = map[Mode]<-chan struct{}{}
	}
	c.reportTail[p.Source] = done
	c.reportMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	go func() {
		defer c.profileMu.RUnlock()
		defer close(done)
		defer cancel()
		if prev != nil {
			<-prev
		}
		_ = a.Report(ctx, p)
	}()
}

// rawCover undoes ImageURL, so the hub keeps the site's own address.
func rawCover(u string) string {
	if !strings.Contains(u, "/api/v1/image?") {
		return u
	}
	pu, err := url.Parse(u)
	if err != nil {
		return u
	}
	return pu.Query().Get("url")
}

func (c *Core) interact(r *http.Request) (any, error) {
	var in Interaction
	if err := decodeBody(r, &in); err != nil {
		return nil, err
	}
	a, err := c.modeLocked(in.Source)
	if err != nil {
		return nil, err
	}
	return a.Interact(r.Context(), in)
}

func (c *Core) danmaku(r *http.Request) (any, error) {
	q := r.URL.Query()
	m, ok := c.parseMode(q.Get("source"))
	if !ok {
		return nil, errBadRequest("缺少 source")
	}
	a, err := c.modeLocked(m)
	if err != nil {
		return nil, err
	}
	ep, _ := strconv.Atoi(q.Get("ep"))
	seg, _ := strconv.Atoi(q.Get("seg"))
	items, err := a.Danmaku(r.Context(), q.Get("id"), ep, seg)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []DanmakuItem{}
	}
	return map[string]any{"items": items}, nil
}

// seekPreview answers a PlaySession's SeekPreviewEndpoint; Count 0 when the
// video has no frames.
func (c *Core) seekPreview(r *http.Request) (any, error) {
	q := r.URL.Query()
	m, ok := c.parseMode(q.Get("source"))
	if !ok {
		return nil, errBadRequest("缺少 source")
	}
	a, err := c.modeLocked(m)
	if err != nil {
		return nil, err
	}
	sp, ok := a.(seekPreviewer)
	if !ok {
		return nil, ErrUnsupported("这个平台没有进度预览")
	}
	ep, _ := strconv.Atoi(q.Get("ep"))
	p, err := sp.SeekPreview(r.Context(), q.Get("id"), ep)
	if err != nil {
		return nil, err
	}
	if p == nil {
		p = &SeekPreview{Sheets: []string{}}
	}
	return p, nil
}

func (c *Core) subtitle(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	c.env.mu.Lock()
	e, ok := c.env.subtitles[id]
	c.env.mu.Unlock()
	if !ok {
		writeError(w, errNotFound("字幕已失效"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	text, err := e.fetch(ctx)
	if err != nil {
		writeError(w, asError(err))
		return
	}
	ct := "text/vtt; charset=utf-8"
	if e.format == "srt" {
		ct = "application/x-subrip; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	_, _ = io.WriteString(w, text)
}

func (c *Core) liveDanmaku(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	m, ok := c.parseMode(q.Get("source"))
	if !ok {
		writeError(w, errBadRequest("缺少 source"))
		return
	}
	// Connecting may persist device credentials. Release the profile once
	// connected so an open live stream does not hold up companion sync.
	c.profileMu.RLock()
	connected := sync.OnceFunc(c.profileMu.RUnlock)
	defer connected()
	a, err := c.modeLocked(m)
	if err != nil {
		writeError(w, asError(err))
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ctx := conn.CloseRead(r.Context())
	err = a.LiveDanmaku(ctx, q.Get("roomId"), connected, func(it DanmakuItem) {
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = wsjson.Write(wctx, conn, it)
		cancel()
	})
	if err != nil && ctx.Err() == nil {
		conn.Close(websocket.StatusInternalError, truncate(err.Error(), 120))
		return
	}
	conn.Close(websocket.StatusNormalClosure, "")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// historyLimit is how many records GET /hub/history returns without a limit,
// as the phone's 观看记录 lists them (#1116).
const historyLimit = 500

// historyResponse is GET /hub/history: the newest records, of ?mode= alone
// when asked, and Modes, every platform that has a record, past the limit
// too, for 观看记录's filter (#1117).
type historyResponse struct {
	Items []MediaCard `json:"items"`
	Modes []Mode      `json:"modes"`
}

func (c *Core) history(r *http.Request) (any, error) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = historyLimit
	}
	items := c.mergedHistory(r.Context())
	modes := []Mode{}
	for _, it := range items {
		if m := Mode(it.Source); !slices.Contains(modes, m) {
			modes = append(modes, m)
		}
	}
	if src := r.URL.Query().Get("mode"); src != "" {
		m, ok := c.parseMode(src)
		if !ok {
			return nil, errNotFound("未知模式：" + src)
		}
		items = slices.DeleteFunc(items, func(it hub.Item) bool { return it.Source != hubSource(m) })
	}
	if len(items) > limit {
		items = items[:limit]
	}
	cards := make([]MediaCard, 0, len(items))
	for _, it := range items {
		cards = append(cards, c.itemCard(it))
	}
	return historyResponse{cards, modes}, nil
}

// mergedHistory is the hub's log with the sites' histories of the modes
// already built, as the desktop's hub page shows it, less what the TV
// deleted and desktop-only sources outside the TV's Mode set.
func (c *Core) mergedHistory(ctx context.Context) []hub.Item {
	all := c.allModes()
	var ps []hub.Provider
	for _, m := range all {
		if l := c.lazyModeOf(m); l != nil {
			if a := l.loaded(); a != nil {
				ps = append(ps, recentProvider{m: m, a: a})
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	server, _ := hub.RecentAll(ctx, ps)
	items := c.hidden.filter(c.env.hub.Visible(hub.Merge(c.env.hub.Recent(0), server)))
	return slices.DeleteFunc(items, func(it hub.Item) bool {
		m, ok := parseModeIn(string(it.Source), all)
		// The desktop's custom book sources (src:<source>:<book>) have no TV reader.
		return !ok || m == ModeFanqie && strings.HasPrefix(it.ID, "src:") || m == ModeLive && isDesktopLiveInput(it.ID)
	})
}

type recentProvider struct {
	m Mode
	a adapter
}

func (p recentProvider) Source() hub.Source                             { return hubSource(p.m) }
func (p recentProvider) Recent(ctx context.Context) ([]hub.Item, error) { return p.a.Recent(ctx) }
func (p recentProvider) Search(context.Context, string) ([]hub.Item, error) {
	return nil, nil
}

// itemCard is a hub item as a card.
func (c *Core) itemCard(it hub.Item) MediaCard {
	m := Mode(it.Source)
	meta := c.modeMetaOf(m)
	cover := c.env.ImageURL(m, it.Cover)
	if ticket, ok := strings.CutPrefix(strings.TrimSpace(it.Cover), comic.ImageScheme); ok && ticket != "" {
		q := url.Values{"ticket": {ticket}, "token": {c.env.token}}
		cover = c.env.apiBase + "/api/v1/modes/" + string(m) + "/comic/image?" + q.Encode()
	}
	card := MediaCard{
		Source: m, ID: it.ID, Title: it.Title, Author: it.Author, AuthorID: it.UID,
		Cover: cover, CoverFormat: "auto", Aspect: Aspect16x9,
		DurationSec: int(it.Duration.Seconds()), ProgressSec: int(it.Progress.Seconds()),
		Episode: it.Episode, TotalEpisodes: it.TotalEpisodes, Ref: it.Ref, IsLive: it.Live, IsVertical: meta.IsVertical,
		Subtitle: meta.Label, Extra: map[string]any{},
	}
	if meta.IsVertical {
		card.Aspect = Aspect9x16
	}
	if pm, ok := c.pluginManifest(m); ok && pm.HasCapability(plugin.CapComic) {
		card.Aspect = Aspect2x3
	}
	switch m {
	case ModeHongguo:
		card.CoverFormat, card.Aspect = "heic", Aspect3x4
	case ModeFanqie:
		card.Aspect = Aspect3x4
		if it.Episode > 0 {
			card.Subtitle = "读到第 " + strconv.Itoa(it.Episode) + " 章"
		}
	case ModeXimalaya:
		card.Aspect = Aspect3x4
		if it.Episode > 0 {
			card.Subtitle = "听到第 " + strconv.Itoa(it.Episode) + " 集"
		}
	default:
		if pm, ok := c.pluginManifest(m); ok {
			if pm.IsVertical {
				card.Aspect = Aspect9x16
			} else {
				card.Aspect = Aspect2x3
			}
			if it.Episode > 0 {
				card.Subtitle = "看到第 " + strconv.Itoa(it.Episode) + " 集"
			}
		}
	}
	if !it.WatchedAt.IsZero() {
		at := it.WatchedAt.UTC()
		card.WatchedAt = &at
	}
	return card
}

func (c *Core) deleteHistory(r *http.Request) (any, error) {
	q := r.URL.Query()
	src, id := q.Get("source"), q.Get("id")
	switch {
	case src == "" && id == "":
		c.env.hub.Clear("")
	case id == "":
		m, ok := c.parseMode(src)
		if !ok {
			return nil, errNotFound("未知模式：" + src)
		}
		c.env.hub.Clear(hubSource(m))
	default:
		c.hidden.hide(hub.Item{Source: hub.Source(src), ID: id}.Key())
		if m, ok := c.parseMode(src); ok {
			var a adapter
			if l := c.lazyModeOf(m); l != nil {
				a = l.loaded()
			}
			if a == nil && m == ModeHongguo {
				a, _ = c.modeLocked(m)
			}
			if hr, ok := a.(historyRemover); ok {
				_ = hr.RemoveHistory(id)
			}
		}
	}
	return map[string]bool{"ok": true}, nil
}

func (c *Core) authStatus(r *http.Request) (any, error) {
	all := c.allModes()
	states := make([]AuthState, len(all))
	ctx := r.Context()
	var wg sync.WaitGroup
	wg.Add(len(all))
	for i, m := range all {
		go func(i int, m Mode) {
			defer wg.Done()
			if a := c.signInMode(m); a != nil {
				states[i] = a.Auth(ctx)
			}
		}(i, m)
	}
	wg.Wait()
	out := make(map[Mode]AuthState, len(all))
	for i, m := range all {
		out[m] = states[i]
	}
	return map[string]any{"modes": out}, nil
}

func (c *Core) qrStart(r *http.Request) (any, error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	return a.QRStart(r.Context())
}

func (c *Core) qrPoll(r *http.Request) (any, error) {
	m, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	p, err := a.QRPoll(r.Context(), r.URL.Query().Get("sessionId"))
	if err == nil {
		if p.Status == QRConfirmed {
			c.env.events.Emit(EvAuthUpdated, map[string]any{"mode": m, "signedIn": true, "account": p.Account})
		} else if p.Status == QRFailed || p.Status == QRExpired {
			summary := string(m) + ": " + p.Message
			log.Printf("core: qr_fetch %s -> %s: %s", m, p.Status, sanitizeDiagText(p.Message))
			c.recordDiag("qr_fetch", http.StatusOK, string(p.Status), summary)
		}
	}
	return p, err
}

func (c *Core) authImport(r *http.Request) (any, error) {
	m, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return c.importAuth(r.Context(), m, a, raw)
}

func (c *Core) importAuth(ctx context.Context, m Mode, a adapter, raw []byte) (AuthState, error) {
	st, err := a.ImportAuth(ctx, raw)
	if err != nil {
		return st, err
	}
	c.env.events.Emit(EvAuthUpdated, map[string]any{"mode": m, "signedIn": st.SignedIn, "account": st.Account})
	return st, nil
}

func (c *Core) logout(r *http.Request) (any, error) {
	m, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	if err := a.Logout(r.Context()); err != nil {
		return nil, err
	}
	if _, ok := a.(accountSwitcher); ok { // another saved account may have taken over
		c.emitAuth(r.Context(), m, a)
	} else {
		c.env.events.Emit(EvAuthUpdated, map[string]any{"mode": m, "signedIn": false, "account": ""})
	}
	return map[string]bool{"ok": true}, nil
}

// verifier is a mode whose reads can be held back for a verification the
// app shows (Error.Verify); POST /auth/{mode}/verified says it passed.
type verifier interface {
	Verified(ctx context.Context) error
}

func (c *Core) verified(r *http.Request) (any, error) {
	_, a, err := c.pathMode(r)
	if err != nil {
		return nil, err
	}
	v, ok := a.(verifier)
	if !ok {
		return nil, ErrUnsupported("该平台没有可在本机完成的验证")
	}
	if err := v.Verified(r.Context()); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func (c *Core) emitAuth(ctx context.Context, m Mode, a adapter) {
	st := a.Auth(ctx)
	c.env.events.Emit(EvAuthUpdated, map[string]any{"mode": m, "signedIn": st.SignedIn, "account": st.Account})
}

func (c *Core) accountMode(r *http.Request) (Mode, adapter, accountSwitcher, error) {
	m, a, err := c.pathMode(r)
	if err != nil {
		return "", nil, nil, err
	}
	as, ok := a.(accountSwitcher)
	if !ok {
		return "", nil, nil, ErrUnsupported("该平台不支持多账号")
	}
	return m, a, as, nil
}

// accountsResponse is GET /auth/{mode}/accounts, and what switching or
// removing one leaves.
type accountsResponse struct {
	Accounts []SavedAccount `json:"accounts"`
}

func (c *Core) accounts(r *http.Request) (any, error) {
	_, _, as, err := c.accountMode(r)
	if err != nil {
		return nil, err
	}
	return accountsResponse{Accounts: as.Accounts(r.Context())}, nil
}

func (c *Core) switchAccount(r *http.Request) (any, error) {
	return c.changeAccount(r, accountSwitcher.SwitchAccount)
}

func (c *Core) removeAccount(r *http.Request) (any, error) {
	return c.changeAccount(r, accountSwitcher.RemoveAccount)
}

func (c *Core) changeAccount(r *http.Request, change func(accountSwitcher, context.Context, string) error) (any, error) {
	m, a, as, err := c.accountMode(r)
	if err != nil {
		return nil, err
	}
	before := a.Auth(r.Context())
	if err := change(as, r.Context(), r.PathValue("id")); err != nil {
		return nil, err
	}
	if a.Auth(r.Context()) != before { // removing a saved account that is not in use changes nothing
		c.emitAuth(r.Context(), m, a)
	}
	return accountsResponse{Accounts: as.Accounts(r.Context())}, nil
}

// The category catalog includes hidden tabs so the client can show them again.
// Keep it out of Settings so a PUT cannot replace or persist the catalog.
type settingsResponse struct {
	Settings
	DouyinPickTabs []FilterOption `json:"douyinPickTabs"`
}

func (c *Core) getSettings(*http.Request) (any, error) {
	return settingsResponse{c.env.settings.Get(), dyPicksFilter(dy.Tabs).Options}, nil
}

func (c *Core) putSettings(r *http.Request) (any, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	s, err := c.applySettings(raw)
	return settingsResponse{s, dyPicksFilter(dy.Tabs).Options}, err
}

// applySettings patches the settings and hands a changed proxy to the
// modes already built.
func (c *Core) applySettings(patch []byte) (Settings, error) {
	var probe struct {
		ProxyURL *string `json:"proxyUrl"`
	}
	_ = json.Unmarshal(patch, &probe)
	if probe.ProxyURL != nil {
		if _, err := netproxy.Parse(*probe.ProxyURL); err != nil {
			return Settings{}, errBadRequest(err.Error())
		}
	}
	old, cur, err := c.env.settings.Patch(patch)
	if err != nil {
		return cur, err
	}
	c.env.hub.SetPaused(cur.Incognito)
	if old.ProxyURL != cur.ProxyURL {
		c.syncWebProxy(cur.ProxyURL, true, true)
		if c.plugins != nil {
			_ = c.plugins.SetProxy(cur.ProxyURL)
		}
		for _, l := range c.snapshotLazyModes() {
			if a := l.loaded(); a != nil {
				if _, isPlugin := a.(*pluginMode); !isPlugin {
					_ = a.SetProxy(cur.ProxyURL)
				}
			}
		}
	}
	if old.TVBoxLocalT3 != cur.TVBoxLocalT3 {
		if l := c.lazyModeOf(ModeTVBox); l != nil {
			if tv, ok := l.loaded().(*tvboxMode); ok {
				tv.applyLocalT3()
			}
		}
	}
	if old.ProxyURL != cur.ProxyURL || old.TVBoxUseProxy != cur.TVBoxUseProxy {
		if l := c.lazyModeOf(ModeTVBox); l != nil {
			if tv, ok := l.loaded().(*tvboxMode); ok {
				_ = tv.applyProxySettings(cur)
				if old.TVBoxUseProxy != cur.TVBoxUseProxy {
					tv.Trim()
				}
			}
		}
	}
	return cur, nil
}

func (c *Core) nativeProxy(r *http.Request) (any, error) {
	var body struct {
		ProxyURL string `json:"proxyUrl"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	if err := netproxy.SetRuntimeSystemProxy(body.ProxyURL); err != nil {
		return nil, errBadRequest(err.Error())
	}
	return map[string]bool{"ok": true}, nil
}
