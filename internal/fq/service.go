// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxCacheLimitMB        = math.MaxInt64 >> 20
	defaultNovelCategoryID = "1"
	audioToneCacheTTL      = 15 * time.Minute
	audioToneCacheMax      = 64
)

type cachedAudioToneInfo struct {
	info      *AudioToneInfo
	fetchedAt time.Time
}

// ResolveDefaultCategoryTab picks the tab option matching defaultTab by value
// first (openhongguo returns tab values like 8), falling back to slice index.
func ResolveDefaultCategoryTab(tabs []FilterOption, defaultTab int) string {
	if len(tabs) == 0 {
		return ""
	}
	want := strconv.Itoa(defaultTab)
	for _, t := range tabs {
		if t.Value == want {
			return t.Value
		}
	}
	if defaultTab >= 0 && defaultTab < len(tabs) {
		return tabs[defaultTab].Value
	}
	return tabs[0].Value
}

func cacheLimitMBToBytes(mb int) (int64, error) {
	if mb < 0 || int64(mb) > maxCacheLimitMB {
		return 0, fmt.Errorf("fq: invalid cache limit %d", mb)
	}
	return int64(mb) << 20, nil
}

// Service is the concurrency-safe facade exposing all Fanqie novel backend
// capabilities (discovery, search, SSR reading, PUA font fallback, shelf/bookmarks,
// bounded disk cache, web session auth, external sidecar, and custom book sources).
type Service struct {
	httpClient     *http.Client
	limiter        *HostLimiter
	web            *webClient
	ohg            *OHGCatalog
	app            *appClient
	commentApp     *appClient
	commentOrigin  string
	store          *Store
	cache          *DiskCache
	scoreCache     *bookScoreCache
	appScoreEnrich bool
	auth           *AuthManager
	sourceStore    *SourceStore
	sourceClient   *SourceClient
	now            func() time.Time

	externalMu sync.RWMutex
	external   map[string]ExternalSource

	commentMu              sync.Mutex
	commentFallbackProfile *appProfile

	sidecarMu sync.RWMutex
	sidecar   *SidecarClient

	progressMu            sync.Mutex
	progressCooldownUntil time.Time
	progressUploadWG      sync.WaitGroup

	audioToneMu    sync.Mutex
	audioToneCache map[string]cachedAudioToneInfo
}

// NewService creates a Service from cfg. Call DefaultConfig(dir) to start with
// the recommended 100 MiB disk cache and 1.5 QPS rate limit.
func NewService(cfg Config) (*Service, error) {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	ua := strings.TrimSpace(cfg.UserAgent)
	if ua == "" {
		ua = defaultUserAgent
	}
	limiter := NewHostLimiter(cfg.QPS, cfg.Burst)
	customHC := cfg.HTTPClient != nil
	hc := cfg.HTTPClient
	if hc == nil {
		hc = NewHTTPClient(cfg.ProxyFunc, 30*time.Second)
	}

	store, err := NewStore(cfg.Dir, now)
	if err != nil {
		return nil, err
	}
	limitBytes, err := cacheLimitMBToBytes(cfg.CacheLimitMB)
	if err != nil {
		if cfg.CacheLimitMB < 0 {
			limitBytes = 0
		} else {
			return nil, err
		}
	}
	cache, err := NewDiskCache(cfg.Dir, limitBytes, cfg.DirectoryTTL, now)
	if err != nil {
		return nil, err
	}
	auth, err := NewAuthManager(cfg.Secrets, hc, limiter, cfg.WebBaseURL, ua, now)
	if err != nil {
		return nil, err
	}
	sidecar, err := NewSidecarClient(cfg.Sidecar, now)
	if err != nil {
		return nil, err
	}
	sourceStore, err := NewSourceStore(cfg.Dir)
	if err != nil {
		return nil, err
	}
	var profilePath string
	if cfg.Dir != "" {
		profilePath = filepath.Join(cfg.Dir, "fanqie-app-device.json")
	}
	commentOrigin := strings.TrimSuffix(strings.TrimSpace(cfg.CommentAPIOrigin), "/")
	if commentOrigin == "" {
		commentOrigin = strings.TrimSuffix(strings.TrimSpace(cfg.AppAPIOrigin), "/")
	}
	if commentOrigin == "" {
		commentOrigin = defaultCommentAPIOrigin
	}
	commentApp := newAppClient(appClientOptions{
		APIOrigin:      cfg.AppAPIOrigin,
		RegisterOrigin: cfg.AppRegisterOrigin,
		ProfilePath:    profilePath,
		Limiter:        limiter,
		HTTPClient:     hc,
		Now:            now,
	})
	var app *appClient
	if !cfg.DisableAppChannel {
		app = commentApp
	}

	var ohg *OHGCatalog
	if !cfg.DisableOHG {
		ohg, err = NewOHGCatalog(OHGOptions{
			Dir:                cfg.Dir,
			Transport:          cfg.OHGTransport,
			APIOrigin:          cfg.OHGAPIOrigin,
			RegisterOrigin:     cfg.OHGRegisterOrigin,
			DistributionOrigin: cfg.OHGDistributionOrigin,
			ProxyFunc:          cfg.ProxyFunc,
			Limiter:            limiter,
		})
		if err != nil {
			return nil, err
		}
	}

	appScoreEnrich := app != nil && (strings.TrimSpace(cfg.AppAPIOrigin) != "" ||
		(strings.TrimSpace(cfg.WebBaseURL) == "" &&
			strings.TrimSpace(cfg.SearchBaseURL) == "" &&
			cfg.OHGTransport == nil &&
			strings.TrimSpace(cfg.OHGAPIOrigin) == ""))

	return &Service{
		httpClient:     hc,
		limiter:        limiter,
		web:            newWebClient(cfg.WebBaseURL, cfg.SearchBaseURL, hc, customHC, limiter, auth, ua, now),
		ohg:            ohg,
		app:            app,
		commentApp:     commentApp,
		commentOrigin:  commentOrigin,
		store:          store,
		cache:          cache,
		scoreCache:     newBookScoreCache(cfg.Dir, now),
		appScoreEnrich: appScoreEnrich,
		auth:           auth,
		sourceStore:    sourceStore,
		sourceClient:   NewSourceClient(limiter, ua, now),
		now:            now,
		sidecar:        sidecar,
		audioToneCache: make(map[string]cachedAudioToneInfo),
	}, nil
}

