package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/companion"
	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/plugin"
)

type emptyPluginInstance struct {
	plugin.BaseInstance
}

func (e *emptyPluginInstance) HomeFeed(context.Context, string) (plugin.HomeFeed, error) {
	return plugin.HomeFeed{}, nil
}
func (e *emptyPluginInstance) BrowseCatalog(context.Context, plugin.BrowseQuery) (plugin.BrowsePage, error) {
	return plugin.BrowsePage{}, nil
}
func (e *emptyPluginInstance) ShortDramaFeed(context.Context, string, string, int) (plugin.ShortDramaFeed, error) {
	return plugin.ShortDramaFeed{}, nil
}
func (e *emptyPluginInstance) WatchCalendar(context.Context, string) ([]plugin.CalendarDay, error) {
	return nil, nil
}
func (e *emptyPluginInstance) Detail(context.Context, string) (plugin.WorkDetail, error) {
	return plugin.WorkDetail{}, nil
}
func (e *emptyPluginInstance) Episodes(context.Context, string, int, int) (plugin.EpisodePage, error) {
	return plugin.EpisodePage{}, nil
}
func (e *emptyPluginInstance) AllEpisodes(context.Context, string) ([]plugin.EpisodeItem, error) {
	return nil, nil
}
func (e *emptyPluginInstance) AISearch(context.Context, string, func(string)) (plugin.AISearchResult, error) {
	return plugin.AISearchResult{}, nil
}

func registerEmptyPlugin(a *app, m plugin.Manifest) {
	reg := a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		return &emptyPluginInstance{BaseInstance: plugin.BaseInstance{M: man, Hist: hist}}, nil
	})
	internPluginManifest(m)
}

type pluginResolveCall struct {
	Token      string
	ProviderID string
}

type fakeDPPlugin struct {
	plugin.BaseInstance
	mu           sync.Mutex
	calls        int
	homeCalls    []string
	browseCalls  []plugin.BrowseQuery
	shortCalls   []string
	calCalls     []string
	detailCalls  []string
	resolveCalls []pluginResolveCall
	aiCalls      []string
	danmakuCalls []string
	imported     string
	loggedOut    int
	auth         plugin.AuthInfo
	mediaClient  *http.Client
}

func newFakeDPPlugin() *fakeDPPlugin {
	return &fakeDPPlugin{
		mediaClient: &http.Client{},
		auth: plugin.AuthInfo{
			SignedIn:  false,
			IsGuest:   true,
			QuotaUsed: 30000,
			QuotaMax:  500000,
		},
	}
}

func registerFakeDPPlugin(a *app) *fakeDPPlugin {
	fake := newFakeDPPlugin()
	reg := a.ensurePluginRegistry()
	dm, ok := reg.Manifest("dongpian")
	if !ok {
		dm = plugin.Manifest{
			ID:          "dongpian",
			Name:        "MyDongpian",
			Label:       "懂片帝",
			Aliases:     []string{"dp", "mydongpian", "懂片帝"},
			Group:       plugin.GroupVODDrama,
			AccentColor: "#6366F1",
			Builtin:     true,
			Capabilities: []string{
				plugin.CapHome, plugin.CapCatalog, plugin.CapShortDrama, plugin.CapCalendar,
				plugin.CapDetail, plugin.CapSearch, plugin.CapSuggest, plugin.CapDanmaku,
				plugin.CapAISearch, plugin.CapCookieAuth,
			},
		}
	}
	reg.RegisterCustom(dm, func(m plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: m, Hist: hist}
		return fake, nil
	})
	internPluginManifest(dm)
	return fake
}

func (f *fakeDPPlugin) totalCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeDPPlugin) Reconfigure(plugin.RuntimeConfig) error {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	return nil
}

func (f *fakeDPPlugin) HomeFeed(_ context.Context, cursor string) (plugin.HomeFeed, error) {
	f.mu.Lock()
	f.calls++
	f.homeCalls = append(f.homeCalls, cursor)
	f.mu.Unlock()
	if cursor == "cur_page_2" {
		return plugin.HomeFeed{
			Sections: []plugin.FeedSection{
				{
					ID:       "sec_more",
					Title:    "深夜高分影单",
					Subtitle: "口碑精选电影",
					Cards: []plugin.CatalogCard{
						{ID: "av_movie_2", WorkID: "aw_2", Title: "星际穿越", ContentKind: "movie", Year: 2014, Area: "美国", Score: "9.4", Remarks: "4K修复", Playable: true},
					},
				},
			},
			HasMore: false,
		}, nil
	}
	return plugin.HomeFeed{
		Sections: []plugin.FeedSection{
			{
				ID:       "sec_hot",
				Title:    "大家都在看",
				Subtitle: "实时热播剧集与国漫",
				Cards: []plugin.CatalogCard{
					{ID: "av_fanren_s1", WorkID: "aw_fanren", Title: "凡人修仙传", ContentKind: "anime", Year: 2020, Area: "中国大陆", Genres: []string{"动画", "奇幻"}, Score: "9.2", Remarks: "更新至65集", Playable: true},
					{ID: "av_manchang", WorkID: "aw_manchang", Title: "漫长的季节", ContentKind: "series", Year: 2023, Area: "中国大陆", Genres: []string{"悬疑", "家庭"}, Score: "9.4", Remarks: "全12集", Playable: true},
				},
			},
		},
		NextCursor: "cur_page_2",
		HasMore:    true,
	}, nil
}

func (f *fakeDPPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	f.mu.Lock()
	f.calls++
	f.browseCalls = append(f.browseCalls, q)
	f.mu.Unlock()

	if strings.TrimSpace(q.Query) != "" {
		return plugin.BrowsePage{
			Cards: []plugin.CatalogCard{
				{ID: "av_fanren_s1", WorkID: "aw_fanren", Title: "凡人修仙传", ContentKind: "anime", Year: 2020, Area: "中国大陆", Remarks: "更新至65集", Score: "9.2", Playable: true},
			},
			Page:    max(1, q.Page),
			HasMore: false,
		}, nil
	}
	return plugin.BrowsePage{
		Cards: []plugin.CatalogCard{
			{ID: "av_cat_1", WorkID: "aw_cat_1", Title: "三体动画精选", ContentKind: pluginFirstNonEmpty(q.Kind, "anime"), Year: 2024, Area: pluginFirstNonEmpty(q.Area, "中国大陆"), Remarks: "全集", Score: "8.8", Playable: true},
		},
		Page:    max(1, q.Page),
		HasMore: false,
	}, nil
}

func (f *fakeDPPlugin) Suggest(_ context.Context, prefix string) ([]plugin.Suggestion, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	return []plugin.Suggestion{
		{Label: prefix + "·直达正片", Subtitle: "国漫 2020", VariantID: "av_fanren_s1", Playable: true},
	}, nil
}

func (f *fakeDPPlugin) ShortDramaFeed(_ context.Context, sortBy, cursor string, _ int) (plugin.ShortDramaFeed, error) {
	f.mu.Lock()
	f.calls++
	f.shortCalls = append(f.shortCalls, sortBy+":"+cursor)
	f.mu.Unlock()
	return plugin.ShortDramaFeed{
		Items: []plugin.ShortDramaItem{
			{
				Card: plugin.CatalogCard{
					ID:          "av_sd_1",
					WorkID:      "aw_sd_1",
					Title:       "小苦瓜勇闯东北",
					ContentKind: "short_drama",
					Year:        2026,
					Area:        "中国大陆",
					Remarks:     "全80集",
					Playable:    true,
				},
				Entry: plugin.PlaybackEntry{
					EpisodeID:       "ep_sd_1",
					Token:           "tok_sd_ep1",
					DisplayName:     "第1集",
					EpisodeNumber:   1,
					ProviderID:      "official-o",
					PlayFrom:        "hongguo",
					ResolveRequired: true,
				},
			},
		},
		HasMore: false,
	}, nil
}

func (f *fakeDPPlugin) WatchCalendar(_ context.Context, kind string) ([]plugin.CalendarDay, error) {
	f.mu.Lock()
	f.calls++
	f.calCalls = append(f.calCalls, kind)
	f.mu.Unlock()
	return []plugin.CalendarDay{
		{
			Day:   "周一",
			Label: "周一更新档",
			Cards: []plugin.CatalogCard{
				{ID: "av_mon_1", Title: "仙逆", ContentKind: "anime", Remarks: "更新至76集", Playable: true},
			},
		},
		{
			Day:   "周五",
			Label: "周五黄金档",
			Cards: []plugin.CatalogCard{
				{ID: "av_fri_1", Title: "吞噬星空", ContentKind: "anime", Remarks: "更新至160集", Playable: true},
			},
		},
	}, nil
}

func (f *fakeDPPlugin) Detail(_ context.Context, variantID string) (plugin.WorkDetail, error) {
	f.mu.Lock()
	f.calls++
	f.detailCalls = append(f.detailCalls, variantID)
	f.mu.Unlock()
	if variantID == "av_fanren_s2" {
		return plugin.WorkDetail{
			Card: plugin.CatalogCard{
				ID:          "av_fanren_s2",
				WorkID:      "aw_fanren",
				Title:       "凡人修仙传 星海飞驰篇",
				ContentKind: "anime",
				Year:        2023,
				Area:        "中国大陆",
				Score:       "9.5",
			},
			Description:         "韩立踏入乱星海开启全新修仙征途。",
			CurrentEpisodeCount: 3,
			TotalEpisodeCount:   3,
			EpisodeProgressText: "全3集",
			Variants: []plugin.SeasonVariant{
				{ID: "av_fanren_s1", Title: "凡人修仙传", Season: "第一季"},
				{ID: "av_fanren_s2", Title: "凡人修仙传 星海飞驰篇", Season: "第二季"},
			},
		}, nil
	}
	return plugin.WorkDetail{
		Card: plugin.CatalogCard{
			ID:          variantID,
			WorkID:      "aw_fanren",
			Title:       onOff(variantID == "av_sd_1", "小苦瓜勇闯东北", "凡人修仙传"),
			ContentKind: onOff(variantID == "av_sd_1", "short_drama", "anime"),
			Year:        2020,
			Area:        "中国大陆",
			Genres:      []string{"动画", "奇幻"},
			Actors:      []string{"钱文青"},
			Directors:   []string{"伍镇焯"},
			Score:       "9.2",
		},
		Description:         "一个普通山村穷小子偶然踏入修行之路的故事。",
		CurrentEpisodeCount: 65,
		TotalEpisodeCount:   65,
		EpisodeProgressText: "更新至65集",
		Variants: []plugin.SeasonVariant{
			{ID: "av_fanren_s1", Title: "凡人修仙传", Season: "第一季"},
			{ID: "av_fanren_s2", Title: "凡人修仙传 星海飞驰篇", Season: "第二季"},
		},
	}, nil
}

func (f *fakeDPPlugin) Episodes(ctx context.Context, variantID string, offset, limit int) (plugin.EpisodePage, error) {
	all, err := f.AllEpisodes(ctx, variantID)
	if err != nil {
		return plugin.EpisodePage{}, err
	}
	end := min(len(all), offset+max(1, limit))
	if offset >= len(all) {
		return plugin.EpisodePage{TotalCount: len(all)}, nil
	}
	return plugin.EpisodePage{
		Episodes:   all[offset:end],
		Offset:     offset,
		Limit:      limit,
		TotalCount: len(all),
		HasMore:    end < len(all),
	}, nil
}

func (f *fakeDPPlugin) AllEpisodes(_ context.Context, variantID string) ([]plugin.EpisodeItem, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if variantID == "av_sd_1" {
		return []plugin.EpisodeItem{
			{ID: "ep_sd_1", Number: 1, Title: "第1集", Token: "tok_sd_ep1"},
			{ID: "ep_sd_2", Number: 2, Title: "第2集", Token: "tok_sd_ep2"},
		}, nil
	}
	count := 65
	if variantID == "av_fanren_s2" {
		count = 3
	}
	eps := make([]plugin.EpisodeItem, count)
	for i := range count {
		no := i + 1
		eps[i] = plugin.EpisodeItem{
			ID:     fmt.Sprintf("%s_ep_%d", variantID, no),
			Number: no,
			Title:  fmt.Sprintf("第%d集", no),
			Token:  fmt.Sprintf("tok_%s_%d", variantID, no),
		}
	}
	return eps, nil
}

func (f *fakeDPPlugin) ResolveEpisode(_ context.Context, episodeToken string) (plugin.EpisodeResolve, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	return plugin.EpisodeResolve{
		EpisodeID:        "epid_" + episodeToken,
		EpisodeToken:     episodeToken,
		DisplayName:      "正片",
		NextEpisodeToken: episodeToken + "_next",
		Lines:            fakeDPLines(),
	}, nil
}

