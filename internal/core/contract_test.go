package core

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/comic"
	"douyin/internal/plugin"
)

var updateContract = flag.Bool("update-contract", false, "rewrite testdata/contract_fixtures.json from Go wire types")

func contractFixtures() map[string]any {
	watchedAt := time.Date(2026, 12, 3, 18, 0, 0, 0, time.UTC)
	card := MediaCard{
		Source:        ModeBili,
		ID:            "BV1xx411c7mD",
		Title:         "标题",
		Subtitle:      "副标题或更新时间",
		Author:        "UP主/导演",
		AuthorID:      "12345",
		Cover:         "https://example.com/cover.jpg",
		CoverFormat:   "auto",
		Aspect:        Aspect16x9,
		Badge:         "4K · 12集全",
		Score:         "9.2",
		DurationSec:   620,
		ProgressSec:   145,
		Episode:       2,
		TotalEpisodes: 12,
		Ref:           0,
		IsLive:        false,
		IsVertical:    false,
		WatchedAt:     &watchedAt,
		Extra:         map[string]any{},
	}
	settings := defaultSettings
	settings.DanmakuBlock = []string{"剧透"}
	settings.PreferredQuality = "1080P"
	settings.BiliAudioQuality = "flac"
	settings.YouTubeQuality = 1440
	settings.DefaultSpeed = 2.5
	settings.HiddenDouyinChannels = []string{"picks"}
	settings.HiddenDouyinPickTabs = []int{0}
	settings.HideDouyinHot = true
	settings.HideTVBoxDisk = true
	settings.HiddenModes = []Mode{ModeTikTok}
	settings.NewModesDisabled = true
	settings.KnownModes = append([]Mode(nil), AllModes...)
	settings.TapToPause = TapToPauseSingle
	settings.DoubleTapLike = false
	settings.DoubleTapSeek = false
	settings.BackgroundPlayback = true
	settings.Incognito = true
	settings.RefreshOnEnter = true
	settings.BiliSponsor = true
	settings.BiliSponsorServer = "https://bsb.example.com"
	return map[string]any{
		"startCoreConfig": Config{
			DeviceID:        "android-tv-uuid",
			DeviceName:      "客厅电视",
			AppVersion:      "0.2.87-tv",
			SystemProxy:     "",
			EnableRemoteWeb: true,
			APIPort:         0,
			RemotePort:      0,
		},
		"startCoreResult": Info{
			APIBaseURL:   "http://127.0.0.1:43210",
			MediaBaseURL: "http://127.0.0.1:43211",
			RemoteWebURL: "http://192.168.1.100:43212/remote",
			Token:        "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			Error:        "",
		},
		"errorBody": map[string]any{
			"error": Error{
				Code:    "need_login",
				Message: "需要登录哔哩哔哩后查看动态",
				Action:  ActionLogin,
			},
		},
		"errorVerifyBody": map[string]any{
			"error": Error{
				Code:    "need_verify",
				Message: "抖音要求先完成验证",
				Action:  ActionCompanion,
				Verify: &VerifyChallenge{
					PageURL:  "https://www.douyin.com/user/self",
					ProbeURL: "https://www.douyin.com/aweme/v1/web/comment/list/reply/?device_platform=webapp&aid=6383&channel=channel_pc_web&item_id=1&comment_id=2&cut_version=1&cursor=0&count=20&item_type=0",
				},
			},
		},
		"modeInfo": ModeInfo{
			ID:          ModeTVBox,
			Name:        "MyTV",
			Label:       "影视",
			AccentColor: "#0EA5E9",
			IsVertical:  false,
			Ready:       true,
			SignedIn:    false,
			NeedsLogin:  false,
			NeedsProxy:  false,
		},
		"modesResponse": map[string]any{
			"modes": []ModeInfo{
				{
					ID:          ModeTVBox,
					Name:        "MyTV",
					Label:       "影视",
					AccentColor: "#0EA5E9",
					Ready:       true,
				},
				{
					ID:          ModeLive,
					Name:        "MyLive",
					Label:       "聚合直播",
					AccentColor: "#10B981",
					Ready:       true,
				},
			},
		},
		"pluginModeInfo": ModeInfo{
			ID:           "notes",
			Name:         "MyNotes",
			Label:        "笔记",
			Group:        plugin.GroupVideoCommunity,
			AccentColor:  "#FF2442",
			Ready:        true,
			Capabilities: []string{"catalog", "detail", "comments", "interact"},
			IconURL:      "/api/v1/modes/notes/icon",
			IsPlugin:     true,
			Layout:       plugin.LayoutWaterfall,
		},
		"mediaCard": card,
		"channelsResponse": map[string]any{
			"channels": []ChannelTab{
				{ID: "discover", Title: "发现", Kind: "shelves"},
				{ID: "live", Title: "直播", Kind: "live"},
			},
			"all": []ChannelTab{
				{ID: "discover", Title: "发现", Kind: "shelves"},
				{ID: "picks", Title: "精选", Kind: "grid"},
				{ID: "live", Title: "直播", Kind: "live"},
			},
		},
		"dmInbox": DMInbox{Conversations: []DMConversation{
			{ID: "0:1:111:222", Name: "小明", Avatar: "http://127.0.0.1:43210/api/v1/image?source=douyin&url=a", LastText: "看这个", LastAt: 1765764000000, Unread: 2},
			{ID: "group-1", Name: "家人群", Group: true, LastText: "妈妈：吃饭了", LastAt: 1765763000000},
		}},
		"dmThread": DMThread{
			Conversation: DMConversation{ID: "0:1:111:222", Name: "小明", LastText: "看这个", LastAt: 1765764000000},
			Messages: []DMMessage{
				{Kind: "text", Text: "在吗", At: 1765763900000},
				{Kind: "text", Mine: true, Text: "在", At: 1765763950000},
				{Kind: "share", Text: "看这个", At: 1765764000000, Share: &MediaCard{Source: ModeDouyin, ID: "v42", Title: "猫猫视频", Aspect: Aspect9x16, IsVertical: true}},
				{Kind: "tip", Text: "对方回复或关注你之前，只能发送一条文字消息", At: 1765764001000},
			},
		},
		"douyinShareFriends": DouyinShareFriends{Friends: []DouyinShareFriend{
			{ID: "sec-alice", UID: "1001", Name: "阿明", Nickname: "小明同学", Avatar: "http://127.0.0.1:43210/api/v1/image?source=douyin&url=a"},
			{ID: "558899", Name: "家人群", Avatar: "http://127.0.0.1:43210/api/v1/image?source=douyin&url=g", Group: true},
		}},
		"douyinShareRequest": DouyinShareRequest{
			VideoID:  "7345678901234567890",
			TargetID: "sec-alice",
			Name:     "阿明",
			Avatar:   "https://p3.douyinpic.com/aweme-avatar/a1.jpg",
			Group:    false,
			Note:     "快看这个视频",
		},
		"douyinShareResult": DouyinShareResult{
			OK:          true,
			Unconfirmed: false,
			NoteError:   "",
			Message:     "",
		},
		"feedPage": FeedPage{
			Hero: nil,
			Shelves: []Shelf{
				{
					ID:      "hot",
					Title:   "热门精选",
					Aspect:  Aspect2x3,
					Items:   []MediaCard{},
					HasMore: false,
					Cursor:  "",
				},
			},
			Items: []MediaCard{},
			Filters: []FilterGroup{
				{
					Key:     "type",
					Label:   "分类",
					Options: []FilterOption{{Value: "", Label: "全部"}},
				},
			},
			NextCursor: "",
			HasMore:    false,
		},
		"dynamicDetail": Detail{
			Card: MediaCard{ID: "dyn:202", Source: ModeBili, Title: "图文标题"},
			PostBody: &bili.PostBody{Title: "图文标题", Images: []string{"https://example.com/post.jpg"}, Blocks: []bili.PostBlock{
				{Kind: "heading", Runs: []bili.PostRun{{Text: "第一节"}}},
				{Kind: "image", Ratio: 1.5},
				{Kind: "quote", Runs: []bili.PostRun{{Text: "来源", URL: "https://example.com/"}}},
			}},
		},
		"detail": Detail{
			Card:        card,
			Description: "剧情简介",
			Tags:        []string{"剧情", "科幻"},
			Year:        "2026",
			Area:        "中国大陆",
			Actors:      []string{"演员A"},
			Routes: []Route{
				{
					ID:   "route-0",
					Name: "主线路",
					Episodes: []Episode{
						{Index: 0, ID: "ep1", Title: "第1集", Ref: 1001, DurationSec: 2700, URL: "", Extra: map[string]any{}, Watched: true},
					},
				},
			},
			ResumeRouteID:      "route-0",
			ResumeEpisodeIndex: 0,
			ResumePositionSec:  0,
			Related:            []MediaCard{},
			CanCollect:         true,
			Collected:          false,
			CanFollow:          false,
			Followed:           false,
		},
		"playRequest": PlayRequest{
			Source:       ModeBili,
			ID:           "BV1xx411c7mD",
			RouteID:      "",
			EpisodeIndex: 0,
			EpisodeID:    "",
			Quality:      "",
			AudioQuality: "30280",
			AudioTrack:   "ja.3",
			Extra:        map[string]any{},
		},
		"playSession": PlaySession{
			SessionID:         "sess-1",
			Source:            ModeBili,
			ID:                "BV1xx411c7mD",
			Title:             "标题",
			Subtitle:          "第1集",
			Author:            "UP主",
			AuthorID:          "12345",
			AuthorAvatar:      "http://127.0.0.1:43210/api/v1/image?url=https%3A%2F%2Fexample.com%2Fa.jpg&source=bili",
			Cover:             "http://127.0.0.1:43210/api/v1/image?url=https%3A%2F%2Fexample.com%2Fc.jpg&source=bili",
			IsLive:            false,
			IsVertical:        false,
			AspectRatio:       1.7777,
			StreamURL:         "http://127.0.0.1:43211/s/xxxx/stream.m3u8",
			StreamType:        "hls",
			Headers:           map[string]string{},
			AudioURL:          "",
			VolumeGain:        0.75,
			DurationSec:       620,
			ResumePositionSec: 145,
			SkipIntroSec:      0,
			SkipOutroSec:      0,
			Qualities:         []Quality{{ID: "80", Label: "1080P 高清", Active: true}},
			AudioQualities:    []Quality{{ID: "30251", Label: "Hi-Res 无损"}, {ID: "30280", Label: "高音质 192K", Active: true}},
			AudioTracks:       []Quality{{ID: "ja.3", Label: "日本語（原声）", Active: true}, {ID: "en.4", Label: "English"}},
			Routes:            []RouteRef{{ID: "route-0", Name: "主线路", Active: true}, {ID: "season", Name: "合集", Episodes: []Episode{{Index: 0, ID: "BV1", Title: "合集第一个"}}}},
			Episodes:          []Episode{},
			Chapters:          []Chapter{{Title: "正文", StartSec: 15, EndSec: 90, Cover: "https://example.com/chapter.jpg"}},
			Subtitles: []Subtitle{
				{ID: "zh-en", Label: "中英双语", Lang: "zh-Hans", URL: "http://127.0.0.1:43210/api/v1/subtitle?id=1", Format: "vtt", Bilingual: true},
			},
			Danmaku: DanmakuInfo{
				Supported:  true,
				Mode:       "vod",
				Endpoint:   "/api/v1/danmaku?source=bili&id=BV1xx411c7mD&ep=0",
				WSEndpoint: "",
			},
			Actions: PlayActions{
				CanLike:       true,
				Liked:         false,
				CanCollect:    true,
				Collected:     false,
				CanFollow:     true,
				Followed:      false,
				Coined:        false,
				LikeCount:     1234,
				CoinCount:     321,
				FavoriteCount: 456,
				ShareCount:    78,
				CommentCount:  56,
			},
			NextCard:            nil,
			SeekPreviewEndpoint: "/api/v1/seek-preview?ep=0&id=BV1xx411c7mD&source=bili",
			Drama:               &DramaInfo{SeasonNumber: 2, SeasonCount: 3, Score: "9.1"},
		},
		"seekPreview": SeekPreview{
			Sheets:  []string{"http://127.0.0.1:43210/api/v1/image?source=bili&url=https%3A%2F%2Fi0.hdslb.com%2Fbfs%2Fvideoshot%2F1.jpg"},
			Count:   3,
			Cols:    10,
			Rows:    10,
			Width:   160,
			Height:  90,
			TimesMs: []int64{0, 4000, 8000},
		},
		"progressReport": ProgressReport{
			SessionID:    "sess-1",
			Source:       ModeBili,
			ID:           "BV1xx411c7mD",
			EpisodeIndex: 0,
			Ref:          1001,
			PositionSec:  145,
			DurationSec:  620,
			Finished:     false,
			Card:         card,
		},
		"interaction": Interaction{
			Source:   ModeBili,
			ID:       "BV1xx411c7mD",
			AuthorID: "12345",
			Action:   "like",
			On:       true,
		},
		"commentPage": CommentPage{
			Items: []Comment{
				{
					ID: "c1", Author: "观众", Text: "不错", TimeText: "刚刚", Location: "广东", ReplyTo: "作者",
					LikeCount: 3, Liked: true, ReplyCount: 1, Pinned: true, Level: 6, VIP: true, IsAuthor: true,
					Images: []string{"https://example.com/comment.jpg"},
					Segments: []CommentSegment{
						{Kind: "text", Text: "不错"},
						{Kind: "emote", Text: "[doge]", URL: "https://example.com/doge.png", Size: 2},
					},
					Replies: []CommentReply{{
						ID: "r1", Author: "作者", Avatar: "https://example.com/avatar.jpg", ReplyTo: "观众",
						Text: "谢谢", TimeText: "刚刚", Location: "浙江", LikeCount: 2,
						Images:   []string{"https://example.com/reply.jpg"},
						Segments: []CommentSegment{{Kind: "mention", Text: "@观众"}, {Kind: "text", Text: " 谢谢"}},
					}},
				},
			},
			NextCursor: "p2",
			HasMore:    true,
			Total:      26000,
		},
		"commentPostRequest": CommentPostRequest{ID: "BV1xx411c7mD", Text: "回复一下", ReplyID: "c1", ReplyToReplyID: "r1"},
		"commentLikeRequest": CommentLikeRequest{ID: "BV1xx411c7mD", CommentID: "c1", Like: true},
		"commentLikeResult":  map[string]bool{"liked": true},
		"liveCommentRequest": LiveCommentRequest{Source: ModeLive, ID: "douyin:123456", Text: "主播好"},
		"liveCommentResult":  LiveCommentResult{Item: DanmakuItem{Text: "主播好", User: "我", Mode: 1}},
		"liveFollowRequest":  LiveFollowRequest{Input: "https://www.huya.com/660000"},
		"liveFollowResult":   LiveFollowResult{Card: card, Added: true},
		"backupImportResult": BackupImportResult{Added: 1, Updated: 2, Skipped: 3},
		"emotePanel": map[string]any{
			"packages": []EmotePackage{
				{ID: "1", Title: "小黄脸", Icon: "https://example.com/icon.png", Emotes: []Emote{{Text: "[doge]", URL: "https://example.com/doge.png"}}},
				{ID: "4", Title: "颜文字", Text: true, Emotes: []Emote{{Text: "_(:з」∠)_"}}},
			},
		},
		"searchResponse": map[string]any{
			"sections": []SearchSection{
				{Source: ModeBili, Kind: "video", Label: "B站", Items: []MediaCard{card}, Error: "", NextCursor: "2"},
			},
		},
		"danmakuPage": map[string]any{
			"items": []DanmakuItem{
				{TimeSec: 1.5, Text: "前方高能", Color: "#ff0000", Mode: 5, Size: 25, User: "观众A", Badge: "荣誉 8"},
			},
		},
		"qrStart": QRStart{
			SessionID:       "qr-1",
			QRURL:           "https://example.com/qr",
			UserCode:        "ABCD-1234",
			VerificationURL: "https://example.com/device",
			ExpiresInSec:    180,
			PollIntervalSec: 5,
			Hint:            "请扫码登录",
		},
		"qrPoll": QRPoll{
			QRURL:    "https://example.com/qr-refreshed",
			SlowDown: true,
			Status:   QRWaiting,
			Account:  "",
			Message:  "等待扫码",
		},
		"settings": settingsResponse{settings, []FilterOption{{Value: "", Label: "全部"}, {Value: "100000", Label: "公开课"}}},
		"eventRemoteSearch": Event{
			Type:    EvRemoteSearch,
			Payload: map[string]any{"query": "三体", "mode": "all"},
		},
		"bridgeRequest": bridgeRequest{
			ID:     "req-1",
			Method: "webview.eval",
			Params: map[string]any{
				"url":       "https://www.youtube.com/robots.txt",
				"js":        "1+1",
				"timeoutMs": 15000,
				"blank":     true,
			},
		},
		"bridgeReply": bridgeReply{
			ID:     "req-1",
			Result: json.RawMessage(`{"value":"2","cookies":[]}`),
			Error:  "",
		},
		"health": map[string]any{
			"ok":              true,
			"version":         version,
			"remoteWebUrl":    "http://192.168.1.100:43212/remote",
			"companionOnline": false,
		},
		"tvUpdate": TVUpdate{
			Current: "0.2.90",
			Latest:  "0.2.91",
			Newer:   true,
			Notes:   "- 修复九宫格输入",
			Asset:   "mydouyin-tv-0.2.91-arm64-v8a.apk",
		},
		"tvDownload": TVDownload{
			State: "ready",
			Asset: "mydouyin-tv-0.2.91-arm64-v8a.apk",
			Done:  18145861,
			Total: 18145861,
			Path:  "/data/user/0/dev.margbug.mydouyin.tv/cache/core/update/1/mydouyin-tv-0.2.91-arm64-v8a.apk",
			Error: "",
		},
		"pluginMarketResponse": map[string]any{
			"plugins": []MarketPlugin{
				{
					ID: "dongpian", Label: "懂片帝", Description: "聚合影视与 AI 找片", Author: "MyDouyin Official",
					Version: "0.2.0", InstalledVersion: "0.1.0", State: MarketUpdateAvailable, Group: "vod_drama",
					AccentColor: "#6366F1", Capabilities: []string{"search", "ai_search"}, Tags: []string{"官方精选"},
					Official: true, IconURL: "/api/v1/modes/dongpian/icon",
				},
				{ID: "radio", Label: "网络电台", Version: "0.1.0", State: MarketNotInstalled, Capabilities: []string{}, Tags: []string{}},
			},
		},
		"aiSearchRequest": map[string]any{"prompt": "想看硬科幻"},
		"aiSearchResponse": map[string]any{
			"answer": "推荐《三体》",
			"items":  []MediaCard{card},
		},
		"suggestResponse": map[string]any{
			"suggestions": []string{"三体"},
			"hot":         []string{"热门"},
			"recent":      []string{"三体"},
		},
		"historyResponse": map[string]any{
			"items": []MediaCard{card},
			"modes": []Mode{ModeBili, ModeDouyin},
		},
		"tvboxSearch": SearchSection{Source: ModeTVBox, Label: "影视", Items: []MediaCard{}, LocalType3: []string{"本机站"}, SkippedType3: []string{"伴侣站"}},
		"tvboxSources": map[string]any{
			"subscriptions": []tvboxSubView{{ID: "sub-1", Name: "主源", URL: "https://example.com/sub.json", Active: true}},
			"disks":         []tvboxDiskView{{ID: "d1", Name: "家里 NAS", Kind: "webdav", URL: "http://192.168.1.20:5005", Username: "admin", RootPath: "/影视"}},
			"lives":         []tvboxLiveView{},
			"activeSubId":   "sub-1",
			"tmdbKey":       "",
			"sites":         []tvboxSiteView{{Key: "csp_Douban", Name: "豆瓣", Type: "3", Searchable: true, Active: true}},
			"skippedType3":  []string{},
			"localType3":    []string{"本机站"},
			"engineUrl":     "http://192.168.1.10:43221",
			"filterAds":     true,
		},
		"addSourceRequest": TVSourceInput{Kind: "disk", Name: "家里 NAS", URL: "http://192.168.1.20:5005", Type: "webdav", Username: "admin", Password: "secret", Token: ""},
		"downloadRequest": DownloadRequest{
			Source: ModeBili, ID: "BV1xx411c7mD", Title: "标题", Subtitle: "第1集", Author: "UP主",
			Cover: "https://example.com/cover.jpg", Aspect: "16:9", RouteID: "route-0", EpisodeIndex: 0,
			EpisodeID: "ep1", Quality: "80", AudioQuality: "30280",
		},
		"downloadsResponse": DownloadList{Items: []DownloadItem{{
			JobID: "dl-1", Source: ModeBili, ID: "BV1xx411c7mD", Title: "标题", Subtitle: "第1集", Author: "UP主",
			Cover: "https://example.com/cover.jpg", Aspect: "16:9", EpisodeIndex: 0, EpisodeID: "ep1", Quality: "80",
			MediaType: "video", StreamType: "progressive", Status: DownloadCompleted, Progress: 1,
			BytesDone: 52428800, BytesTotal: 52428800,
			FilePath:  "/data/user/0/dev.margbug.mydouyin.tv/files/core/downloads/dl-1.mp4",
			FileURL:   "http://127.0.0.1:43210/api/v1/downloads/dl-1/file?token=abc",
			CreatedAt: "2026-12-03T18:00:00Z", UpdatedAt: "2026-12-03T18:05:00Z",
		}}},
		"eventDownloadUpdated": Event{
			Type: EvDownloadUpdated,
			Payload: DownloadItem{
				JobID: "dl-2", Source: ModeDouyin, ID: "7300000000000000001", Title: "短视频", MediaType: "video",
				StreamType: "hls", Status: DownloadDownloading, Progress: 0.42, BytesDone: 4200, BytesTotal: 10000,
				CreatedAt: "2026-12-03T18:00:00Z", UpdatedAt: "2026-12-03T18:01:00Z",
			},
		},
		"companionSyncResult": syncResult{Files: 3, History: 42},
		"diskListing": map[string]any{
			"entries": []map[string]any{
				{"id": "remote:d1:/a.mp4", "cover": "", "name": "a.mp4", "path": "/a.mp4", "isDir": false, "size": 1024, "isVideo": true, "url": ""},
			},
		},
		"liveGroups": map[string]any{
			"groups": []map[string]any{
				{"name": "央视", "channels": []map[string]any{{"id": "c1", "name": "CCTV1", "logo": "", "urls": []string{"http://example.com/1.m3u8"}, "group": "央视"}}},
			},
		},
		"authStatus": map[string]any{
			"modes": map[Mode]AuthState{
				ModeBili:    {SignedIn: true, Account: "user1", CanQR: true, CanImport: false},
				ModeLive:    {SignedIn: false, Account: "", CanQR: false, CanImport: true},
				ModeYouTube: {SignedIn: true, Account: "Alice", CanQR: true, MultiAccount: true},
			},
		},
		"authAccounts": accountsResponse{Accounts: []SavedAccount{
			{ID: "dev-a", Name: "Alice", Handle: "@alice", Avatar: "http://127.0.0.1:43210/api/v1/image?url=a", Active: true},
			{ID: "dev-b", Name: "Bob"},
		}},
		"proxyUpdate": map[string]any{
			"proxyUrl": "http://127.0.0.1:7890",
		},
		"readChapter": ReadChapter{
			BookID: "7200000000000000001", BookTitle: "四季", ItemID: "7200000000000000102", Title: "第二章 落雪",
			Index: 1, Total: 3, PrevID: "7200000000000000101", NextID: "7200000000000000103",
			Paragraphs: []string{"落雪了。", "天黑了。"}, Paragraph: 1, Notice: "这一章用了番茄的加密字体，有些字显示不出来",
			Images: []ReadImage{{Index: 1, URL: "http://127.0.0.1:43210/api/v1/image?source=weread&url=https%3A%2F%2Fres.weread.qq.com%2Fp.jpg", Ratio: 1.5}},
		},
		"readProgress": ReadProgress{BookID: "7200000000000000001", ItemID: "7200000000000000102", Paragraph: 1},
		"comicChapter": ComicChapterWire{
			BookID:    "jm::422866",
			BookTitle: "示例漫画",
			ChapterID: "ep-2",
			Title:     "第2话",
			Index:     1,
			Total:     12,
			PrevID:    "ep-1",
			NextID:    "ep-3",
			PageIndex: 3,
			Pages: []ComicPageWire{
				{
					Index:  0,
					URL:    "http://127.0.0.1:43210/api/v1/modes/comic/comic/image?ticket=eyJzb3VyY2VLZXkiOiJqbSIsImNvbWljSWQiOiI0MjI4NjYiLCJjaGFwdGVySWQiOiJlcC0yIiwiaW1hZ2VLZXkiOiIwMDAwMS53ZWJwIn0&token=abc",
					Width:  800,
					Height: 1200,
				},
			},
		},
		"comicSources": ComicSourcesWire{
			Repos: []comic.RepoSubscription{
				{
					URL:       "https://example.com/venera-configs/index.json",
					Name:      "example/venera-configs",
					UpdatedAt: watchedAt,
					Sources: []comic.RepoSourceEntry{
						{
							Key:         "jm",
							Name:        "示例漫源",
							FileName:    "jm.js",
							Version:     "1.0.0",
							Description: "示例 Venera 漫源",
							URL:         "https://example.com/venera-configs/jm.js",
						},
					},
				},
			},
			Sources: []comic.SourceMeta{
				{
					Key:             "jm",
					Name:            "示例漫源",
					Version:         "1.0.0",
					URL:             "https://example.com/venera-configs/jm.js",
					SiteURL:         "https://jm.example.com",
					Description:     "示例 Venera 漫源",
					Enabled:         true,
					NetworkMode:     comic.NetworkModeCustom,
					ProxyURL:        "http://127.0.0.1:7890",
					RepoURL:         "https://example.com/venera-configs/index.json",
					SettingsSchema:  []comic.SettingField{{Key: "quality", Title: "画质", Type: "select", Options: []comic.SettingOption{{Value: "hd", Text: "高清"}}, Default: "hd"}},
					Settings:        map[string]any{"quality": "hd"},
					HasAccount:      true,
					HasAccountLogin: true,
					HasExplore:      true,
					HasCategory:     true,
					HasSearch:       true,
					ExploreTabs:     []comic.ExploreTabMeta{{Index: 0, Title: "推荐", Type: "multiPageComicList"}},
				},
			},
		},
		"comicPrompts": ComicPromptsWire{
			Prompts: []comic.PromptRequest{
				{
					ID:           "prompt-1",
					SourceKey:    "jm",
					SourceName:   "示例漫源",
					Kind:         "input",
					Title:        "请输入验证码",
					Message:      "验证码错误，请重试",
					ImageDataURL: "data:image/png;base64,iVBORw0KGgo=",
					CreatedAt:    watchedAt,
				},
				{
					ID:           "prompt-2",
					SourceKey:    "jm",
					SourceName:   "示例漫源",
					Kind:         "select",
					Title:        "选择线路",
					Options:      []string{"主线路", "备用线路"},
					InitialIndex: 1,
					CreatedAt:    watchedAt,
				},
			},
			Notices: []comic.PromptNotice{
				{
					ID:        "notice-1",
					SourceKey: "jm",
					Title:     "提示",
					Message:   "登录成功",
					CreatedAt: watchedAt,
				},
			},
		},
		"comicPromptReply": comic.PromptReply{
			Cancelled: false,
			Value:     "ABCD",
			Index:     1,
		},
		"companionPeers": map[string]any{
			"peers": []map[string]any{
				{"id": "peer-1", "name": "书房电脑", "host": "192.168.1.10", "port": 43220, "ver": "1"},
			},
		},
		"pairRequest": map[string]any{
			"host": "192.168.1.10",
			"port": 43220,
			"code": "123456",
		},
		"pairResult": map[string]any{
			"paired":   true,
			"peerId":   "peer-1",
			"peerName": "书房电脑",
		},
		"companionStatus": map[string]any{
			"paired":       true,
			"online":       true,
			"peerId":       "peer-1",
			"peerName":     "书房电脑",
			"host":         "192.168.1.10",
			"port":         43220,
			"capabilities": []string{"handoff", "history"},
			"lastSyncAt":   "2026-12-03T18:00:00Z",
			"saved": []savedCompanionView{
				{
					PeerID:        "peer-1",
					PeerName:      "书房电脑",
					Host:          "192.168.1.10",
					Port:          43220,
					Version:       "1",
					Active:        true,
					Online:        true,
					Capabilities:  []string{"handoff", "history"},
					LastSyncAt:    "2026-12-03T18:00:00Z",
					HasSnapshot:   true,
					SnapshotFiles: 3,
				},
				{
					PeerID:        "peer-2",
					PeerName:      "MyDouyin NAS",
					Host:          "192.168.1.20",
					Port:          43220,
					Version:       "1",
					Active:        false,
					Online:        false,
					Capabilities:  []string{"export", "tvbox-engine"},
					LastSyncAt:    "2026-12-02T10:00:00Z",
					HasSnapshot:   true,
					SnapshotFiles: 2,
				},
			},
		},
		"activateCompanionRequest": map[string]any{
			"peerId": "peer-2",
		},
		"activateCompanionResult": activateCompanionResult{
			OK:              true,
			PeerID:          "peer-2",
			PeerName:        "MyDouyin NAS",
			Online:          false,
			AppliedSnapshot: true,
			LastSyncAt:      "2026-12-02T10:00:00Z",
		},
		"webdavView": WebDAVView{
			URL:           "https://dav.jianguoyun.com/dav/MyDouyin/",
			Dir:           "home",
			User:          "me@example.com",
			PasswordSet:   true,
			PassphraseSet: true,
		},
		"webdavPatch": WebDAVPatch{
			URL:        new("https://dav.jianguoyun.com/dav/MyDouyin/"),
			Passphrase: new("correct horse"),
		},
		"webdavResult": WebDAVResult{Logins: 3, TVBoxSubscriptions: 2},
		"diagnosticsSnapshot": DiagnosticsSnapshot{
			Report:    "MyDouyin 0.3.12-tv (312)\n设备  Dangbei B3\nAndroid 9  SDK=28",
			Version:   "0.3.12",
			Platform:  "Android TV",
			OSDetail:  "Dangbei B3，Android 9",
			Mode:      "红果短剧（MyHongguo）",
			UpdatedAt: 1797177600000,
		},
		"pluginSettings": PluginSettingsWire{
			Title:      "Emby 服务器设置",
			Status:     "已连接 · Home Emby (alice)",
			StatusTone: "ok",
			Sections: []PluginSettingsSectionWire{
				{
					ID:          "connection",
					Title:       "连接设置",
					Description: "配置家庭 Emby / Jellyfin 服务器地址与凭据",
					Fields: []PluginSettingFieldWire{
						{
							Key:         "server_url",
							Kind:        plugin.SettingKindText,
							Label:       "服务器地址",
							Placeholder: "http://192.168.1.50:8096",
							Value:       "http://192.168.1.50:8096",
						},
						{
							Key:         "password",
							Kind:        plugin.SettingKindPassword,
							Label:       "密码",
							Placeholder: "留空保持不变",
							HasSecret:   true,
							Badge:       "已保存",
						},
						{
							Key:       "direct_play",
							Kind:      plugin.SettingKindToggle,
							Label:     "优先直连原画",
							BoolValue: true,
							ActionID:  "toggle_direct_play",
						},
						{
							Key:      "bitrate",
							Kind:     plugin.SettingKindSelect,
							Label:    "转码码率",
							Value:    "20m",
							Options:  []FilterOption{{Value: "auto", Label: "自动"}, {Value: "20m", Label: "20 Mbps"}},
							ActionID: "set_bitrate",
						},
						{
							Key:         "save",
							Kind:        plugin.SettingKindButton,
							Label:       "测试并保存",
							ActionID:    "save_server",
							ButtonLabel: "连接并保存",
						},
						{
							Key:      "servers",
							Kind:     plugin.SettingKindList,
							Label:    "已保存服务器",
							ActionID: "manage_servers",
							Items: []PluginSettingListItemWire{
								{
									ID:        "srv-1",
									Title:     "Home Emby",
									Subtitle:  "http://192.168.1.50:8096",
									Badge:     "当前",
									Enabled:   true,
									HasToggle: true,
									Removable: true,
								},
							},
						},
					},
				},
			},
		},
		"pluginSettingActionRequest": PluginSettingActionRequest{
			ActionID: "save_server",
			Payload: map[string]string{
				"server_url": "http://192.168.1.50:8096",
				"username":   "alice",
			},
		},
		"pluginSettingActionResult": PluginSettingActionResultWire{
			Message: "已连接并保存服务器",
			Reload:  true,
			Schema: &PluginSettingsWire{
				Title:      "Emby 服务器设置",
				Status:     "已连接 · Home Emby (alice)",
				StatusTone: "ok",
				Sections:   []PluginSettingsSectionWire{},
			},
		},
	}
}