// Close waits briefly for in-flight cloud progress uploads and releases idle
// connections held by underlying HTTP transports.
// RecoveredFiles lists where NewService moved local state files it found
// corrupt (#1138): the shelf or the book sources start empty instead.
func (s *Service) RecoveredFiles() []string {
	var out []string
	for _, p := range []string{s.store.recovered, s.sourceStore.recovered} {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (s *Service) Close() error {
	s.waitProgressUploads(1500 * time.Millisecond)
	if s.httpClient != nil {
		s.httpClient.CloseIdleConnections()
	}
	if s.web != nil {
		s.web.closeIdleConnections()
	}
	if s.ohg != nil {
		s.ohg.closeIdleConnections()
	}
	if s.sourceClient != nil {
		s.sourceClient.CloseIdleConnections()
	}
	if sc := s.getSidecar(); sc != nil {
		sc.CloseIdleConnections()
	}
	return nil
}

func (s *Service) waitProgressUploads(timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		s.progressUploadWG.Wait()
		close(done)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}

func (s *Service) getSidecar() *SidecarClient {
	s.sidecarMu.RLock()
	defer s.sidecarMu.RUnlock()
	return s.sidecar
}

// MediaClient returns the configured HTTP client (including proxy settings)
// for downloading Fanqie media streams such as official AI reading audio.
func (s *Service) MediaClient() *http.Client {
	return s.httpClient
}

// --- Official Fanqie AI Reading Audio ---

func (s *Service) getCachedAudioToneInfo(bookID string) (*AudioToneInfo, bool) {
	nowFn := s.now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()

	s.audioToneMu.Lock()
	defer s.audioToneMu.Unlock()
	entry, ok := s.audioToneCache[bookID]
	if !ok || entry.info == nil {
		return nil, false
	}
	if now.Sub(entry.fetchedAt) >= audioToneCacheTTL {
		delete(s.audioToneCache, bookID)
		return nil, false
	}
	return entry.info.clone(), true
}

func (s *Service) putCachedAudioToneInfo(bookID string, info *AudioToneInfo) {
	if bookID == "" || info == nil {
		return
	}
	nowFn := s.now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()

	s.audioToneMu.Lock()
	defer s.audioToneMu.Unlock()
	if s.audioToneCache == nil {
		s.audioToneCache = make(map[string]cachedAudioToneInfo)
	}
	if _, exists := s.audioToneCache[bookID]; !exists && len(s.audioToneCache) >= audioToneCacheMax {
		for k, entry := range s.audioToneCache {
			if now.Sub(entry.fetchedAt) >= audioToneCacheTTL {
				delete(s.audioToneCache, k)
			}
		}
		if len(s.audioToneCache) >= audioToneCacheMax {
			var oldestKey string
			var oldestAt time.Time
			first := true
			for k, entry := range s.audioToneCache {
				if first || entry.fetchedAt.Before(oldestAt) || (entry.fetchedAt.Equal(oldestAt) && k < oldestKey) {
					oldestKey = k
					oldestAt = entry.fetchedAt
					first = false
				}
			}
			if !first {
				delete(s.audioToneCache, oldestKey)
			}
		}
	}
	s.audioToneCache[bookID] = cachedAudioToneInfo{
		info:      info.clone(),
		fetchedAt: now,
	}
}

// AudioToneInfo returns the book-level AI reading tone panel, serving from an
// in-memory 15-minute cache when fresh.
func (s *Service) AudioToneInfo(ctx context.Context, bookID string) (*AudioToneInfo, error) {
	bookID = strings.TrimSpace(bookID)
	if err := ValidateStrictID(bookID); err != nil {
		return nil, err
	}
	if s.app == nil {
		return nil, ErrUnavailable
	}
	if cached, ok := s.getCachedAudioToneInfo(bookID); ok {
		return cached, nil
	}
	info, err := s.app.AudioToneInfo(ctx, bookID)
	if err != nil {
		return nil, err
	}
	s.putCachedAudioToneInfo(bookID, info)
	return info.clone(), nil
}

// AudioPlayInfo resolves one chapter's official AI reading stream and
// unwrapped decryption key. When the requested tone is unavailable for the
// book (code 101019), it refreshes the book's tone catalog and retries once
// with the best available fallback tone.
func (s *Service) AudioPlayInfo(ctx context.Context, bookID, itemID string, toneID int64) (*AudioPlayInfo, error) {
	bookID = strings.TrimSpace(bookID)
	itemID = strings.TrimSpace(itemID)
	if err := ValidateStrictID(bookID); err != nil {
		return nil, err
	}
	if err := ValidateStrictID(itemID); err != nil {
		return nil, err
	}
	if s.app == nil {
		return nil, ErrUnavailable
	}

	requestedTone := toneID
	targetTone := toneID
	if targetTone <= 0 {
		targetTone = DefaultAudioToneID
	}
	var knownTones []AudioTone
	if cached, ok := s.getCachedAudioToneInfo(bookID); ok && len(cached.TTSTones) > 0 {
		knownTones = cached.TTSTones
		if resolved, ok := ResolveAudioTone(cached.TTSTones, requestedTone); ok {
			targetTone = resolved.ID
		}
	}

	usedTone := targetTone
	items, err := s.app.AudioPlayInfo(ctx, bookID, []string{itemID}, usedTone, "play")
	if errors.Is(err, ErrToneNotFound) {
		freshInfo, terr := s.app.AudioToneInfo(ctx, bookID)
		if terr == nil && freshInfo != nil {
			s.putCachedAudioToneInfo(bookID, freshInfo)
			knownTones = freshInfo.TTSTones
			if resolved, ok := ResolveAudioTone(freshInfo.TTSTones, requestedTone); ok && resolved.ID != targetTone {
				usedTone = resolved.ID
				items, err = s.app.AudioPlayInfo(ctx, bookID, []string{itemID}, usedTone, "play")
			}
		}
	}
	if errors.Is(err, ErrToneNotFound) {
		// The book lists the tone but this chapter was never rendered in it,
		// as with 成熟大叔音 past a book's first chapters.
		err = fmt.Errorf("%w: %w", ErrNoChapterAudio, err)
	}
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}

	item := items[0]
	item.ToneID = usedTone
	item.ToneTitle = AudioToneLabel(knownTones, usedTone)
	return &item, nil
}

// AudioTimePoints fetches paragraph-to-audio alignment timestamps for one
// chapter.
func (s *Service) AudioTimePoints(ctx context.Context, bookID, itemID string, toneID int64) (*AudioTimePointSet, error) {
	bookID = strings.TrimSpace(bookID)
	itemID = strings.TrimSpace(itemID)
	if err := ValidateStrictID(bookID); err != nil {
		return nil, err
	}
	if err := ValidateStrictID(itemID); err != nil {
		return nil, err
	}
	if s.app == nil {
		return nil, ErrUnavailable
	}
	if toneID <= 0 {
		toneID = DefaultAudioToneID
	}
	return s.app.AudioTimePoints(ctx, bookID, itemID, toneID)
}

// StreamTTSItem requests one page of Fanqie's official streaming TTS synthesis
// (/reading/media/streamtts/item/) with the signed-in session cookies, or
// anonymously when signed out: Fanqie serves a signed-out reader a tone only
// for chapters without prebuilt audio, and answers 102049 for the rest, which
// comes back as ErrAuthRequired. On an initial request (empty TaskID), when
// the requested tone is unavailable for the book (code 101019), it refreshes
// the book's tone catalog and retries once with the best available fallback
// tone.
func (s *Service) StreamTTSItem(ctx context.Context, req StreamTTSRequest) (*StreamTTSResponse, error) {
	req.BookID = strings.TrimSpace(req.BookID)
	req.ItemID = strings.TrimSpace(req.ItemID)
	req.TaskID = strings.TrimSpace(req.TaskID)
	if err := ValidateStrictID(req.BookID); err != nil {
		return nil, err
	}
	if err := ValidateStrictID(req.ItemID); err != nil {
		return nil, err
	}
	if s.app == nil {
		return nil, ErrUnavailable
	}
	cookieHeader, _, signedIn := s.auth.activeSession()
	var userID string
	if signedIn {
		userID = strings.TrimSpace(s.auth.Status().UserID)
	}

	requestedTone := req.ToneID
	targetTone := req.ToneID
	if targetTone <= 0 {
		targetTone = DefaultAudioToneID
	}
	var knownTones []AudioTone
	if cached, ok := s.getCachedAudioToneInfo(req.BookID); ok && len(cached.TTSTones) > 0 {
		knownTones = cached.TTSTones
		if req.TaskID == "" {
			if resolved, ok := ResolveAudioTone(cached.TTSTones, requestedTone); ok {
				targetTone = resolved.ID
			}
		}
	}

	usedTone := targetTone
	reqCopy := req
	reqCopy.ToneID = usedTone
	resp, err := s.app.StreamTTSItem(ctx, reqCopy, cookieHeader, userID)
	if errors.Is(err, ErrToneNotFound) && req.TaskID == "" {
		freshInfo, terr := s.app.AudioToneInfo(ctx, req.BookID)
		if terr == nil && freshInfo != nil {
			s.putCachedAudioToneInfo(req.BookID, freshInfo)
			knownTones = freshInfo.TTSTones
			if resolved, ok := ResolveAudioTone(freshInfo.TTSTones, requestedTone); ok && resolved.ID != targetTone {
				usedTone = resolved.ID
				reqCopy.ToneID = usedTone
				resp, err = s.app.StreamTTSItem(ctx, reqCopy, cookieHeader, userID)
			}
		}
	}
	if !signedIn && errors.Is(err, ErrStreamTTSAccountGate) {
		return nil, fmt.Errorf("%w: %w", ErrAuthRequired, err)
	}
	if err != nil {
		return nil, err
	}

	toneTitle := AudioToneLabel(knownTones, usedTone)
	resp.ToneID = usedTone
	resp.ToneTitle = toneTitle
	if resp.OffAudio != nil {
		resp.OffAudio.ToneID = usedTone
		resp.OffAudio.ToneTitle = toneTitle
	}
	return resp, nil
}

// --- Discovery, Search, Ranks & Categories ---

// Search queries novel.snssdk.com (novels and publications) and falls back to
// the anonymous app book search when web search fails or returns empty, then
// to openhongguo's "小说" search tab if both fail.
func (s *Service) Search(ctx context.Context, query string, offset, count int) (*SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return &SearchResult{SourceName: SourceWeb}, nil
	}
	res, err := s.web.Search(ctx, query, offset, count)
	if err == nil && len(res.Items) > 0 {
		s.enrichSummaries(ctx, res.Items)
		return res, nil
	}
	if s.app != nil && ctx.Err() == nil {
		if afb, aerr := s.app.Search(ctx, query, offset, count); aerr == nil && (err != nil || len(afb.Items) > 0) {
			s.enrichSummaries(ctx, afb.Items)
			return afb, nil
		}
	}
	if err == nil {
		return res, nil
	}
	if s.ohg != nil && ctx.Err() == nil {
		cursor := ""
		if offset > 0 {
			cursor = strconv.Itoa(offset)
		}
		if fb, ferr := s.ohg.Search(ctx, query, cursor, count); ferr == nil {
			s.enrichSummaries(ctx, fb.Items)
			return fb, nil
		}
	}
	return nil, err
}

