package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/fq"
	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/tiktok"
)

func init() { constructors[ModeFanqie] = newFanqieMode }

// newFQService builds MyFanqie's service; tests swap in one on a fake site.
var newFQService = fq.NewService

// fanqieMode is MyFanqie: 番茄小说 through internal/fq, its shelf kept where
// the desktop keeps it (Douyin/fanqie). Books open a detail page whose one
// route is the table of contents; a chapter opens the TV's reader, which reads
// through /api/v1/fanqie/* rather than Play.
type fanqieMode struct {
	base
	e   *env
	svc *fq.Service

	books *adaptCache[fq.BookDetail]
	dirs  *adaptCache[fq.Directory]

	catsMu sync.Mutex
	cats   map[string][]fq.FilterOption

	syncMu        sync.Mutex
	lastCloudSync time.Time
}

const (
	fqCloudSyncCooldown = 60 * time.Second
	fqCloudSyncTimeout  = 30 * time.Second
	// fqDirectoryTTL keeps Core's disk directory cache aligned with adaptCacheTTL
	// so serialized novels pick up new chapters within minutes rather than staying
	// stuck for 24h (#1319).
	fqDirectoryTTL = 5 * time.Minute
)

func newFanqieMode(e *env) (adapter, error) {
	dir := ""
	if e.profileDir != "" {
		dir = filepath.Join(e.profileDir, "fanqie")
	}
	cfg := fq.DefaultConfig(dir)
	cfg.DirectoryTTL = fqDirectoryTTL
	if dir != "" {
		cfg.Secrets = fq.NewFileSecretStore(filepath.Join(dir, "fanqie-session.json"))
	}
	svc, err := newFQService(cfg)
	if err != nil {
		return nil, err
	}
	return &fanqieMode{
		e: e, svc: svc,
		books: newAdaptCache[fq.BookDetail](16),
		dirs:  newAdaptCache[fq.Directory](8),
		cats:  map[string][]fq.FilterOption{},
	}, nil
}

func (f *fanqieMode) Info(ctx context.Context) ModeInfo {
	return ModeInfo{Ready: true, SignedIn: f.Auth(ctx).SignedIn}
}

func (f *fanqieMode) Auth(context.Context) AuthState {
	st := f.svc.AuthStatus()
	signedIn := st.Authenticated && !st.Expired
	account := ""
	if signedIn {
		account = firstNonEmptyString(st.Nickname, st.UserID)
	}
	return AuthState{
		SignedIn:  signedIn,
		Account:   account,
		CanQR:     false,
		CanImport: true,
	}
}

func (f *fanqieMode) QRStart(context.Context) (QRStart, error) {
	return QRStart{}, ErrUnsupported("番茄小说不支持直接扫码登录，请用手机扫码助手导入 Cookie，或在左侧「桌面伴侣」一键同步电脑登录")
}

// ImportAuth accepts a JSON cookie array, wrapped {"cookie"/"cookies"} object,
// flat name->value JSON object, Netscape cookies.txt / cURL, or raw Cookie header.
func (f *fanqieMode) ImportAuth(ctx context.Context, raw []byte) (AuthState, error) {
	cookies, err := parseFanqieImportCookies(raw)
	if err != nil {
		return AuthState{}, errBadRequest(err.Error())
	}
	st, err := f.svc.SetAuthCookies(cookies)
	if err != nil {
		return AuthState{}, errBadRequest("Cookie 格式不对或不含番茄小说登录凭证：" + err.Error())
	}
	if !st.Authenticated {
		_ = f.svc.ClearAuth()
		return AuthState{}, errBadRequest("这份 Cookie 里没有有效的番茄小说登录凭证，请确认已登录后再导出")
	}
	if _, verr := f.svc.VerifyWebSession(ctx); errors.Is(verr, fq.ErrSessionExpired) {
		_ = f.svc.ClearAuth()
		return AuthState{}, ErrNeedLogin("这份番茄小说 Cookie 已失效，请重新登录后再导入")
	}
	f.Trim()
	f.syncCloudShelf(ctx, true)
	return f.Auth(ctx), nil
}

func (f *fanqieMode) Logout(context.Context) error {
	f.syncMu.Lock()
	f.lastCloudSync = time.Time{}
	f.syncMu.Unlock()
	f.Trim()
	return f.svc.ClearAuth()
}

func (f *fanqieMode) syncCloudShelf(ctx context.Context, force bool) {
	st := f.svc.AuthStatus()
	if !st.Authenticated || st.Expired {
		return
	}
	f.syncMu.Lock()
	if !force && !f.lastCloudSync.IsZero() && time.Since(f.lastCloudSync) < fqCloudSyncCooldown {
		f.syncMu.Unlock()
		return
	}
	f.syncMu.Unlock()

	sctx, cancel := context.WithTimeout(ctx, fqCloudSyncTimeout)
	defer cancel()
	if _, err := f.svc.SyncCloudShelf(sctx); err == nil {
		f.syncMu.Lock()
		f.lastCloudSync = time.Now()
		f.syncMu.Unlock()
	}
}

func (f *fanqieMode) videoFavoritesForMerge(ctx context.Context) []fq.CloudVideoFavorite {
	f.syncCloudShelf(ctx, false)
	return f.svc.ListVideoFavorites()
}

