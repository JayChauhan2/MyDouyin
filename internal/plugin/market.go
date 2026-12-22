package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// DefaultMarketURL is the official MyDouyin Plugin Market index.
	DefaultMarketURL = "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/index.json"

	officialPluginsRawPrefix = "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/"
	officialPluginsCDNPrefix = "https://cdn.jsdelivr.net/gh/margbug01/mydouyin-plugins@main/"

	maxMarketIndexBytes = 2 << 20 // 2 MiB
	marketFetchTimeout  = 15 * time.Second
	marketSourceTimeout = 4 * time.Second
	marketHostCooldown  = 2 * time.Minute
)

var (
	marketMirrorMu      sync.Mutex
	marketHostSkipUntil = map[string]time.Time{}
	marketGitHubProxies = []string{"https://wget.la/", "https://gh-proxy.org/", "https://gh-proxy.com/"}
)

func officialMarketIndexURLs() []string {
	urls := make([]string, 0, 1+len(marketGitHubProxies)+1)
	urls = append(urls, DefaultMarketURL)
	for _, pfx := range marketGitHubProxies {
		urls = append(urls, pfx+DefaultMarketURL)
	}
	urls = append(urls, officialPluginsCDNPrefix+"index.json")
	return urls
}

func officialBundleFallbackURLs(rawURL string) []string {
	rel, ok := strings.CutPrefix(rawURL, officialPluginsRawPrefix)
	if !ok || rel == "" {
		return nil
	}
	out := make([]string, 0, len(marketGitHubProxies)+1)
	for _, pfx := range marketGitHubProxies {
		out = append(out, pfx+rawURL)
	}
	out = append(out, officialPluginsCDNPrefix+rel)
	return out
}

func marketURLOnCooldown(rawURL string, now time.Time) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return false
	}
	marketMirrorMu.Lock()
	until, ok := marketHostSkipUntil[u.Host]
	marketMirrorMu.Unlock()
	return ok && now.Before(until)
}

func markMarketHostState(rawURL string, failed bool, now time.Time) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return
	}
	marketMirrorMu.Lock()
	if failed {
		marketHostSkipUntil[u.Host] = now.Add(marketHostCooldown)
	} else {
		delete(marketHostSkipUntil, u.Host)
	}
	marketMirrorMu.Unlock()
}