// SearchSource routes a search query to the built-in Fanqie source (when sourceID
// is "" or "fanqie") or to an enabled custom declarative BookSource.
func (s *Service) SearchSource(ctx context.Context, sourceID, query string, page int) (*SearchResult, error) {
	if isBuiltinSource(sourceID) {
		if page <= 0 {
			page = 1
		}
		const pageSize = 20
		return s.Search(ctx, query, (page-1)*pageSize, pageSize)
	}
	src, ok := s.sourceStore.Get(sourceID)
	if !ok {
		return nil, ErrNotFound
	}
	return s.sourceClient.Search(ctx, src, query, page)
}

// Discover fetches recommended novels from openhongguo's "小说" channel, falling
// back to Fanqie's web recommend list if openhongguo is unavailable or errors.
func (s *Service) Discover(ctx context.Context, cursor string) (*SearchResult, error) {
	var ohgErr error
	if s.ohg != nil {
		res, err := s.ohg.Discover(ctx, cursor)
		if err == nil {
			s.enrichSummaries(ctx, res.Items)
			return res, nil
		}
		ohgErr = err
	}
	offset := 0
	if cursor != "" {
		if v, err := strconv.Atoi(cursor); err == nil && v >= 0 {
			offset = v
		}
	}
	board, err := s.web.RecommendList(ctx, 20, offset)
	if err != nil {
		if ohgErr != nil {
			return nil, ohgErr
		}
		return nil, err
	}
	s.enrichSummaries(ctx, board.Items)
	return &SearchResult{
		Items:      board.Items,
		Offset:     board.NextOffset,
		Cursor:     strconv.Itoa(board.NextOffset),
		HasMore:    board.HasMore,
		SourceName: board.SourceName,
	}, nil
}