// TestContractFixturesInSync guarantees internal/core/testdata/contract_fixtures.json
// matches the real Go structs marshaled over /api/v1/* (decoded by Android's ContractJsonTest).
func TestContractFixturesInSync(t *testing.T) {
	got, err := json.MarshalIndent(contractFixtures(), "", "  ")
	if err != nil {
		t.Fatalf("marshal contract fixtures: %v", err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "contract_fixtures.json")
	if *updateContract {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s (run `go test ./internal/core -run TestContractFixturesInSync -update-contract`): %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is out of sync with Go wire structs; update Kotlin Models.kt/ContractJsonTest.kt and run `go test ./internal/core -run TestContractFixturesInSync -update-contract`", path)
	}
}

// TestCoreBridgeJNIExportsMatchKotlinAndBuildScript verifies JNI symbol parity
// across cmd/tvcore/main.go, Kotlin CoreBridge.kt, and scripts/build-android-tv-core.sh.
func TestCoreBridgeJNIExportsMatchKotlinAndBuildScript(t *testing.T) {
	goSrc, err := os.ReadFile(filepath.Join("..", "..", "cmd", "tvcore", "main.go"))
	if err != nil {
		t.Fatalf("read cmd/tvcore/main.go: %v", err)
	}
	ktSrc, err := os.ReadFile(filepath.Join("..", "..", "tv", "android", "app", "src", "main", "java", "dev", "margbug", "mydouyin", "tv", "core", "CoreBridge.kt"))
	if err != nil {
		t.Fatalf("read CoreBridge.kt: %v", err)
	}
	shSrc, err := os.ReadFile(filepath.Join("..", "..", "scripts", "build-android-tv-core.sh"))
	if err != nil {
		t.Fatalf("read scripts/build-android-tv-core.sh: %v", err)
	}

	prefix := "Java_dev_margbug_mydouyin_tv_core_CoreBridge_"
	goSyms := extractMatches(string(goSrc), `//export\s+`+prefix+`(\w+)`)
	ktSyms := extractMatches(string(ktSrc), `external\s+fun\s+(\w+)\s*\(`)
	shSyms := extractMatches(string(shSrc), prefix+`(\w+)`)

	if len(goSyms) == 0 {
		t.Fatal("no JNI exports found in cmd/tvcore/main.go")
	}
	if !reflect.DeepEqual(goSyms, ktSyms) {
		t.Errorf("JNI export mismatch: cmd/tvcore=%v vs CoreBridge.kt=%v", goSyms, ktSyms)
	}
	if !reflect.DeepEqual(goSyms, shSyms) {
		t.Errorf("JNI export mismatch: cmd/tvcore=%v vs build-android-tv-core.sh=%v", goSyms, shSyms)
	}
}

// TestCoreRoutesCoverKotlinClientPaths verifies every HTTP method + /api/v1/* path
// called by Kotlin CoreClient.kt is registered in internal/core/server.go.
func TestCoreRoutesCoverKotlinClientPaths(t *testing.T) {
	srvSrc, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatalf("read server.go: %v", err)
	}
	ktSrc, err := os.ReadFile(filepath.Join("..", "..", "tv", "android", "app", "src", "main", "java", "dev", "margbug", "mydouyin", "tv", "core", "CoreClient.kt"))
	if err != nil {
		t.Fatalf("read CoreClient.kt: %v", err)
	}

	routeRe := regexp.MustCompile(`"(GET|POST|PUT|DELETE)\s+(/api/v1/[^"]+)"`)
	paramRe := regexp.MustCompile(`\{[^}]+\}`)
	routes := map[string]bool{}
	for _, m := range routeRe.FindAllStringSubmatch(string(srvSrc), -1) {
		routes[m[1]+" "+paramRe.ReplaceAllString(m[2], "{*}")] = true
	}
	if len(routes) == 0 {
		t.Fatal("no /api/v1 routes parsed from server.go")
	}

	kt := string(ktSrc)
	v1CallRe := regexp.MustCompile(`v1\(([^)]+)\)`)
	locs := v1CallRe.FindAllStringSubmatchIndex(kt, -1)
	if len(locs) == 0 {
		t.Fatal("no v1(...) calls parsed from CoreClient.kt")
	}
	checked := 0
	for _, loc := range locs {
		argsStr := kt[loc[2]:loc[3]]
		if strings.Contains(argsStr, "vararg ") {
			continue // helper declaration `private fun v1(vararg segments: String)`
		}
		rawArgs := strings.Split(argsStr, ",")
		var segs []string
		for _, a := range rawArgs {
			a = strings.TrimSpace(a)
			if strings.HasPrefix(a, `"`) && strings.HasSuffix(a, `"`) {
				segs = append(segs, strings.Trim(a, `"`))
			} else if a != "" {
				segs = append(segs, "{*}")
			}
		}
		if len(segs) == 0 {
			continue
		}
		// Infer HTTP method from the immediately preceding expression in CoreClient.kt.
		prefixStart := max(0, loc[0]-64)
		prefix := kt[prefixStart:loc[0]]
		method := "GET"
		switch {
		case strings.Contains(prefix, `"DELETE"`):
			method = "DELETE"
		case strings.Contains(prefix, `"PUT"`):
			method = "PUT"
		case strings.Contains(prefix, `"POST"`), regexp.MustCompile(`\bpost\s*(<.*>)?\s*\(\s*$`).MatchString(prefix):
			method = "POST"
		case strings.Contains(prefix, "importAuth"):
			method = "POST"
		}
		// Handle `val url = v1("auth", mode.id, "import").build()` followed by `execute("POST", url, ...)`
		// and OkHttp `Request.Builder().url(v1("play").build()).post(...)` / `.delete()`.
		suffixEnd := min(len(kt), loc[1]+120)
		suffix := kt[loc[1]:suffixEnd]
		if m := regexp.MustCompile(`execute\(\s*"(GET|POST|PUT|DELETE)"`).FindStringSubmatch(suffix); len(m) == 2 {
			method = m[1]
		} else if m := regexp.MustCompile(`^\s*\.build\(\)\s*\)\s*\.(post|put|delete)\(`).FindStringSubmatch(suffix); len(m) == 2 {
			method = strings.ToUpper(m[1])
		}
		checked++
		key := method + " /api/v1/" + strings.Join(segs, "/")
		if !routes[key] {
			t.Errorf("CoreClient.kt calls %q (from v1(%s)) which is not registered in internal/core/server.go", key, argsStr)
		}
	}
	if checked == 0 {
		t.Fatal("no v1(...) client calls verified")
	}
}