func (f *fakeDPPlugin) ResolveLine(_ context.Context, ticket string) (plugin.LineOption, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if ticket == "tk_4k" {
		return plugin.LineOption{
			ID:         "resolved:" + ticket,
			ProviderID: "bytevod-lv5",
			Label:      "专享4K-Y",
			URL:        "https://cdn.example.com/" + ticket + ".mp4",
			URLKind:    "mp4",
		}, nil
	}
	return plugin.LineOption{
		ID:         "resolved:" + ticket,
		ProviderID: "bytevod-lv3",
		Label:      "1080P-官方S",
		URL:        "https://cdn.example.com/" + ticket + ".mp4",
		URLKind:    "mp4",
	}, nil
}

func (f *fakeDPPlugin) MediaClient() *http.Client { return f.mediaClient }

func fakeDPLines() []plugin.LineOption {
	return []plugin.LineOption{
		{ID: "l_s", ProviderID: "bytevod-lv3", Label: "1080P-官方S", URL: "resolve://tk_s", URLKind: "resolve_ticket", ResolveRequired: true, PreferenceWeight: 1000, Quality: "1080P"},
		{ID: "l_4k", ProviderID: "bytevod-lv5", Label: "专享4K-Y", URL: "resolve://tk_4k", URLKind: "resolve_ticket", ResolveRequired: true, PreferenceWeight: 980, Quality: "4K"},
		{ID: "l_md", ProviderID: "mdzy", Label: "魔都资源", URL: "https://play.example.com/index.m3u8", URLKind: "m3u8", ResolveRequired: false, PreferenceWeight: 600, Quality: "HD"},
	}
}

func (f *fakeDPPlugin) ResolvePlayable(_ context.Context, episodeToken, preferredProviderID string) (plugin.ResolvedStream, error) {
	f.mu.Lock()
	f.calls++
	f.resolveCalls = append(f.resolveCalls, pluginResolveCall{Token: episodeToken, ProviderID: preferredProviderID})
	f.mu.Unlock()

	lines := fakeDPLines()
	chosen := lines[0]
	for _, l := range lines {
		if preferredProviderID != "" && strings.EqualFold(l.ProviderID, preferredProviderID) {
			chosen = l
			break
		}
	}
	if preferredProviderID == "official-o" {
		chosen = plugin.LineOption{ID: "l_o", ProviderID: "official-o", Label: "1080P-专享O", URLKind: "mp4"}
	}
	kind := "mp4"
	if chosen.URLKind == "m3u8" {
		kind = "m3u8"
	}
	return plugin.ResolvedStream{
		StreamURL:        fmt.Sprintf("https://cdn.example.com/%s/%s.%s", chosen.ProviderID, episodeToken, kind),
		URLKind:          kind,
		ProviderID:       chosen.ProviderID,
		Label:            chosen.Label,
		EpisodeID:        "epid_" + episodeToken,
		EpisodeToken:     episodeToken,
		DisplayName:      "正片",
		NextEpisodeToken: "tok_sd_ep2",
		Lines:            lines,
	}, nil
}

func (f *fakeDPPlugin) Danmaku(_ context.Context, episodeID string) ([]plugin.DanmakuItem, error) {
	f.mu.Lock()
	f.calls++
	f.danmakuCalls = append(f.danmakuCalls, episodeID)
	f.mu.Unlock()
	return []plugin.DanmakuItem{
		{TimeMs: 1200, Text: "韩天尊名场面来了", Color: 0xFFFFFF, Mode: 1},
		{TimeMs: 2500, Text: "高燃预警", Color: 0xFF6B6B, Mode: 5},
	}, nil
}

func (f *fakeDPPlugin) AISearch(_ context.Context, prompt string, onDelta func(string)) (plugin.AISearchResult, error) {
	f.mu.Lock()
	f.calls++
	f.aiCalls = append(f.aiCalls, prompt)
	f.mu.Unlock()
	if onDelta != nil {
		onDelta("根据你描述的修仙逆袭设定，")
		onDelta("首推《凡人修仙传》与高分悬疑剧《漫长的季节》。")
	}
	return plugin.AISearchResult{
		Answer: "根据你描述的修仙逆袭设定，首推《凡人修仙传》与高分悬疑剧《漫长的季节》。",
		Cards: []plugin.CatalogCard{
			{ID: "av_fanren_s1", WorkID: "aw_fanren", Title: "凡人修仙传", ContentKind: "anime", Year: 2020, Area: "中国大陆", Remarks: "更新至65集", Score: "9.2", Playable: true},
			{ID: "av_manchang", WorkID: "aw_manchang", Title: "漫长的季节", ContentKind: "series", Year: 2023, Area: "中国大陆", Remarks: "全12集", Score: "9.4", Playable: true},
		},
	}, nil
}

func (f *fakeDPPlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.auth, nil
}

func (f *fakeDPPlugin) ImportCookie(raw string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.imported = raw
	f.auth = plugin.AuthInfo{
		SignedIn:  true,
		IsGuest:   false,
		UserID:    "u_dp_1",
		Nickname:  "影迷阿哲",
		QuotaUsed: 60000,
		QuotaMax:  2000000,
	}
	return nil
}

func (f *fakeDPPlugin) Logout(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.loggedOut++
	f.auth = plugin.AuthInfo{
		SignedIn:  false,
		IsGuest:   true,
		QuotaUsed: 30000,
		QuotaMax:  500000,
	}
	return nil
}

func novaVODTestManifest() plugin.Manifest {
	return plugin.Manifest{
		ID:          "novavod",
		Version:     "1.0.0",
		Name:        "MyNova",
		Label:       "新影视",
		Aliases:     []string{"nova"},
		Group:       plugin.GroupVODDrama,
		AccentColor: "#14B8A6",
		Capabilities: []string{
			plugin.CapHome,
			plugin.CapCatalog,
			plugin.CapDetail,
			plugin.CapSearch,
		},
		Channels: []plugin.ChannelSpec{
			{ID: "home", Title: "推荐", Kind: "shelves"},
			{ID: "catalog", Title: "影视库", Kind: "grid"},
		},
		Routes: []plugin.RouteSpec{
			{ID: "nova-bd", Name: "极速蓝光", ProviderID: "nova-bd"},
			{ID: "nova-cdn", Name: "海外直连", ProviderID: "nova-cdn"},
		},
	}
}

type fakeNovaPlugin struct {
	plugin.BaseInstance
	mu           sync.Mutex
	browseCalls  []plugin.BrowseQuery
	resolveCalls []pluginResolveCall
}

func registerFakeNovaPlugin(a *app) *fakeNovaPlugin {
	m := novaVODTestManifest()
	fake := &fakeNovaPlugin{}
	reg := a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	return fake
}

func (f *fakeNovaPlugin) HomeFeed(context.Context, string) (plugin.HomeFeed, error) {
	return plugin.HomeFeed{
		Sections: []plugin.FeedSection{
			{
				ID:       "nv_hot",
				Title:    "新影视热播",
				Subtitle: "院线大片与独播剧集",
				Cards: []plugin.CatalogCard{
					{ID: "nv_dune2", Title: "沙丘2", ContentKind: "movie", Year: 2024, Area: "美国", Score: "8.9", Remarks: "IMAX版", Playable: true},
					{ID: "nv_qing2", Title: "庆余年第二季", ContentKind: "series", Year: 2024, Area: "中国大陆", Score: "8.6", Remarks: "全36集", Playable: true},
				},
			},
		},
	}, nil
}

func (f *fakeNovaPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	f.mu.Lock()
	f.browseCalls = append(f.browseCalls, q)
	f.mu.Unlock()
	if strings.TrimSpace(q.Query) != "" {
		return plugin.BrowsePage{
			Cards: []plugin.CatalogCard{
				{ID: "nv_dune2", Title: "沙丘2", ContentKind: "movie", Year: 2024, Area: "美国", Remarks: "IMAX版", Score: "8.9", Playable: true},
			},
			Page: 1,
		}, nil
	}
	return plugin.BrowsePage{
		Cards: []plugin.CatalogCard{
			{ID: "nv_qing2", Title: "庆余年第二季", ContentKind: "series", Year: 2024, Area: "中国大陆", Remarks: "全36集", Score: "8.6", Playable: true},
		},
		Page: 1,
	}, nil
}

func (f *fakeNovaPlugin) Detail(_ context.Context, variantID string) (plugin.WorkDetail, error) {
	title := "沙丘2"
	kind := "movie"
	if variantID == "nv_qing2" {
		title = "庆余年第二季"
		kind = "series"
	}
	return plugin.WorkDetail{
		Card: plugin.CatalogCard{
			ID:          variantID,
			Title:       title,
			ContentKind: kind,
			Year:        2024,
			Area:        "美国",
			Score:       "8.9",
		},
		Description:         "保罗·厄崔迪与弗雷曼人并肩作战的史诗旅程。",
		CurrentEpisodeCount: 4,
		TotalEpisodeCount:   4,
		EpisodeProgressText: "全4集",
	}, nil
}

func (f *fakeNovaPlugin) AllEpisodes(_ context.Context, variantID string) ([]plugin.EpisodeItem, error) {
	eps := make([]plugin.EpisodeItem, 4)
	for i := range 4 {
		no := i + 1
		eps[i] = plugin.EpisodeItem{
			ID:     fmt.Sprintf("%s_ep_%d", variantID, no),
			Number: no,
			Title:  fmt.Sprintf("第%d集", no),
			Token:  fmt.Sprintf("nvtok_%s_%d", variantID, no),
		}
	}
	return eps, nil
}

func (f *fakeNovaPlugin) Episodes(ctx context.Context, variantID string, offset, limit int) (plugin.EpisodePage, error) {
	all, _ := f.AllEpisodes(ctx, variantID)
	end := min(len(all), offset+max(1, limit))
	if offset >= len(all) {
		return plugin.EpisodePage{TotalCount: len(all)}, nil
	}
	return plugin.EpisodePage{Episodes: all[offset:end], Offset: offset, Limit: limit, TotalCount: len(all)}, nil
}

func (f *fakeNovaPlugin) ResolvePlayable(_ context.Context, episodeToken, preferredProviderID string) (plugin.ResolvedStream, error) {
	f.mu.Lock()
	f.resolveCalls = append(f.resolveCalls, pluginResolveCall{Token: episodeToken, ProviderID: preferredProviderID})
	f.mu.Unlock()
	prov := pluginFirstNonEmpty(preferredProviderID, "nova-bd")
	lines := []plugin.LineOption{
		{ID: "nv_1", ProviderID: "nova-bd", Label: "极速蓝光", URLKind: "mp4", ResolveRequired: true},
		{ID: "nv_2", ProviderID: "nova-cdn", Label: "海外直连", URLKind: "mp4", ResolveRequired: true},
	}
	lbl := "极速蓝光"
	if prov == "nova-cdn" {
		lbl = "海外直连"
	}
	return plugin.ResolvedStream{
		StreamURL:    fmt.Sprintf("https://nova.example.com/%s/%s.mp4", prov, episodeToken),
		URLKind:      "mp4",
		ProviderID:   prov,
		Label:        lbl,
		EpisodeID:    "nvepid_" + episodeToken,
		EpisodeToken: episodeToken,
		DisplayName:  "正片",
		Lines:        lines,
	}, nil
}

type fakePluginClockVideo struct {
	mu      sync.Mutex
	playing bool
	pos     time.Duration
	dur     time.Duration
	speed   float64
	vol     float64
	muted   bool
	seeking bool
	err     error
}

func newFakePluginClockVideo(dur time.Duration) *fakePluginClockVideo {
	return &fakePluginClockVideo{dur: dur, speed: 1, vol: 1}
}

func (v *fakePluginClockVideo) Play() {
	v.mu.Lock()
	v.playing = true
	v.mu.Unlock()
}

func (v *fakePluginClockVideo) Pause() {
	v.mu.Lock()
	v.playing = false
	v.mu.Unlock()
}

func (v *fakePluginClockVideo) Playing() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.playing
}

func (v *fakePluginClockVideo) Err() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.err
}