// Ranks fetches Fanqie's /rank boards (decoding PUA titles/authors) and falls back
// to openhongguo's RankGroups when /rank fails.
func (s *Service) Ranks(ctx context.Context) (*RanksResult, error) {
	res, err := s.web.Ranks(ctx)
	if err == nil {
		s.enrichRankBoards(ctx, res.Boards)
		return res, nil
	}
	if s.ohg != nil && ctx.Err() == nil {
		cats, cerr := s.ohg.RankGroups(ctx)
		if cerr == nil {
			out := &RanksResult{Categories: cats, SourceName: SourceOHG}
			if len(cats) > 0 && cats[0].ID != "" {
				if board, berr := s.ohg.RankRows(ctx, cats[0].ID, 0); berr == nil {
					s.enrichSummaries(ctx, board.Items)
					out.Boards = append(out.Boards, *board)
				}
			}
			return out, nil
		}
	}
	return nil, err
}

// RecommendList queries Fanqie's /api/rank/recommend/list endpoint.
func (s *Service) RecommendList(ctx context.Context, limit, offset int) (*RankBoard, error) {
	board, err := s.web.RecommendList(ctx, limit, offset)
	if err != nil {
		return nil, err
	}
	s.enrichSummaries(ctx, board.Items)
	return board, nil
}

// TopBookList queries Fanqie's /api/author/misc/top_book_list/v1/ endpoint.
func (s *Service) TopBookList(ctx context.Context, limit, offset int) (*RankBoard, error) {
	board, err := s.web.TopBookList(ctx, limit, offset)
	if err != nil {
		return nil, err
	}
	s.enrichSummaries(ctx, board.Items)
	return board, nil
}

// PublicationList queries Fanqie's /api/node/publication/list endpoint.
func (s *Service) PublicationList(ctx context.Context, pageIndex, pageCount int) (*RankBoard, error) {
	board, err := s.web.PublicationList(ctx, pageIndex, pageCount)
	if err != nil {
		return nil, err
	}
	s.enrichSummaries(ctx, board.Items)
	return board, nil
}

// RankGroups returns ranking channels from openhongguo.
func (s *Service) RankGroups(ctx context.Context) ([]RankCategory, error) {
	if s.ohg == nil {
		return nil, ErrUnavailable
	}
	return s.ohg.RankGroups(ctx)
}

// RankRows fetches one openhongguo ranking channel page.
func (s *Service) RankRows(ctx context.Context, cellID string, offset int) (*RankBoard, error) {
	if s.ohg == nil {
		return nil, ErrUnavailable
	}
	board, err := s.ohg.RankRows(ctx, cellID, offset)
	if err != nil {
		return nil, err
	}
	s.enrichSummaries(ctx, board.Items)
	return board, nil
}

// CategoryList queries Fanqie's top-level novel categories (/api/author/book/category_list/v0/).
func (s *Service) CategoryList(ctx context.Context, gender string) ([]FilterOption, error) {
	return s.web.CategoryList(ctx, gender)
}

// Categories fetches novel category tabs and default landing rows via openhongguo.
// An empty categoryID defaults to defaultNovelCategoryID ("1", 都市).
func (s *Service) Categories(ctx context.Context, categoryID string) (*CategoryPage, error) {
	if s.ohg == nil {
		return nil, ErrUnavailable
	}
	categoryID = strings.TrimSpace(categoryID)
	if categoryID == "" {
		categoryID = defaultNovelCategoryID
	}
	front, err := s.ohg.Categories(ctx, categoryID)
	if err != nil {
		return nil, err
	}
	if front.CategoryID == "" {
		front.CategoryID = categoryID
	}
	if len(front.Items) == 0 && len(front.Filters) == 0 {
		tab := ResolveDefaultCategoryTab(front.Tabs, front.DefaultTab)
		landing, lerr := s.ohg.CategoryLanding(ctx, categoryID, tab, nil, "")
		if lerr != nil {
			return nil, lerr
		}
		landing.Tabs = front.Tabs
		landing.DefaultTab = front.DefaultTab
		if landing.CategoryID == "" {
			landing.CategoryID = categoryID
		}
		s.enrichSummaries(ctx, landing.Items)
		return landing, nil
	}
	s.enrichSummaries(ctx, front.Items)
	return front, nil
}

// CategoryLanding queries a filtered novel category page via openhongguo.
func (s *Service) CategoryLanding(ctx context.Context, categoryID, tab string, filters map[string]string, cursor string) (*CategoryPage, error) {
	if s.ohg == nil {
		return nil, ErrUnavailable
	}
	categoryID = strings.TrimSpace(categoryID)
	if categoryID == "" {
		categoryID = defaultNovelCategoryID
	}
	pg, err := s.ohg.CategoryLanding(ctx, categoryID, tab, filters, cursor)
	if err != nil {
		return nil, err
	}
	s.enrichSummaries(ctx, pg.Items)
	return pg, nil
}

// --- Book Detail, Directory, Reading & Font Fallback ---