// TestContractFixturesCoverCoreClientModels ensures any new @Serializable wire
// model introduced in Models.kt and referenced by CoreClient.kt is also covered
// by ContractJsonTest.kt (preventing silent Go/Kotlin contract drift).
func TestContractFixturesCoverCoreClientModels(t *testing.T) {
	modelsSrc, err := os.ReadFile(filepath.Join("..", "..", "tv", "android", "app", "src", "main", "java", "dev", "margbug", "mydouyin", "tv", "core", "Models.kt"))
	if err != nil {
		t.Fatalf("read Models.kt: %v", err)
	}
	clientSrc, err := os.ReadFile(filepath.Join("..", "..", "tv", "android", "app", "src", "main", "java", "dev", "margbug", "mydouyin", "tv", "core", "CoreClient.kt"))
	if err != nil {
		t.Fatalf("read CoreClient.kt: %v", err)
	}
	testSrc, err := os.ReadFile(filepath.Join("..", "..", "tv", "android", "app", "src", "test", "java", "dev", "margbug", "mydouyin", "tv", "core", "ContractJsonTest.kt"))
	if err != nil {
		t.Fatalf("read ContractJsonTest.kt: %v", err)
	}

	modelRe := regexp.MustCompile(`@Serializable\s+data\s+class\s+(\w+)`)
	models := modelRe.FindAllStringSubmatch(string(modelsSrc), -1)
	if len(models) == 0 {
		t.Fatal("no @Serializable data classes found in Models.kt")
	}
	clientText := string(clientSrc)
	testText := string(testSrc)
	for _, m := range models {
		name := m[1]
		wordRe := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`)
		if !wordRe.MatchString(clientText) {
			continue
		}
		if !wordRe.MatchString(testText) {
			t.Errorf("CoreClient.kt uses @Serializable model %q, but ContractJsonTest.kt does not test it (keep Go contract_fixtures.json and ContractJsonTest.kt in sync)", name)
		}
	}
}

// TestCoreEventsMatchKotlinParser ensures every WS /api/v1/events type emitted
// by Go internal/core/events.go is handled by Kotlin Events.kt and vice versa.
func TestCoreEventsMatchKotlinParser(t *testing.T) {
	goSrc, err := os.ReadFile("events.go")
	if err != nil {
		t.Fatalf("read events.go: %v", err)
	}
	ktSrc, err := os.ReadFile(filepath.Join("..", "..", "tv", "android", "app", "src", "main", "java", "dev", "margbug", "mydouyin", "tv", "core", "Events.kt"))
	if err != nil {
		t.Fatalf("read Events.kt: %v", err)
	}

	goEvs := extractMatches(string(goSrc), `Ev\w+\s*=\s*"([^"]+)"`)
	ktEvs := extractMatches(string(ktSrc), `"([^"]+)"\s*->\s*CoreJson\.decodeFromJsonElement`)

	if len(goEvs) == 0 {
		t.Fatal("no Ev* constants found in events.go")
	}
	if !reflect.DeepEqual(goEvs, ktEvs) {
		t.Errorf("WS event type mismatch: Go events.go=%v vs Kotlin Events.kt=%v", goEvs, ktEvs)
	}
}

func extractMatches(src, pattern string) []string {
	re := regexp.MustCompile(pattern)
	seen := map[string]bool{}
	var out []string
	for _, m := range re.FindAllStringSubmatch(src, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return out
}