func (v *fakePluginClockVideo) Size() (int, int)          { return 1920, 1080 }
func (v *fakePluginClockVideo) Draw(*ui.Painter, ui.Rect) {}
func (v *fakePluginClockVideo) Close()                    { v.Pause() }
func (v *fakePluginClockVideo) Position() time.Duration {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.pos
}
func (v *fakePluginClockVideo) Duration() time.Duration {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.dur
}
func (v *fakePluginClockVideo) Seek(d time.Duration) {
	v.mu.Lock()
	v.pos = d
	v.seeking = false
	v.mu.Unlock()
}
func (v *fakePluginClockVideo) Seeking() bool          { v.mu.Lock(); defer v.mu.Unlock(); return v.seeking }
func (v *fakePluginClockVideo) SetVolume(g float64)    { v.mu.Lock(); v.vol = g; v.mu.Unlock() }
func (v *fakePluginClockVideo) SetMuted(m bool)        { v.mu.Lock(); v.muted = m; v.mu.Unlock() }
func (v *fakePluginClockVideo) SetSpeed(s float64)     { v.mu.Lock(); v.speed = s; v.mu.Unlock() }
func (v *fakePluginClockVideo) setPos(d time.Duration) { v.mu.Lock(); v.pos = d; v.mu.Unlock() }

type pluginTestEnv struct {
	a       *app
	tt      *ui.Tester
	dp      *fakeDPPlugin
	mu      sync.Mutex
	streams []string
	videos  []*fakePluginClockVideo
}

func newPluginTestEnv(t *testing.T) *pluginTestEnv {
	t.Helper()
	dir := t.TempDir()
	env := &pluginTestEnv{}
	a := withRoots(&app{
		pages:        []*page{stub("推荐", 1)},
		posted:       make(chan func(), 256),
		settingsFile: filepath.Join(dir, "settings.json"),
		openPluginStream: func(_ context.Context, rawURL string, _ media.StreamOptions, _ bool) (players, error) {
			vp := newFakePluginClockVideo(24 * time.Minute)
			env.mu.Lock()
			env.streams = append(env.streams, rawURL)
			env.videos = append(env.videos, vp)
			env.mu.Unlock()
			return players{vp: vp}, nil
		},
	})
	stubOfflineServices(a)
	env.dp = registerFakeDPPlugin(a)
	a.openHubLog()
	tt := newTester(a)
	tt.SetSize(1280, 820)
	tt.Frame()
	env.a = a
	env.tt = tt
	t.Cleanup(func() {
		a.pluginsClose()
		a.fqClose()
		a.hgClose()
		a.biliClose()
		a.settingsSave.cancel()
		if a.hub != nil {
			_ = a.hub.Flush()
		}
	})
	return env
}

func (e *pluginTestEnv) wait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e.tt.Frame()
		if cond() {
			e.tt.Frame()
			return
		}
		select {
		case fn := <-e.a.posted:
			fn()
		case <-time.After(8 * time.Millisecond):
		}
	}
	t.Fatalf("timed out waiting for %s; texts=%q", what, e.tt.Texts())
}

func (e *pluginTestEnv) lastVideo() *fakePluginClockVideo {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.videos) == 0 {
		return nil
	}
	return e.videos[len(e.videos)-1]
}

func (e *pluginTestEnv) lastStreamURL() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.streams) == 0 {
		return ""
	}
	return e.streams[len(e.streams)-1]
}

func TestPluginDongpianIdentityLazyInitAndSchemeBVODGroup(t *testing.T) {
	t.Parallel()
	dpMode := pluginMode("dongpian")
	for _, alias := range []string{"dongpian", "dp", "mydongpian", "MyDongpian", "懂片帝"} {
		if got := parseAppMode(alias); got != dpMode {
			t.Fatalf("parseAppMode(%q) = %v, want %v", alias, got, dpMode)
		}
	}
	if dpMode.String() != "dongpian" || modeTitle(dpMode) != "MyDongpian" || modeLogo(dpMode) == nil {
		t.Fatalf("dongpian mode identity mismatch: str=%q title=%q logo=%v", dpMode.String(), modeTitle(dpMode), modeLogo(dpMode))
	}
	wantAccent := parsePluginAccent("#6366F1")
	if paletteFor(true, dpMode).accent != wantAccent || paletteFor(false, dpMode).accent != wantAccent {
		t.Fatal("paletteFor(dongpian) did not apply indigo-violet accent (#6366F1)")
	}
	if modeGroupOf(dpMode) != modeGroupPlugin || !strings.HasSuffix(modeKeyName(dpMode), "7") {
		t.Fatalf("dongpian group=%v key=%q, want modeGroupPlugin and suffix 7", modeGroupOf(dpMode), modeKeyName(dpMode))
	}

	env := newPluginTestEnv(t)
	if len(env.a.plugins) != 0 || env.dp.totalCalls() != 0 {
		t.Fatalf("expected zero plugin activity before entering dongpian: plugins=%v calls=%d", env.a.plugins, env.dp.totalCalls())
	}

	env.a.switchMode(dpMode)
	env.wait(t, "MyDongpian HomeFeed loaded", func() bool {
		p := env.a.activePlugin()
		return p != nil && p.homeLoaded
	})
	for _, want := range []string{"MyDongpian", "推荐", "影视库", "短剧", "追剧周表", "AI 找片", "大家都在看", "凡人修仙传"} {
		if !env.tt.HasText(want) {
			t.Fatalf("MyDongpian home missing %q: %q", want, env.tt.Texts())
		}
	}

	if err := env.tt.Click("加载更多"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "HomeFeed page 2 loaded", func() bool {
		return env.tt.HasText("深夜高分影单") && env.tt.HasText("星际穿越")
	})
}