// BookDetail fetches book metadata from Fanqie SSR (falling back to the
// anonymous app directory metadata when SSR fails or returns an empty title)
// or from a custom source.
func (s *Service) BookDetail(ctx context.Context, sourceID, bookID string) (*BookDetail, error) {
	if isBuiltinSource(sourceID) {
		detail, err := s.web.BookDetail(ctx, bookID)
		if err == nil && detail != nil && strings.TrimSpace(detail.Title) != "" {
			s.enrichBookDetail(ctx, detail)
			return detail, nil
		}
		if !errors.Is(err, ErrInvalidID) && s.app != nil && ctx.Err() == nil {
			if ad, aerr := s.app.BookDetail(ctx, bookID); aerr == nil {
				s.enrichBookDetail(ctx, ad)
				return ad, nil
			}
		}
		if err == nil {
			s.enrichBookDetail(ctx, detail)
			return detail, nil
		}
		return nil, err
	}
	if ext, ok := s.externalSource(sourceID); ok {
		return ext.BookDetail(ctx, bookID)
	}
	src, ok := s.sourceStore.Get(sourceID)
	if !ok {
		return nil, ErrNotFound
	}
	return s.sourceClient.BookDetail(ctx, src, bookID)
}

// Directory returns a book's chapter list, serving from the 24h TTL disk cache
// unless refresh is true.
func (s *Service) Directory(ctx context.Context, sourceID, bookID string, refresh bool) (*Directory, error) {
	srcID := normalizeSourceID(sourceID)
	if !refresh {
		if cached, ok, err := s.cache.GetDirectory(srcID, bookID); err != nil {
			return nil, err
		} else if ok {
			// Pre-app-channel web snapshots mark free chapters locked behind the
			// QR wall; refetch them once instead of waiting out the TTL.
			if !(srcID == BuiltinSourceID && s.app != nil && cached.SourceName == SourceWeb) {
				return cached, nil
			}
		}
	}
	var (
		dir *Directory
		err error
	)
	if srcID == BuiltinSourceID {
		// The web TOC marks free chapters locked behind the app QR wall, which
		// poisons prefetch decisions in the reader; the app directory reflects
		// the anonymous reading truth.
		if s.app != nil {
			if adir, aerr := s.app.Directory(ctx, bookID); aerr == nil {
				dir = adir
			}
		}
		if dir == nil {
			dir, err = s.web.Directory(ctx, bookID)
		}
	} else if ext, ok := s.externalSource(srcID); ok {
		dir, err = ext.Directory(ctx, bookID)
	} else {
		src, ok := s.sourceStore.Get(srcID)
		if !ok {
			return nil, ErrNotFound
		}
		dir, err = s.sourceClient.Directory(ctx, src, bookID)
	}
	if err != nil {
		return nil, err
	}
	_ = s.cache.PutDirectory(srcID, bookID, dir)
	if srcID == BuiltinSourceID && dir != nil && len(dir.Chapters) > 0 {
		s.store.HydrateProgressFromDirectory(bookID, dir)
	}
	return dir, nil
}

// StaleDirectory returns a disk-cached Directory regardless of TTL so callers
// can fall back to the last known TOC when a live refresh fails offline.
func (s *Service) StaleDirectory(sourceID, bookID string) (*Directory, bool) {
	if s == nil || s.cache == nil {
		return nil, false
	}
	dir, ok, err := s.cache.GetStaleDirectory(normalizeSourceID(sourceID), bookID)
	if err != nil || !ok || dir == nil || len(dir.Chapters) == 0 {
		return nil, false
	}
	return dir, true
}

// Chapter retrieves sanitized chapter paragraphs using the chain:
// disk cache -> (if built-in & sidecar enabled) sidecar -> anonymous app
// channel -> Web SSR fallback. Locked previews are not written to disk cache
// so signing in or enabling a sidecar takes effect immediately.
func (s *Service) Chapter(ctx context.Context, sourceID, bookID, itemID string, refresh bool) (*ChapterContent, error) {
	srcID := normalizeSourceID(sourceID)
	if srcID == BuiltinSourceID {
		if err := ValidateStrictID(itemID); err != nil {
			return nil, err
		}
		if bookID != "" {
			if err := ValidateStrictID(bookID); err != nil {
				return nil, err
			}
		}
	}

	if !refresh && bookID != "" {
		if cached, ok, err := s.cache.GetChapter(srcID, bookID, itemID); err != nil {
			return nil, err
		} else if ok && ((cached.SourceName != SourceApp && cached.SourceName != SourceWeb) || cached.Format >= chapterPicturesFormat) {
			return cached, nil
		}
	}

	var (
		ch  *ChapterContent
		err error
	)
	if srcID == BuiltinSourceID {
		if sc := s.getSidecar(); sc != nil && sc.Enabled() {
			if sch, serr := sc.FetchChapter(ctx, bookID, itemID); serr == nil && sch != nil {
				ch = sch
			}
		}
		if ch == nil {
			ch, err = s.chapterBuiltin(ctx, bookID, itemID)
		}
	} else if ext, ok := s.externalSource(srcID); ok {
		ch, err = ext.Chapter(ctx, bookID, itemID)
	} else {
		src, ok := s.sourceStore.Get(srcID)
		if !ok {
			return nil, ErrNotFound
		}
		ch, err = s.sourceClient.Chapter(ctx, src, bookID, itemID)
	}
	if err != nil {
		return nil, err
	}

	cacheBookID := firstNonEmpty(bookID, ch.BookID)
	if cacheBookID != "" && !ch.Locked && len(ch.Paragraphs) > 0 {
		_ = s.cache.PutChapter(srcID, cacheBookID, itemID, ch)
	}
	return ch, nil
}

// chapterBuiltin reads a built-in chapter. The anonymous app channel is tried
// first because the web pages lock free chapters behind an app-QR wall; the
// web channel (with the user's login cookies) is the fallback for failures and
// for paid chapters the anonymous device cannot read.
func (s *Service) chapterBuiltin(ctx context.Context, bookID, itemID string) (*ChapterContent, error) {
	if s.app == nil {
		return s.web.Chapter(ctx, bookID, itemID)
	}
	ch, appErr := s.app.Chapter(ctx, bookID, itemID)
	if appErr == nil && !ch.Locked {
		return ch, nil
	}
	webCh, webErr := s.web.Chapter(ctx, bookID, itemID)
	if webErr == nil {
		return webCh, nil
	}
	if appErr != nil {
		return nil, errors.Join(appErr, webErr)
	}
	// app 读出但锁定、web 失败：把 app 的试读/锁定结果给上层展示。
	return ch, nil
}