func parseFanqieImportCookies(raw []byte) (map[string]string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, errors.New("缺少登录凭证")
	}
	type jsonCookie struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	collectList := func(list []jsonCookie) map[string]string {
		out := make(map[string]string, len(list))
		for _, c := range list {
			k, v := strings.TrimSpace(c.Name), strings.TrimSpace(c.Value)
			if k != "" && v != "" {
				out[k] = v
			}
		}
		return out
	}

	if strings.HasPrefix(trimmed, "[") {
		var list []jsonCookie
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, fmt.Errorf("Cookie JSON 格式不对：%w", err)
		}
		if out := collectList(list); len(out) > 0 {
			return out, nil
		}
		return nil, errors.New("Cookie JSON 数组为空")
	}
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(trimmed), &obj); err == nil && len(obj) > 0 {
			if rawStr, ok := obj["cookie"]; ok {
				var s string
				if json.Unmarshal(rawStr, &s) == nil && strings.TrimSpace(s) != "" {
					return parseFanqieImportCookies([]byte(s))
				}
			}
			if rawCookies, ok := obj["cookies"]; ok {
				if out, err := parseFanqieImportCookies(rawCookies); err == nil {
					return out, nil
				}
			}
			out := make(map[string]string, len(obj))
			for k, v := range obj {
				var s string
				if json.Unmarshal(v, &s) == nil && strings.TrimSpace(s) != "" {
					out[strings.TrimSpace(k)] = strings.TrimSpace(s)
				}
			}
			if len(out) > 0 {
				return out, nil
			}
		}
	}
	if parsed, err := fq.ParseCookieString(trimmed); err == nil && len(parsed) > 0 {
		return parsed, nil
	}
	if cs, err := tiktok.ParseImportedCookies(trimmed); err == nil && len(cs) > 0 {
		out := make(map[string]string, len(cs))
		for _, c := range cs {
			k, v := strings.TrimSpace(c.Name), strings.TrimSpace(c.Value)
			if k != "" && v != "" {
				out[k] = v
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, errors.New("未识别到有效的番茄小说 Cookie")
}

func (f *fanqieMode) Close() { _ = f.svc.Close() }

func (f *fanqieMode) Trim() {
	f.books.clear()
	f.dirs.clear()
	f.catsMu.Lock()
	clear(f.cats)
	f.catsMu.Unlock()
}

const (
	fqChShelf        = "shelf"
	fqChRecent       = "recent"
	fqChDiscover     = "discover"
	fqChRank         = "rank"
	fqTOCRoute       = "toc"
	fqShelfKindNovel = "novel"
	fqShelfKindComic = "comic"
)

func (f *fanqieMode) Channels(context.Context) ([]ChannelTab, error) {
	// 推荐 first: a new reader's shelf is empty, and the TV remembers the channel last used.
	return []ChannelTab{
		{ID: fqChDiscover, Title: "推荐", Kind: "grid"},
		{ID: fqChShelf, Title: "书架", Kind: "grid"},
		{ID: fqChRecent, Title: "最近在读", Kind: "grid"},
		{ID: fqChRank, Title: "排行", Kind: "shelves"},
	}, nil
}

func (f *fanqieMode) Feed(ctx context.Context, q FeedQuery) (FeedPage, error) {
	switch q.Channel {
	case fqChShelf:
		filters := []FilterGroup{{
			Key:   "kind",
			Label: "分类",
			Options: []FilterOption{
				{Value: fqShelfKindNovel, Label: "小说"},
				{Value: fqShelfKindComic, Label: "漫剧"},
			},
		}}
		if q.Filter.Get("kind") == fqShelfKindComic {
			return FeedPage{Items: f.comicShelfCards(ctx), Filters: filters}, nil
		}
		f.syncCloudShelf(ctx, false)
		f.svc.EnrichShelfScores(ctx)
		return FeedPage{Items: f.shelfCards(f.svc.ListShelf()), Filters: filters}, nil
	case fqChRecent:
		f.svc.EnrichShelfScores(ctx)
		return FeedPage{Items: f.shelfCards(f.svc.ListRecent(60))}, nil
	case fqChDiscover, "":
		return f.discoverFeed(ctx, q)
	case fqChRank:
		res, err := f.svc.Ranks(ctx)
		if err != nil {
			return FeedPage{}, err
		}
		var out FeedPage
		for i, b := range res.Boards {
			// A board whose titles kept the site's private-use glyphs would show boxes.
			if b.FontUnmapped || len(b.Items) == 0 {
				continue
			}
			out.Shelves = append(out.Shelves, Shelf{ID: "rank" + strconv.Itoa(i), Title: b.Name, Aspect: Aspect3x4, Items: f.bookCards(b.Items)})
		}
		return out, nil
	}
	return FeedPage{}, errNotFound("番茄小说没有这个频道：" + q.Channel)
}

func (f *fanqieMode) Search(ctx context.Context, q, cursor string) (SearchSection, error) {
	const pageSize = 20
	offset := adaptAtoi(cursor)
	res, err := f.svc.Search(ctx, q, offset, pageSize)
	if err != nil {
		return SearchSection{}, err
	}
	out := SearchSection{Items: f.bookCards(res.Items)}
	if res.HasMore && len(res.Items) > 0 {
		out.NextCursor = strconv.Itoa(offset + len(res.Items))
	}
	return out, nil
}

func (f *fanqieMode) bookCards(bs []fq.BookSummary) []MediaCard {
	out := make([]MediaCard, 0, len(bs))
	for _, b := range bs {
		if b.BookID == "" || (b.SourceID != "" && b.SourceID != fq.BuiltinSourceID) {
			continue
		}
		status := fqStatus(b.CreationStatus, "")
		tags := fqBookTags(b.Category)
		extra := map[string]any{}
		if cat := strings.TrimSpace(b.Category); cat != "" {
			extra["category"] = cat
		}
		if len(tags) > 0 {
			extra["tags"] = tags
		}
		if status != "" {
			extra["status"] = status
		}
		if words := fqWords(b.WordCount); words != "" {
			extra["words"] = words
		}
		badge := ""
		if len(tags) > 0 {
			badge = tags[0]
		}
		var cardExtra map[string]any
		if len(extra) > 0 {
			cardExtra = extra
		}
		out = append(out, MediaCard{
			Source: ModeFanqie, ID: b.BookID, Title: b.Title, Author: b.Author,
			Subtitle: joinNonEmpty(" · ", b.Category, status), Score: fq.NormalizeBookScore(b.Score),
			Cover: f.e.ImageURL(ModeFanqie, b.CoverURL), Aspect: Aspect3x4, Badge: badge,
			TotalEpisodes: b.ChapterCount, Extra: cardExtra,
		})
	}
	return out
}

var fqDefaultDiscoverCategories = map[string][]fq.FilterOption{
	"": {
		{Name: "都市", Value: "1"},
		{Name: "玄幻", Value: "7"},
		{Name: "历史", Value: "11"},
		{Name: "科幻", Value: "8"},
		{Name: "悬疑", Value: "16"},
		{Name: "游戏", Value: "12"},
		{Name: "现代言情", Value: "3"},
		{Name: "古代言情", Value: "5"},
	},
	"1": {
		{Name: "都市", Value: "1"},
		{Name: "玄幻", Value: "7"},
		{Name: "历史", Value: "11"},
		{Name: "科幻", Value: "8"},
		{Name: "悬疑", Value: "16"},
		{Name: "游戏", Value: "12"},
		{Name: "都市脑洞", Value: "258"},
		{Name: "玄幻脑洞", Value: "257"},
	},
	"0": {
		{Name: "现代言情", Value: "3"},
		{Name: "古代言情", Value: "5"},
		{Name: "现言脑洞", Value: "248"},
		{Name: "古言脑洞", Value: "253"},
		{Name: "宫斗宅斗", Value: "246"},
		{Name: "玄幻言情", Value: "249"},
	},
}

func (f *fanqieMode) discoverCategories(ctx context.Context, gender string) []fq.FilterOption {
	key := strings.TrimSpace(gender)
	if key != "0" && key != "1" {
		key = ""
	}
	f.catsMu.Lock()
	if cached := f.cats[key]; len(cached) > 0 {
		out := append([]fq.FilterOption(nil), cached...)
		f.catsMu.Unlock()
		return out
	}
	f.catsMu.Unlock()

	queryGender := key
	if queryGender == "" {
		queryGender = "8"
	}
	if list, err := f.svc.CategoryList(ctx, queryGender); err == nil && len(list) > 0 {
		f.catsMu.Lock()
		f.cats[key] = append([]fq.FilterOption(nil), list...)
		f.catsMu.Unlock()
		return list
	}
	return fqDefaultDiscoverCategories[key]
}

func fqFilterGroupLabel(key string) string {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "book_status", "creation_status", "status":
		return "状态"
	case "word_count", "word_number", "words":
		return "字数"
	case "sort", "sort_by", "order":
		return "排序"
	case "sub_category", "tag", "tags":
		return "标签"
	default:
		return "筛选"
	}
}

func (f *fanqieMode) discoverFilters(cats []fq.FilterOption, upstream []fq.FilterGroup) []FilterGroup {
	genderGroup := FilterGroup{
		Key:   "gender",
		Label: "频道",
		Options: []FilterOption{
			{Value: "", Label: "全部"},
			{Value: "1", Label: "男频"},
			{Value: "0", Label: "女频"},
		},
	}
	catOpts := make([]FilterOption, 0, len(cats)+1)
	catOpts = append(catOpts, FilterOption{Value: "", Label: "推荐"})
	seenCat := map[string]bool{"": true}
	for _, c := range cats {
		v := strings.TrimSpace(c.Value)
		label := strings.TrimSpace(c.Name)
		if v == "" || label == "" || seenCat[v] {
			continue
		}
		seenCat[v] = true
		catOpts = append(catOpts, FilterOption{Value: v, Label: label})
	}
	catGroup := FilterGroup{Key: "category", Label: "分类", Options: catOpts}

	groups := []FilterGroup{genderGroup, catGroup}
	seenKeys := map[string]bool{"gender": true, "category": true}
	hasStatus := false
	for _, g := range upstream {
		k := strings.TrimSpace(g.Key)
		if k == "" || seenKeys[k] || len(g.Options) == 0 {
			continue
		}
		opts := make([]FilterOption, 0, len(g.Options))
		for _, o := range g.Options {
			if strings.TrimSpace(o.Name) == "" {
				continue
			}
			opts = append(opts, FilterOption{Value: strings.TrimSpace(o.Value), Label: strings.TrimSpace(o.Name)})
		}
		if len(opts) == 0 {
			continue
		}
		seenKeys[k] = true
		if k == "status" || k == "book_status" || k == "creation_status" {
			hasStatus = true
		}
		groups = append(groups, FilterGroup{Key: k, Label: fqFilterGroupLabel(k), Options: opts})
	}
	if !hasStatus {
		groups = append(groups, FilterGroup{
			Key:   "status",
			Label: "状态",
			Options: []FilterOption{
				{Value: "", Label: "全部"},
				{Value: "1", Label: "连载中"},
				{Value: "0", Label: "已完结"},
			},
		})
	}
	groups = append(groups, FilterGroup{
		Key:   "score",
		Label: "评分",
		Options: []FilterOption{
			{Value: "", Label: "全部"},
			{Value: "9.0", Label: "9.0分+"},
			{Value: "8.5", Label: "8.5分+"},
			{Value: "8.0", Label: "8.0分+"},
		},
	})
	return groups
}

func (f *fanqieMode) discoverFeed(ctx context.Context, q FeedQuery) (FeedPage, error) {
	gender := strings.TrimSpace(q.Filter.Get("gender"))
	category := strings.TrimSpace(q.Filter.Get("category"))
	statusFilter := strings.TrimSpace(q.Filter.Get("status"))
	scoreFilter := strings.TrimSpace(q.Filter.Get("score"))

	cats := f.discoverCategories(ctx, gender)

	upstreamFilters := map[string]string{}
	for k, vals := range q.Filter {
		if k == "gender" || k == "category" || k == "status" || k == "score" {
			continue
		}
		if len(vals) > 0 && strings.TrimSpace(vals[0]) != "" {
			upstreamFilters[k] = strings.TrimSpace(vals[0])
		}
	}

	var (
		items        []fq.BookSummary
		nextCursor   string
		hasMore      bool
		upstreamGrps []fq.FilterGroup
		usedCategory bool
	)

	if category != "" || gender != "" || len(upstreamFilters) > 0 {
		catID := category
		if catID == "" && len(cats) > 0 {
			catID = cats[0].Value
		}
		if catID != "" {
			var (
				pg  *fq.CategoryPage
				err error
			)
			if gender == "" && len(upstreamFilters) == 0 && q.Cursor == "" {
				pg, err = f.svc.Categories(ctx, catID)
			} else {
				pg, err = f.svc.CategoryLanding(ctx, catID, gender, upstreamFilters, q.Cursor)
			}
			if err == nil && pg != nil {
				usedCategory = true
				items = pg.Items
				upstreamGrps = pg.Filters
				if pg.HasMore && pg.NextOffset > 0 {
					nextCursor = strconv.Itoa(pg.NextOffset)
					hasMore = nextCursor != q.Cursor
				}
			}
		}
	}

	if !usedCategory {
		res, err := f.svc.Discover(ctx, q.Cursor)
		if err != nil {
			return FeedPage{}, err
		}
		items = res.Items
		if res.HasMore && res.Cursor != "" && res.Cursor != q.Cursor {
			nextCursor, hasMore = res.Cursor, true
		}
	}

	catName := ""
	if !usedCategory && category != "" {
		for _, c := range cats {
			if c.Value == category {
				catName = c.Name
				break
			}
		}
	}

	filtered := fqFilterSummaries(items, catName, statusFilter, scoreFilter)
	return FeedPage{
		Items:      f.bookCards(filtered),
		Filters:    f.discoverFilters(cats, upstreamGrps),
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

func fqFilterSummaries(items []fq.BookSummary, catName, statusFilter, scoreFilter string) []fq.BookSummary {
	if catName == "" && statusFilter == "" && scoreFilter == "" {
		return items
	}
	minScore, hasScore := 0.0, false
	if scoreFilter != "" {
		if v, err := strconv.ParseFloat(strings.TrimSuffix(scoreFilter, "分"), 64); err == nil && v > 0 {
			minScore, hasScore = v, true
		}
	}
	wantStatus := fqStatus(statusFilter, "")
	out := make([]fq.BookSummary, 0, len(items))
	for _, b := range items {
		if catName != "" && !strings.Contains(b.Category, catName) {
			continue
		}
		if wantStatus != "" {
			if st := fqStatus(b.CreationStatus, ""); st != "" && st != wantStatus {
				continue
			} else if st == "" {
				continue
			}
		}
		if hasScore {
			sc := fq.NormalizeBookScore(b.Score)
			v, err := strconv.ParseFloat(sc, 64)
			if err != nil || v < minScore {
				continue
			}
		}
		out = append(out, b)
	}
	return out
}

func fqBookTags(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case '·', '/', ',', '，', '、', '|', ' ':
			return true
		default:
			return false
		}
	})
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// shelfCards puts where each book was left in Subtitle (读到 …).
func (f *fanqieMode) shelfCards(items []fq.ShelfItem) []MediaCard {
	out := make([]MediaCard, 0, len(items))
	for _, it := range items {
		if !fqBuiltin(it.SourceID) {
			continue
		}
		c := MediaCard{
			Source: ModeFanqie, ID: it.BookID, Title: it.Title, Author: it.Author,
			Score: fq.NormalizeBookScore(it.Score),
			Cover: f.e.ImageURL(ModeFanqie, it.CoverURL), Aspect: Aspect3x4,
			Episode: it.LastOrder, TotalEpisodes: it.ChapterTotal, Subtitle: "未开始",
		}
		if it.LastTitle != "" {
			c.Subtitle = "读到 " + it.LastTitle
		} else if it.LastOrder > 0 {
			c.Subtitle = fmt.Sprintf("读到 第%d章", it.LastOrder)
		}
		if !it.LastReadAt.IsZero() {
			t := it.LastReadAt
			c.WatchedAt = &t
		}
		out = append(out, c)
	}
	return out
}

func (f *fanqieMode) comicShelfCards(ctx context.Context) []MediaCard {
	f.syncCloudShelf(ctx, false)
	favs := f.svc.ListVideoFavorites()
	if len(favs) == 0 {
		return []MediaCard{}
	}
	var hm *hongguoMode
	if a, err := f.e.peerMode(ModeHongguo); err == nil {
		hm, _ = a.(*hongguoMode)
	}
	if hm != nil {
		favs = hm.hydrateFanqieVideoFavorites(ctx, f.svc, favs)
	}
	out := make([]MediaCard, 0, len(favs))
	for _, vf := range favs {
		if vf.SeriesID == "" {
			continue
		}
		badge := "番茄"
		if vf.IsComic() {
			badge = "漫剧"
		}
		totalEps := vf.EpisodeCount
		subtitle := "番茄收藏"
		if totalEps > 0 {
			subtitle = "共" + strconv.Itoa(totalEps) + "集"
		}
		var ep, progressSec int
		var watchedAt *time.Time
		if hm != nil && hm.hist != nil {
			if e, ok := hm.hist.Get(vf.SeriesID); ok && e.EpisodeIndex > 0 {
				ep = e.EpisodeIndex
				progressSec = int(e.Position.Seconds())
				subtitle = "看到第" + strconv.Itoa(e.EpisodeIndex) + "集"
				totalEps = cmp.Or(vf.EpisodeCount, e.EpisodeCount)
				if !e.UpdatedAt.IsZero() {
					at := e.UpdatedAt.UTC()
					watchedAt = &at
				}
			}
		}
		if watchedAt == nil {
			ts := vf.UpdatedAt
			if vf.CollectedAt.After(ts) {
				ts = vf.CollectedAt
			}
			if !ts.IsZero() {
				at := ts.UTC()
				watchedAt = &at
			}
		}
		out = append(out, MediaCard{
			Source:        ModeHongguo,
			ID:            vf.SeriesID,
			Title:         firstNonEmptyString(vf.Title, "剧集 "+vf.SeriesID),
			Subtitle:      subtitle,
			Cover:         f.e.ImageURL(ModeHongguo, vf.CoverURL),
			CoverFormat:   hgCoverFormat(vf.CoverURL),
			Aspect:        Aspect3x4,
			Badge:         badge,
			Episode:       ep,
			TotalEpisodes: totalEps,
			ProgressSec:   progressSec,
			WatchedAt:     watchedAt,
			IsVertical:    true,
			Extra: map[string]any{
				"contentType": vf.ContentType,
				"favSource":   "fanqie",
				"fanqieOnly":  true,
			},
		})
	}
	return out
}

func fqBuiltin(sourceID string) bool { return sourceID == "" || sourceID == fq.BuiltinSourceID }

func (f *fanqieMode) book(ctx context.Context, id string, refresh bool) (fq.BookDetail, error) {
	if !refresh {
		if b, ok := f.books.get(id); ok {
			return b, nil
		}
	}
	b, err := f.svc.BookDetail(ctx, fq.BuiltinSourceID, id)
	if err != nil {
		if refresh {
			if prev, ok := f.books.get(id); ok {
				return prev, nil
			}
		}
		return fq.BookDetail{}, err
	}
	f.books.put(id, *b)
	return *b, nil
}

func (f *fanqieMode) directory(ctx context.Context, id string, refresh bool) (fq.Directory, error) {
	if !refresh {
		if d, ok := f.dirs.get(id); ok {
			return d, nil
		}
	}
	d, err := f.svc.Directory(ctx, fq.BuiltinSourceID, id, refresh)
	if err != nil {
		if prev, ok := f.dirs.get(id); ok {
			return prev, nil
		}
		if stale, ok := f.svc.StaleDirectory(fq.BuiltinSourceID, id); ok {
			f.dirs.put(id, *stale)
			return *stale, nil
		}
		return fq.Directory{}, err
	}
	if len(d.Chapters) == 0 {
		return fq.Directory{}, errNotFound("这本书还没有可读的章节")
	}
	f.dirs.put(id, *d)
	return *d, nil
}

func fqDirectoryBehindBook(d fq.Directory, b fq.BookDetail) bool {
	if b.ChapterCount > len(d.Chapters) || len(b.Chapters) > len(d.Chapters) {
		return true
	}
	if b.LastChapterID != "" && chapterIndex(d, b.LastChapterID) < 0 {
		return true
	}
	return false
}

func (f *fanqieMode) bookStatusFor(ctx context.Context, bookID string, d fq.Directory, fetchIfMissing, refreshBook bool) string {
	if st := fqStatus(d.CreationStatus, ""); st != "" {
		return st
	}
	if fetchIfMissing {
		if b, err := f.book(ctx, bookID, refreshBook); err == nil {
			if st := fqStatus(b.CreationStatus, b.Status); st != "" {
				return st
			}
		}
	}
	if b, ok := f.books.get(bookID); ok {
		if st := fqStatus(b.CreationStatus, b.Status); st != "" {
			return st
		}
	}
	return ""
}

// Detail is the book: its blurb, 加入书架, and its table of contents as the
// one route's episodes. ResumeRouteID is set only when the book has been read,
// and ResumeEpisodeIndex is then the chapter it was left on.
func (f *fanqieMode) Detail(ctx context.Context, q DetailQuery) (Detail, error) {
	b, err := f.book(ctx, q.ID, q.Refresh)
	if err != nil {
		return Detail{}, err
	}
	d, err := f.directory(ctx, q.ID, q.Refresh)
	if err != nil {
		return Detail{}, err
	}
	if !q.Refresh && fqDirectoryBehindBook(d, b) {
		if fresh, ferr := f.directory(ctx, q.ID, true); ferr == nil {
			d = fresh
		}
	}
	eps := make([]Episode, len(d.Chapters))
	for i, ch := range d.Chapters {
		title := ch.Title
		if ch.Locked {
			title += " 🔒"
		}
		eps[i] = Episode{Index: i, ID: ch.ItemID, Title: title}
	}
	card := f.bookCards([]fq.BookSummary{b.BookSummary})
	if len(card) == 0 {
		return Detail{}, errNotFound("找不到这本书")
	}
	card[0].TotalEpisodes = len(eps)
	det := Detail{
		Card: card[0], Description: b.Abstract, Tags: nonEmpty(b.Category, fqStatus(b.CreationStatus, b.Status), fqWords(b.WordCount)),
		Routes:     []Route{{ID: fqTOCRoute, Name: "目录", Episodes: eps}},
		CanCollect: true,
	}
	if it, ok := f.svc.GetShelfItem(fq.BuiltinSourceID, q.ID); ok {
		det.Collected = it.InShelf
		if det.Card.Score == "" && it.Score != "" {
			det.Card.Score = fq.NormalizeBookScore(it.Score)
		}
		if i := chapterIndex(d, it.LastItemID); i >= 0 {
			det.ResumeRouteID, det.ResumeEpisodeIndex = fqTOCRoute, i
		}
	}
	return det, nil
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// fqStatus is the desktop's fqStatusLabel: the site sends codes or words.
func fqStatus(creation, status string) string {
	switch firstNonEmptyString(creation, status) {
	case "0", "完结", "已完结", "完本":
		return "已完结"
	case "1", "连载", "连载中", "更新中":
		return "连载中"
	}
	return ""
}

func fqWords(n int64) string {
	switch {
	case n >= 10000:
		return fmt.Sprintf("%.1f 万字", float64(n)/10000)
	case n > 0:
		return fmt.Sprintf("%d 字", n)
	}
	return ""
}

func chapterIndex(d fq.Directory, itemID string) int {
	if itemID == "" {
		return -1
	}
	for i, ch := range d.Chapters {
		if ch.ItemID == itemID {
			return i
		}
	}
	return -1
}

// Interact's collect puts the book on the shelf or takes it off.
func (f *fanqieMode) Interact(ctx context.Context, in Interaction) (PlayActions, error) {
	if in.Action != "collect" {
		return PlayActions{}, ErrUnsupported("番茄小说只能加入书架")
	}
	if !in.On {
		if err := f.svc.RemoveFromShelf(fq.BuiltinSourceID, in.ID); err != nil {
			return PlayActions{}, err
		}
		return PlayActions{CanCollect: true}, nil
	}
	b, err := f.book(ctx, in.ID, false)
	if err != nil {
		return PlayActions{}, err
	}
	if _, err := f.svc.AddToShelf(f.shelfMeta(b)); err != nil {
		return PlayActions{}, err
	}
	return PlayActions{CanCollect: true, Collected: true}, nil
}

func (f *fanqieMode) shelfMeta(b fq.BookDetail) fq.ShelfItem {
	n := b.ChapterCount
	if d, ok := f.dirs.get(b.BookID); ok {
		n = len(d.Chapters)
	}
	return fq.ShelfItem{
		BookID: b.BookID, SourceID: fq.BuiltinSourceID, Title: b.Title, Author: b.Author,
		CoverURL: b.CoverURL, Category: b.Category, Score: fq.NormalizeBookScore(b.Score), ChapterTotal: n,
	}
}

// ReadChapter is GET /api/v1/fanqie/chapter: one chapter as paragraphs, where
// it sits in the book, and (for the chapter the book was left on) the
// paragraph to resume at.
type ReadChapter struct {
	BookID     string   `json:"bookId"`
	BookTitle  string   `json:"bookTitle"`
	ItemID     string   `json:"itemId"`
	Title      string   `json:"title"`
	Index      int      `json:"index"`
	Total      int      `json:"total"`
	PrevID     string   `json:"prevId"`
	NextID     string   `json:"nextId"`
	Paragraphs []string `json:"paragraphs"`
	Paragraph  int      `json:"paragraph"`
	// Locked chapters carry no text; Notice says why. Notice also warns when
	// the site's private-use font left glyphs undecoded.
	Locked bool   `json:"locked"`
	Notice string `json:"notice"`
	// Images are the chapter's pictures, each in the empty paragraph at its
	// Index (a reader plugin's illustrations and comic pages, #1104).
	Images []ReadImage `json:"images,omitempty"`
	// BookStatus is "已完结" or "连载中" when known so the reader only labels
	// a genuinely completed book as "全书完" (#1319).
	BookStatus string `json:"bookStatus,omitempty"`
}

// ReadImage is a picture of a chapter: Paragraphs[Index] is the empty
// paragraph it takes, URL is behind the core's image proxy, and Ratio is its
// height over its width (0 when unknown).
type ReadImage struct {
	Index int     `json:"index"`
	URL   string  `json:"url"`
	Ratio float64 `json:"ratio,omitempty"`
}

// ReadProgress is POST /api/v1/fanqie/progress.
type ReadProgress struct {
	BookID    string `json:"bookId"`
	ItemID    string `json:"itemId"`
	Paragraph int    `json:"paragraph"`
	Offset    int    `json:"offset,omitempty"`
}

// Chapter reads itemID of bookID; an empty itemID is where the book was
// left, else its first chapter.
func (f *fanqieMode) Chapter(ctx context.Context, bookID, itemID string) (ReadChapter, error) {
	return f.ChapterWithRefresh(ctx, bookID, itemID, false)
}

// ChapterWithRefresh reads itemID of bookID, optionally bypassing cached
// directories when refresh is true. When landing on the last cached chapter
// of a non-completed book (or when itemID is absent from a cached TOC), it
// refreshes the catalog from upstream so newly published chapters appear (#1319).
func (f *fanqieMode) ChapterWithRefresh(ctx context.Context, bookID, itemID string, refresh bool) (ReadChapter, error) {
	if bookID == "" {
		return ReadChapter{}, errBadRequest("缺少 book")
	}
	refreshed := refresh
	d, err := f.directory(ctx, bookID, refresh)
	if err != nil {
		return ReadChapter{}, err
	}
	resume := -1
	if it, ok := f.svc.GetShelfItem(fq.BuiltinSourceID, bookID); ok && it.LastItemID != "" && (itemID == "" || itemID == it.LastItemID) {
		itemID, resume = it.LastItemID, it.ParagraphIndex
	}
	i := chapterIndex(d, itemID)
	if itemID == "" {
		i = 0
	}
	if i < 0 && !refreshed {
		if fresh, ferr := f.directory(ctx, bookID, true); ferr == nil {
			d = fresh
			refreshed = true
			i = chapterIndex(d, itemID)
		}
	}
	if i < 0 {
		return ReadChapter{}, errNotFound("目录里没有这一章")
	}
	bookStatus := f.bookStatusFor(ctx, bookID, d, i+1 >= len(d.Chapters), false)
	if i+1 >= len(d.Chapters) && !refreshed && bookStatus != "已完结" {
		if fresh, ferr := f.directory(ctx, bookID, true); ferr == nil {
			d = fresh
			refreshed = true
			if idx := chapterIndex(d, itemID); idx >= 0 {
				i = idx
			} else if itemID == "" && len(d.Chapters) > 0 {
				i = 0
			}
			bookStatus = f.bookStatusFor(ctx, bookID, d, i+1 >= len(d.Chapters), true)
		}
	} else if refreshed {
		if st := f.bookStatusFor(ctx, bookID, d, i+1 >= len(d.Chapters), true); st != "" {
			bookStatus = st
		}
	}
	meta := d.Chapters[i]
	out := ReadChapter{
		BookID: bookID, ItemID: meta.ItemID, Title: meta.Title,
		Index: i, Total: len(d.Chapters), Paragraph: max(resume, 0),
		BookStatus: bookStatus,
	}
	if b, ok := f.books.get(bookID); ok {
		out.BookTitle = b.Title
	}
	if i > 0 {
		out.PrevID = d.Chapters[i-1].ItemID
	}
	if i+1 < len(d.Chapters) {
		out.NextID = d.Chapters[i+1].ItemID
	}
	ch, err := f.svc.Chapter(ctx, fq.BuiltinSourceID, bookID, meta.ItemID, false)
	if err != nil {
		return ReadChapter{}, err
	}
	out.Title = firstNonEmptyString(ch.Title, meta.Title)
	switch {
	case ch.Locked || len(ch.Paragraphs) == 0:
		out.Locked = true
		out.Notice = "这一章需要在番茄小说 App 里购买或登录后才能读"
	default:
		out.Paragraphs = ch.Paragraphs
		for i := range ch.Paragraphs { // a publication's pictures (#1218)
			if im, ok := ch.Images[i]; ok {
				if u := f.e.readerImageURL(ModeFanqie, im.URL); u != "" {
					out.Images = append(out.Images, ReadImage{Index: i, URL: u, Ratio: im.Ratio})
				}
			}
		}
		if ch.FontUnmapped {
			out.Notice = "这一章用了番茄的加密字体，有些字显示不出来"
		}
	}
	if out.Paragraph >= len(out.Paragraphs) {
		out.Paragraph = 0
	}
	return out, nil
}

// SaveProgress records the chapter and paragraph the reader is on, which
// also puts the book in 最近在读.
func (f *fanqieMode) SaveProgress(ctx context.Context, p ReadProgress) error {
	if p.BookID == "" || p.ItemID == "" {
		return errBadRequest("缺少 bookId 或 itemId")
	}
	item := fq.ShelfItem{BookID: p.BookID, SourceID: fq.BuiltinSourceID, ParagraphIndex: max(p.Paragraph, 0), LastItemID: p.ItemID}
	if b, err := f.book(ctx, p.BookID, false); err == nil {
		meta := f.shelfMeta(b)
		item.Title, item.Author, item.CoverURL, item.Category, item.Score, item.ChapterTotal = meta.Title, meta.Author, meta.CoverURL, meta.Category, meta.Score, meta.ChapterTotal
	}
	if d, ok := f.dirs.get(p.BookID); ok {
		if i := chapterIndex(d, p.ItemID); i >= 0 {
			item.LastTitle, item.LastOrder = d.Chapters[i].Title, i+1
		}
	}
	if _, err := f.svc.SetProgress(item); err != nil {
		return err
	}
	if st := f.svc.AuthStatus(); st.Authenticated && !st.Expired {
		f.svc.UploadCloudProgressAsync(fq.CloudProgressUpload{
			SourceID:       fq.BuiltinSourceID,
			BookID:         p.BookID,
			BookTitle:      item.Title,
			CoverURL:       item.CoverURL,
			ItemID:         p.ItemID,
			ChapterTitle:   item.LastTitle,
			ChapterOrder:   item.LastOrder,
			ChapterTotal:   item.ChapterTotal,
			ParagraphIndex: item.ParagraphIndex,
			ReadAt:         time.Now().UTC(),
		}, 10*time.Second, nil)
	}
	// As the desktop records it (fqRecordHubProgress), so 继续观看 lists the book on both.
	ref, _ := strconv.ParseInt(p.ItemID, 10, 64)
	f.e.hub.Record(hub.Item{
		Source: hub.Fanqie, ID: p.BookID, Episode: item.LastOrder, Ref: ref,
		Title: item.Title, Author: item.Author, Cover: item.CoverURL, WatchedAt: time.Now(),
	})
	return nil
}

func (c *Core) fanqie() (*fanqieMode, error) {
	a, err := c.modeLocked(ModeFanqie)
	if err != nil {
		return nil, err
	}
	f, ok := a.(*fanqieMode)
	if !ok {
		return nil, ErrUnsupported("番茄小说尚未接入")
	}
	return f, nil
}

func (c *Core) fqChapter(r *http.Request) (any, error) {
	f, err := c.fanqie()
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	refresh := q.Get("refresh") == "1" || q.Get("refresh") == "true"
	return f.ChapterWithRefresh(r.Context(), q.Get("book"), q.Get("item"), refresh)
}

func (c *Core) fqProgress(r *http.Request) (any, error) {
	var p ReadProgress
	if err := decodeBody(r, &p); err != nil {
		return nil, err
	}
	f, err := c.fanqie()
	if err != nil {
		return nil, err
	}
	if err := f.SaveProgress(r.Context(), p); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

// FanqieAudioTone is one official Fanqie AI reading voice in GET /api/v1/fanqie/audio/tones.
type FanqieAudioTone struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	DisplayName string `json:"displayName"`
	Description string `json:"description,omitempty"`
	Badge       string `json:"badge,omitempty"`
	MultiTone   bool   `json:"multiTone,omitempty"`
	Gender      int    `json:"gender,omitempty"`
}

// FanqieAudioTones is GET /api/v1/fanqie/audio/tones.
type FanqieAudioTones struct {
	BookID        string            `json:"bookId"`
	DefaultToneID int64             `json:"defaultToneId"`
	TTSStatus     string            `json:"ttsStatus,omitempty"`
	Tones         []FanqieAudioTone `json:"tones"`
}

// FanqieAudioPlay is GET /api/v1/fanqie/audio/play.
type FanqieAudioPlay struct {
	SessionID  string     `json:"sessionId"`
	BookID     string     `json:"bookId"`
	ItemID     string     `json:"itemId"`
	ToneID     int64      `json:"toneId"`
	ToneTitle  string     `json:"toneTitle"`
	StreamURL  string     `json:"streamUrl"`
	DurationMS int64      `json:"durationMs"`
	Codec      string     `json:"codec,omitempty"`
	Bitrate    int        `json:"bitrate,omitempty"`
	Size       int64      `json:"size,omitempty"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
}

// FanqieAudioStreamRequest is POST /api/v1/fanqie/audio/stream.
type FanqieAudioStreamRequest struct {
	SessionID               string         `json:"sessionId,omitempty"`
	BookID                  string         `json:"bookId"`
	ItemID                  string         `json:"itemId"`
	ToneID                  int64          `json:"toneId,omitempty"`
	TaskID                  string         `json:"taskId,omitempty"`
	StartPoint              map[string]any `json:"startPoint,omitempty"`
	StartPointV2            map[string]any `json:"startPointV2,omitempty"`
	IsLocalBook             bool           `json:"isLocalBook,omitempty"`
	BlockReaderSentencePart bool           `json:"blockReaderSentencePart,omitempty"`
}

// FanqieAudioStreamSegment is one proxied audio segment inside FanqieAudioStream.
type FanqieAudioStreamSegment struct {
	PartNo            int    `json:"partNo"`
	SentenceIndex     int    `json:"sentenceIndex"`
	DurationMS        int64  `json:"durationMs"`
	PredictDurationMS int64  `json:"predictDurationMs,omitempty"`
	StreamURL         string `json:"streamUrl"`
	ParaIndex         int    `json:"paraIndex,omitempty"`
	HasParaIndex      bool   `json:"hasParaIndex,omitempty"`
	StartOffset       int    `json:"startOffset,omitempty"`
	EndOffset         int    `json:"endOffset,omitempty"`
	Text              string `json:"text,omitempty"`
}

// FanqieAudioStream is the response of POST /api/v1/fanqie/audio/stream.
type FanqieAudioStream struct {
	SessionID           string                     `json:"sessionId"`
	BookID              string                     `json:"bookId"`
	ItemID              string                     `json:"itemId"`
	ToneID              int64                      `json:"toneId"`
	ToneTitle           string                     `json:"toneTitle"`
	OffAudio            *FanqieAudioPlay           `json:"offAudio,omitempty"`
	TaskID              string                     `json:"taskId,omitempty"`
	Segments            []FanqieAudioStreamSegment `json:"segments"`
	IsEnd               bool                       `json:"isEnd"`
	Status              int                        `json:"status,omitempty"`
	ReqGapMS            int                        `json:"reqGapMs,omitempty"`
	PredictDurationMS   int64                      `json:"predictDurationMs,omitempty"`
	StartSentenceIndex  int                        `json:"startSentenceIndex,omitempty"`
	NotSupportAudioSync bool                       `json:"notSupportAudioSync,omitempty"`
}

func fqAudioError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, fq.ErrInvalidID):
		return errBadRequest("book 或 item 参数无效")
	case errors.Is(err, fq.ErrAuthRequired):
		return ErrNeedLogin("请先登录番茄小说账号后再使用逐句流式合成")
	case errors.Is(err, fq.ErrStreamTTSAccountGate):
		return ErrNeedLogin("当前番茄账号暂未开放逐句流式合成，请使用整章官方朗读")
	case errors.Is(err, fq.ErrNoChapterAudio):
		// The client streams such a chapter instead (POST .../audio/stream).
		return &Error{Status: http.StatusNotFound, Code: "no_chapter_audio", Message: "这一章暂无该音色的整章音频", Action: ActionNone}
	case errors.Is(err, fq.ErrNotFound), errors.Is(err, fq.ErrNoAudioProduct), errors.Is(err, fq.ErrToneNotFound):
		return errNotFound(err.Error())
	default:
		return ErrUpstream(err)
	}
}

// AudioTones returns the book-level official AI reading tone catalog.
func (f *fanqieMode) AudioTones(ctx context.Context, bookID string) (FanqieAudioTones, error) {
	bookID = strings.TrimSpace(bookID)
	if bookID == "" {
		return FanqieAudioTones{}, errBadRequest("缺少 book")
	}
	info, err := f.svc.AudioToneInfo(ctx, bookID)
	if err != nil {
		return FanqieAudioTones{}, fqAudioError(err)
	}
	defaultToneID := fq.DefaultAudioToneID
	if t, ok := fq.ResolveAudioTone(info.TTSTones, fq.DefaultAudioToneID); ok {
		defaultToneID = t.ID
	}
	tones := make([]FanqieAudioTone, 0, len(info.TTSTones))
	for _, t := range info.TTSTones {
		tones = append(tones, FanqieAudioTone{
			ID:          t.ID,
			Title:       t.Title,
			DisplayName: t.DisplayName(),
			Description: t.Description,
			Badge:       t.Badge,
			MultiTone:   t.IsMultiTone,
			Gender:      t.Gender,
		})
	}
	return FanqieAudioTones{
		BookID:        firstNonEmptyString(info.BookID, bookID),
		DefaultToneID: defaultToneID,
		TTSStatus:     info.TTSStatus,
		Tones:         tones,
	}, nil
}

func (f *fanqieMode) exposeAudioPlay(ctx context.Context, scope *PlayScope, bookID, itemID string, info *fq.AudioPlayInfo) (FanqieAudioPlay, error) {
	opts := media.StreamOptions{
		Client:     f.svc.MediaClient(),
		DecryptKey: info.DecryptKey,
	}
	if info.BackupURL != "" && info.BackupURL != info.MainURL {
		opts.FallbackSources = []string{info.BackupURL}
	}
	if info.Loudness != 0 || info.Peak != 0 {
		opts.Loudness = media.NewLoudnessMeta(info.Loudness, info.Peak)
	}
	streamURL, err := scope.Stream(ctx, info.MainURL, opts, true)
	if err != nil {
		return FanqieAudioPlay{}, err
	}
	out := FanqieAudioPlay{
		SessionID:  scope.id,
		BookID:     firstNonEmptyString(info.BookID, bookID),
		ItemID:     firstNonEmptyString(info.ItemID, itemID),
		ToneID:     info.ToneID,
		ToneTitle:  info.ToneTitle,
		StreamURL:  streamURL,
		DurationMS: info.Duration.Milliseconds(),
		Codec:      info.Codec,
		Bitrate:    info.Bitrate,
		Size:       info.Size,
	}
	if !info.ExpiresAt.IsZero() {
		exp := info.ExpiresAt.UTC()
		out.ExpiresAt = &exp
	}
	return out, nil
}

// AudioPlay resolves one chapter's official AI reading audio stream and
// exposes it through scope's loopback proxy (handling CENC-AES-CTR decryption).
func (f *fanqieMode) AudioPlay(ctx context.Context, scope *PlayScope, bookID, itemID string, toneID int64) (FanqieAudioPlay, error) {
	bookID = strings.TrimSpace(bookID)
	itemID = strings.TrimSpace(itemID)
	if bookID == "" || itemID == "" {
		return FanqieAudioPlay{}, errBadRequest("缺少 book 或 item")
	}
	info, err := f.svc.AudioPlayInfo(ctx, bookID, itemID, toneID)
	if err != nil {
		return FanqieAudioPlay{}, fqAudioError(err)
	}
	return f.exposeAudioPlay(ctx, scope, bookID, itemID, info)
}

// AudioStream drives one paginated poll of Fanqie's logged-in streaming TTS
// endpoint and proxies each returned segment (or off-audio fallback) through
// scope's loopback media server.
func (f *fanqieMode) AudioStream(ctx context.Context, scope *PlayScope, req FanqieAudioStreamRequest) (FanqieAudioStream, error) {
	bookID := strings.TrimSpace(req.BookID)
	itemID := strings.TrimSpace(req.ItemID)
	if bookID == "" || itemID == "" {
		return FanqieAudioStream{}, errBadRequest("缺少 bookId 或 itemId")
	}
	if req.ToneID < 0 {
		return FanqieAudioStream{}, errBadRequest("toneId 参数无效")
	}
	res, err := f.svc.StreamTTSItem(ctx, fq.StreamTTSRequest{
		BookID:                  bookID,
		ItemID:                  itemID,
		ToneID:                  req.ToneID,
		TaskID:                  strings.TrimSpace(req.TaskID),
		StartPoint:              req.StartPoint,
		StartPointV2:            req.StartPointV2,
		IsLocalBook:             req.IsLocalBook,
		BlockReaderSentencePart: req.BlockReaderSentencePart,
	})
	if err != nil {
		return FanqieAudioStream{}, fqAudioError(err)
	}
	out := FanqieAudioStream{
		SessionID:           scope.id,
		BookID:              firstNonEmptyString(res.BookID, bookID),
		ItemID:              firstNonEmptyString(res.ItemID, itemID),
		ToneID:              res.ToneID,
		ToneTitle:           res.ToneTitle,
		Segments:            []FanqieAudioStreamSegment{},
		NotSupportAudioSync: res.NotSupportAudioSync,
	}
	if res.OffAudio != nil {
		off, err := f.exposeAudioPlay(ctx, scope, out.BookID, out.ItemID, res.OffAudio)
		if err != nil {
			return FanqieAudioStream{}, err
		}
		out.OffAudio = &off
	}
	if sa := res.StreamAudio; sa != nil {
		out.TaskID = sa.TaskID
		out.IsEnd = sa.IsEnd
		out.Status = sa.Status
		out.ReqGapMS = sa.ReqGapMS
		out.PredictDurationMS = sa.PredictAudioDurationMS
		if len(sa.Segments) > 0 {
			out.Segments = make([]FanqieAudioStreamSegment, 0, len(sa.Segments))
		}
		segOpts := media.StreamOptions{
			Client:     f.svc.MediaClient(),
			DecryptKey: sa.DecryptKey,
		}
		for _, seg := range sa.Segments {
			segURL := strings.TrimSpace(seg.URL)
			if segURL == "" {
				continue
			}
			proxied, err := scope.CachedStream(ctx, segURL, segURL, segOpts, true)
			if err != nil {
				return FanqieAudioStream{}, err
			}
			item := FanqieAudioStreamSegment{
				PartNo:            seg.PartNo,
				SentenceIndex:     seg.SentenceIndex,
				DurationMS:        seg.DurationMS,
				PredictDurationMS: seg.PredictDurationMS,
				StreamURL:         proxied,
			}
			if sp := seg.SentencePart; sp != nil {
				item.ParaIndex = sp.ParaIndex
				item.HasParaIndex = sp.HasParaIndex
				item.StartOffset = sp.StartOffset
				item.EndOffset = sp.EndOffset
				item.Text = sp.Text
			}
			out.Segments = append(out.Segments, item)
		}
	}
	if res.UserSelectPoint != nil {
		out.StartSentenceIndex = res.UserSelectPoint.TTSSentenceIndex
	}
	return out, nil
}

func (c *Core) fqAudioTones(r *http.Request) (any, error) {
	f, err := c.fanqie()
	if err != nil {
		return nil, err
	}
	return f.AudioTones(r.Context(), r.URL.Query().Get("book"))
}

func (c *Core) fqAudioPlay(r *http.Request) (any, error) {
	f, err := c.fanqie()
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	var toneID int64
	if rawTone := strings.TrimSpace(q.Get("tone")); rawTone != "" {
		v, perr := strconv.ParseInt(rawTone, 10, 64)
		if perr != nil || v < 0 {
			return nil, errBadRequest("tone 参数无效")
		}
		toneID = v
	}
	scope := newScope(c.env)
	res, err := f.AudioPlay(r.Context(), scope, q.Get("book"), q.Get("item"), toneID)
	if err != nil {
		scope.release()
		return nil, err
	}
	if r.Context().Err() != nil {
		scope.release()
		return nil, r.Context().Err()
	}
	c.addSession(scope, false)
	return res, nil
}

func (c *Core) fqAudioStream(r *http.Request) (any, error) {
	var req FanqieAudioStreamRequest
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	f, err := c.fanqie()
	if err != nil {
		return nil, err
	}
	scope := c.sessionScope(req.SessionID)
	created := false
	if scope == nil {
		scope = newScope(c.env)
		created = true
	}
	res, err := f.AudioStream(r.Context(), scope, req)
	if err != nil {
		if created {
			scope.release()
		}
		return nil, err
	}
	if r.Context().Err() != nil {
		if created {
			scope.release()
		}
		return nil, r.Context().Err()
	}
	if created {
		c.addSession(scope, false)
	}
	return res, nil
}

// chapterServer & chapterRefresher conformance (server.go generic chapter endpoints).
var (
	_ chapterServer    = (*fanqieMode)(nil)
	_ chapterRefresher = (*fanqieMode)(nil)
)