func TestPluginDongpianCatalogCalendarShortDramaAISearchAndAuth(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	dpMode := pluginMode("dongpian")
	env.a.switchMode(dpMode)
	env.wait(t, "initial HomeFeed", func() bool {
		p := env.a.activePlugin()
		return p != nil && p.homeLoaded
	})
	p := env.a.activePlugin()

	// 1. 影视库 tab: filter by 动漫 + 美国 + 最热.
	if err := env.tt.Click("影视库"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "initial catalog", func() bool { return p.catalog.loaded })
	for _, pill := range []string{"动漫", "美国", "最热"} {
		if err := env.tt.Click(pill); err != nil {
			t.Fatalf("click filter %q: %v", pill, err)
		}
		env.wait(t, "catalog reload after "+pill, func() bool { return p.catalog.loaded && !p.catalog.loading })
	}
	env.dp.mu.Lock()
	lastBrowse := env.dp.browseCalls[len(env.dp.browseCalls)-1]
	env.dp.mu.Unlock()
	if lastBrowse.Kind != "anime" || lastBrowse.Area != "美国" || lastBrowse.Sort != "heat_desc" {
		t.Fatalf("BrowseQuery = %+v, want Kind=anime Area=美国 Sort=heat_desc", lastBrowse)
	}

	// 2. 追剧周表 tab: filter by 周五.
	if err := env.tt.Click("追剧周表"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "watch calendar loaded", func() bool { return p.calLoaded })
	if !env.tt.HasText("仙逆") || !env.tt.HasText("吞噬星空") {
		t.Fatalf("calendar missing weekday cards: %q", env.tt.Texts())
	}
	if err := env.tt.Click("周五"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if env.tt.HasText("仙逆") || !env.tt.HasText("吞噬星空") {
		t.Fatalf("weekday filter 周五 failed: %q", env.tt.Texts())
	}

	// 3. 短剧 tab: clicking a ShortDramaItem immediately plays Episode 1 via Entry.Token.
	if err := env.tt.Click("短剧"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "short drama feed loaded", func() bool { return p.shortLoaded })
	if err := env.tt.Click("小苦瓜勇闯东北"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "short drama instant Ep 1 playback", func() bool {
		return env.a.pluginPlaying() && p.player != nil && p.player.pl.vp != nil && len(p.player.episodes) == 2
	})
	if got := env.lastStreamURL(); !strings.Contains(got, "official-o/tok_sd_ep1") {
		t.Fatalf("short drama stream URL = %q, want official-o/tok_sd_ep1", got)
	}
	if err := env.tt.Click("下一集"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "short drama Ep 2 playback", func() bool {
		return strings.Contains(env.lastStreamURL(), "tok_sd_ep2")
	})

	// 4. One-click "AI 智能找片" from top search bar streams prose and renders matched cards.
	p.searchQuery = "修仙逆袭"
	env.tt.Frame()
	if err := env.tt.Click("AI 智能找片"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "AISearch streamed response & cards", func() bool {
		return p.root == pluginRootAISearch && p.ai.loaded && !p.ai.loading
	})
	if !env.tt.HasText("根据你描述的修仙逆袭设定，首推《凡人修仙传》与高分悬疑剧《漫长的季节》。") || !env.tt.HasText("漫长的季节") {
		t.Fatalf("AI search view missing streamed prose or cards: %q", env.tt.Texts())
	}

	// 5. Session Cookie import & logout dialog.
	if err := env.tt.Click("懂片帝会话"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	p.cookieDraft = "ai_movie_session=sess_token_123"
	if err := env.tt.Click("保存会话"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "cookie imported", func() bool {
		return !p.authOpen && p.authInfo.SignedIn
	})
	if !env.tt.HasText("影迷阿哲") {
		t.Fatalf("top right did not show imported nickname: %q", env.tt.Texts())
	}
	if err := env.tt.Click("懂片帝会话"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if err := env.tt.Click("退出会话"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "logged out", func() bool {
		return !p.authOpen && !p.authInfo.SignedIn
	})
}

func TestPluginDongpianSkipIntroOutro(t *testing.T) {
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	a.switchMode(pluginMode("dongpian"))
	p := a.activePlugin()
	env.wait(t, "home", func() bool { return p.homeLoaded })
	if err := tt.Click("凡人修仙传"); err != nil {
		t.Fatal(err)
	}
	playing := func() bool { return p.player != nil && p.player.pl.vp != nil && len(p.player.episodes) > 1 }
	env.wait(t, "first episode", playing)
	card := p.player.card
	for _, label := range []string{"片头片尾", "片头 60s", "片尾 120s"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v", label, err)
		}
		tt.Frame()
	}
	a.pluginOpenWorkAt(p, card, "", 1, "", 0)
	env.wait(t, "reopened work", playing)
	if got := env.lastVideo().Position(); got != time.Minute {
		t.Fatalf("reopened at %v, want 1m", got)
	}
	a.pluginSeek(p, p.player, 10*time.Second)
	tt.Frame()
	tt.Frame()
	if got := env.lastVideo().Position(); got != 10*time.Second {
		t.Fatalf("skipped intro twice: %v", got)
	}
	env.lastVideo().setPos(22 * time.Minute)
	env.wait(t, "outro advance", func() bool { return playing() && p.player.epIdx == 1 })
	if got := env.lastVideo().Position(); got != time.Minute {
		t.Fatalf("episode 2 started at %v", got)
	}
	if err := tt.Click("第二季"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "another season", func() bool { return playing() && p.player.card.ID != card.ID })
	if got := env.lastVideo().Position(); got != 0 {
		t.Fatalf("another work inherited the intro: %v", got)
	}
}

func TestPluginDongpianPlayerChunkedEpisodesLineSwitchingVariantsAndHistory(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	env.a.switchMode(pluginMode("dongpian"))
	env.wait(t, "HomeFeed loaded", func() bool {
		p := env.a.activePlugin()
		return p != nil && p.homeLoaded
	})
	p := env.a.activePlugin()

	if err := env.tt.Click("凡人修仙传"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "player opened on Ep 1 with 65 episodes and danmaku", func() bool {
		pl := p.player
		return pl != nil && pl.pl.vp != nil && len(pl.episodes) == 65 && pl.dmLoaded
	})
	pl := p.player
	if len(pl.danmaku) != 2 || pl.stream.ProviderID != "bytevod-lv3" {
		t.Fatalf("initial stream/danmaku mismatch: provider=%q dm=%d", pl.stream.ProviderID, len(pl.danmaku))
	}

	env.lastVideo().setPos(42 * time.Second)
	if err := env.tt.Click("专享4K-Y"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "switched to 4K line", func() bool {
		return pl.pl.vp != nil && !pl.loading && pl.stream.ProviderID == "bytevod-lv5"
	})
	if got := env.lastVideo().Position(); got != 42*time.Second {
		t.Fatalf("line switch position = %v, want 42s preserved", got)
	}

	if err := env.tt.Click("51-65"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if err := env.tt.Click("第52集"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "Episode 52 playing", func() bool {
		return pl.pl.vp != nil && !pl.loading && pl.epIdx == 51
	})
	if !strings.Contains(env.lastStreamURL(), "tok_av_fanren_s1_52") {
		t.Fatalf("Episode 52 stream URL = %q", env.lastStreamURL())
	}
	env.lastVideo().setPos(95 * time.Second)
	env.a.pluginCheckpointFor(p, true)

	saved, ok := p.hist.Get("av_fanren_s1")
	if !ok || saved.EpisodeNum != 52 || int(saved.PositionSec) != 95 {
		t.Fatalf("HistoryStore entry = (%+v, %v), want ep 52 at 95s", saved, ok)
	}

	if err := env.tt.Click("第二季"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "Season 2 loaded and playing", func() bool {
		return p.player != nil && p.player.card.ID == "av_fanren_s2" && p.player.pl.vp != nil && !p.player.loading
	})

	if err := env.tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if !env.tt.HasText("继续观看") {
		t.Fatalf("expected 继续观看 rail on home: %q", env.tt.Texts())
	}
}

func TestPluginDongpianHubSearchResumeSplitCompanionCLIAndEnglishUI(t *testing.T) {
	defer setUILang("")
	env := newPluginTestEnv(t)
	dpMode := pluginMode("dongpian")

	// 1. Companion export includes dongpian-session.json and dongpian-history.json.
	if !slices.Contains(companionFiles[companion.PartSessions], "Douyin/dongpian-session.json") {
		t.Fatalf("PartSessions missing Douyin/dongpian-session.json: %v", companionFiles[companion.PartSessions])
	}
	if !slices.Contains(companionFiles[companion.PartConfig], "Douyin/dongpian-history.json") {
		t.Fatalf("PartConfig missing Douyin/dongpian-history.json: %v", companionFiles[companion.PartConfig])
	}

	// 2. CLI aliases and --mode launch MyDongpian and run fast search.
	for _, args := range [][]string{
		{"dp", "凡人修仙传"},
		{"dongpian", "凡人修仙传"},
		{"mydongpian", "凡人修仙传"},
		{"/dp", "凡人修仙传"},
		{"--mode", "dongpian", "凡人修仙传"},
		{"--mode=dp", "凡人修仙传"},
	} {
		cmd, err := ParseCLIWithRegistry(args, env.a.ensurePluginRegistry())
		if err != nil || cmd.Mode != dpMode || cmd.Query != "凡人修仙传" {
			t.Fatalf("ParseCLI(%q) = (%+v, %v)", args, cmd, err)
		}
	}
	env.a.executeCLI(CLICommand{Kind: cliKindMode, Mode: dpMode, Query: "凡人修仙传"}, false)
	env.wait(t, "CLI search results", func() bool {
		p := env.a.activePlugin()
		top := p.top()
		return env.a.mode == dpMode && top != nil && top.kind == pluginPageSearch && top.search.loaded
	})
	if !env.tt.HasText("凡人修仙传") {
		t.Fatalf("CLI search view missing result: %q", env.tt.Texts())
	}

	// 3. Global Cmd+K Hub search includes hub.Source("dongpian") and opening resumes in MyDongpian.
	p := env.a.ensurePlugin("dongpian")
	env.a.switchMode(modeDouyin)
	p.hist.Put(plugin.HistoryEntry{
		VariantID:    "av_fanren_s1",
		Title:        "凡人修仙传",
		EpisodeToken: "tok_av_fanren_s1_8",
		EpisodeNum:   8,
		ProviderID:   "bytevod-lv5",
		PositionSec:  75,
		DurationSec:  1200,
		UpdatedAt:    time.Now(),
	})
	env.a.openHubSearch("凡人")
	env.wait(t, "Hub search section for Dongpian", func() bool {
		return !env.a.hubUI.pending[hub.Dongpian] && len(env.a.hubUI.sections) > 0
	})
	env.a.hubOpenItem(hub.Item{
		Source:   hub.Dongpian,
		ID:       "av_fanren_s1",
		Episode:  8,
		Title:    "凡人修仙传",
		Progress: 75 * time.Second,
	})
	env.wait(t, "Hub item resumed in MyDongpian", func() bool {
		return env.a.mode == dpMode && env.a.activePluginID == "dongpian" && p.player != nil && p.player.pl.vp != nil && !p.player.loading
	})
	if env.lastVideo().Position() != 75*time.Second || p.player.stream.ProviderID != "bytevod-lv5" {
		t.Fatalf("Hub resume mismatch: pos=%v provider=%q", env.lastVideo().Position(), p.player.stream.ProviderID)
	}

	// 4. Split view side-pane playback for dongpian.
	env.a.splitOpen()
	if env.a.split.side != dpMode {
		t.Fatalf("splitOpen from playing MyDongpian: side=%v, want %v", env.a.split.side, dpMode)
	}
	sp, playing := env.a.sidePlayback()
	if !playing || sp.qualities == nil || len(sp.qualities()) < 2 {
		t.Fatalf("sidePlayback for dongpian: playing=%v hasQualities=%v", playing, sp.qualities != nil)
	}
	env.a.splitClose()

	// 5. English UI audit across all 5 tabs + auth dialog + player view.
	setUILang(langEnglish)
	env.a.switchMode(dpMode)
	fixtures := []string{
		"大家都在看", "实时热播剧集与国漫", "凡人修仙传", "漫长的季节", "更新至65集", "全12集",
		"2020 · 中国大陆 · 动画", "2023 · 中国大陆 · 悬疑", "2024 · 中国大陆", "2026 · 中国大陆",
		"正片 · 01:15", "第8集 · 01:15", "2020 · 中国大陆 · 更新至65集", "钱文青", "伍镇焯",
		"三体动画精选", "全集", "小苦瓜勇闯东北", "全80集",
		"周一", "周一更新档", "仙逆", "更新至76集", "周五", "周五黄金档", "吞噬星空", "更新至160集",
		"第一季", "第二季", "1080P-官方S", "专享4K-Y", "魔都资源", "正片",
		"一个普通山村穷小子偶然踏入修行之路的故事。", "动画", "奇幻", "中国大陆",
	}
	for no := 1; no <= 65; no++ {
		fixtures = append(fixtures, fmt.Sprintf("第%d集", no))
	}
	checkNoChineseChrome := func(where string) {
		env.tt.Frame()
		if left := han(env.tt.Texts(), fixtures...); len(left) > 0 {
			t.Fatalf("MyDongpian %s in English still shows Chinese chrome: %q", where, left)
		}
	}
	for _, root := range []pluginRootKind{pluginRootHome, pluginRootCatalog, pluginRootShortDrama, pluginRootCalendar, pluginRootAISearch} {
		env.a.pluginSelectRoot(root)
		env.wait(t, fmt.Sprintf("English root %d", root), func() bool {
			cur := env.a.activePlugin()
			switch root {
			case pluginRootHome:
				return cur.homeLoaded
			case pluginRootCatalog:
				return cur.catalog.loaded
			case pluginRootShortDrama:
				return cur.shortLoaded
			case pluginRootCalendar:
				return cur.calLoaded
			default:
				return true
			}
		})
		checkNoChineseChrome(fmt.Sprintf("root=%d", root))
	}
	p.authOpen = true
	checkNoChineseChrome("auth dialog")
	p.authOpen = false
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "av_fanren_s1", Title: "凡人修仙传"})
	env.wait(t, "English player", func() bool {
		return p.player != nil && p.player.pl.vp != nil && len(p.player.episodes) > 0
	})
	checkNoChineseChrome("player view")
}

func TestMultiPluginCapabilityDrivenDockIsolationHubAndBackup(t *testing.T) {
	env := newPluginTestEnv(t)
	nova := registerFakeNovaPlugin(env.a)
	dpMode := pluginMode("dongpian")
	novaMode := pluginMode("novavod")

	// 1. Both "dongpian" and "novavod" appear in visibleModeGroups() under 插件,
	// brand switcher menu, Hub providers, and CLI --mode novavod.
	pluginGroup, ok := env.a.visibleModeGroupOf(novaMode)
	if !ok || pluginGroup.id != modeGroupPlugin || !slices.Contains(pluginGroup.modes, dpMode) || !slices.Contains(pluginGroup.modes, novaMode) {
		t.Fatalf("插件 group modes = %+v, want both dongpian (%v) and novavod (%v)", pluginGroup.modes, dpMode, novaMode)
	}
	var providerSources []hub.Source
	for _, hp := range env.a.hubProviders() {
		providerSources = append(providerSources, hp.Source())
	}
	if !slices.Contains(providerSources, hub.Source("dongpian")) || !slices.Contains(providerSources, hub.Source("novavod")) {
		t.Fatalf("hubProviders sources = %v, want both dongpian and novavod", providerSources)
	}
	if env.a.paletteFor(true, dpMode).accent != parsePluginAccent("#6366F1") {
		t.Fatal("dongpian accent mismatch")
	}
	if env.a.paletteFor(true, novaMode).accent != parsePluginAccent("#14B8A6") {
		t.Fatal("novavod accent (#14B8A6) mismatch")
	}

	// Brand menu shows both plugins as tiles of 插件.
	if err := env.tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if _, okDP := env.tt.Find("切换到 MyDongpian"); !okDP {
		t.Fatalf("brand menu missing MyDongpian tab: %q", env.tt.Texts())
	}
	if _, okNV := env.tt.Find("切换到 MyNova"); !okNV {
		t.Fatalf("brand menu missing MyNova tab: %q", env.tt.Texts())
	}
	env.a.brandMenuOpen = false

	// 2. Capability-driven dock:
	// "dongpian" renders all 5 dock tabs + AI Finder button + Cookie auth pill.
	env.a.switchMode(dpMode)
	env.wait(t, "dongpian home loaded", func() bool {
		return env.a.activePlugin() != nil && env.a.activePlugin().homeLoaded
	})
	for _, tab := range []string{"推荐", "影视库", "短剧", "追剧周表", "AI 找片", "AI 智能找片"} {
		if !env.tt.HasText(tab) {
			t.Fatalf("dongpian missing capability UI %q: %q", tab, env.tt.Texts())
		}
	}
	if _, hasAuth := env.tt.Find("懂片帝会话"); !hasAuth {
		t.Fatalf("dongpian missing cookie auth pill: %q", env.tt.Texts())
	}

	// "novavod" declares only ["home", "catalog", "detail", "search"]:
	// dock renders ONLY 推荐 and 影视库, hides 短剧/追剧周表/AI 找片, hides AI button & cookie auth.
	env.a.applyLaunchCLI([]string{"--mode", "novavod"})
	if env.a.mode != novaMode || env.a.activePluginID != "novavod" {
		t.Fatalf("--mode novavod resulted in mode=%v activePluginID=%q", env.a.mode, env.a.activePluginID)
	}
	env.wait(t, "novavod home loaded", func() bool {
		return env.a.activePlugin() != nil && env.a.activePlugin().homeLoaded
	})
	for _, want := range []string{"MyNova", "推荐", "影视库", "新影视热播", "沙丘2", "庆余年第二季"} {
		if !env.tt.HasText(want) {
			t.Fatalf("novavod home missing %q: %q", want, env.tt.Texts())
		}
	}
	for _, forbidden := range []string{"短剧", "追剧周表", "AI 找片", "AI 智能找片", "会话 / 额度"} {
		if env.tt.HasText(forbidden) {
			t.Fatalf("novavod unexpectedly rendered unsupported capability %q: %q", forbidden, env.tt.Texts())
		}
	}
	if _, hasNovaAuth := env.tt.Find("新影视会话"); hasNovaAuth {
		t.Fatal("novavod without cookie_auth unexpectedly rendered cookie session button")
	}

	// 3. State, search, watch history, and episode playback isolation across plugins!
	dpApp := env.a.ensurePlugin("dongpian")
	novaApp := env.a.ensurePlugin("novavod")

	env.a.switchMode(dpMode)
	env.a.pluginSearch("dongpian", "凡人修仙传")
	env.wait(t, "dongpian search loaded", func() bool {
		top := dpApp.top()
		return top != nil && top.kind == pluginPageSearch && top.search.loaded
	})
	env.a.pluginOpenWorkAt(dpApp, plugin.CatalogCard{ID: "av_fanren_s1", Title: "凡人修仙传"}, "tok_av_fanren_s1_3", 3, "bytevod-lv5", 50*time.Second)
	env.wait(t, "dongpian ep 3 playing", func() bool {
		return dpApp.player != nil && dpApp.player.pl.vp != nil && !dpApp.player.loading
	})
	env.lastVideo().setPos(66 * time.Second)
	env.a.pluginCheckpointFor(dpApp, true)

	// Switch to novavod: searchQuery and stack are completely clean and independent!
	env.a.switchMode(novaMode)
	if novaApp.searchQuery != "" || novaApp.top() != nil {
		t.Fatalf("novavod state polluted by dongpian: query=%q stack=%d", novaApp.searchQuery, len(novaApp.stack))
	}
	env.a.pluginSearch("novavod", "沙丘")
	env.wait(t, "novavod search loaded", func() bool {
		top := novaApp.top()
		return top != nil && top.kind == pluginPageSearch && top.search.loaded
	})
	if len(nova.browseCalls) == 0 || nova.browseCalls[len(nova.browseCalls)-1].Query != "沙丘" {
		t.Fatalf("novavod did not receive isolated search query: %+v", nova.browseCalls)
	}
	if dpApp.searchQuery != "凡人修仙传" {
		t.Fatalf("dongpian searchQuery clobbered by novavod: got %q", dpApp.searchQuery)
	}

	// Global Hub search queries BOTH plugins, and clicking novavod's card in Hub switches
	// to novavod and starts isolated playback!
	env.a.switchMode(modeDouyin)
	env.a.openHubSearch("沙丘")
	env.wait(t, "Hub search sections for dongpian & novavod", func() bool {
		return !env.a.hubUI.pending[hub.Source("dongpian")] && !env.a.hubUI.pending[hub.Source("novavod")]
	})
	env.a.hubOpenItem(hub.Item{
		Source:   hub.Source("novavod"),
		ID:       "nv_dune2",
		Episode:  2,
		Title:    "沙丘2",
		Progress: 33 * time.Second,
	})
	env.wait(t, "Hub opened novavod player on Ep 2", func() bool {
		return env.a.mode == novaMode && env.a.activePluginID == "novavod" && novaApp.player != nil && novaApp.player.pl.vp != nil && !novaApp.player.loading
	})
	if !strings.Contains(env.lastStreamURL(), "nova.example.com/nova-bd/nvtok_nv_dune2_2.mp4") || env.lastVideo().Position() != 33*time.Second {
		t.Fatalf("novavod playback mismatch: url=%q pos=%v", env.lastStreamURL(), env.lastVideo().Position())
	}
	env.lastVideo().setPos(88 * time.Second)
	env.a.pluginCheckpointFor(novaApp, true)

	// Verify histories are isolated on disk and in memory.
	if _, leaked := novaApp.hist.Get("av_fanren_s1"); leaked {
		t.Fatal("dongpian history entry leaked into novavod HistoryStore")
	}
	if _, leaked := dpApp.hist.Get("nv_dune2"); leaked {
		t.Fatal("novavod history entry leaked into dongpian HistoryStore")
	}
	if nvEntry, ok := novaApp.hist.Get("nv_dune2"); !ok || nvEntry.EpisodeNum != 2 || int(nvEntry.PositionSec) != 88 {
		t.Fatalf("novavod history entry = (%+v, %v), want ep 2 at 88s", nvEntry, ok)
	}
	if dpEntry, ok := dpApp.hist.Get("av_fanren_s1"); !ok || dpEntry.EpisodeNum != 3 || int(dpEntry.PositionSec) != 66 {
		t.Fatalf("dongpian history entry = (%+v, %v), want ep 3 at 66s", dpEntry, ok)
	}

	// Switching back to dongpian resumes dongpian at 66s on Episode 3 without touching novavod!
	env.a.switchMode(dpMode)
	env.wait(t, "dongpian resumed on Ep 3 at 66s", func() bool {
		return dpApp.player != nil && dpApp.player.pl.vp != nil && !dpApp.player.loading
	})
	if !strings.Contains(env.lastStreamURL(), "cdn.example.com/bytevod-lv5/tok_av_fanren_s1_3") || env.lastVideo().Position() != 66*time.Second {
		t.Fatalf("dongpian resume after plugin switch mismatch: url=%q pos=%v", env.lastStreamURL(), env.lastVideo().Position())
	}

	// 4. WebDAV backup & restore round-trips <id>-history.json and <id>-session.json for ALL registered plugins.
	if err := os.WriteFile(env.a.pluginSessionPath("dongpian"), []byte(`{"cookies":{"dp_sid":"111"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(env.a.pluginSessionPath("novavod"), []byte(`{"cookies":{"nv_sid":"222"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dav := &fakeDAV{dirs: map[string]bool{"/dav/": true}, files: map[string][]byte{}}
	srv := httptest.NewServer(dav)
	defer srv.Close()
	davCfg := webdavConfig{URL: srv.URL + "/dav/MyDouyin", User: "me", Password: "dav-pass"}
	env.a.backup.dav = davCfg
	bundle, err := env.a.webdavBackupBundle(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	client := davClient{cfg: davCfg, http: srv.Client()}
	ctx := context.Background()
	if err := client.uploadBundle(ctx, bundle); err != nil {
		t.Fatal(err)
	}

	dstDir := t.TempDir()
	dst := settingsApp(t, `{}`)
	dst.settingsFile = filepath.Join(dstDir, "settings.json")
	if err := writeSettings(dst.settingsFile, &defaultSettings); err != nil {
		t.Fatal(err)
	}
	registerFakeDPPlugin(dst)
	registerFakeNovaPlugin(dst)

	dl, err := client.downloadBundle(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, hasSiblings, err := dst.restoreWebDAVBundle(dl); err != nil || !hasSiblings {
		t.Fatalf("restoreWebDAVBundle: hasSiblings=%v err=%v", hasSiblings, err)
	}
	nvSessRaw, err := os.ReadFile(dst.pluginSessionPath("novavod"))
	if err != nil || !strings.Contains(string(nvSessRaw), "nv_sid") {
		t.Fatalf("restored novavod-session.json = (%q, %v)", string(nvSessRaw), err)
	}
	dpSessRaw, err := os.ReadFile(dst.pluginSessionPath("dongpian"))
	if err != nil || !strings.Contains(string(dpSessRaw), "dp_sid") {
		t.Fatalf("restored dongpian-session.json = (%q, %v)", string(dpSessRaw), err)
	}
	restoredNVHist, err := plugin.NewHistoryStore(dst.pluginHistoryPath("novavod"))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := restoredNVHist.Get("nv_dune2"); !ok || got.EpisodeNum != 2 || int(got.PositionSec) != 88 {
		t.Fatalf("restored novavod-history.json = (%+v, %v)", got, ok)
	}
}

func TestPluginMarketTabOneClickPullAndUninstall(t *testing.T) {
	t.Cleanup(func() { hub.UnregisterSource("cinehub") })

	// Build an in-memory .mdp (zip) plugin package served over HTTP alongside a remote market index.
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	writeZipEntry := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	writeZipEntry("cinehub/manifest.json", `{"id":"cinehub","version":"1.2.0","name":"MyCine","label":"星幕影院","group":"vod_drama","accentColor":"#10B981","entry":"plugin.ts","capabilities":["home","catalog","detail","search"],"channels":[{"id":"home","title":"推荐","kind":"shelves"}]}`)
	writeZipEntry("cinehub/plugin.ts", `export async function homeFeed(_c: string) { return { sections: [{ id: "s1", title: "星幕热播", cards: [{ id: "ch_1", title: "星际穿越" }] }] }; }
export async function browseCatalog(_q: { query?: string }) { return { cards: [], page: 1, has_more: false }; }`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	mdpBytes := zipBuf.Bytes()

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/market.json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"plugins":[{"id":"cinehub","name":"MyCine","label":"星幕影院","labelEn":"CineHub","version":"1.2.0","description":"第三方远程市场一键拉取测试插件","descriptionEn":"Remote market one-click pull test plugin","group":"vod_drama","accentColor":"#10B981","tags":["4K直连"],"tagsEn":["4K"],"downloadUrl":%q}]}`, srvURL+"/cinehub.mdp")
		case "/cinehub.mdp":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(mdpBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "Douyin", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o700); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{
		pages:  []*page{stub("推荐", 1)},
		posted: make(chan func(), 64),
	})
	a.loadSettings(settingsPath)
	t.Cleanup(func() {
		a.pluginsClose()
		if a.pluginReg != nil {
			_ = a.pluginReg.Close()
		}
	})

	tt := newTester(a)
	tt.SetSize(1080, 760)
	a.openSettings(settingsModes)
	tt.Frame()

	// 1. Click the dedicated "插件市场" tab in Settings left sidebar.
	if err := tt.Click("插件市场"); err != nil {
		t.Fatalf("click 插件市场 tab: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	if a.settingsPage != settingsPlugins || !tt.HasText("直链拉取与市场源") || !tt.HasText("懂片帝") || !tt.HasText("网络电台") {
		t.Fatalf("Plugin Market tab did not render expected header/seed items: page=%v texts=%q", a.settingsPage, tt.Texts())
	}

	// Filter to 影视剧集 so 懂片帝 and 星幕影院 stay at the top of the viewport.
	if err := tt.Click("影视剧集"); err != nil {
		t.Fatalf("click 影视剧集 filter: %v", err)
	}
	tt.Frame()

	// 2. Uninstall built-in seed plugin "懂片帝" in 1 click -> vanishes from active modes, card shows "一键安装".
	if err := tt.Click("卸载"); err != nil {
		t.Fatalf("click 卸载 on dongpian: %v", err)
	}
	tt.Frame()
	if _, ok := a.ensurePluginRegistry().Manifest("dongpian"); ok {
		t.Fatal("expected dongpian to be uninstalled after clicking 卸载")
	}
	if !tt.HasText("一键安装") {
		t.Fatalf("expected 一键安装 button after uninstalling dongpian: %q", tt.Texts())
	}

	// 3. Click "一键安装" on "懂片帝" -> pulls & compiles on moejs -> re-mounts live without restart!
	if err := tt.Click("一键安装"); err != nil {
		t.Fatalf("click 一键安装 on dongpian: %v", err)
	}
	waitPluginCond(t, a, tt, "dongpian one-click market install", func() bool {
		_, ok := a.ensurePluginRegistry().Manifest("dongpian")
		return ok && !a.pluginInstalling["dongpian"]
	})
	if !tt.HasText("已安装") || !tt.HasText("打开") {
		t.Fatalf("dongpian card did not transition to 已安装/打开: %q", tt.Texts())
	}

	// 4. Add remote market index URL via direct pull bar -> "星幕影院" appears -> 1-click install -> "打开"!
	a.pluginMarketDraft = srv.URL + "/market.json"
	tt.Frame()
	if err := tt.Click("拉取安装"); err != nil {
		t.Fatalf("click 拉取安装 for market URL: %v", err)
	}
	waitPluginCond(t, a, tt, "remote market index loaded", func() bool {
		return !a.pluginURLPulling && !a.pluginMarketLoading && tt.HasText("星幕影院")
	})

	clickScrolled(t, tt, "一键安装") // 星幕影院's
	waitPluginCond(t, a, tt, "cinehub pulled over HTTP and compiled on moejs", func() bool {
		_, ok := a.ensurePluginRegistry().Manifest("cinehub")
		return ok && !a.pluginInstalling["cinehub"]
	})
	a.settingsOpen = false
	a.switchMode(pluginMode("cinehub"))
	tt.Frame()
	if a.mode != pluginMode("cinehub") || a.activePluginID != "cinehub" {
		t.Fatalf("failed to enter newly pulled cinehub plugin: mode=%v active=%q", a.mode, a.activePluginID)
	}
}

func waitPluginCond(t *testing.T, a *app, tt *ui.Tester, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted(t, a.posted)
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts=%q", desc, tt.Texts())
}

func TestPluginPlayerForwardsMediaClientAndAutoFailsOverOnBrokenCDN(t *testing.T) {
	dir := t.TempDir()
	var (
		mu         sync.Mutex
		openedURLs []string
		openedOpts []media.StreamOptions
	)
	a := withRoots(&app{
		pages:        []*page{stub("推荐", 1)},
		posted:       make(chan func(), 256),
		settingsFile: filepath.Join(dir, "settings.json"),
		openPluginStream: func(_ context.Context, rawURL string, opts media.StreamOptions, _ bool) (players, error) {
			mu.Lock()
			idx := len(openedURLs)
			openedURLs = append(openedURLs, rawURL)
			openedOpts = append(openedOpts, opts)
			mu.Unlock()
			if idx == 0 {
				return players{}, errors.New("media: simulated broken primary CDN")
			}
			return players{vp: newFakePluginClockVideo(20 * time.Minute)}, nil
		},
	})
	dp := registerFakeDPPlugin(a)
	tt := newTester(a)
	a.switchMode(pluginMode("dongpian"))
	tt.Frame()

	p := a.ensurePlugin("dongpian")
	a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "av_fanren_s1", Title: "凡人修仙传"})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if p.player != nil && p.player.pl.vp != nil {
			break
		}
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(8 * time.Millisecond):
		}
	}
	if p.player == nil || p.player.pl.vp == nil {
		t.Fatalf("expected auto-failover to open backup line, errMsg=%q", p.player.errMsg)
	}
	a.pluginSelectLine(p, p.player, plugin.LineOption{
		ID:         "l_md",
		ProviderID: "mdzy",
		Label:      "魔都资源",
		URL:        "https://play.example.com/index.m3u8",
		URLKind:    "m3u8",
	})
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !p.player.loading && p.player.stream.ProviderID == "mdzy" {
			break
		}
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(8 * time.Millisecond):
		}
	}
	if p.player.loading || p.player.stream.ProviderID != "mdzy" {
		t.Fatalf("expected manual line switch to mdzy, got loading=%v prov=%q", p.player.loading, p.player.stream.ProviderID)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(openedURLs) < 3 {
		t.Fatalf("openedURLs = %v, want primary failure, backup line, and manual line switch", openedURLs)
	}
	for i, o := range openedOpts {
		if o.Client != dp.MediaClient() {
			t.Fatalf("call %d StreamOptions.Client = %p, want dp.MediaClient() %p", i, o.Client, dp.MediaClient())
		}
		if !o.FilterAds {
			t.Fatalf("call %d StreamOptions.FilterAds = false, want true", i)
		}
	}
}

func TestPluginLineActiveDisambiguationAndDirectSwitchDanmaku(t *testing.T) {
	t.Parallel()
	pl := &pluginPlayer{
		stream: plugin.ResolvedStream{
			ProviderID: "bytevod-cloudflare",
			Label:      "海外-官方C",
			StreamURL:  "https://cdn.example.com/c1.m3u8",
		},
	}
	lineSD := plugin.LineOption{ID: "l_c1", ProviderID: "bytevod-cloudflare", Label: "海外-官方C", URL: "resolve://tk_c1", ResolveRequired: true}
	line4K := plugin.LineOption{ID: "l_c4k", ProviderID: "bytevod-cloudflare", Label: "4K海外-官方C", URL: "resolve://tk_c4k", ResolveRequired: true}
	if !pluginIsLineActive(pl, lineSD) {
		t.Fatal("expected 海外-官方C to be active")
	}
	if pluginIsLineActive(pl, line4K) {
		t.Fatal("expected 4K海外-官方C NOT to be active when 海外-官方C is playing on shared ProviderID")
	}

	env := newPluginTestEnv(t)
	env.a.dmOff = true
	env.a.switchMode(pluginMode("dongpian"))
	env.wait(t, "HomeFeed loaded", func() bool {
		p := env.a.activePlugin()
		return p != nil && p.homeLoaded
	})
	if err := env.tt.Click("凡人修仙传"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "player opened with dmOff=true", func() bool {
		p := env.a.activePlugin()
		return p != nil && p.player != nil && p.player.pl.vp != nil && !p.player.loading && len(p.player.lines) >= 3
	})
	player := env.a.activePlugin().player
	if player.dmLoaded {
		t.Fatal("expected danmaku unloaded while dmOff=true")
	}
	env.a.dmOff = false
	if err := env.tt.Click("魔都资源"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "direct line switched and danmaku loaded", func() bool {
		return player.pl.vp != nil && !player.loading && player.stream.ProviderID == "mdzy" && player.dmLoaded
	})
	if len(player.danmaku) != 2 {
		t.Fatalf("direct line switch danmaku = %d, want 2", len(player.danmaku))
	}
}

func TestPluginNativeHLSDurationProgressBarSeekAndHistory(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	hlsDir := t.TempDir()
	out := filepath.Join(hlsDir, "hls")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("ffmpeg", "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=64x64:rate=10",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono",
		"-t", "20", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-g", "10",
		"-c:a", "aac", "-b:a", "64k",
		"-f", "hls", "-hls_time", "2", "-hls_playlist_type", "vod",
		"-hls_segment_filename", filepath.Join(out, "seg%03d.ts"),
		filepath.Join(out, "index.m3u8"))
	if rawOut, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg hls fixture: %v\n%s", err, rawOut)
	}
	hlsSrv := httptest.NewServer(http.FileServer(http.Dir(out)))
	defer hlsSrv.Close()

	dir := t.TempDir()
	a := withRoots(&app{
		pages:        []*page{stub("推荐", 1)},
		posted:       make(chan func(), 256),
		settingsFile: filepath.Join(dir, "settings.json"),
		openPluginStream: func(ctx context.Context, _ string, opts media.StreamOptions, _ bool) (players, error) {
			return openStreamPlayers(ctx, hlsSrv.URL+"/index.m3u8", opts, media.NativeAvailable, true)
		},
	})
	registerFakeDPPlugin(a)
	defer func() {
		if p := a.plugins["dongpian"]; p != nil && p.player != nil {
			p.player.releasePlayer()
		}
	}()
	tt := newTester(a)
	tt.SetSize(1280, 820)
	a.switchMode(pluginMode("dongpian"))
	tt.Frame()

	p := a.ensurePlugin("dongpian")
	a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "av_fanren_s1", Title: "凡人修仙传"})
	pump := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if cond() {
				tt.Frame()
				return
			}
			select {
			case fn := <-a.posted:
				fn()
			case <-time.After(15 * time.Millisecond):
			}
		}
		t.Fatalf("timed out waiting for %s; texts=%q", what, tt.Texts())
	}

	pump("native HLS stream ready with non-zero duration", func() bool {
		return p.player != nil && p.player.pl.vp != nil && !p.player.loading && p.player.duration() >= 19*time.Second
	})
	pl := p.player
	pl.pauseMedia()
	pl.paused = true
	tt.Frame()

	for _, txt := range tt.Texts() {
		if strings.HasSuffix(txt, "/ 00:00") {
			t.Fatalf("player clock rendered zero total duration %q", txt)
		}
	}
	if !tt.HasText("00:00 / 00:20") && !tt.HasText("00:01 / 00:20") {
		t.Fatalf("expected / 00:20 total duration in controls, got texts=%q", tt.Texts())
	}

	bar, ok := tt.Find("进度")
	if !ok {
		t.Fatalf("missing progress element: %q", tt.Texts())
	}
	midY := bar.Y + bar.H/2
	tt.Press(bar.X+bar.W*0.25, midY)
	tt.Frame()
	tt.Move(bar.X+bar.W*0.50, midY)
	tt.Frame()
	if !pl.dragging || !tt.HasText("00:10 / 00:20") {
		t.Fatalf("drag preview failed: dragging=%v texts=%q", pl.dragging, tt.Texts())
	}
	tt.Release(bar.X+bar.W*0.50, midY)
	pump("native HLS seek to ~10s complete", func() bool {
		pos := pl.at()
		return !pl.isSeeking() && pos >= 8500*time.Millisecond && pos <= 12500*time.Millisecond
	})

	a.pluginCheckpointFor(p, true)
	saved, ok := p.hist.Get("av_fanren_s1")
	if !ok || saved.DurationSec < 19 || saved.PositionSec < 8 {
		t.Fatalf("checkpoint saved = (%+v, %v), want DurationSec>=19 PositionSec>=8", saved, ok)
	}
}

type gatedFastPlayPlugin struct {
	plugin.BaseInstance
	detailGate      chan struct{}
	fullEpGate      chan struct{}
	resolveGate     chan struct{}
	mu              sync.Mutex
	resolvePlayable int
	resolveLine     int
}

func (g *gatedFastPlayPlugin) Detail(_ context.Context, variantID string) (plugin.WorkDetail, error) {
	<-g.detailGate
	return plugin.WorkDetail{
		Card:                plugin.CatalogCard{ID: variantID, Title: "凡人修仙传", ContentKind: "anime"},
		CurrentEpisodeCount: 120,
		TotalEpisodeCount:   120,
	}, nil
}

func (g *gatedFastPlayPlugin) Episodes(_ context.Context, variantID string, offset, limit int) (plugin.EpisodePage, error) {
	if offset > 0 {
		<-g.fullEpGate
	}
	const total = 120
	end := min(total, offset+max(1, limit))
	var eps []plugin.EpisodeItem
	for i := offset; i < end; i++ {
		no := i + 1
		eps = append(eps, plugin.EpisodeItem{
			ID:     fmt.Sprintf("%s_ep_%d", variantID, no),
			Number: no,
			Title:  fmt.Sprintf("第%d集", no),
			Token:  fmt.Sprintf("tok_%d", no),
		})
	}
	return plugin.EpisodePage{
		Episodes:   eps,
		Offset:     offset,
		Limit:      limit,
		TotalCount: total,
		HasMore:    end < total,
	}, nil
}

func (g *gatedFastPlayPlugin) AllEpisodes(ctx context.Context, variantID string) ([]plugin.EpisodeItem, error) {
	<-g.fullEpGate
	pg, err := g.Episodes(ctx, variantID, 0, 120)
	return pg.Episodes, err
}

func (g *gatedFastPlayPlugin) ResolvePlayable(_ context.Context, tok, _ string) (plugin.ResolvedStream, error) {
	g.mu.Lock()
	g.resolvePlayable++
	g.mu.Unlock()
	var lines []plugin.LineOption
	lines = append(lines,
		plugin.LineOption{ID: "l_s", ProviderID: "bytevod-lv3", Label: "1080P-官方S", URL: "resolve://tk_s", URLKind: "resolve_ticket", ResolveRequired: true},
		plugin.LineOption{ID: "l_4k", ProviderID: "bytevod-lv5", Label: "专享4K-Y", URL: "resolve://tk_4k", URLKind: "resolve_ticket", ResolveRequired: true},
		plugin.LineOption{ID: "l_dead", ProviderID: "official-r", Label: "1080P-官方R", URL: "resolve://tk_dead", URLKind: "resolve_ticket", ResolveRequired: true},
	)
	for i := 4; i <= 15; i++ {
		lines = append(lines, plugin.LineOption{
			ID:              fmt.Sprintf("l_ext_%d", i),
			ProviderID:      fmt.Sprintf("prov_%d", i),
			Label:           fmt.Sprintf("备用源%d", i),
			URL:             fmt.Sprintf("https://cdn.example.com/ext_%d.m3u8", i),
			URLKind:         "m3u8",
			ResolveRequired: false,
		})
	}
	return plugin.ResolvedStream{
		StreamURL:    "https://cdn.example.com/s/" + tok + ".mp4",
		URLKind:      "mp4",
		ProviderID:   "bytevod-lv3",
		Label:        "1080P-官方S",
		EpisodeID:    "ep_1",
		EpisodeToken: tok,
		Lines:        lines,
	}, nil
}

func (g *gatedFastPlayPlugin) ResolveLine(_ context.Context, ticket string) (plugin.LineOption, error) {
	if g.resolveGate != nil {
		<-g.resolveGate
	}
	g.mu.Lock()
	g.resolveLine++
	g.mu.Unlock()
	if ticket == "tk_dead" {
		return plugin.LineOption{}, errors.New("dongpian: HTTP 404: 播放资源暂时不可用")
	}
	return plugin.LineOption{
		ID:         "l_4k",
		ProviderID: "bytevod-lv5",
		Label:      "专享4K-Y",
		URL:        "https://cdn.example.com/4k/" + ticket + ".mp4",
		URLKind:    "mp4",
	}, nil
}

func TestPluginFastFirstPageStartupSeamlessLineSwitchAndInlineLineExpand(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	gated := &gatedFastPlayPlugin{
		detailGate:  make(chan struct{}),
		fullEpGate:  make(chan struct{}),
		resolveGate: make(chan struct{}),
	}
	reg := env.a.ensurePluginRegistry()
	dm, _ := reg.Manifest("dongpian")
	reg.RegisterCustom(dm, func(m plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		gated.BaseInstance = plugin.BaseInstance{M: m, Hist: hist}
		return gated, nil
	})
	internPluginManifest(dm)

	env.a.switchMode(pluginMode("dongpian"))
	p := env.a.ensurePlugin("dongpian")
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "av_fanren", Title: "凡人修仙传"})

	env.wait(t, "Ep 1 playing while Detail and AllEpisodes still in-flight", func() bool {
		return p.player != nil && p.player.pl.vp != nil && !p.player.loading
	})
	pl := p.player
	if len(pl.episodes) != pluginPlayerFirstEpisodeBatch {
		t.Fatalf("initial episodes = %d, want fast first page %d", len(pl.episodes), pluginPlayerFirstEpisodeBatch)
	}
	close(gated.detailGate)
	close(gated.fullEpGate)
	env.wait(t, "full 120 episodes hydrated in background", func() bool {
		return len(pl.episodes) == 120 && pl.detailLoaded
	})

	firstVP := pl.pl.vp
	env.lastVideo().setPos(30 * time.Second)
	if err := env.tt.Click("专享4K-Y"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if pl.pl.vp != firstVP {
		t.Fatal("expected current video player to stay alive during in-flight line resolution (no black flash)")
	}
	if !pluginIsLineSelected(pl, pl.lines[1]) {
		t.Fatal("expected clicked line pill 专享4K-Y to highlight immediately while switching")
	}
	env.lastVideo().setPos(33 * time.Second)
	close(gated.resolveGate)
	env.wait(t, "switched seamlessly to 专享4K-Y", func() bool {
		return !pl.loading && pl.stream.ProviderID == "bytevod-lv5"
	})
	gated.mu.Lock()
	rpCalls, rlCalls := gated.resolvePlayable, gated.resolveLine
	gated.mu.Unlock()
	if rpCalls != 1 || rlCalls != 1 {
		t.Fatalf("expected direct ResolveLine (1) without extra ResolvePlayable (1): got rp=%d rl=%d", rpCalls, rlCalls)
	}
	if got := env.lastVideo().Position(); got != 33*time.Second {
		t.Fatalf("seamless switch position = %v, want live position 33s", got)
	}

	activeVP := pl.pl.vp
	if err := env.tt.Click("1080P-官方R"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "failed line handled gracefully", func() bool {
		return !pl.loading
	})
	if pl.pl.vp != activeVP || pl.errMsg != "" || pl.stream.ProviderID != "bytevod-lv5" {
		t.Fatalf("broken manual line interrupted active playback: vpSame=%v errMsg=%q prov=%q", pl.pl.vp == activeVP, pl.errMsg, pl.stream.ProviderID)
	}

	gated.mu.Lock()
	rlBefore := gated.resolveLine
	gated.mu.Unlock()
	if err := env.tt.Click("1080P-官方S"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "cached switch back to 1080P-官方S", func() bool {
		return !pl.loading && pl.stream.ProviderID == "bytevod-lv3"
	})
	gated.mu.Lock()
	rlAfter := gated.resolveLine
	gated.mu.Unlock()
	if rlAfter != rlBefore {
		t.Fatalf("expected cached official line switch to do 0 ResolveLine calls, got %d -> %d", rlBefore, rlAfter)
	}

	env.tt.Advance(5 * time.Second)
	env.tt.Frame()
	if env.tt.HasText("备用源15") {
		t.Fatal("expected line #15 hidden before expanding")
	}
	if err := env.tt.Click("全部 15 条线路"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if !env.tt.HasText("备用源15") || !env.tt.HasText("收起线路") {
		t.Fatalf("inline line expansion missing 备用源15 or 收起线路: %q", env.tt.Texts())
	}
	if err := env.tt.Click("收起线路"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if env.tt.HasText("备用源15") {
		t.Fatal("expected line #15 collapsed after clicking 收起线路")
	}
}

func buildTestDongpianMDP(t *testing.T, ver string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	put("dongpian/manifest.json", fmt.Sprintf(`{"id":"dongpian","version":%q,"name":"MyDongpian","label":"懂片帝","group":"vod_drama","accentColor":"#6366F1","entry":"plugin.ts","capabilities":["home","catalog","detail","search"],"channels":[{"id":"home","title":"推荐","kind":"shelves"}]}`, ver))
	put("dongpian/plugin.ts", `export async function homeFeed(_c: string) {
  return { sections: [{ id: "s1", title: "热播", cards: [{ id: "dp_1", title: "凡人修仙传", playable: true }] }], has_more: false };
}
export async function browseCatalog(_q: { query?: string }) {
  return { cards: [{ id: "dp_1", title: "凡人修仙传", playable: true }], page: 1, has_more: false };
}
export async function detail(id: string) {
  return { card: { id, title: "凡人修仙传", playable: true }, current_episode_count: 1, total_episode_count: 1 };
}
export async function episodes(id: string, _o: number, _l: number) {
  return { episodes: [{ id: id + "_ep1", number: 1, title: "第1集", token: "tok_1" }], offset: 0, limit: 30, total_count: 1, has_more: false };
}
export async function resolvePlayable(tok: string, _p: string) {
  return { stream_url: "http://127.0.0.1/stream/" + tok + ".mp4", url_kind: "mp4", provider_id: "direct", label: "直连", episode_id: "dp_1_ep1", episode_token: tok };
}`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPluginBackgroundUpdateNotificationDotUpdateAllAndSilentHotUpdate(t *testing.T) {
	mdpV2 := buildTestDongpianMDP(t, "2.0.0")
	mdpV9 := buildTestDongpianMDP(t, "9.9.9")
	mdpV10 := buildTestDongpianMDP(t, "10.0.0")

	var (
		srvMu     sync.Mutex
		servedVer = "2.0.0"
		servedMDP = mdpV2
		srvURL    string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srvMu.Lock()
		ver, pkg := servedVer, servedMDP
		srvMu.Unlock()
		switch r.URL.Path {
		case "/market.json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"plugins":[{"id":"dongpian","name":"MyDongpian","label":"懂片帝","labelEn":"Dongpian","version":%q,"description":"聚合影视与短剧","descriptionEn":"Movies and short dramas","group":"vod_drama","accentColor":"#6366F1","official":true,"downloadUrl":%q}]}`, ver, srvURL+"/dongpian.mdp")
		case "/dongpian.mdp":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(pkg)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "Douyin", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o700); err != nil {
		t.Fatal(err)
	}

	var openedVideos []*fakePluginClockVideo
	a := withRoots(&app{
		pages:  []*page{stub("推荐", 1)},
		posted: make(chan func(), 128),
		openPluginStream: func(_ context.Context, _ string, _ media.StreamOptions, _ bool) (players, error) {
			vp := newFakePluginClockVideo(20 * time.Minute)
			vp.Play()
			openedVideos = append(openedVideos, vp)
			return players{vp: vp}, nil
		},
	})
	a.loadSettings(settingsPath)
	t.Cleanup(func() {
		a.pluginsClose()
		if a.pluginReg != nil {
			_ = a.pluginReg.Close()
		}
		if defaultPluginReg != nil {
			if dm, ok := defaultPluginReg.Manifest("dongpian"); ok {
				internPluginManifest(dm)
			}
		}
	})

	const winW, winH = 1080, 760
	tt := newTester(a)
	tt.SetSize(winW, winH)
	a.pluginMarketURLs = []string{srv.URL + "/market.json"}
	tt.Frame()

	hasAccentInRect := func(r ui.Rect, rightHalfOnly bool) bool {
		img := tt.Image()
		scale := float32(img.Rect.Dx()) / float32(winW)
		want := pal.accent
		x0 := int(r.X * scale)
		if rightHalfOnly {
			x0 = int((r.X + r.W*0.5) * scale)
		}
		x1 := int((r.X + r.W) * scale)
		y0 := int(r.Y * scale)
		y1 := int((r.Y + r.H) * scale)
		absDiff := func(u, v uint8) int {
			if u > v {
				return int(u - v)
			}
			return int(v - u)
		}
		matches := 0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				px := img.RGBAAt(x, y)
				if px.A > 200 && absDiff(px.R, want.R) <= 16 && absDiff(px.G, want.G) <= 16 && absDiff(px.B, want.B) <= 16 {
					matches++
				}
			}
		}
		return matches >= 6
	}

	if a.pluginAutoUpdate {
		t.Fatal("expected pluginAutoUpdate to default to false")
	}
	if a.pluginUpdateCount() != 0 {
		t.Fatalf("initial pluginUpdateCount = %d, want 0", a.pluginUpdateCount())
	}
	settingsBtnRect, ok := tt.Find("设置")
	if !ok {
		t.Fatal("missing main window 设置 button")
	}
	if hasAccentInRect(settingsBtnRect, false) {
		t.Fatal("unexpected accent dot on main window 设置 button before update check")
	}

	a.refreshPluginMarket(false)
	waitPluginCond(t, a, tt, "silent market check finds dongpian 2.0.0", func() bool {
		return !a.pluginMarketLoading && a.pluginUpdateCount() == 1
	})
	if a.toast != "" {
		t.Fatalf("silent background market check unexpectedly set toast %q", a.toast)
	}
	settingsBtnRect, _ = tt.Find("设置")
	if !hasAccentInRect(settingsBtnRect, false) {
		t.Fatal("expected 7x7 accent notification dot on main window 设置 button when pluginUpdateCount == 1")
	}

	a.openSettings(settingsModes)
	tt.Frame()
	plgTabRect, ok := tt.Find("插件市场")
	if !ok {
		t.Fatal("missing Settings sidebar 插件市场 tab")
	}
	if !hasAccentInRect(plgTabRect, true) {
		t.Fatal("expected 6x6 accent notification dot on Settings sidebar 插件市场 tab when pluginUpdateCount == 1")
	}

	if err := tt.Click("插件市场"); err != nil {
		t.Fatalf("click 插件市场 tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("有 1 款可更新") || !tt.HasText("全部更新") {
		t.Fatalf("expected 有 1 款可更新 and 全部更新 in 插件市场, got texts=%q", tt.Texts())
	}

	if err := tt.Click("全部更新"); err != nil {
		t.Fatalf("click 全部更新: %v", err)
	}
	waitPluginCond(t, a, tt, "one-click 全部更新 installs dongpian 2.0.0", func() bool {
		m, ok := a.ensurePluginRegistry().Manifest("dongpian")
		return ok && m.Version == "2.0.0" && !a.pluginInstalling["dongpian"]
	})
	if a.pluginUpdateCount() != 0 || tt.HasText("有 1 款可更新") || tt.HasText("全部更新") {
		t.Fatalf("update badge/button did not clear after 全部更新: count=%d texts=%q", a.pluginUpdateCount(), tt.Texts())
	}

	a.settingsPage = settingsModes
	tt.Frame()
	plgTabRect, _ = tt.Find("插件市场")
	if hasAccentInRect(plgTabRect, true) {
		t.Fatal("expected accent dot on Settings sidebar 插件市场 tab to disappear after update")
	}
	a.settingsOpen = false
	tt.Frame()
	settingsBtnRect, _ = tt.Find("设置")
	if hasAccentInRect(settingsBtnRect, false) {
		t.Fatal("expected accent dot on main window 设置 button to disappear after update")
	}

	a.switchMode(pluginMode("dongpian"))
	p := a.ensurePlugin("dongpian")
	a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "dp_1", Title: "凡人修仙传", Playable: true})
	waitPluginCond(t, a, tt, "dongpian active video playback started", func() bool {
		return p.player != nil && p.player.pl.vp != nil && !p.player.loading
	})
	if len(openedVideos) != 1 {
		t.Fatalf("openedVideos = %d, want 1", len(openedVideos))
	}
	activeVP := openedVideos[0]
	activeVP.setPos(42 * time.Second)

	srvMu.Lock()
	servedVer = "9.9.9"
	servedMDP = mdpV9
	srvMu.Unlock()

	a.refreshPluginMarket(false)
	waitPluginCond(t, a, tt, "dongpian 9.9.9 detected while video playing", func() bool {
		return !a.pluginMarketLoading && a.pluginUpdateCount() == 1
	})

	a.toast = ""
	a.openSettings(settingsPlugins)
	tt.Frame()
	if err := tt.Click("自动静默更新开关"); err != nil {
		t.Fatalf("click 自动静默更新开关: %v; texts=%q", err, tt.Texts())
	}
	if !a.pluginAutoUpdate {
		t.Fatal("expected pluginAutoUpdate == true after toggling 自动静默更新开关")
	}
	waitPluginCond(t, a, tt, "silent auto-update hot-swaps dongpian to 9.9.9 without interrupting playback", func() bool {
		m, ok := a.ensurePluginRegistry().Manifest("dongpian")
		return ok && m.Version == "9.9.9" && !a.pluginInstalling["dongpian"]
	})

	if a.toast != "" {
		t.Fatalf("silent auto-update unexpectedly overwrote toast: %q", a.toast)
	}
	if a.pluginUpdateCount() != 0 {
		t.Fatalf("pluginUpdateCount after silent hot-update = %d, want 0", a.pluginUpdateCount())
	}
	if p.manifest.Version != "9.9.9" || p.inst == nil || p.inst.Manifest().Version != "9.9.9" {
		t.Fatalf("active pluginApp did not hot-swap manifest/inst in place: manifest=%q inst=%v", p.manifest.Version, p.inst)
	}
	if p.player == nil || p.player.pl.vp != activeVP || !activeVP.Playing() || activeVP.Position() != 42*time.Second || len(openedVideos) != 1 {
		t.Fatalf("active video playback was interrupted during silent hot-update: player=%v sameVP=%v playing=%v pos=%v opened=%d",
			p.player != nil, p.player != nil && p.player.pl.vp == activeVP, activeVP.Playing(), activeVP.Position(), len(openedVideos))
	}

	a.settingsOpen = false
	tt.Frame()
	settingsBtnRect, _ = tt.Find("设置")
	if hasAccentInRect(settingsBtnRect, false) {
		t.Fatal("expected main window notification dot to be removed after silent auto-update")
	}

	srvMu.Lock()
	servedVer = "10.0.0"
	servedMDP = mdpV10
	srvMu.Unlock()
	a.checkPluginUpdates()
	waitPluginCond(t, a, tt, "background checkPluginUpdates silently hot-updates dongpian to 10.0.0", func() bool {
		m, ok := a.ensurePluginRegistry().Manifest("dongpian")
		return ok && m.Version == "10.0.0" && !a.pluginInstalling["dongpian"]
	})
	if a.toast != "" || a.pluginUpdateCount() != 0 || p.manifest.Version != "10.0.0" || p.player == nil || p.player.pl.vp != activeVP || !activeVP.Playing() {
		t.Fatalf("periodic background hot-update broke playback or left stale state: toast=%q count=%d ver=%q sameVP=%v playing=%v",
			a.toast, a.pluginUpdateCount(), p.manifest.Version, p.player != nil && p.player.pl.vp == activeVP, activeVP.Playing())
	}

	flushTestSettings(t, a)
	rawSettings, err := os.ReadFile(settingsPath)
	if err != nil || !strings.Contains(string(rawSettings), `"pluginAutoUpdate": true`) {
		t.Fatalf("expected settings.json to persist pluginAutoUpdate: true, got (%s, %v)", string(rawSettings), err)
	}
	reloaded := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	reloaded.loadSettings(settingsPath)
	t.Cleanup(func() {
		if reloaded.pluginReg != nil {
			_ = reloaded.pluginReg.Close()
		}
	})
	if !reloaded.pluginAutoUpdate {
		t.Fatal("reloaded app did not restore pluginAutoUpdate == true from settings.json")
	}
}

type fakeRadioPluginInstance struct {
	plugin.BaseInstance
	detail   plugin.WorkDetail
	episodes []plugin.EpisodeItem
	stream   plugin.ResolvedStream
}

func (f *fakeRadioPluginInstance) HomeFeed(context.Context, string) (plugin.HomeFeed, error) {
	return plugin.HomeFeed{
		Sections: []plugin.FeedSection{{
			ID:    "cn_hot",
			Title: "华语热门电台",
			Cards: []plugin.CatalogCard{f.detail.Card},
		}},
	}, nil
}

func (f *fakeRadioPluginInstance) Detail(context.Context, string) (plugin.WorkDetail, error) {
	return f.detail, nil
}

func (f *fakeRadioPluginInstance) Episodes(context.Context, string, int, int) (plugin.EpisodePage, error) {
	return plugin.EpisodePage{
		Episodes:   f.episodes,
		TotalCount: len(f.episodes),
	}, nil
}

func (f *fakeRadioPluginInstance) AllEpisodes(context.Context, string) ([]plugin.EpisodeItem, error) {
	return f.episodes, nil
}

func (f *fakeRadioPluginInstance) ResolvePlayable(context.Context, string, string) (plugin.ResolvedStream, error) {
	return f.stream, nil
}

type fakeRadioAudioVideo struct {
	*fakePluginClockVideo
}

func (f *fakeRadioAudioVideo) Size() (int, int) { return 0, 0 }

func TestPluginPlayerLiveAudioRadioStageAndTransportBar(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "Douyin", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o700); err != nil {
		t.Fatal(err)
	}

	radioManifest := plugin.Manifest{
		ID:           "radio",
		Version:      "0.1.0",
		Name:         "MyRadio",
		Label:        "网络电台",
		Group:        plugin.GroupReadListen,
		AccentColor:  "#0EA5E9",
		Capabilities: []string{plugin.CapHome, plugin.CapCatalog, plugin.CapDetail, plugin.CapSearch},
		Channels:     []plugin.ChannelSpec{{ID: "home", Title: "推荐", Kind: "shelves"}},
	}

	card := plugin.CatalogCard{
		ID:          "st-cnr-1",
		Title:       "CNR-1 中国之声",
		ContentKind: "radio",
		Area:        "中国大陆",
		Language:    "chinese",
		Genres:      []string{"news", "talk"},
		Remarks:     "AAC · 192k",
		Playable:    true,
	}
	inst := &fakeRadioPluginInstance{
		BaseInstance: plugin.BaseInstance{M: radioManifest},
		detail: plugin.WorkDetail{
			Card:                card,
			Description:         "地区：中国大陆\n流格式：AAC · 192 kbps",
			CurrentEpisodeCount: 1,
			TotalEpisodeCount:   1,
			EpisodeProgressText: "正在直播",
		},
		episodes: []plugin.EpisodeItem{{
			ID:     "st-cnr-1",
			Number: 1,
			Title:  "正在直播",
			Token:  "st-cnr-1",
		}},
		stream: plugin.ResolvedStream{
			StreamURL:    "https://radio.example/cnr1.aac",
			URLKind:      "live_audio",
			IsLive:       true,
			ProviderID:   "primary",
			Label:        "主线路 · AAC 192kbps",
			EpisodeID:    "st-cnr-1",
			EpisodeToken: "st-cnr-1",
			DisplayName:  "正在直播",
			Lines: []plugin.LineOption{
				{ID: "primary", ProviderID: "primary", Label: "主线路 · AAC 192kbps", URL: "https://radio.example/cnr1.aac", URLKind: "live_audio"},
				{ID: "fallback", ProviderID: "fallback", Label: "备用线路 · MP3 128kbps", URL: "https://radio.example/cnr1.mp3", URLKind: "live_audio"},
			},
		},
	}

	var openedURL string
	baseClock := newFakePluginClockVideo(7 * time.Hour)
	baseClock.setPos(18 * time.Second)
	fakeAudio := &fakeRadioAudioVideo{fakePluginClockVideo: baseClock}

	a := withRoots(&app{
		pages:  []*page{stub("推荐", 1)},
		posted: make(chan func(), 128),
		openPluginStream: func(_ context.Context, rawURL string, _ media.StreamOptions, _ bool) (players, error) {
			openedURL = rawURL
			fakeAudio.Play()
			return players{vp: fakeAudio}, nil
		},
	})
	a.loadSettings(settingsPath)
	reg := a.ensurePluginRegistry()
	reg.RegisterCustom(radioManifest, func(_ plugin.Manifest, _ plugin.RuntimeConfig, h *plugin.HistoryStore) (plugin.Instance, error) {
		inst.Hist = h
		return inst, nil
	})
	internPluginManifest(radioManifest)
	t.Cleanup(func() {
		a.pluginsClose()
		if a.pluginReg != nil {
			_ = a.pluginReg.Close()
		}
	})

	tt := newTester(a)
	tt.SetSize(1180, 780)
	a.switchMode(pluginMode("radio"))
	p := a.ensurePlugin("radio")
	a.pluginOpenCardFor(p, card)

	waitPluginCond(t, a, tt, "live radio audio stream opened", func() bool {
		return p.player != nil && !p.player.loading && p.player.pl.vp != nil
	})

	if openedURL != "https://radio.example/cnr1.aac" {
		t.Fatalf("openedURL = %q", openedURL)
	}
	pl := p.player
	if !pl.isLive() || !pl.isAudioStage() {
		t.Fatalf("expected isLive=true and isAudioStage=true, got live=%v audioStage=%v", pl.isLive(), pl.isAudioStage())
	}
	if pl.duration() != 0 {
		t.Fatalf("live radio duration() = %v, want 0", pl.duration())
	}

	// Render stage and verify centered radio card + live transport bar (no scrub bar or speed menu).
	tt.Frame()
	if !tt.HasText("CNR-1 中国之声") || !tt.HasText("直播中") || !tt.HasText("直播") {
		t.Fatalf("radio stage missing title/live badges; texts=%q", tt.Texts())
	}
	if !tt.HasText("主线路 · AAC 192kbps · 中国大陆 · chinese") {
		t.Fatalf("radio stage missing line/region subtitle; texts=%q", tt.Texts())
	}
	if _, hasScrub := tt.Find("进度"); hasScrub {
		t.Fatal("live radio transport bar should hide VOD seek scrub bar")
	}
	if tt.HasText("片头片尾") {
		t.Fatal("live radio should hide intro/outro settings")
	}
	if tt.HasText("倍速") {
		t.Fatal("live radio transport bar should hide playback speed selector")
	}

	// Seeking is a no-op for live streams.
	seekBefore := fakeAudio.Position()
	a.pluginSeek(p, pl, 5*time.Minute)
	if fakeAudio.Position() != seekBefore {
		t.Fatalf("pluginSeek mutated live stream position: got %v, want %v", fakeAudio.Position(), seekBefore)
	}

	// History records station for quick re-open without fake VOD resume offset.
	a.pluginCheckpointFor(p, true)
	saved, ok := p.hist.Get("st-cnr-1")
	if !ok {
		t.Fatal("expected live radio station to be recorded in plugin history")
	}
	if saved.PositionSec != 0 || saved.DurationSec != 0 {
		t.Fatalf("expected 0s history offset for live radio, got pos=%.1f dur=%.1f", saved.PositionSec, saved.DurationSec)
	}

	// Pausing updates the live stage badge to 已暂停.
	a.pluginTogglePlayFor(p)
	tt.Frame()
	if !pl.paused || !tt.HasText("已暂停") {
		t.Fatalf("expected paused radio stage to show 已暂停; paused=%v texts=%q", pl.paused, tt.Texts())
	}

	// Returning to radio home renders radio-specific copy, recent-listen rail, and procedural monogram cover.
	a.pluginPopFor(p)
	p.homeLoaded = true
	p.homeSections = []plugin.FeedSection{{
		ID:    "cn_hot",
		Title: "华语热门电台",
		Cards: []plugin.CatalogCard{card},
	}}
	tt.Frame()
	if !tt.HasText("全球直播电台精选与最近收听") || !tt.HasText("最近收听") || !tt.HasText("CNR-1") {
		t.Fatalf("radio home missing radio copy or procedural cover monogram; texts=%q", tt.Texts())
	}
}

func TestRadioCoverMonogramAndDomesticClientRouting(t *testing.T) {
	t.Parallel()
	monoCases := [][2]string{
		{"CNR-1 中国之声", "CNR-1"},
		{"CCTV-13 新闻（伴音）", "CCTV"},
		{"NHK WORLD RADIO", "NHK"},
		{"BBC World Service", "BBC"},
		{"RTHK Radio-1", "RTHK"},
		{"怀集音乐之声", "怀集"},
		{"第一财经", "第一"},
		{"WKDM 纽约华语广播", "WKDM"},
		{"891线上音乐台", "891"},
	}
	for _, tc := range monoCases {
		if got := radioCoverMonogram(tc[0]); got != tc[1] {
			t.Errorf("radioCoverMonogram(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}

	if !isDomesticRadioHost("http://lhttp.qtfm.cn/live/15318317/64k.mp3") || !isDomesticRadioHost("https://piccpndali.v.myalicdn.com/audio/cctv4_2.m3u8") {
		t.Fatal("expected domestic Chinese radio CDNs to match isDomesticRadioHost")
	}
	if isDomesticRadioHost("https://stream.live.vc.bbcmedia.co.uk/bbc_world_service") || isDomesticRadioHost("http://127.0.0.1:8080/live.mp3") {
		t.Fatal("international or loopback host should not match isDomesticRadioHost")
	}
	proxyCl := &http.Client{}
	cnOrder := pluginLiveStreamClients("http://lhttp.qtfm.cn/live/15318317/64k.mp3", proxyCl)
	if len(cnOrder) != 2 || cnOrder[0] != pluginDirectMediaClient() || cnOrder[1] != proxyCl {
		t.Fatalf("domestic client order = %v, want [direct, proxy]", cnOrder)
	}
	intlOrder := pluginLiveStreamClients("https://stream.live.vc.bbcmedia.co.uk/bbc_world_service", proxyCl)
	if len(intlOrder) != 2 || intlOrder[0] != proxyCl || intlOrder[1] != pluginDirectMediaClient() {
		t.Fatalf("international client order = %v, want [proxy, direct]", intlOrder)
	}
}