// FetchFontTTF returns unpacked SFNT (TTF/OTF) bytes for an unmapped font,
// checking the disk font cache first by fontID.
func (s *Service) FetchFontTTF(ctx context.Context, fontID, fontURL string) ([]byte, error) {
	fontID = strings.ToLower(strings.TrimSpace(fontID))
	if fontID != "" {
		if err := ValidateStrictID(fontID); err != nil {
			return nil, err
		}
		if raw, ok, err := s.cache.GetFont(fontID, "ttf"); err == nil && ok {
			return raw, nil
		}
	}
	ttf, err := s.web.FetchFontTTF(ctx, fontURL)
	if err != nil {
		return nil, err
	}
	if fontID != "" {
		_ = s.cache.PutFont(fontID, "ttf", ttf)
	}
	return ttf, nil
}

// SearchCachedBook performs a case-insensitive substring search across all
// locally cached chapters of a book.
func (s *Service) SearchCachedBook(sourceID, bookID, query string, maxHits int) ([]CachedSearchHit, error) {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return nil, nil
	}
	if maxHits <= 0 {
		maxHits = 100
	}
	chapters, err := s.cache.ListCachedChapters(sourceID, bookID)
	if err != nil {
		return nil, err
	}
	var hits []CachedSearchHit
	for _, ch := range chapters {
		order := ch.Order
		if order == 0 {
			order = ch.RealOrder
		}
		for idx, para := range ch.Paragraphs {
			lower := strings.ToLower(para)
			pos := strings.Index(lower, needle)
			if pos < 0 {
				continue
			}
			hits = append(hits, CachedSearchHit{
				BookID:         ch.BookID,
				ItemID:         ch.ItemID,
				ChapterTitle:   ch.Title,
				Order:          order,
				ParagraphIndex: idx,
				Snippet:        makeSearchSnippet(para, needle, 40),
			})
			if len(hits) >= maxHits {
				return hits, nil
			}
		}
	}
	return hits, nil
}

func makeSearchSnippet(text, lowerNeedle string, radius int) string {
	runes := []rune(text)
	lowerRunes := []rune(strings.ToLower(text))
	needleRunes := []rune(lowerNeedle)
	matchIdx := -1
	for i := 0; i+len(needleRunes) <= len(lowerRunes); i++ {
		matched := true
		for j := range needleRunes {
			if lowerRunes[i+j] != needleRunes[j] {
				matched = false
				break
			}
		}
		if matched {
			matchIdx = i
			break
		}
	}
	if matchIdx < 0 {
		if len(runes) <= radius*2 {
			return text
		}
		return string(runes[:radius*2]) + "…"
	}
	start := matchIdx - radius
	end := matchIdx + len(needleRunes) + radius
	prefix, suffix := "", ""
	if start < 0 {
		start = 0
	} else if start > 0 {
		prefix = "…"
	}
	if end > len(runes) {
		end = len(runes)
	} else if end < len(runes) {
		suffix = "…"
	}
	return prefix + string(runes[start:end]) + suffix
}

// --- Shelf, Progress & Bookmarks ---

func (s *Service) AddToShelf(item ShelfItem) (ShelfItem, error) {
	item.Score = NormalizeBookScore(item.Score)
	if item.Score == "" && isBuiltinSource(item.SourceID) {
		item.Score = s.scoreCache.GetScore(item.BookID)
	}
	saved, err := s.store.AddToShelf(item)
	if err == nil && saved.Score != "" && isBuiltinSource(saved.SourceID) {
		s.scoreCache.Put(saved.BookID, saved.Score)
	}
	return saved, err
}

func (s *Service) RemoveFromShelf(sourceID, bookID string) error {
	return s.store.RemoveFromShelf(sourceID, bookID)
}

func (s *Service) SetProgress(item ShelfItem) (ShelfItem, error) {
	item.Score = NormalizeBookScore(item.Score)
	if item.Score == "" && isBuiltinSource(item.SourceID) {
		item.Score = s.scoreCache.GetScore(item.BookID)
	}
	saved, err := s.store.SetProgress(item)
	if err == nil && saved.Score != "" && isBuiltinSource(saved.SourceID) {
		s.scoreCache.Put(saved.BookID, saved.Score)
	}
	return saved, err
}

func (s *Service) GetShelfItem(sourceID, bookID string) (ShelfItem, bool) {
	it, ok := s.store.GetShelfItem(sourceID, bookID)
	if ok && it.Score == "" && isBuiltinSource(it.SourceID) {
		it.Score = s.scoreCache.GetScore(it.BookID)
	}
	return it, ok
}

func (s *Service) ListShelf() []ShelfItem {
	items := s.store.ListShelf()
	s.fillShelfScoresFromCache(items)
	return items
}

func (s *Service) ListReadOf(sourceID string) []ShelfItem {
	return s.store.ListReadOf(sourceID)
}

func (s *Service) ListRecent(limit int) []ShelfItem {
	items := s.store.ListRecent(limit)
	s.fillShelfScoresFromCache(items)
	return items
}

// RecordBookScore normalizes rawScore and persists it into both the score cache
// (for built-in Fanqie books) and any matching shelf/recent store entry.
func (s *Service) RecordBookScore(sourceID, bookID, rawScore string) string {
	score := NormalizeBookScore(rawScore)
	bookID = strings.TrimSpace(bookID)
	if score == "" || bookID == "" {
		return ""
	}
	if isBuiltinSource(sourceID) {
		s.scoreCache.Put(bookID, score)
	}
	s.store.UpdateBookScore(sourceID, bookID, score)
	return score
}