// MarketItem describes one plugin card in the Plugin Market catalog.
type MarketItem struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Label         string   `json:"label"`
	LabelEn       string   `json:"labelEn,omitempty"`
	Version       string   `json:"version"`
	Author        string   `json:"author,omitempty"`
	Description   string   `json:"description"`
	DescriptionEn string   `json:"descriptionEn,omitempty"`
	Group         string   `json:"group,omitempty"`
	AccentColor   string   `json:"accentColor,omitempty"`
	Capabilities  []string `json:"capabilities,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	TagsEn        []string `json:"tagsEn,omitempty"`
	IconURL       string   `json:"iconUrl,omitempty"`
	DownloadURL   string   `json:"downloadUrl"`
	SHA256        string   `json:"sha256,omitempty"`
	Official      bool     `json:"official,omitempty"`
	IconPNG       []byte   `json:"-"`
}

// MarketIndex is the JSON payload served by a Plugin Market subscription URL.
type MarketIndex struct {
	UpdatedAt string       `json:"updatedAt,omitempty"`
	Plugins   []MarketItem `json:"plugins"`
}

// SeedMarketItems returns the built-in official catalog cards so the Plugin
// Market renders immediately even when offline or before R2 index deployment.
func SeedMarketItems() []MarketItem {
	var dpPNG []byte
	var dpCaps []string
	dpVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/dongpian"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			dpPNG = m.PNGBytes
			dpCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				dpVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var radioPNG []byte
	var radioCaps []string
	radioVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/radio"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			radioPNG = m.PNGBytes
			radioCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				radioVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var cctvPNG []byte
	var cctvCaps []string
	cctvVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/cctv"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			cctvPNG = m.PNGBytes
			cctvCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				cctvVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var xhsPNG []byte
	var xhsCaps []string
	xhsVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/xhs"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			xhsPNG = m.PNGBytes
			xhsCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				xhsVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var wxrPNG []byte
	var wxrCaps []string
	wxrVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/weread"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			wxrPNG = m.PNGBytes
			wxrCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				wxrVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var zhPNG []byte
	var zhCaps []string
	zhVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/zhihu"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			zhPNG = m.PNGBytes
			zhCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				zhVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var twPNG []byte
	var twCaps []string
	twVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/twitter"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			twPNG = m.PNGBytes
			twCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				twVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var insPNG []byte
	var insCaps []string
	insVer := "0.1.4"
	if sub, err := fs.Sub(builtinFS, "builtin/ins"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			insPNG = m.PNGBytes
			insCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				insVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var comicPNG []byte
	var comicCaps []string
	comicVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/comic"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			comicPNG = m.PNGBytes
			comicCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				comicVer = strings.TrimSpace(m.Version)
			}
		}
	}
	var embyPNG []byte
	var embyCaps []string
	embyVer := "0.1.0"
	if sub, err := fs.Sub(builtinFS, "builtin/emby"); err == nil {
		if m, merr := readManifestFromFS(sub, true, ""); merr == nil {
			embyPNG = m.PNGBytes
			embyCaps = slices.Clone(m.Capabilities)
			if strings.TrimSpace(m.Version) != "" {
				embyVer = strings.TrimSpace(m.Version)
			}
		}
	}
	return []MarketItem{
		{
			ID:            "dongpian",
			Name:          "MyDongpian",
			Label:         "懂片帝",
			LabelEn:       "Dongpian",
			Version:       dpVer,
			Author:        "MyDouyin Official",
			Description:   "聚合电影、剧集、动漫、综艺、竖屏短剧与追剧周表，支持自然语言 AI 剧情找片与多线路弹幕播放",
			DescriptionEn: "Movies, series, anime, variety, vertical short dramas, release schedule, streaming AI plot finder, and multi-line danmaku",
			Group:         GroupVODDrama,
			AccentColor:   "#6366F1",
			Capabilities:  dpCaps,
			Tags:          []string{"官方精选", "AI 找片", "竖屏短剧", "追剧周表", "弹幕"},
			TagsEn:        []string{"Official", "AI Finder", "Short Dramas", "Schedule", "Danmaku"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/dongpian-" + dpVer + ".mdp",
			Official:      true,
			IconPNG:       dpPNG,
		},
		{
			ID:            "radio",
			Name:          "MyRadio",
			Label:         "网络电台",
			LabelEn:       "Radio",
			Version:       radioVer,
			Author:        "MyDouyin Official",
			Description:   "聚合全球网络电台与直播广播（Radio Browser），支持华语电台、音乐流派、新闻资讯与全球广播按地区筛选收听",
			DescriptionEn: "Global live internet radio directory powered by Radio Browser with Chinese, music, news, and country channels",
			Group:         GroupReadListen,
			AccentColor:   "#0EA5E9",
			Capabilities:  radioCaps,
			Tags:          []string{"官方精选", "网络电台", "全球广播", "音乐电台", "直播音频"},
			TagsEn:        []string{"Official", "Internet Radio", "Global FM", "Music", "Live Audio"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/radio-" + radioVer + ".mdp",
			Official:      true,
			IconPNG:       radioPNG,
		},
		{
			ID:            "cctv",
			Name:          "MyCCTV",
			Label:         "央视直播",
			LabelEn:       "CCTV Live",
			Version:       cctvVer,
			Author:        "MyDouyin Official",
			Description:   "21 路央视官方电视直播（CCTV-1 至 CCTV-17、中文国际欧美版与 CCTV-4K），含 EPG 节目单、正在播出提示、多云 CDN 多线路多码率切换与纯伴音线路",
			DescriptionEn: "21 official CCTV live TV channels with EPG program guide, multi-CDN redundant lines, bitrate variants, and audio-only companion streams",
			Group:         GroupLiveHub,
			AccentColor:   "#C8281E",
			Capabilities:  cctvCaps,
			Tags:          []string{"官方精选", "电视直播", "央视", "EPG 节目单", "高清直播"},
			TagsEn:        []string{"Official", "Live TV", "CCTV", "EPG Guide", "HD Streams"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/cctv-" + cctvVer + ".mdp",
			Official:      true,
			IconPNG:       cctvPNG,
		},
		{
			ID:            "xhs",
			Name:          "MyXHS",
			Label:         "小红书",
			LabelEn:       "Xiaohongshu",
			Version:       xhsVer,
			Author:        "MyDouyin Official",
			Description:   "小红书图文与视频笔记：推荐/频道信息流、综合与视频搜索、图文图集浏览、视频多码率播放，支持扫码登录与 Cookie 导入",
			DescriptionEn: "Xiaohongshu (RED) image-and-video notes: recommended feed and category channels, search with sort and type filters, gallery reader, multi-bitrate playback, QR login and cookie import",
			Group:         GroupVideoCommunity,
			AccentColor:   "#FF2442",
			Capabilities:  xhsCaps,
			Tags:          []string{"官方精选", "小红书", "图文笔记", "视频笔记", "扫码登录"},
			TagsEn:        []string{"Official", "Xiaohongshu", "RED Notes", "Video Notes", "QR Login"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/xhs-" + xhsVer + ".mdp",
			Official:      true,
			IconPNG:       xhsPNG,
		},
		{
			ID:            "weread",
			Name:          "MyWXRead",
			Label:         "微信读书",
			LabelEn:       "WeRead",
			Version:       wxrVer,
			Author:        "MyDouyin Official",
			Description:   "微信读书：微信扫码登录，书架与阅读进度和网页/App 同步，榜单分类与搜索，EPUB/TXT 正文与插图，付费章试读，书评",
			DescriptionEn: "WeChat Read: WeChat QR sign-in, shelf and reading progress synced with the web and app, rankings, categories and search, EPUB/TXT chapters with pictures, paid-chapter previews, book reviews",
			Group:         GroupReadListen,
			AccentColor:   "#1B6FF2",
			Capabilities:  wxrCaps,
			Tags:          []string{"官方精选", "微信读书", "电子书", "进度同步", "扫码登录", "书评"},
			TagsEn:        []string{"Official", "WeRead", "Ebooks", "Progress Sync", "QR Login", "Reviews"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/weread-" + wxrVer + ".mdp",
			Official:      true,
			IconPNG:       wxrPNG,
		},
		{
			ID:            "zhihu",
			Name:          "MyZhihu",
			Label:         "知乎",
			LabelEn:       "Zhihu",
			Version:       zhVer,
			Author:        "MyDouyin Official",
			Description:   "知乎问答、热榜、专栏长文、想法图集与知乎视频：免登录看全站热榜，支持多回答目录阅读、高清插图、视频播放、评论互动与扫码/Cookie 登录",
			DescriptionEn: "Zhihu Q&A, Hot List, Zhuanlan articles, Pin photo galleries, and ZVideos: guest hot list, multi-answer chapter reader with HD images, MP4 playback, comments, interactions, and QR/Cookie sign-in",
			Group:         GroupReadListen,
			AccentColor:   "#1772F6",
			Capabilities:  zhCaps,
			Tags:          []string{"官方精选", "知乎", "热榜", "问答专栏", "知乎视频", "扫码登录"},
			TagsEn:        []string{"Official", "Zhihu", "Hot List", "Q&A & Columns", "ZVideo", "QR Login"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/zhihu-" + zhVer + ".mdp",
			Official:      true,
			IconPNG:       zhPNG,
		},
		{
			ID:            "twitter",
			Name:          "MyTwitter",
			Label:         "推特",
			LabelEn:       "X (Twitter)",
			Version:       twVer,
			Author:        "MyDouyin Official",
			Description:   "X (Twitter) 推文与视频时间线：免登录浏览热门趋势与话题，支持内置网页登录与 Cookie 导入，含为你推荐/正在关注/书签/个人资料、蓝V认证、Grok 自动翻译、转推与引用、文章卡片及评论互动",
			DescriptionEn: "X (Twitter) posts and video timeline: guest trending and topics, built-in WebView and Cookie sign-in, For You, Following, Bookmarks, Profile, verified badges, Grok auto-translation, retweets, articles, and replies",
			Group:         GroupVideoCommunity,
			AccentColor:   "#1D9BF0",
			Capabilities:  twCaps,
			Tags:          []string{"官方精选", "推特", "X", "时间线", "视频推文", "自动翻译"},
			TagsEn:        []string{"Official", "Twitter", "X", "Timeline", "Video Posts", "Auto-Translate"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/twitter-" + twVer + ".mdp",
			Official:      true,
			IconPNG:       twPNG,
		},
		{
			ID:            "ins",
			Name:          "MyIns",
			Label:         "Instagram",
			LabelEn:       "Instagram",
			Version:       insVer,
			Author:        "MyDouyin Official",
			Description:   "Instagram 图文、多图轮播与 Reels 短视频：推荐与分类瀑布流、博主主页、关键词与话题搜索、无损原图浏览、多码率视频播放、评论互动与网页/Cookie 登录",
			DescriptionEn: "Instagram photos, carousels, and Reels: masonry waterfall feeds, discovery channels, creator profiles, search, full-resolution gallery viewer, multi-bitrate video playback, comments, interactions, and Web/Cookie sign-in",
			Group:         GroupVideoCommunity,
			AccentColor:   "#E1306C",
			Capabilities:  insCaps,
			Tags:          []string{"官方精选", "Instagram", "图文轮播", "Reels", "博主主页", "瀑布流"},
			TagsEn:        []string{"Official", "Instagram", "Carousels", "Reels", "Profiles", "Waterfall"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/ins-" + insVer + ".mdp",
			Official:      true,
			IconPNG:       insPNG,
		},
		{
			ID:            "comic",
			Name:          "MyComic",
			Label:         "漫画",
			LabelEn:       "Comics",
			Version:       comicVer,
			Author:        "MyDouyin Official",
			Description:   "聚合漫画阅读器：支持订阅 Venera 漫源仓库与第三方 .js 漫画源，跨源搜索、统一追更书架、条漫瀑布流与日漫页漫阅读，支持图片反混淆解密",
			DescriptionEn: "Multi-source comic reader supporting Venera JS comic source repos, cross-source search, unified bookshelf, vertical webtoon and RTL/LTR paged reading, and image descrambling",
			Group:         GroupReadListen,
			AccentColor:   "#F97316",
			Capabilities:  comicCaps,
			Tags:          []string{"官方精选", "漫画", "Venera 漫源", "条漫", "页漫", "追更书架"},
			TagsEn:        []string{"Official", "Comics", "Venera Sources", "Webtoon", "Manga", "Bookshelf"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/comic-" + comicVer + ".mdp",
			Official:      true,
			IconPNG:       comicPNG,
		},
		{
			ID:            "emby",
			Name:          "MyEmby",
			Label:         "Emby",
			LabelEn:       "Emby",
			Version:       embyVer,
			Author:        "MyDouyin Official",
			Description:   "纯原生 Emby 媒体库客户端：支持账号密码与 API 密钥直连、继续观看/接下来播放与动态媒体库频道、多版本 4K 原片直连与转码回退、外挂多语言特效字幕、多音轨切换、弹弹play 弹幕匹配、TMDB 元数据补全与播放进度双向同步",
			DescriptionEn: "Native Emby client with password & API key auth, Continue Watching, Next Up, dynamic library channels, multi-version 4K DirectPlay & HLS transcode fallback, external multi-format subtitles, multi-audio tracks, Dandanplay danmaku, TMDB enrichment, and playback progress sync",
			Group:         GroupVODDrama,
			AccentColor:   "#52B54B",
			Capabilities:  embyCaps,
			Tags:          []string{"官方精选", "Emby", "NAS 媒体库", "原片直连", "弹幕", "进度同步"},
			TagsEn:        []string{"Official", "Emby", "NAS Media", "DirectPlay", "Danmaku", "Progress Sync"},
			DownloadURL:   "https://raw.githubusercontent.com/margbug01/mydouyin-plugins/main/dist/emby-" + embyVer + ".mdp",
			Official:      true,
			IconPNG:       embyPNG,
		},
	}
}

// NewMarketHTTPClient builds an HTTP client for market index and bundle pulls,
// honoring optional proxyURL for non-loopback targets.
func NewMarketHTTPClient(proxyURL string) *http.Client {
	trimmed := strings.TrimSpace(proxyURL)
	var parsed *url.URL
	if trimmed != "" {
		if !strings.Contains(trimmed, "://") {
			trimmed = "http://" + trimmed
		}
		parsed, _ = url.Parse(trimmed)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext
	tr.TLSHandshakeTimeout = 5 * time.Second
	tr.ResponseHeaderTimeout = 6 * time.Second
	tr.Proxy = func(req *http.Request) (*url.URL, error) {
		if req == nil || req.URL == nil || isLoopbackHost(req.URL.Hostname()) {
			return nil, nil
		}
		if parsed != nil {
			return parsed, nil
		}
		return http.ProxyFromEnvironment(req)
	}
	return &http.Client{
		Transport: tr,
		Timeout:   marketFetchTimeout,
	}
}

func marketHTTPClient(client *http.Client) *http.Client {
	if client != nil {
		return client
	}
	return NewMarketHTTPClient("")
}

// FetchMarket loads the official seed catalog and merges remote MarketIndex
// entries from DefaultMarketURL and any user-configured extraSources.
// Failure on DefaultMarketURL alone falls back cleanly to SeedMarketItems;
// explicit extraSources return an error only when every requested extra source fails.
func FetchMarket(ctx context.Context, client *http.Client, extraSources []string) ([]MarketItem, error) {
	hc := marketHTTPClient(client)
	items := SeedMarketItems()
	byID := make(map[string]int, len(items))
	for i, it := range items {
		byID[it.ID] = i
	}

	merge := func(remote []MarketItem) {
		for _, it := range remote {
			it.ID = strings.TrimSpace(it.ID)
			if it.ID == "" {
				continue
			}
			if idx, exists := byID[it.ID]; exists {
				prev := items[idx]
				if prev.Official && strings.TrimSpace(prev.Version) != "" && strings.TrimSpace(it.Version) != "" &&
					CompareVersions(prev.Version, it.Version) > 0 {
					continue
				}
				if len(it.IconPNG) == 0 {
					it.IconPNG = prev.IconPNG
				}
				if it.LabelEn == "" {
					it.LabelEn = prev.LabelEn
				}
				if it.DescriptionEn == "" {
					it.DescriptionEn = prev.DescriptionEn
				}
				if len(it.TagsEn) == 0 {
					it.TagsEn = prev.TagsEn
				}
				items[idx] = it
			} else {
				byID[it.ID] = len(items)
				items = append(items, it)
			}
		}
	}

	if !testing.Testing() {
		if idx, ok := fetchOfficialMarketIndex(ctx, hc, officialMarketIndexURLs()); ok {
			merge(idx.Plugins)
		}
	}

	var firstExtraErr error
	for _, src := range extraSources {
		src = strings.TrimSpace(src)
		if src == "" || src == DefaultMarketURL {
			continue
		}
		idx, err := FetchMarketIndex(ctx, hc, src)
		if err != nil {
			if firstExtraErr == nil {
				firstExtraErr = err
			}
			continue
		}
		merge(idx.Plugins)
	}
	return items, firstExtraErr
}

func fetchOfficialMarketIndex(ctx context.Context, hc *http.Client, urls []string) (MarketIndex, bool) {
	now := time.Now()
	active := make([]string, 0, len(urls))
	for _, u := range urls {
		if !marketURLOnCooldown(u, now) {
			active = append(active, u)
		}
	}
	if len(active) == 0 {
		active = urls
	}
	for _, u := range active {
		if ctx.Err() != nil {
			return MarketIndex{}, false
		}
		attemptCtx, cancel := context.WithTimeout(ctx, marketSourceTimeout)
		idx, err := FetchMarketIndex(attemptCtx, hc, u)
		cancel()
		if err == nil {
			markMarketHostState(u, false, time.Now())
			return idx, true
		}
		markMarketHostState(u, true, time.Now())
	}
	return MarketIndex{}, false
}

// FetchMarketIndex fetches and parses a remote MarketIndex JSON URL.
func FetchMarketIndex(ctx context.Context, client *http.Client, indexURL string) (MarketIndex, error) {
	raw, _, err := fetchURLBytes(ctx, marketHTTPClient(client), indexURL, maxMarketIndexBytes)
	if err != nil {
		return MarketIndex{}, err
	}
	var idx MarketIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return MarketIndex{}, fmt.Errorf("plugin market: invalid index JSON from %s: %w", indexURL, err)
	}
	if idx.Plugins == nil {
		return MarketIndex{}, fmt.Errorf("plugin market: %s missing plugins array", indexURL)
	}
	return idx, nil
}

// PullMarketItem pulls a MarketItem's Bundle over HTTP (verifying SHA256 when
// specified), falling back to the embedded official bundle if an official item's
// remote CDN package is temporarily offline or not yet uploaded.
func PullMarketItem(ctx context.Context, client *http.Client, item MarketItem) (Bundle, error) {
	if item.Official {
		if seedM, _, ok := embeddedSeedPlugin(item.ID, ""); ok &&
			strings.TrimSpace(seedM.Version) != "" && strings.TrimSpace(item.Version) != "" &&
			CompareVersions(seedM.Version, item.Version) > 0 {
			if seed, ok := BuiltinBundle(item.ID); ok {
				return seed, nil
			}
		}
	}
	hc := marketHTTPClient(client)
	dl := strings.TrimSpace(item.DownloadURL)
	if dl != "" {
		b, err := pullBundleWithSHA(ctx, hc, dl, item.SHA256)
		if err == nil {
			return b, nil
		}
		if item.Official {
			if seed, ok := BuiltinBundle(item.ID); ok {
				return seed, nil
			}
		}
		return Bundle{}, err
	}
	if seed, ok := BuiltinBundle(item.ID); ok {
		return seed, nil
	}
	return Bundle{}, fmt.Errorf("plugin market: %q has no downloadUrl", item.ID)
}

func pullBundleWithSHA(ctx context.Context, client *http.Client, rawURL, wantSHA256 string) (Bundle, error) {
	wantSHA256 = strings.ToLower(strings.TrimSpace(wantSHA256))
	if wantSHA256 == "" {
		return PullBundleFromURL(ctx, client, rawURL)
	}
	candidates := append([]string{rawURL}, officialBundleFallbackURLs(rawURL)...)
	var lastErr error
	for _, cand := range candidates {
		if ctx.Err() != nil {
			return Bundle{}, ctx.Err()
		}
		raw, _, err := fetchURLBytes(ctx, client, cand, maxBundleArchiveBytes)
		if err != nil {
			lastErr = err
			continue
		}
		sum := sha256.Sum256(raw)
		got := hex.EncodeToString(sum[:])
		if got != wantSHA256 {
			lastErr = fmt.Errorf("plugin: sha256 mismatch for %s (got %s, want %s)", cand, got, wantSHA256)
			continue
		}
		return BundleFromZipBytes(raw)
	}
	return Bundle{}, lastErr
}

// PullBundleFromURL downloads and packages a plugin Bundle from:
//  1. A .zip or .mdp HTTP(S) archive URL
//  2. A GitHub repository or subdirectory URL (https://github.com/owner/repo[/tree/ref/dir])
//  3. A direct manifest.json HTTP(S) URL (fetching entry script and icons relative to it)
func PullBundleFromURL(ctx context.Context, client *http.Client, rawURL string) (Bundle, error) {
	hc := marketHTTPClient(client)
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return Bundle{}, errors.New("plugin: empty URL")
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return Bundle{}, fmt.Errorf("plugin: invalid HTTP(S) URL %q", trimmed)
	}

	if strings.EqualFold(u.Hostname(), "github.com") {
		if b, handled, gerr := pullFromGitHubURL(ctx, hc, u); handled {
			return b, gerr
		}
	}

	data, ct, err := fetchURLBytes(ctx, hc, trimmed, maxBundleArchiveBytes)
	if err != nil {
		return Bundle{}, err
	}

	// Detect ZIP / MDP archive by magic header PK\x03\x04 or file extension.
	lowerPath := strings.ToLower(u.Path)
	if (len(data) >= 4 && bytes.Equal(data[:4], []byte{'P', 'K', 3, 4})) ||
		strings.HasSuffix(lowerPath, ".zip") || strings.HasSuffix(lowerPath, ".mdp") ||
		strings.Contains(strings.ToLower(ct), "zip") {
		return BundleFromZipBytes(data)
	}

	// Otherwise treat as manifest.json (or a base directory URL containing manifest.json).
	manifestURL := u
	manifestRaw := data
	var m Manifest
	if err := json.Unmarshal(bytes.TrimSpace(manifestRaw), &m); err != nil || strings.TrimSpace(m.ID) == "" {
		// Try appending /manifest.json when user pasted a directory URL.
		dirURL := *u
		if !strings.HasSuffix(dirURL.Path, "/") {
			dirURL.Path += "/"
		}
		candURL, _ := dirURL.Parse("manifest.json")
		mdata, _, merr := fetchURLBytes(ctx, hc, candURL.String(), maxBundleFileBytes)
		if merr != nil {
			return Bundle{}, fmt.Errorf("plugin: URL did not return a .zip/.mdp archive or valid manifest.json: %w", err)
		}
		if jerr := json.Unmarshal(bytes.TrimSpace(mdata), &m); jerr != nil || strings.TrimSpace(m.ID) == "" {
			return Bundle{}, fmt.Errorf("plugin: invalid remote manifest.json: %w", jerr)
		}
		manifestURL = candURL
		manifestRaw = mdata
	}
	m.ID = strings.TrimSpace(m.ID)
	if err := validatePluginID(m.ID); err != nil {
		return Bundle{}, err
	}

	files := map[string][]byte{}
	entryCandidates := defaultEntryCandidates
	if e := strings.TrimSpace(m.Entry); e != "" {
		entryCandidates = []string{e}
	}
	var foundEntry bool
	for _, cand := range entryCandidates {
		clean, cerr := cleanPluginRelPath(cand)
		if cerr != nil {
			continue
		}
		ref, rerr := manifestURL.Parse(clean)
		if rerr != nil {
			continue
		}
		scriptBytes, _, ferr := fetchURLBytes(ctx, hc, ref.String(), maxBundleFileBytes)
		if ferr == nil {
			files[clean] = scriptBytes
			foundEntry = true
			break
		}
	}
	if !foundEntry {
		return Bundle{}, fmt.Errorf("plugin %s: could not fetch entry script relative to %s", m.ID, manifestURL.String())
	}

	for _, asset := range []string{m.Icon, m.IconPNG} {
		asset = strings.TrimSpace(asset)
		if asset == "" {
			continue
		}
		clean, cerr := cleanPluginRelPath(asset)
		if cerr != nil {
			continue
		}
		if ref, rerr := manifestURL.Parse(clean); rerr == nil {
			if abytes, _, ferr := fetchURLBytes(ctx, hc, ref.String(), maxBundleFileBytes); ferr == nil {
				files[clean] = abytes
			}
		}
	}
	return Bundle{
		ID:           m.ID,
		ManifestJSON: manifestRaw,
		Files:        files,
	}, nil
}

func pullFromGitHubURL(ctx context.Context, client *http.Client, u *url.URL) (Bundle, bool, error) {
	var segs []string
	for _, s := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	if len(segs) < 2 {
		return Bundle{}, false, nil
	}
	// Let /releases/download/... or /archive/... go through normal archive download.
	if len(segs) >= 3 && (segs[2] == "releases" || segs[2] == "archive" || segs[2] == "raw") {
		return Bundle{}, false, nil
	}
	owner := segs[0]
	repo := strings.TrimSuffix(segs[1], ".git")
	var refs []string
	var subdir string
	switch {
	case len(segs) == 2:
		refs = []string{"refs/heads/main", "refs/heads/master"}
	case len(segs) >= 4 && segs[2] == "tree":
		refs = []string{segs[3]}
		if len(segs) > 4 {
			subdir = strings.Join(segs[4:], "/")
		}
	default:
		return Bundle{}, false, nil
	}

	var lastErr error
	for _, ref := range refs {
		zipURL := fmt.Sprintf("https://codeload.github.com/%s/%s/zip/%s", owner, repo, ref)
		data, _, err := fetchURLBytes(ctx, client, zipURL, maxBundleArchiveBytes)
		if err != nil {
			lastErr = err
			continue
		}
		b, berr := bundleFromZipBytesSubdir(data, subdir)
		return b, true, berr
	}
	return Bundle{}, true, fmt.Errorf("plugin: pull GitHub %s/%s failed: %w", owner, repo, lastErr)
}

func fetchURLBytes(ctx context.Context, client *http.Client, targetURL string, maxBytes int64) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "MyDouyin-PluginMarket/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP %d from %s", resp.StatusCode, targetURL)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > maxBytes {
		return nil, "", fmt.Errorf("response from %s exceeds %d bytes", targetURL, maxBytes)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// CompareVersions returns 1 if a > b, -1 if a < b, and 0 if equal (dotted ints).
func CompareVersions(a, b string) int {
	pa := parseVerParts(a)
	pb := parseVerParts(b)
	n := max(len(pa), len(pb))
	for i := range n {
		var va, vb int
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va > vb {
			return 1
		}
		if va < vb {
			return -1
		}
	}
	return 0
}

func parseVerParts(v string) []int {
	v = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v), "v"), "V")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, _ := strconv.Atoi(strings.TrimSpace(p))
		out = append(out, n)
	}
	return out
}