// EnrichShelfScores hydrates missing ratings for built-in Fanqie books on the
// local bookshelf and recent reading list using cached scores first and one
// batched multi-detail request for any uncached IDs.
func (s *Service) EnrichShelfScores(ctx context.Context) int {
	shelf := s.store.ListShelf()
	recent := s.store.ListRecent(60)
	seen := make(map[string]struct{}, len(shelf)+len(recent))
	fromCache := make(map[string]string)
	var missing []string

	collect := func(items []ShelfItem) {
		for _, it := range items {
			if !isBuiltinSource(it.SourceID) || it.BookID == "" || NormalizeBookScore(it.Score) != "" {
				continue
			}
			if _, dup := seen[it.BookID]; dup {
				continue
			}
			seen[it.BookID] = struct{}{}
			if cached, hit := s.scoreCache.Get(it.BookID); hit {
				if cached != "" {
					fromCache[it.BookID] = cached
				}
				continue
			}
			missing = append(missing, it.BookID)
		}
	}
	collect(shelf)
	collect(recent)

	updated := 0
	if len(fromCache) > 0 {
		updated += s.store.UpdateBookScores(BuiltinSourceID, fromCache)
	}
	if len(missing) == 0 || !s.appScoreEnrich || ctx.Err() != nil {
		return updated
	}
	bctx, cancel := context.WithTimeout(ctx, scoreEnrichBatchTimeout)
	defer cancel()
	fetched, err := s.app.FetchBookScores(bctx, missing)
	if err != nil || len(fetched) == 0 {
		return updated
	}
	s.scoreCache.PutBatch(fetched)
	updated += s.store.UpdateBookScores(BuiltinSourceID, fetched)
	return updated
}

func (s *Service) fillShelfScoresFromCache(items []ShelfItem) {
	if s.scoreCache == nil {
		return
	}
	for i := range items {
		if items[i].Score != "" || !isBuiltinSource(items[i].SourceID) {
			continue
		}
		if sc := s.scoreCache.GetScore(items[i].BookID); sc != "" {
			items[i].Score = sc
		}
	}
}

func (s *Service) enrichBookDetail(ctx context.Context, detail *BookDetail) {
	if detail == nil || !isBuiltinSource(detail.SourceID) || detail.BookID == "" {
		return
	}
	detail.Score = NormalizeBookScore(detail.Score)
	if detail.Score != "" {
		s.scoreCache.Put(detail.BookID, detail.Score)
		s.store.UpdateBookScore(BuiltinSourceID, detail.BookID, detail.Score)
		return
	}
	if cached, hit := s.scoreCache.Get(detail.BookID); hit {
		if cached != "" {
			detail.Score = cached
			s.store.UpdateBookScore(BuiltinSourceID, detail.BookID, cached)
		}
		return
	}
	if !s.appScoreEnrich || ctx.Err() != nil {
		return
	}
	bctx, cancel := context.WithTimeout(ctx, scoreEnrichBatchTimeout)
	defer cancel()
	fetched, err := s.app.FetchBookScores(bctx, []string{detail.BookID})
	if err != nil || len(fetched) == 0 {
		return
	}
	s.scoreCache.PutBatch(fetched)
	if sc := fetched[detail.BookID]; sc != "" {
		detail.Score = sc
		s.store.UpdateBookScore(BuiltinSourceID, detail.BookID, sc)
	}
}

func (s *Service) enrichRankBoards(ctx context.Context, boards []RankBoard) {
	if len(boards) == 0 {
		return
	}
	var all []*BookSummary
	for bi := range boards {
		for ii := range boards[bi].Items {
			all = append(all, &boards[bi].Items[ii])
		}
	}
	s.enrichSummaryPtrs(ctx, all)
}

func (s *Service) enrichSummaries(ctx context.Context, items []BookSummary) {
	if len(items) == 0 {
		return
	}
	ptrs := make([]*BookSummary, len(items))
	for i := range items {
		ptrs[i] = &items[i]
	}
	s.enrichSummaryPtrs(ctx, ptrs)
}

func (s *Service) enrichSummaryPtrs(ctx context.Context, items []*BookSummary) {
	if len(items) == 0 {
		return
	}
	known := make(map[string]string)
	seenMissing := make(map[string]struct{})
	var missing []string

	for _, b := range items {
		if b == nil {
			continue
		}
		b.Score = NormalizeBookScore(b.Score)
		if !isBuiltinSource(b.SourceID) || b.BookID == "" {
			continue
		}
		if b.Score != "" {
			known[b.BookID] = b.Score
			continue
		}
		if cached, hit := s.scoreCache.Get(b.BookID); hit {
			if cached != "" {
				b.Score = cached
			}
			continue
		}
		if _, dup := seenMissing[b.BookID]; !dup {
			seenMissing[b.BookID] = struct{}{}
			missing = append(missing, b.BookID)
		}
	}

	if len(known) > 0 {
		s.scoreCache.PutBatch(known)
		s.store.UpdateBookScores(BuiltinSourceID, known)
	}

	if len(missing) == 0 || !s.appScoreEnrich || ctx.Err() != nil {
		return
	}
	bctx, cancel := context.WithTimeout(ctx, scoreEnrichBatchTimeout)
	defer cancel()
	fetched, err := s.app.FetchBookScores(bctx, missing)
	if err != nil || len(fetched) == 0 {
		return
	}
	s.scoreCache.PutBatch(fetched)
	s.store.UpdateBookScores(BuiltinSourceID, fetched)
	for _, b := range items {
		if b == nil || b.Score != "" || !isBuiltinSource(b.SourceID) {
			continue
		}
		if sc := fetched[b.BookID]; sc != "" {
			b.Score = sc
		}
	}
}

func (s *Service) AddBookmark(bm Bookmark) (Bookmark, error) {
	return s.store.AddBookmark(bm)
}

func (s *Service) DeleteBookmark(id string) error {
	return s.store.DeleteBookmark(id)
}

func (s *Service) ListBookmarks(sourceID, bookID string) []Bookmark {
	return s.store.ListBookmarks(sourceID, bookID)
}

func (s *Service) ExportShelfJSON() ([]byte, error) {
	return s.store.ExportJSON()
}

func (s *Service) ImportShelfJSON(data []byte) (importedItems, importedBookmarks int, err error) {
	return s.store.ImportJSON(data)
}

func (s *Service) FetchCloudShelf(ctx context.Context) ([]ShelfItem, error) {
	items, _, _, err := s.web.fetchCloudShelf(ctx)
	return items, err
}

func (s *Service) SyncCloudShelf(ctx context.Context) (CloudShelfSyncResult, error) {
	return s.syncCloudShelf(ctx)
}

func (s *Service) AddCloudShelf(ctx context.Context, bookID string) error {
	return s.web.addCloudShelf(ctx, bookID)
}

func (s *Service) RemoveCloudShelf(ctx context.Context, bookID string) error {
	return s.web.removeCloudShelf(ctx, bookID)
}

func (s *Service) ListVideoFavorites() []CloudVideoFavorite {
	return s.store.ListVideoFavorites()
}

func (s *Service) FetchCloudVideoShelf(ctx context.Context) ([]CloudVideoFavorite, error) {
	items, _, err := s.web.fetchCloudVideoShelf(ctx)
	return items, err
}

func (s *Service) SyncCloudVideoShelf(ctx context.Context) ([]CloudVideoFavorite, error) {
	items, _, err := s.web.fetchCloudVideoShelf(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.ReplaceCloudVideoFavorites(items); err != nil {
		return nil, err
	}
	return s.store.ListVideoFavorites(), nil
}

func (s *Service) HydrateVideoFavorites(patches []CloudVideoFavorite) int {
	return s.store.HydrateVideoFavorites(patches)
}

func (s *Service) FetchCloudProgress(ctx context.Context) ([]CloudProgress, error) {
	return s.web.fetchCloudProgress(ctx)
}

func (s *Service) hydrateCloudProgress(entries []CloudProgress) []CloudProgress {
	if len(entries) == 0 || s.cache == nil {
		return entries
	}
	out := make([]CloudProgress, len(entries))
	copy(out, entries)
	for i := range out {
		cp := &out[i]
		if cp.ItemID == "" || (cp.ChapterOrder > 0 && cp.ChapterTitle != "") {
			continue
		}
		dir, ok, err := s.cache.GetDirectory(BuiltinSourceID, cp.BookID)
		if err != nil || !ok || dir == nil {
			continue
		}
		if ord, title, found := lookupDirectoryChapter(dir, cp.ItemID); found {
			if cp.ChapterOrder <= 0 && ord > 0 {
				cp.ChapterOrder = ord
			}
			if cp.ChapterTitle == "" && title != "" {
				cp.ChapterTitle = title
			}
		}
	}
	return out
}

func (s *Service) SyncCloudProgress(ctx context.Context) (int, error) {
	entries, err := s.web.fetchCloudProgress(ctx)
	if err != nil {
		return 0, err
	}
	return s.store.MergeCloudProgress(s.hydrateCloudProgress(entries))
}

func (s *Service) UploadCloudProgress(ctx context.Context, req CloudProgressUpload) error {
	return s.uploadCloudProgress(ctx, req)
}

// UploadCloudProgressAsync dispatches a tracked best-effort cloud progress
// upload so Close() can wait briefly for it before tearing down HTTP pools.
func (s *Service) UploadCloudProgressAsync(req CloudProgressUpload, timeout time.Duration, onDone func(error)) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	s.progressUploadWG.Add(1)
	go func() {
		defer s.progressUploadWG.Done()
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := s.uploadCloudProgress(ctx, req)
		if onDone != nil {
			onDone(err)
		}
	}()
}

func (s *Service) ApplyCloudProgress(bookID string, cp CloudProgress) (ShelfItem, error) {
	return s.store.ApplyCloudProgress(bookID, cp)
}

func (s *Service) AutoSyncCloudProgress() bool {
	return s.store.AutoSyncCloudProgress()
}

func (s *Service) SetAutoSyncCloudProgress(enabled bool) error {
	return s.store.SetAutoSyncCloudProgress(enabled)
}

// --- Web Session Auth ---

func (s *Service) AuthStatus() AuthStatus {
	return s.auth.Status()
}

func (s *Service) SetAuthCookieString(raw string) (AuthStatus, error) {
	return s.auth.SetCookieString(raw)
}

func (s *Service) SetAuthCookies(cookies map[string]string) (AuthStatus, error) {
	return s.auth.SetCookies(cookies)
}

func (s *Service) ClearAuth() error {
	err := s.auth.Clear()
	_ = s.store.ClearCloudVideoFavorites()
	return err
}

func (s *Service) MarkAuthExpired() error {
	return s.auth.MarkExpired()
}

func (s *Service) VerifyWebSession(ctx context.Context) (AuthStatus, error) {
	return s.auth.VerifyWebSession(ctx)
}

// --- External HTTP Sidecar ---

func (s *Service) SidecarConfig() SidecarConfig {
	return s.getSidecar().Config()
}

func (s *Service) SetSidecarConfig(cfg SidecarConfig) error {
	next, err := NewSidecarClient(cfg, s.now)
	if err != nil {
		return err
	}
	s.sidecarMu.Lock()
	prev := s.sidecar
	s.sidecar = next
	s.sidecarMu.Unlock()
	if prev != nil {
		prev.CloseIdleConnections()
	}
	return nil
}

func (s *Service) TestSidecar(ctx context.Context) SidecarStatus {
	return s.getSidecar().Health(ctx)
}

// --- Custom Book Sources ---

func (s *Service) ListSources() []BookSource {
	return s.sourceStore.List()
}

func (s *Service) GetSource(id string) (BookSource, bool) {
	return s.sourceStore.Get(id)
}

func (s *Service) SaveSource(src BookSource) error {
	return s.sourceStore.Upsert(src)
}

func (s *Service) DeleteSource(id string) error {
	return s.sourceStore.Delete(id)
}

func (s *Service) SetSourceEnabled(id string, enabled bool) error {
	return s.sourceStore.SetEnabled(id, enabled)
}

func (s *Service) ExportSourcesJSON() ([]byte, error) {
	return s.sourceStore.ExportJSON()
}

func (s *Service) ImportSourcesJSON(data []byte) (int, error) {
	return s.sourceStore.ImportJSON(data)
}

func (s *Service) FetchSourceJSON(ctx context.Context, rawURL string) ([]byte, error) {
	return s.sourceClient.FetchSourceJSON(ctx, rawURL)
}

func (s *Service) ImportSourcesFromURL(ctx context.Context, rawURL string) (int, error) {
	data, err := s.FetchSourceJSON(ctx, rawURL)
	if err != nil {
		return 0, err
	}
	return s.sourceStore.ImportJSON(data)
}

// --- Cache ---

func (s *Service) CacheStats() CacheStats {
	return s.cache.Stats()
}

func (s *Service) ClearCache() error {
	return s.cache.Clear()
}

func (s *Service) SetCacheLimitMB(mb int) error {
	limitBytes, err := cacheLimitMBToBytes(mb)
	if err != nil {
		return err
	}
	return s.cache.SetLimitBytes(limitBytes)
}
