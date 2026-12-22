package app

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"douyin/internal/aisub"
	"douyin/internal/atomicfile"
	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/fq"
	"douyin/internal/hub"
	livepkg "douyin/internal/live"
	"douyin/internal/plugin"
	"douyin/internal/yt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) doubleSpaceLikeEnabled() bool {
	return !a.doubleSpaceLikeConfigured || a.doubleSpaceLike
}

func normalizeDefaultVideoPanel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "comments", "author", "related":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

// settings are what the app keeps between launches: the choices of the
// settings dialog, and of the bar under the video that are the same ones
// (连播, the bullet comments, the definition, the volume). They live beside
// the login's cookies.
type settings struct {
	AutoNext              bool          `json:"autoNext"`
	BiliAutoNext          *bool         `json:"biliAutoNext,omitempty"` // B 站连播 (#949); nil, as before it was its own, takes AutoNext
	ReverseNext           bool          `json:"reverseNext,omitempty"`  // 倒序连播 in an author's works or a 合集 (#229)
	FollowLatest          bool          `json:"followLatest,omitempty"` // 关注 sorted 最新, the newest videos first (#227)
	SearchVideos          bool          `json:"searchVideos,omitempty"` // 抖音 searches 视频 only, not 综合 (#358)
	SkipLive              bool          `json:"skipLive,omitempty"`
	LiveStay              bool          `json:"liveStay,omitempty"` // 连播刷到直播间 stays there (#1020); false, as before it was a choice, skips it after 10 s
	HideDouyinHot         bool          `json:"hideDouyinHot,omitempty"`
	HideDouyinGuess       bool          `json:"hideDouyinGuess,omitempty"` // 隐藏抖音猜你想搜 (#1188)
	SkipAds               bool          `json:"skipAds,omitempty"`         // 推荐 skips what Douyin marks an ad, 带货 among them (#183)
	DouyinFilter          dyFilter      `json:"douyinFilter,omitzero"`     // how far SkipAds goes, and 推荐流过滤与屏蔽 (#908, #909)
	QuietLikes            bool          `json:"quietLikes,omitempty"`      // 点赞不计入通知红点 (#766)
	LoudnessNorm          bool          `json:"loudnessNorm,omitempty"`    // 音量均衡
	Danmaku               bool          `json:"danmaku"`
	DanmakuSpeed          float64       `json:"danmakuSpeed,omitempty"`
	DanmakuSize           float32       `json:"danmakuSize,omitempty"`
	DanmakuWeight         int           `json:"danmakuWeight,omitempty"`
	DanmakuStroke         string        `json:"danmakuStroke,omitempty"`
	DanmakuOpacity        float32       `json:"danmakuOpacity,omitempty"`
	DanmakuArea           float32       `json:"danmakuArea,omitempty"`
	DanmakuMerge          *bool         `json:"danmakuMerge,omitempty"`     // nil or true folds repeats into one, as 来了×12
	DanmakuMergeText      bool          `json:"danmakuMergeText,omitempty"` // the count as 来了(12) in the comment's white (#349)
	DanmakuOverBars       bool          `json:"danmakuOverBars,omitempty"`  // comments take the black bar above the picture (#349)
	DanmakuBlock          []string      `json:"danmakuBlock,omitempty"`     // words whose bullet comments are not shown
	Quality               string        `json:"quality"`                    // "" or 智能 for Douyin's pick
	LiveQuality           string        `json:"liveQuality,omitempty"`      // "" or 智能 for live default
	Volume                float64       `json:"volume"`
	PlaybackSpeed         float64       `json:"playbackSpeed"`
	SystemMediaControls   *bool         `json:"systemMediaControls,omitempty"` // nil or true reports playback to SMTC / Now Playing / MPRIS (#1106)
	DouyinDoubleClick     dyDoubleClick `json:"douyinDoubleClick,omitempty"`
	DoubleSpaceLike       *bool         `json:"doubleSpaceLike,omitempty"`    // nil or true keeps double-tapping Space as like (#1179)
	DouyinDefaultSpeed    float64       `json:"douyinDefaultSpeed,omitempty"` // 抖音全局默认倍速 (#576); 0 = 记住上次
	BiliAudioQuality      string        `json:"biliAudioQuality,omitempty"`
	BiliDefaultSpeed      float64       `json:"biliDefaultSpeed,omitempty"` // B 站全局默认倍速 (#576); 0 = 记住上次
	VolumeStepPercent     int           `json:"volumeStepPercent,omitempty"`
	WheelVolumeStepPct    int           `json:"wheelVolumeStepPct,omitempty"` // 滚轮音量步进 (#1000)
	SeekStepSec           int           `json:"seekStepSec,omitempty"`        // 快进 / 快退步进 (#1046)
	VolumeBoost           bool          `json:"volumeBoost,omitempty"`        // 超 100% 音量增益 (#922)
	VolumeMax             int           `json:"volumeMax,omitempty"`          // its ceiling in percent, one of volumeMaxSteps
	SpeedStep             float64       `json:"speedStep,omitempty"`          // 调速步进 of the speed keys
	BoostRate             float64       `json:"boostRate,omitempty"`          // 长按前进倍速 while → is held (#518)
	HoldForward           string        `json:"holdForward,omitempty"`        // 长按前进键行为: "" boosts, "seek" keeps seeking (#1045)
	Muted                 bool          `json:"muted"`
	AutoUpdate            bool          `json:"autoUpdate"`
	AutoDownloadUpdate    bool          `json:"autoDownloadUpdate,omitempty"`
	Theme                 string        `json:"theme,omitempty"` // "", "light", or "dark"
	Mode                  string        `json:"mode,omitempty"`
	StartPage             string        `json:"startPage,omitempty"`   // 抖音's launch page: "" for 引力场, "picks" or "feed" (#257)
	ModeOrder             []string      `json:"modeOrder,omitempty"`   // the modes' order in the lists, by appMode.String; nil for appMode's (#197)
	HiddenModes           []string      `json:"hiddenModes,omitempty"` // the modes the lists leave out
	DockOrder             []string      `json:"dockOrder,omitempty"`   // Douyin's sidebar order by dyDockID; nil for default (#449)
	HiddenDock            []string      `json:"hiddenDock,omitempty"`  // Douyin's hidden sidebar entries (#449)
	HiddenDouyinPickTabs  []int         `json:"hiddenDouyinPickTabs,omitempty"`
	PickLayout            string        `json:"pickLayout,omitempty"`        // 精选's first card: "" big, "auto" or "uniform" (#906)
	FeedView              string        `json:"feedView,omitempty"`          // 推荐: "" one video at a time, "grid" as covers (#907)
	FeedCardRatio         string        `json:"feedCardRatio,omitempty"`     // 推荐网格卡片比例: "" 3:4, "16:9" or "4:3" (#964)
	PickPreview           string        `json:"pickPreview,omitempty"`       // 精选's previews: "" on, "hover" or "off" (#913)
	DyCoverPreviewOff     bool          `json:"dyCoverPreviewOff,omitempty"` // a right click on a Douyin cover opens its menu, not the preview (#917)
	DyCoverPreviewMouse   bool          `json:"dyCoverPreviewMouse,omitempty"`
	BiliDockOrder         []string      `json:"biliDockOrder,omitempty"`
	HiddenBiliDock        []string      `json:"hiddenBiliDock,omitempty"`
	EdgeDockOff           bool          `json:"edgeDockOff,omitempty"` // the window's left edge brings no mode dock out
	HGDirect              *bool         `json:"hgDirect,omitempty"`
	HGSignerURL           string        `json:"hgSignerURL,omitempty"`
	HGSignerToken         string        `json:"hgSignerToken,omitempty"`
	HGNewKind             int           `json:"hgNewKind,omitempty"`
	HGRankContent         string        `json:"hgRankContent,omitempty"`
	HGOrbitSource         int           `json:"hgOrbitSource,omitempty"`
	HGFeedScope           string        `json:"hgFeedScope,omitempty"`           // what 红果刷剧 plays: "" for all, 真人剧 or 漫剧
	HGFeedEpisodes        bool          `json:"hgFeedEpisodes,omitempty"`        // 刷剧's navigation goes to the next episode, not drama
	HGWheelAction         string        `json:"hgWheelAction,omitempty"`         // "volume" or "episode" (default)
	HGNextSeason          *bool         `json:"hgNextSeason,omitempty"`          // nil or true: a season's last episode goes on to the next season's first (#189)
	HGSourceReader        bool          `json:"hgSourceReader,omitempty"`        // Media Engine here rejected 红果's HEVC (#52)
	HGDenseGrid           bool          `json:"hgDenseGrid,omitempty"`           // 红果's series grids show smaller cards, more to a screen (#199)
	HGTrackWaterfall      bool          `json:"hgTrackWaterfall,omitempty"`      // 红果追剧/最近观看/预约瀑布流视图 (#509)
	ExtPlayer             string        `json:"extPlayer,omitempty"`             // 外部播放器's ID, "" for the first found (#185)
	ExtPlayerPath         string        `json:"extPlayerPath,omitempty"`         // the player program picked by hand
	ExtPlayerArgs         string        `json:"extPlayerArgs,omitempty"`         // the options it starts with: 超分, 插帧
	ExtEnhance            extEnhance    `json:"extEnhance,omitempty"`            // composable mpv 超分 / 画面增强 / 60·90·120 补帧 (#546)
	ExtLocalDefault       bool          `json:"extLocalDefault,omitempty"`       // 本地视频默认使用外部播放器打开 (#1311)
	DownloadDir           string        `json:"downloadDir,omitempty"`           // 下载位置, "" for the system's Downloads (#366)
	DownloadCover         bool          `json:"downloadCover,omitempty"`         // 下载时保存封面 (#473)
	DownloadDanmakuSub    bool          `json:"downloadDanmakuSub,omitempty"`    // 下载时保存字幕与弹幕 (#473)
	DownloadDanmakuFormat string        `json:"downloadDanmakuFormat,omitempty"` // 弹幕保存格式: "", "both", "ass", or "xml" (#473)
	SubtitleSidebar       bool          `json:"subtitleSidebar,omitempty"`       // 启用侧栏字幕列表 (#920)
	DownloadWithSubtitles bool          `json:"downloadWithSubtitles,omitempty"` // 下载视频时同步下载可用字幕 (#921)
	AISubAutoCache        bool          `json:"aiSubAutoCache,omitempty"`        // AI 字幕识别完成后自动缓存为本地 .srt (#921)
	ProxyURL              string        `json:"proxyUrl,omitempty"`              // TikTok's proxy, http(s):// or socks5://; "" finds the system's
	TikTokRegion          string        `json:"tiktokRegion,omitempty"`          // e.g. "US", "JP", "GB"
	TikTokAutoTranslate   *bool         `json:"tiktokAutoTranslate,omitempty"`   // nil or true auto-translates TikTok captions & comments (#1190)
	Subtitles             *bool         `json:"subtitles,omitempty"`             // nil or true shows WebVTT subtitles on TikTok
	SubTranslate          *bool         `json:"subTranslate,omitempty"`          // nil or true translates non-Chinese subtitles to Chinese
	SubtitleSize          float32       `json:"subtitleSize,omitempty"`          // 字幕大小, a scale of subSizes; 0 for 标准
	SeeThrough            float64       `json:"seeThrough,omitempty"`            // the pinned window's and 小窗's 透明度, 0 to maxSeeThrough
	PipShape              string        `json:"pipShape,omitempty"`              // 小窗方向: "" follows the picture, "portrait" or "landscape" (#371)
	CloseToTray           bool          `json:"closeToTray,omitempty"`           // 关闭窗口时缩到托盘 rather than quit
	MinimizeToTray        bool          `json:"minimizeToTray,omitempty"`        // 最小化窗口时缩到托盘 (#362)
	AlwaysShowTray        bool          `json:"alwaysShowTray,omitempty"`        // 托盘图标常驻 (#503)
	TrayKeepsPlaying      bool          `json:"trayPlaying,omitempty"`           // 缩到托盘时继续播放 rather than pause (#362)
	BlurAction            string        `json:"blurAction,omitempty"`            // 切走窗口时: "", "pause" or "pip" (#220)
	KeepOverlays          bool          `json:"keepOverlays,omitempty"`          // 沉浸播放 off: Douyin's overlays stay while it plays (#143)
	RevealOnSwitch        bool          `json:"revealOnSwitch,omitempty"`        // 切换视频时显示文案 in 沉浸播放 (#765)
	KeepIdleCaption       bool          `json:"keepIdleCaption,omitempty"`       // 空闲时保留标题 in 沉浸播放 (#795)
	ClearScreen           bool          `json:"clearScreen,omitempty"`           // 清屏模式: video alone, no title/rail/danmaku or bar flash on switch (#247)
	ClearDanmaku          bool          `json:"clearDanmaku,omitempty"`          // 清屏时保留弹幕, as the bar's 弹幕 or B left it in 清屏 (#902)
	LiveChatHidden        bool          `json:"liveChatHidden,omitempty"`        // Douyin chat opens by default in existing settings (#952)
	LiveDanmakuOff        bool          `json:"liveDanmakuOff,omitempty"`        // MyLive's 全部弹幕 off (#1193); absent, as in older files, it is on
	LiveHideGifts         bool          `json:"liveHideGifts,omitempty"`         // 屏蔽直播礼物消息: live chats leave out gifts (#1137)
	TurnToastsOff         bool          `json:"turnToastsOff,omitempty"`         // 点赞 / 收藏操作提示 off (#976)
	WorksStepOff          bool          `json:"worksStepOff,omitempty"`          // 打开「TA的作品」时优先切换作者作品 off (#1003)
	DramaAutoLineOff      bool          `json:"dramaAutoLineOff,omitempty"`      // 影视剧集自动换线路 off (#1064); absent, as in older files, it is on
	KeyHintsOff           bool          `json:"keyHintsOff,omitempty"`           // 界面快捷键提示浮层 off (#1004)
	KeyHintKey            string        `json:"keyHintKey,omitempty"`            // its trigger: "?" or "/" alone; both when empty
	CommentsBelow         bool          `json:"commentsBelow,omitempty"`         // 互动面板位置 下方: every mode's comments and live chat open under the video (#207, #325)
	CommentsHeight        float32       `json:"commentsHeight,omitempty"`        // their height there, as the divider left it; 0 for the default
	CommentsWidth         float32       `json:"commentsWidth,omitempty"`         // 抖音's comments' width beside the video, as its divider left it; 0 for the default (#226)
	ThreeCol              bool          `json:"threeCol,omitempty"`              // 竖屏宽屏三栏布局 (#982)
	ThreeColLeftWidth     float32       `json:"threeColLeftWidth,omitempty"`     // its left column's width, as its divider left it; 0 for the default
	BiliDrawerWidth       float32       `json:"biliDrawerWidth,omitempty"`       // MyBili video's side panel's, as its edge left it; 0 for the default (#349)
	DockLabels            bool          `json:"dockLabels,omitempty"`            // 侧栏显示文字: each dock entry's name under its icon (#151)
	DockAway              bool          `json:"dockAway,omitempty"`              // compatibility with the playback-only toggle
	DockAwayMode          string        `json:"dockAwayMode,omitempty"`          // "" (off), "playing", or "always"
	SoftwareRender        bool          `json:"softwareRender,omitempty"`        // Windows 兼容渲染模式 (MYGO_GPU=0, #457)
	FullScreenMaximized   bool          `json:"fullScreenMaximized,omitempty"`   // Windows 全屏时使用最大化窗口形态, for top-edge tools (#757)
	RightClickFullScreen  bool          `json:"rightClickFullScreen,omitempty"`  // RightClickAction is "fullscreen", for builds before it (#963)
	RightClickAction      string        `json:"rightClickAction,omitempty"`      // 播放画面鼠标右键单击: "", "fullscreen" or "theater" (#963)
	MiddleClickAction     string        `json:"middleClickAction,omitempty"`     // 播放画面鼠标中键单击, as RightClickAction (#963)
	StageWheel            string        `json:"stageWheel,omitempty"`            // 播放画面鼠标滚轮: "", "volume", "leftVideo" or "leftVolume" (#972)
	StageClock            string        `json:"stageClock,omitempty"`            // 播放画面时间显示: "", "fullScreen" or "always" (#1077)
	StageClockLeft        bool          `json:"stageClockLeft,omitempty"`        // the time at the top left, not the top right (#1077)
	StageClockSeconds     bool          `json:"stageClockSeconds,omitempty"`     // 精确到秒 (#1177)
	StageClockDate        bool          `json:"stageClockDate,omitempty"`        // 显示日期 (#1177)
	StageClockHideYear    bool          `json:"stageClockHideYear,omitempty"`    // 隐藏年份 (#1177)
	StageClockTZ          string        `json:"stageClockTZ,omitempty"`          // 地区 / 时区, "" defaults to Asia/Shanghai (#1177)
	Companion             bool          `json:"companion,omitempty"`             // 客厅伴侣服务: serve paired MyDouyin TVs on the LAN
	CompanionMode         string        `json:"companionMode,omitempty"`         // "off", "server", or "client" (#416)
	UIScale               float32       `json:"uiScale,omitempty"`               // 界面大小, one of uiScales or a wheel's 5% step; 0 for 100%
	WindowBounds          *windowBounds `json:"windowBounds,omitempty"`          // last normal main-window frame (#1114)
	WheelZoom             bool          `json:"wheelZoom,omitempty"`             // 允许 Ctrl + 鼠标滚轮缩放界面 (#965)
	Incognito             bool          `json:"incognito,omitempty"`             // 无痕模式: no watch record, and 观看记录 hides what it has (#1151)
	RefreshOnEnter        bool          `json:"refreshOnEnter,omitempty"`        // 进入时刷新: 抖音, TikTok and 红果 load anew each time one is switched to (#1154)
	RefreshSavesProgress  bool          `json:"refreshSavesProgress,omitempty"`  // 刷新时保留列表与位置，供侧键后退恢复 (#1181)
	EscapeRefresh         bool          `json:"escapeRefresh,omitempty"`         // 根页 Esc 无可退时刷新 (#1182)
	DefaultVideoPanel     string        `json:"defaultVideoPanel,omitempty"`     // "", "comments", "author" or "related" (#1185)
	MouseGestures         bool          `json:"mouseGestures,omitempty"`         // 鼠标手势: the right button held and dragged goes back, forward, to the top or refreshes (#1130)
	MouseSideNavigation   *bool         `json:"mouseSideNavigation,omitempty"`   // 鼠标侧键作为浏览器前进 / 后退, absent means on (#1180)
	WheelZoomStep         int           `json:"wheelZoomStep,omitempty"`         // its step in percent, 0 for 10
	WheelZoomMin          int           `json:"wheelZoomMin,omitempty"`          // the least it zooms to in percent, 0 for 80
	WheelZoomMax          int           `json:"wheelZoomMax,omitempty"`          // the most, 0 for 150
	UIFont                string        `json:"uiFont,omitempty"`                // 界面字体, "" for default, preset value, or custom family list (#498)
	YTQuality             int           `json:"ytQuality,omitempty"`             // MyYouTube's 固定画质, a height of ytQualities; 0 for 自动 (#128)
	YTTheater             bool          `json:"ytTheater,omitempty"`             // MyYouTube opens videos in 剧场 (#130)
	AISub                 *aisub.Config `json:"aiSub,omitempty"`                 // AI 实时字幕接口与本地模型配置
	AISubAuto             bool          `json:"aiSubAuto,omitempty"`             // 无自带字幕时自动启用 AI 字幕
	Lang                  string        `json:"lang,omitempty"`                  // 界面语言: "" for Chinese, "en" for English (#228)

	IsolatedSearch      map[hub.Source]bool `json:"isolatedSearch,omitempty"`
	SearchRetentionDays int                 `json:"searchRetentionDays,omitempty"` // 搜索历史保留天数: 0/365=1年, -1=长期保存 (#1252)

	// CommentFind is 评论区查找's 加载更多 and 自动加载更多评论 (#1048).
	CommentFind commentFindPrefs `json:"commentFind,omitzero"`

	// DanmakuByMode is each mode's own 弹 by appMode.String; a mode left out
	// keeps Danmaku, the one 弹 all modes shared before (#771).
	DanmakuByMode map[string]bool `json:"danmakuByMode,omitempty"`

	BiliGridDensity        string `json:"biliGridDensity,omitempty"`        // default large
	BiliDynamicGridDensity string `json:"biliDynamicGridDensity,omitempty"` // default medium

	BiliWatchLayout       string         `json:"biliWatchLayout,omitempty"` // MyBili watch page layout: "" (classic wide) or "immersive"
	BiliWindowMode        string         `json:"biliWindowMode,omitempty"`  // MyBili window mode: "" (single window) or "multi" (independent video windows, #541)
	BiliFocusMainOnReturn bool           `json:"biliFocusMainOnReturn,omitempty"`
	BiliNoHoverPreview    bool           `json:"biliNoHoverPreview,omitempty"`
	BiliReplyAutoLoad     bool           `json:"biliReplyAutoLoad,omitempty"` // 楼中楼回复自动加载 (#1164); off, a thread pages by 加载更多回复
	LiveWindowSize        [2]int         `json:"liveWindowSize,omitzero"`
	LiveRoomDelays        map[string]int `json:"liveRoomDelays,omitempty"`  // MyLive per-room playback delay in seconds (1..30)
	BiliWindowSize        [2]int         `json:"biliWindowSize,omitzero"`   // last normal video window size in DIPs
	BiliRightClick        string         `json:"biliRightClick,omitempty"`  // a right click on the picture: a biliRightAction, "" for none (#361)
	BiliRightDouble       string         `json:"biliRightDouble,omitempty"` // a right double click on it

	// 空降助手 (#278): off with no server until the user fills one in, and
	// each category's policy where not its default.
	BiliSponsor       bool              `json:"biliSponsor,omitempty"`
	BiliSponsorServer string            `json:"biliSponsorServer,omitempty"`
	BiliSponsorPolicy map[string]string `json:"biliSponsorPolicy,omitempty"`

	// 番茄小说 (#293): reader defaults, bounded offline cache (pointer so explicit 0 disables cache), and optional external chapter sidecar.
	FQFontSize           int    `json:"fqFontSize,omitempty"`
	FQCommentScale       int    `json:"fqCommentScale,omitempty"` // 评论字号 in percent (#946); 0 is 100
	FQLineHeight         int    `json:"fqLineHeight,omitempty"`   // line-height percent 130..240 (1.30..2.40); 0 for default 175
	FQPageWidth          int    `json:"fqPageWidth,omitempty"`
	ComicWebtoonWidthPct int    `json:"comicWebtoonWidthPct,omitempty"` // 条漫阅读宽度百分比 (35..100); 0 for default 65 (#1300)
	FQPaperTheme         string `json:"fqPaperTheme,omitempty"`         // "", "follow", "paper", "sepia", "green", "night"
	FQReaderFont         string `json:"fqReaderFont,omitempty"`
	FQPageAnimation      string `json:"fqPageAnimation,omitempty"`
	FQPageMode           string `json:"fqPageMode,omitempty"`
	FQSpineStyle         string `json:"fqSpineStyle,omitempty"`
	FQTapTurn            string `json:"fqTapTurn,omitempty"`
	FQCommentsLayout     string `json:"fqCommentsLayout,omitempty"` // "", "modal", "docked"
	FQParaBubbles        *bool  `json:"fqParaBubbles,omitempty"`    // nil or true shows inline paragraph comment bubbles
	FQCacheLimitMB       *int   `json:"fqCacheLimitMB,omitempty"`
	FQRecordHistory      *bool  `json:"fqRecordHistory,omitempty"` // nil or true records local reading history
	FQSidecarURL         string `json:"fqSidecarURL,omitempty"`
	FQSidecarAllowRemote bool   `json:"fqSidecarAllowRemote,omitempty"`
	FQSidecarChapterPath string `json:"fqSidecarChapterPath,omitempty"`

	FQTTS *fqTTSSettingsJSON `json:"fqTTS,omitempty"`

	// KeyBindings are the shortcuts bound to other keys than their defaults,
	// by keyAction id, as "speedUp": "Shift+Period"; "" for none.
	KeyBindings     map[string]string      `json:"keyBindings,omitempty"`
	HiddenDMs       hiddenDMs              `json:"hiddenDMs,omitempty"`
	DMNotifications dmNotificationSettings `json:"dmNotifications"`

	// MutedVideos are the short videos muted for themselves, by ID, oldest
	// first, at most maxVideoMutes (#980).
	MutedVideos []string `json:"mutedVideos,omitempty"`

	// ModeSpeeds are each mode's speed by appMode.String, 1x left out (#217).
	// nil, as written before, plays every mode at PlaybackSpeed.
	ModeSpeeds map[string]float64 `json:"modeSpeeds,omitempty"`

	// PluginMarketURLs are custom remote Plugin Market index URLs added by the user.
	PluginMarketURLs       []string            `json:"pluginMarketURLs,omitempty"`
	PluginAutoUpdate       bool                `json:"pluginAutoUpdate,omitempty"`
	BrowserMode            bool                `json:"browserMode,omitempty"`
	BrowserTabLayout       string              `json:"browserTabLayout,omitempty"`
	BrowserTabOpenPosition string              `json:"browserTabOpenPosition,omitempty"`
	BrowserWheelSwitchKey  string              `json:"browserWheelSwitchKey,omitempty"` // ctrl, alt or shift; empty is off (#1208)
	BrowserWheelReverse    bool                `json:"browserWheelSwitchReverse,omitempty"`
	BrowserSideCollapsed   bool                `json:"browserSideCollapsed,omitempty"`
	BrowserRestoreSession  *bool               `json:"browserRestoreSession,omitempty"`
	BrowserAutoPip         bool                `json:"browserAutoPip,omitempty"`
	BrowserSleepMinutes    int                 `json:"browserSleepMinutes,omitempty"`
	BrowserDirectPreview   bool                `json:"browserDirectPreview,omitempty"`
	BrowserSavedTabs       []browserSavedTab   `json:"browserSavedTabs,omitempty"`
	BrowserSavedGroups     []browserSavedGroup `json:"browserSavedGroups,omitempty"`
	BrowserSavedActive     int                 `json:"browserSavedActive,omitempty"`

	PluginInputPrefs map[string]pluginInputPrefs `json:"pluginInputPrefs,omitempty"`
	PluginThemes     map[string]string           `json:"pluginThemes,omitempty"` // per-plugin theme override: "light" or "dark"; absent means follow global (#1326)
}

// biliAutoNext is B 站's 连播: 抖音's in a file from before it had its own.
func (s settings) biliAutoNext() bool {
	if s.BiliAutoNext == nil {
		return s.AutoNext
	}
	return *s.BiliAutoNext
}

func (s settings) equal(other settings) bool {
	d1, d2 := true, true
	if s.HGDirect != nil {
		d1 = *s.HGDirect
	}
	if other.HGDirect != nil {
		d2 = *other.HGDirect
	}
	eqBoolPtr := func(a, b *bool, def bool) bool {
		va, vb := def, def
		if a != nil {
			va = *a
		}
		if b != nil {
			vb = *b
		}
		return va == vb
	}
	eqIntPtr := func(a, b *int, def int) bool {
		va, vb := def, def
		if a != nil {
			va = *a
		}
		if b != nil {
			vb = *b
		}
		return va == vb
	}
	eqAISub := func(a, b *aisub.Config) bool {
		var va, vb aisub.Config
		if a != nil {
			va = a.Normalized()
		}
		if b != nil {
			vb = b.Normalized()
		}
		return va == vb
	}
	return s.AutoNext == other.AutoNext &&
		s.biliAutoNext() == other.biliAutoNext() &&
		s.ReverseNext == other.ReverseNext &&
		s.FollowLatest == other.FollowLatest &&
		s.SearchVideos == other.SearchVideos &&
		maps.Equal(s.IsolatedSearch, other.IsolatedSearch) &&
		normalizeSearchRetentionDays(s.SearchRetentionDays) == normalizeSearchRetentionDays(other.SearchRetentionDays) &&
		s.SkipLive == other.SkipLive &&
		s.LiveStay == other.LiveStay &&
		s.SkipAds == other.SkipAds &&
		s.DouyinFilter.equal(other.DouyinFilter) &&
		s.QuietLikes == other.QuietLikes &&
		s.HideDouyinHot == other.HideDouyinHot &&
		s.HideDouyinGuess == other.HideDouyinGuess &&
		s.LoudnessNorm == other.LoudnessNorm &&
		s.Danmaku == other.Danmaku &&
		maps.Equal(s.DanmakuByMode, other.DanmakuByMode) &&
		s.DanmakuSpeed == other.DanmakuSpeed &&
		s.DanmakuSize == other.DanmakuSize &&
		s.DanmakuWeight == other.DanmakuWeight &&
		s.DanmakuStroke == other.DanmakuStroke &&
		s.DanmakuOpacity == other.DanmakuOpacity &&
		s.DanmakuArea == other.DanmakuArea &&
		eqBoolPtr(s.DanmakuMerge, other.DanmakuMerge, true) &&
		s.DanmakuMergeText == other.DanmakuMergeText &&
		s.DanmakuOverBars == other.DanmakuOverBars &&
		slices.Equal(s.DanmakuBlock, other.DanmakuBlock) &&
		s.Quality == other.Quality &&
		s.LiveQuality == other.LiveQuality &&
		s.Volume == other.Volume &&
		s.PlaybackSpeed == other.PlaybackSpeed &&
		eqBoolPtr(s.SystemMediaControls, other.SystemMediaControls, true) &&
		s.DouyinDoubleClick == other.DouyinDoubleClick &&
		eqBoolPtr(s.DoubleSpaceLike, other.DoubleSpaceLike, true) &&
		s.DouyinDefaultSpeed == other.DouyinDefaultSpeed &&
		s.BiliDefaultSpeed == other.BiliDefaultSpeed &&
		s.BiliAudioQuality == other.BiliAudioQuality &&
		maps.Equal(s.ModeSpeeds, other.ModeSpeeds) &&
		slices.Equal(s.PluginMarketURLs, other.PluginMarketURLs) &&
		s.PluginAutoUpdate == other.PluginAutoUpdate &&
		maps.Equal(normalizePluginInputPrefs(s.PluginInputPrefs), normalizePluginInputPrefs(other.PluginInputPrefs)) &&
		maps.Equal(normalizePluginThemes(s.PluginThemes), normalizePluginThemes(other.PluginThemes)) &&
		s.VolumeStepPercent == other.VolumeStepPercent &&
		s.WheelVolumeStepPct == other.WheelVolumeStepPct &&
		s.SeekStepSec == other.SeekStepSec &&
		s.HoldForward == other.HoldForward &&
		s.VolumeBoost == other.VolumeBoost &&
		normalizeVolumeMax(s.VolumeMax) == normalizeVolumeMax(other.VolumeMax) &&
		s.SpeedStep == other.SpeedStep &&
		normalizeBoostRate(s.BoostRate) == normalizeBoostRate(other.BoostRate) &&
		s.Muted == other.Muted &&
		s.AutoUpdate == other.AutoUpdate &&
		s.AutoDownloadUpdate == other.AutoDownloadUpdate &&
		s.Theme == other.Theme &&
		s.Mode == other.Mode &&
		s.StartPage == other.StartPage &&
		slices.Equal(s.ModeOrder, other.ModeOrder) &&
		slices.Equal(s.HiddenModes, other.HiddenModes) &&
		slices.Equal(s.DockOrder, other.DockOrder) &&
		slices.Equal(s.HiddenDock, other.HiddenDock) &&
		slices.Equal(s.HiddenDouyinPickTabs, other.HiddenDouyinPickTabs) &&
		s.PickLayout == other.PickLayout && s.FeedView == other.FeedView &&
		normalizeFeedCardRatio(s.FeedCardRatio) == normalizeFeedCardRatio(other.FeedCardRatio) &&
		s.PickPreview == other.PickPreview && s.DyCoverPreviewOff == other.DyCoverPreviewOff && s.DyCoverPreviewMouse == other.DyCoverPreviewMouse &&
		slices.Equal(s.BiliDockOrder, other.BiliDockOrder) &&
		slices.Equal(s.HiddenBiliDock, other.HiddenBiliDock) &&
		s.EdgeDockOff == other.EdgeDockOff &&
		d1 == d2 &&
		s.HGSignerURL == other.HGSignerURL &&
		s.HGSignerToken == other.HGSignerToken &&
		s.HGNewKind == other.HGNewKind &&
		s.HGRankContent == other.HGRankContent &&
		s.HGOrbitSource == other.HGOrbitSource &&
		s.HGFeedScope == other.HGFeedScope &&
		s.HGFeedEpisodes == other.HGFeedEpisodes &&
		s.HGWheelAction == other.HGWheelAction &&
		eqBoolPtr(s.HGNextSeason, other.HGNextSeason, true) &&
		s.HGSourceReader == other.HGSourceReader &&
		s.HGDenseGrid == other.HGDenseGrid &&
		s.HGTrackWaterfall == other.HGTrackWaterfall &&
		s.ExtPlayer == other.ExtPlayer && s.ExtPlayerPath == other.ExtPlayerPath && s.ExtPlayerArgs == other.ExtPlayerArgs &&
		normalizeExtEnhance(s.ExtEnhance) == normalizeExtEnhance(other.ExtEnhance) &&
		s.ExtLocalDefault == other.ExtLocalDefault &&
		s.DownloadDir == other.DownloadDir &&
		s.DownloadCover == other.DownloadCover &&
		s.DownloadDanmakuSub == other.DownloadDanmakuSub &&
		s.SubtitleSidebar == other.SubtitleSidebar && s.DownloadWithSubtitles == other.DownloadWithSubtitles && s.AISubAutoCache == other.AISubAutoCache &&
		normalizeDanmakuFormat(s.DownloadDanmakuFormat) == normalizeDanmakuFormat(other.DownloadDanmakuFormat) &&
		s.ProxyURL == other.ProxyURL &&
		s.TikTokRegion == other.TikTokRegion &&
		eqBoolPtr(s.TikTokAutoTranslate, other.TikTokAutoTranslate, true) &&
		eqBoolPtr(s.Subtitles, other.Subtitles, true) &&
		eqBoolPtr(s.SubTranslate, other.SubTranslate, true) &&
		s.SubtitleSize == other.SubtitleSize &&
		s.SeeThrough == other.SeeThrough &&
		s.PipShape == other.PipShape &&
		s.CloseToTray == other.CloseToTray &&
		s.MinimizeToTray == other.MinimizeToTray &&
		s.AlwaysShowTray == other.AlwaysShowTray &&
		s.TrayKeepsPlaying == other.TrayKeepsPlaying &&
		s.BlurAction == other.BlurAction &&
		s.BiliRightClick == other.BiliRightClick &&
		s.BiliRightDouble == other.BiliRightDouble &&
		s.KeepOverlays == other.KeepOverlays &&
		s.RevealOnSwitch == other.RevealOnSwitch &&
		s.KeepIdleCaption == other.KeepIdleCaption &&
		s.ClearScreen == other.ClearScreen &&
		s.ClearDanmaku == other.ClearDanmaku &&
		s.LiveChatHidden == other.LiveChatHidden &&
		s.LiveDanmakuOff == other.LiveDanmakuOff &&
		s.LiveHideGifts == other.LiveHideGifts &&
		s.TurnToastsOff == other.TurnToastsOff &&
		s.WorksStepOff == other.WorksStepOff &&
		s.DramaAutoLineOff == other.DramaAutoLineOff &&
		s.CommentFind.normal() == other.CommentFind.normal() &&
		s.KeyHintsOff == other.KeyHintsOff &&
		s.KeyHintKey == other.KeyHintKey &&
		s.CommentsBelow == other.CommentsBelow &&
		s.CommentsHeight == other.CommentsHeight &&
		s.CommentsWidth == other.CommentsWidth &&
		s.ThreeCol == other.ThreeCol && s.ThreeColLeftWidth == other.ThreeColLeftWidth &&
		s.BiliDrawerWidth == other.BiliDrawerWidth &&
		s.DockLabels == other.DockLabels &&
		s.DockAway == other.DockAway &&
		s.DockAwayMode == other.DockAwayMode &&
		s.SoftwareRender == other.SoftwareRender &&
		s.FullScreenMaximized == other.FullScreenMaximized &&
		s.RightClickFullScreen == other.RightClickFullScreen &&
		s.RightClickAction == other.RightClickAction &&
		s.MiddleClickAction == other.MiddleClickAction &&
		s.StageWheel == other.StageWheel &&
		s.StageClock == other.StageClock && s.StageClockLeft == other.StageClockLeft &&
		s.StageClockSeconds == other.StageClockSeconds && s.StageClockDate == other.StageClockDate &&
		s.StageClockHideYear == other.StageClockHideYear &&
		parseStageClockTZ(s.StageClockTZ) == parseStageClockTZ(other.StageClockTZ) &&
		s.Companion == other.Companion &&
		normalizeCompanionMode(s.CompanionMode, s.Companion) == normalizeCompanionMode(other.CompanionMode, other.Companion) &&
		s.UIScale == other.UIScale &&
		equalWindowBounds(s.WindowBounds, other.WindowBounds) &&
		s.WheelZoom == other.WheelZoom &&
		s.Incognito == other.Incognito &&
		s.RefreshOnEnter == other.RefreshOnEnter &&
		s.RefreshSavesProgress == other.RefreshSavesProgress &&
		s.EscapeRefresh == other.EscapeRefresh &&
		normalizeDefaultVideoPanel(s.DefaultVideoPanel) == normalizeDefaultVideoPanel(other.DefaultVideoPanel) &&
		s.MouseGestures == other.MouseGestures &&
		eqBoolPtr(s.MouseSideNavigation, other.MouseSideNavigation, true) &&
		pickPct(s.WheelZoomStep, wheelZoomSteps, wheelZoomStepDefault) == pickPct(other.WheelZoomStep, wheelZoomSteps, wheelZoomStepDefault) &&
		pickPct(s.WheelZoomMin, wheelZoomMins, wheelZoomMinDefault) == pickPct(other.WheelZoomMin, wheelZoomMins, wheelZoomMinDefault) &&
		pickPct(s.WheelZoomMax, wheelZoomMaxes, wheelZoomMaxDefault) == pickPct(other.WheelZoomMax, wheelZoomMaxes, wheelZoomMaxDefault) &&
		strings.TrimSpace(s.UIFont) == strings.TrimSpace(other.UIFont) &&
		s.YTQuality == other.YTQuality &&
		s.YTTheater == other.YTTheater &&
		eqAISub(s.AISub, other.AISub) &&
		s.AISubAuto == other.AISubAuto &&
		s.Lang == other.Lang &&
		s.BiliGridDensity == other.BiliGridDensity &&
		s.BiliDynamicGridDensity == other.BiliDynamicGridDensity &&
		s.BiliWatchLayout == other.BiliWatchLayout &&
		normalizeBiliWindowMode(s.BiliWindowMode) == normalizeBiliWindowMode(other.BiliWindowMode) &&
		s.BiliFocusMainOnReturn == other.BiliFocusMainOnReturn &&
		s.BiliNoHoverPreview == other.BiliNoHoverPreview &&
		s.BiliReplyAutoLoad == other.BiliReplyAutoLoad &&
		s.LiveWindowSize == other.LiveWindowSize &&
		maps.Equal(normalizeLiveRoomDelays(s.LiveRoomDelays), normalizeLiveRoomDelays(other.LiveRoomDelays)) &&
		s.BiliWindowSize == other.BiliWindowSize &&
		s.BiliSponsor == other.BiliSponsor &&
		s.BiliSponsorServer == other.BiliSponsorServer &&
		maps.Equal(s.BiliSponsorPolicy, other.BiliSponsorPolicy) &&
		clampFQFontSize(s.FQFontSize) == clampFQFontSize(other.FQFontSize) &&
		normalizeFQCommentScale(s.FQCommentScale) == normalizeFQCommentScale(other.FQCommentScale) &&
		clampFQLineHeightPct(s.FQLineHeight) == clampFQLineHeightPct(other.FQLineHeight) &&
		clampFQPageWidth(s.FQPageWidth) == clampFQPageWidth(other.FQPageWidth) &&
		clampComicWebtoonWidthPct(s.ComicWebtoonWidthPct) == clampComicWebtoonWidthPct(other.ComicWebtoonWidthPct) &&
		normalizeFQPaperTheme(s.FQPaperTheme) == normalizeFQPaperTheme(other.FQPaperTheme) &&
		s.FQReaderFont == other.FQReaderFont && s.FQPageAnimation == other.FQPageAnimation &&
		normalizeFQPageMode(s.FQPageMode) == normalizeFQPageMode(other.FQPageMode) &&
		normalizeFQSpineStyle(s.FQSpineStyle) == normalizeFQSpineStyle(other.FQSpineStyle) &&
		normalizeFQTapTurn(s.FQTapTurn) == normalizeFQTapTurn(other.FQTapTurn) &&
		normalizeFQCommentsLayout(s.FQCommentsLayout) == normalizeFQCommentsLayout(other.FQCommentsLayout) &&
		eqBoolPtr(s.FQParaBubbles, other.FQParaBubbles, true) &&
		eqIntPtr(s.FQCacheLimitMB, other.FQCacheLimitMB, fq.DefaultCacheLimitMB) &&
		eqBoolPtr(s.FQRecordHistory, other.FQRecordHistory, true) &&
		strings.TrimSpace(s.FQSidecarURL) == strings.TrimSpace(other.FQSidecarURL) &&
		s.FQSidecarAllowRemote == other.FQSidecarAllowRemote &&
		strings.TrimSpace(s.FQSidecarChapterPath) == strings.TrimSpace(other.FQSidecarChapterPath) &&
		eqFQTTSSettings(s.FQTTS, other.FQTTS) &&
		maps.Equal(s.KeyBindings, other.KeyBindings) &&
		slices.Equal(s.MutedVideos, other.MutedVideos) &&
		s.DMNotifications == other.DMNotifications &&
		s.BrowserMode == other.BrowserMode &&
		normalizeBrowserTabLayout(s.BrowserTabLayout) == normalizeBrowserTabLayout(other.BrowserTabLayout) &&
		normalizeBrowserTabOpenPosition(s.BrowserTabOpenPosition) == normalizeBrowserTabOpenPosition(other.BrowserTabOpenPosition) &&
		normalizeBrowserWheelKey(s.BrowserWheelSwitchKey) == normalizeBrowserWheelKey(other.BrowserWheelSwitchKey) &&
		s.BrowserWheelReverse == other.BrowserWheelReverse &&
		s.BrowserSideCollapsed == other.BrowserSideCollapsed &&
		eqBoolPtr(s.BrowserRestoreSession, other.BrowserRestoreSession, true) &&
		s.BrowserAutoPip == other.BrowserAutoPip &&
		normalizeBrowserSleepMinutes(s.BrowserSleepMinutes) == normalizeBrowserSleepMinutes(other.BrowserSleepMinutes) &&
		s.BrowserDirectPreview == other.BrowserDirectPreview &&
		slices.Equal(s.BrowserSavedTabs, other.BrowserSavedTabs) &&
		slices.Equal(s.BrowserSavedGroups, other.BrowserSavedGroups) &&
		s.BrowserSavedActive == other.BrowserSavedActive &&
		maps.EqualFunc(s.HiddenDMs, other.HiddenDMs, maps.Equal[map[string]int64, map[string]int64])
}

// defaultSettings are a first launch's. HGDirect stays nil so unmarshaling
// cannot mutate a shared pointer and absent values default to true.
var defaultSettings = settings{Danmaku: true, Volume: 1, PlaybackSpeed: 1, AutoUpdate: true}

// negated flips each value: the app keeps each mode's 弹 as hidden, the file
// as shown, as danmaku is.
func negated(m map[string]bool) map[string]bool {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = !v
	}
	return out
}

// settingsFile is where they are kept; "" without a configuration
// directory, as in a test.
func settingsFile() string {
	dir, err := appUserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Douyin", "settings.json")
}

// knownSettingsJSONKeys caches the JSON object field names defined on settings
// so unknown keys from newer app versions can be preserved on save without
// reviving cleared omitempty fields (#504).
var knownSettingsJSONKeys = sync.OnceValue(func() map[string]struct{} {
	t := reflect.TypeFor[settings]()
	keys := make(map[string]struct{}, t.NumField())
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			name = f.Name
		}
		keys[name] = struct{}{}
	}
	return keys
})

func extractUnknownSettingsFields(raw []byte) map[string]json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil || len(all) == 0 {
		return nil
	}
	known := knownSettingsJSONKeys()
	var unknown map[string]json.RawMessage
	for k, v := range all {
		if _, ok := known[k]; ok {
			continue
		}
		if unknown == nil {
			unknown = make(map[string]json.RawMessage)
		}
		unknown[k] = slices.Clone(v)
	}
	return unknown
}

func cloneRawJSONMap(src map[string]json.RawMessage) map[string]json.RawMessage {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]json.RawMessage, len(src))
	for k, v := range src {
		dst[k] = slices.Clone(v)
	}
	return dst
}

// settingsIODelay is the retry backoff for transient file read locks (e.g.
// antivirus or installer scanners right after upgrade, #504); renames retry
// in atomicfile.Rename. Tests may lower it to keep retry tests instantaneous.
var settingsIODelay = 25 * time.Millisecond

// settingsSaveDelay is the debounce window for coalescing settings saves.
var settingsSaveDelay = 1500 * time.Millisecond

func settingsBackupPath(path string) string {
	if path == "" {
		return ""
	}
	return path + ".bak"
}

func isValidSettingsJSONObject(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}

func parseSettingsJSON(raw []byte, dst *settings) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	parsed := defaultSettings
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return false
	}
	*dst = parsed
	return true
}

func readFileWithRetry(path string) ([]byte, error) {
	const maxAttempts = 5
	var (
		b   []byte
		err error
	)
	for attempt := range maxAttempts {
		b, err = os.ReadFile(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return b, err
		}
		if attempt < maxAttempts-1 && settingsIODelay > 0 {
			time.Sleep(settingsIODelay * time.Duration(attempt+1))
		}
	}
	return b, err
}

func writeFileAtomicSynced(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmp, perm)
	if err := atomicfile.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func quarantineCorruptSettings(file string, raw []byte) {
	if file == "" || len(raw) == 0 {
		return
	}
	dst := fmt.Sprintf("%s.corrupt-%s", file, time.Now().Format("20060102-150405"))
	if err := writeFileAtomicSynced(dst, raw, 0o644); err != nil {
		log.Printf("settings: quarantine corrupt %s failed: %v", file, err)
	}
}

// loadSettings reads the settings, the defaults for what is not there, and
// puts them in place. When settings.json is transiently locked, truncated, or
// missing after an upgrade, it retries and recovers from settings.json.bak and
// refuses to clobber an unreadable existing file with defaults (#504).
func (a *app) loadSettings(file string) {
	s := defaultSettings
	var unknown map[string]json.RawMessage
	loadBlocked := false
	if file != "" {
		bakPath := settingsBackupPath(file)
		tryLoadBackup := func() ([]byte, bool) {
			bakBytes, bErr := readFileWithRetry(bakPath)
			if bErr != nil || !parseSettingsJSON(bakBytes, &s) {
				return nil, false
			}
			unknown = extractUnknownSettingsFields(bakBytes)
			return bakBytes, true
		}
		b, err := readFileWithRetry(file)
		switch {
		case err == nil:
			if parseSettingsJSON(b, &s) {
				unknown = extractUnknownSettingsFields(b)
				if bakBytes, bErr := os.ReadFile(bakPath); bErr != nil || !isValidSettingsJSONObject(bakBytes) {
					_ = writeFileAtomicSynced(bakPath, b, 0o644)
				}
			} else {
				quarantineCorruptSettings(file, b)
				if bakBytes, ok := tryLoadBackup(); ok {
					log.Printf("settings: %s is corrupt; recovered from backup %s", file, bakPath)
					_ = writeFileAtomicSynced(file, bakBytes, 0o644)
				} else {
					log.Printf("settings: %s is corrupt and no valid backup exists; using defaults", file)
				}
			}
		case errors.Is(err, os.ErrNotExist):
			if bakBytes, ok := tryLoadBackup(); ok {
				log.Printf("settings: %s missing; recovered from backup %s", file, bakPath)
				_ = writeFileAtomicSynced(file, bakBytes, 0o644)
			}
		default:
			if _, ok := tryLoadBackup(); ok {
				log.Printf("settings: read %s failed (%v); recovered from backup %s", file, err, bakPath)
			} else {
				a.toast = "设置没读出来：" + err.Error()
				log.Printf("settings: read %s failed (%v); preserving existing file on disk", file, err)
				loadBlocked = true
			}
		}
	}
	setUILang(s.Lang)
	hgDirect := true
	if s.HGDirect != nil {
		hgDirect = *s.HGDirect
	}
	a.autoNext, a.dmOff, a.quality, a.liveQuality, a.upd.auto = s.AutoNext, !s.Danmaku, s.Quality, s.LiveQuality, s.AutoUpdate
	a.systemMediaControlsOff = s.SystemMediaControls != nil && !*s.SystemMediaControls
	a.upd.autoDownload = s.AutoDownloadUpdate
	a.biliAutoNext = s.biliAutoNext()
	a.reverseNext, a.followLatest, a.searchVideos = s.ReverseNext, s.FollowLatest, s.SearchVideos
	a.isolatedSearch = maps.Clone(s.IsolatedSearch)
	a.setSearchRetentionDays(s.SearchRetentionDays)
	a.dmOffBy = negated(s.DanmakuByMode)
	a.setSkipLive(s.SkipLive)
	a.liveStay = s.LiveStay
	a.dyf.rules = s.DouyinFilter.normalized()
	a.setSkipAds(s.SkipAds)
	a.quietLikes = s.QuietLikes
	a.hideDouyinHot = s.HideDouyinHot
	a.hideGuess = s.HideDouyinGuess
	a.setDanmakuStyle(danmakuStyle{
		Speed:   s.DanmakuSpeed,
		Size:    s.DanmakuSize,
		Weight:  s.DanmakuWeight,
		Stroke:  s.DanmakuStroke,
		Opacity: s.DanmakuOpacity,
		Area:    s.DanmakuArea,
	})
	a.dmMergeOff = s.DanmakuMerge != nil && !*s.DanmakuMerge
	a.dmMergeText = s.DanmakuMergeText
	a.dmOverBars = s.DanmakuOverBars
	a.setDanmakuBlock(s.DanmakuBlock)
	a.pluginMarketURLs = slices.Clone(s.PluginMarketURLs)
	a.pluginAutoUpdate = s.PluginAutoUpdate
	a.pluginInputPrefs = normalizePluginInputPrefs(s.PluginInputPrefs)
	a.pluginThemes = normalizePluginThemes(s.PluginThemes)
	a.browser.layout = normalizeBrowserTabLayout(s.BrowserTabLayout)
	a.browser.openPosition = normalizeBrowserTabOpenPosition(s.BrowserTabOpenPosition)
	a.browser.wheelKey = normalizeBrowserWheelKey(s.BrowserWheelSwitchKey)
	a.browser.wheelReverse = s.BrowserWheelReverse
	a.browser.sideCollapsed = s.BrowserSideCollapsed
	a.browser.restoreSession = s.BrowserRestoreSession == nil || *s.BrowserRestoreSession
	a.browser.autoPip = s.BrowserAutoPip
	a.browser.sleepMinutes = normalizeBrowserSleepMinutes(s.BrowserSleepMinutes)
	a.browser.dyDirectPreview = s.BrowserDirectPreview
	a.browserClearPendingRestore()
	reg := a.initPluginRegistryForSettingsFile(file, s.ProxyURL)
	a.orbit.theme = s.Theme
	a.mode = parseModeWith(s.Mode, reg)
	if a.mode.isPlugin() {
		a.activePluginID = a.resolvePluginID(a.mode)
	} else {
		a.activePluginID = ""
	}
	a.recordGroupMode(a.mode)
	if s.BrowserMode != a.browser.on {
		a.setBrowserMode(s.BrowserMode)
	}
	if a.browser.on && a.browser.restoreSession && len(s.BrowserSavedTabs) > 0 {
		if a.win == nil {
			a.browser.pendingRestoreTabs = slices.Clone(s.BrowserSavedTabs)
			a.browser.pendingRestoreGroups = slices.Clone(s.BrowserSavedGroups)
			a.browser.pendingRestoreActive = s.BrowserSavedActive
			a.browser.pendingRestoreReady = true
		} else {
			a.browserRestoreSavedSession(s.BrowserSavedTabs, s.BrowserSavedGroups, s.BrowserSavedActive)
		}
	}
	if slices.ContainsFunc(launchPages, func(l struct{ value, label string }) bool { return l.value == s.StartPage }) {
		a.launchPage = s.StartPage
	}
	a.modes, a.dockOff = parseModeLayoutWithRegistry(s.ModeOrder, s.HiddenModes, reg), s.EdgeDockOff
	a.dyDock = parseDyDockLayout(s.DockOrder, s.HiddenDock)
	a.setHiddenPickTabs(s.HiddenDouyinPickTabs)
	a.setPickLayout(pickLayout(s.PickLayout))
	a.setGridPreview(gridPreview(s.PickPreview))
	a.dyPreview.off = s.DyCoverPreviewOff
	a.dyPreview.mouseZoom = s.DyCoverPreviewMouse
	a.setFeedCardRatio(s.FeedCardRatio)
	if s.FeedView != a.saved.FeedView { // read anew, as a restored backup is: the view it had before stays otherwise
		a.setFeedGrid(s.FeedView == "grid")
	}
	a.biliSidebar = biliDockCatalog.parse(s.BiliDockOrder, s.HiddenBiliDock)
	a.hgDirect = hgDirect
	a.hgSignerURL = strings.TrimSpace(s.HGSignerURL)
	a.hgSignerToken = strings.TrimSpace(s.HGSignerToken)
	if slices.ContainsFunc(hgFeedScopes, func(sc struct{ label, value string }) bool { return sc.value == s.HGFeedScope }) {
		a.hgFeedScope = s.HGFeedScope
	}
	a.hgFeedEpisodes = s.HGFeedEpisodes
	a.hgWheelVolume = s.HGWheelAction == "volume"
	a.hgNextSeasonOff = s.HGNextSeason != nil && !*s.HGNextSeason
	a.hgSourceReader = s.HGSourceReader
	a.hgDenseGrid = s.HGDenseGrid
	if s.HGNewKind < 0 || s.HGNewKind > int(hgNewKindComic) {
		s.HGNewKind = 0
	}
	if s.HGOrbitSource < 0 || s.HGOrbitSource > int(hgOrbitTrack) {
		s.HGOrbitSource = 0
	}
	// Content IDs accepted by the Hongguo SDK's ShortRankQuery.
	switch s.HGRankContent {
	case "all", "human", "comic_series_rank", "ai_playlet", "series_album":
	default:
		s.HGRankContent = ""
	}
	a.settingsSave.hgNewKind = hgNewKindFilter(s.HGNewKind)
	a.settingsSave.hgRankContent = s.HGRankContent
	a.settingsSave.hgOrbitSource = hgOrbitSource(s.HGOrbitSource)
	a.settingsSave.hgTrackWaterfall = s.HGTrackWaterfall
	if a.hg != nil {
		a.hg.trackWaterfall = s.HGTrackWaterfall
	}
	a.ext.id, a.ext.path, a.ext.args = s.ExtPlayer, s.ExtPlayerPath, s.ExtPlayerArgs
	a.ext.enhance = normalizeExtEnhance(s.ExtEnhance)
	a.ext.localDefault = s.ExtLocalDefault
	setDownloadDir(s.DownloadDir)
	a.dl.saveCover = s.DownloadCover
	a.dl.saveDanmakuSub = s.DownloadDanmakuSub
	a.subPanel.sidebar, a.subPanel.dlSubs, a.subPanel.aiCache = s.SubtitleSidebar, s.DownloadWithSubtitles, s.AISubAutoCache
	if strings.TrimSpace(s.DownloadDanmakuFormat) != "" {
		a.dl.danmakuFormat = normalizeDanmakuFormat(s.DownloadDanmakuFormat)
	} else {
		a.dl.danmakuFormat = ""
	}
	a.applyThemeSource()
	a.loudnessNorm = s.LoudnessNorm
	loudnessNormNow.Store(a.loudnessNorm)
	a.volumeBoost, a.volumeMaxPct = s.VolumeBoost, normalizeVolumeMax(s.VolumeMax)
	a.setVolume(s.Volume, s.Muted)
	a.pluginSpeeds = nil
	for i := range modeCount {
		m := appMode(i)
		sp := s.ModeSpeeds[m.String()] // 0, read as 1x, for one left out
		if s.ModeSpeeds == nil {       // kept before #217: one speed for all
			sp = s.PlaybackSpeed
		}
		a.speeds[m] = clampSpeed(sp)
	}
	for _, pm := range a.pluginManifests() {
		id := strings.TrimSpace(pm.ID)
		if id == "" {
			continue
		}
		sp := s.ModeSpeeds[id]
		if s.ModeSpeeds == nil {
			sp = s.PlaybackSpeed
		}
		cs := clampSpeed(sp)
		if id == "dongpian" {
			a.speeds[modePlugin] = cs
		}
		if cs != 1 {
			if a.pluginSpeeds == nil {
				a.pluginSpeeds = map[string]float64{}
			}
			a.pluginSpeeds[id] = cs
		}
	}
	for k, rawSp := range s.ModeSpeeds {
		if _, isBuiltin := parseBuiltinAppMode(k); isBuiltin || k == "dongpian" {
			continue
		}
		if cs := clampSpeed(rawSp); cs != 1 {
			if a.pluginSpeeds == nil {
				a.pluginSpeeds = map[string]float64{}
			}
			a.pluginSpeeds[k] = cs
		}
	}
	a.douyinDoubleClick = s.DouyinDoubleClick
	if a.douyinDoubleClick < doubleLike || a.douyinDoubleClick > doubleNone {
		a.douyinDoubleClick = doubleLike
	}
	a.doubleSpaceLike = s.DoubleSpaceLike == nil || *s.DoubleSpaceLike
	a.doubleSpaceLikeConfigured = true
	a.refreshSavesProgress = s.RefreshSavesProgress
	a.escapeRefresh = s.EscapeRefresh
	a.defaultVideoPanel = normalizeDefaultVideoPanel(s.DefaultVideoPanel)
	a.defaultSpeeds = [modeCount]float64{}
	if s.DouyinDefaultSpeed > 0 && !math.IsNaN(s.DouyinDefaultSpeed) && !math.IsInf(s.DouyinDefaultSpeed, 0) {
		a.defaultSpeeds[modeDouyin] = clampSpeed(s.DouyinDefaultSpeed)
		a.speeds[modeDouyin] = a.defaultSpeeds[modeDouyin]
	}
	a.biliAudioQuality = bili.NormalizeAudioTier(s.BiliAudioQuality)
	if s.BiliDefaultSpeed > 0 && !math.IsNaN(s.BiliDefaultSpeed) && !math.IsInf(s.BiliDefaultSpeed, 0) {
		a.defaultSpeeds[modeBili] = clampSpeed(s.BiliDefaultSpeed)
		a.speeds[modeBili] = a.defaultSpeeds[modeBili]
	}
	a.settingsSave.boostRate = normalizeBoostRate(s.BoostRate)
	a.applyRate()
	a.volumeStepPct = s.VolumeStepPercent
	a.wheelStepPct = s.WheelVolumeStepPct
	a.seekStepSec = s.SeekStepSec
	a.holdForward = onOff(s.HoldForward == holdForwardSeekID, holdSeek, holdBoost)
	a.speedStep = s.SpeedStep
	a.setKeyBindings(resolveKeys(s.KeyBindings))
	a.videoMutes.load(s.MutedVideos)
	a.hiddenDMs = s.HiddenDMs
	a.dmPrefs = s.DMNotifications
	a.dmPrefs.normalize()
	a.subtitlesOff = s.Subtitles != nil && !*s.Subtitles
	a.subTranslateOff = s.SubTranslate != nil && !*s.SubTranslate
	a.ttAutoTranslate = s.TikTokAutoTranslate == nil || *s.TikTokAutoTranslate
	a.ttAutoTransSet = true
	a.subSize = s.SubtitleSize
	a.seeThrough = min(maxSeeThrough, max(0, s.SeeThrough))
	if slices.ContainsFunc(pipShapes, func(p struct{ value, label string }) bool { return p.value == s.PipShape }) {
		a.pipShape = s.PipShape
	}
	a.closeToTray = s.CloseToTray
	a.minimizeToTray, a.trayKeepsPlaying = s.MinimizeToTray, s.TrayKeepsPlaying
	a.alwaysShowTray = s.AlwaysShowTray
	if slices.ContainsFunc(blurActions, func(b struct{ value, label string }) bool { return b.value == s.BlurAction }) {
		a.blurAction = s.BlurAction
	}
	a.biliRight = [2]biliRightAction{parseBiliRightAction(s.BiliRightClick), parseBiliRightAction(s.BiliRightDouble)}
	a.keepOverlay = s.KeepOverlays
	a.revealOnSwitch = s.RevealOnSwitch
	a.keepIdleCaption = s.KeepIdleCaption
	a.setClear(s.ClearScreen)
	a.clearDanmaku = s.ClearDanmaku
	a.setLiveChatHidden(s.LiveChatHidden)
	a.liveDanmakuOff = s.LiveDanmakuOff
	a.liveHideGifts = s.LiveHideGifts
	a.turnToastsOff = s.TurnToastsOff
	a.worksStepOff = s.WorksStepOff
	a.dramaAutoLineOff = s.DramaAutoLineOff
	a.commentFindPrefs = s.CommentFind
	a.keyHintsOff, a.keyHintTrigger = s.KeyHintsOff, parseKeyHintTrigger(s.KeyHintKey)
	a.commentsBelow, a.commentsH, a.commentsW = s.CommentsBelow, max(0, s.CommentsHeight), max(0, s.CommentsWidth)
	a.threeCol, a.threeColLeftW = s.ThreeCol, max(0, s.ThreeColLeftWidth)
	a.biliDrawerW = max(0, s.BiliDrawerWidth)
	a.dockLabels = s.DockLabels
	a.dockAwayMode = dockAwayMode(normalizeDockAwayMode(s.DockAwayMode, s.DockAway))
	a.softwareRender = s.SoftwareRender
	a.fullScreenMaximized = s.FullScreenMaximized
	right := parsePictureAction(s.RightClickAction)
	if right == pictureNone && s.RightClickFullScreen {
		right = pictureFullScreen // the switch before the choice
	}
	a.setRightClick(right)
	a.middleClick = parsePictureAction(s.MiddleClickAction)
	a.stageWheel = parseStageWheel(s.StageWheel)
	a.stageClock, a.stageClockLeft = parseStageClock(s.StageClock), s.StageClockLeft
	a.stageClockSeconds, a.stageClockDate, a.stageClockHideYear = s.StageClockSeconds, s.StageClockDate, s.StageClockHideYear
	a.stageClockTZ = parseStageClockTZ(s.StageClockTZ)
	a.comp.mode = normalizeCompanionMode(s.CompanionMode, s.Companion)
	a.comp.on = a.comp.mode == companionModeServer // started once the hub's log is open (Run)
	if validUIScale(s.UIScale) {
		a.uiScale = s.UIScale
	}
	a.windowBounds = cloneWindowBounds(s.WindowBounds)
	a.wheelZoom = s.WheelZoom
	a.incognito = s.Incognito
	a.refreshOnEnter = s.RefreshOnEnter
	a.mouseGestures = s.MouseGestures
	a.mouseSideNavigationConfigured = true
	a.mouseSideNavigation = s.MouseSideNavigation == nil || *s.MouseSideNavigation
	a.hub.SetPaused(a.incognito)
	a.wheelZoomStep, a.wheelZoomMin, a.wheelZoomMax = s.WheelZoomStep, s.WheelZoomMin, s.WheelZoomMax
	a.setUIFont(s.UIFont)
	if slices.Contains(ytQualities, s.YTQuality) {
		a.ytQuality = s.YTQuality
	}
	a.ytTheater = s.YTTheater
	if s.AISub != nil {
		a.aiSub.cfg = s.AISub.Normalized()
	} else {
		a.aiSub.cfg = aisub.Config{}
	}
	a.aiSub.configChanged()
	a.setAISubAuto(s.AISubAuto)
	a.biliGridDensity = normalizeBiliGridDensity(s.BiliGridDensity)
	a.biliDynamicGridDensity = normalizeBiliDynamicGridDensity(s.BiliDynamicGridDensity)
	a.biliWatchLayout = normalizeBiliWatchLayout(s.BiliWatchLayout)
	a.settingsSave.biliWindowMode = normalizeBiliWindowMode(s.BiliWindowMode)
	a.settingsSave.biliFocusMainOnReturn = s.BiliFocusMainOnReturn
	a.settingsSave.biliNoHoverPreview = s.BiliNoHoverPreview
	a.settingsSave.biliReplyAutoLoad = s.BiliReplyAutoLoad
	a.settingsSave.liveWindowSize = s.LiveWindowSize
	a.settingsSave.liveRoomDelays = normalizeLiveRoomDelays(s.LiveRoomDelays)
	a.settingsSave.biliWindowSize = s.BiliWindowSize
	a.sponsor.on, a.sponsor.server, a.sponsor.policy = s.BiliSponsor, s.BiliSponsorServer, loadSponsorPolicy(s.BiliSponsorPolicy)
	a.fqFontSize = clampFQFontSize(s.FQFontSize)
	a.fqCommentScalePct = normalizeFQCommentScale(s.FQCommentScale)
	a.fqLineHeightPct = clampFQLineHeightPct(s.FQLineHeight)
	a.fqPageWidth = clampFQPageWidth(s.FQPageWidth)
	a.comicWebtoonWidthPct = clampComicWebtoonWidthPct(s.ComicWebtoonWidthPct)
	a.fqPaperTheme = normalizeFQPaperTheme(s.FQPaperTheme)
	a.fqReaderFont = fqChoiceValue(fqReaderFonts, s.FQReaderFont)
	a.fqPageAnimation = fqChoiceValue(fqPageAnimations, s.FQPageAnimation)
	a.fqPageMode = normalizeFQPageMode(s.FQPageMode)
	a.fqSpineStyle = normalizeFQSpineStyle(s.FQSpineStyle)
	a.fqTapTurn = normalizeFQTapTurn(s.FQTapTurn)
	a.settingsSave.fqCommentsLayout = normalizeFQCommentsLayout(s.FQCommentsLayout)
	a.settingsSave.fqParaBubblesOff = s.FQParaBubbles != nil && !*s.FQParaBubbles
	if a.fq != nil {
		a.fq.paraBubblesOff = a.settingsSave.fqParaBubblesOff
		a.fq.paraBubblesInit = true
	}
	if s.FQCacheLimitMB != nil {
		a.fqCacheLimitMB = clampFQCacheLimitMB(*s.FQCacheLimitMB)
		a.fqCacheLimitSet = true
	} else {
		a.fqCacheLimitMB = fq.DefaultCacheLimitMB
		a.fqCacheLimitSet = false
	}
	a.fqRecordHistoryOff = s.FQRecordHistory != nil && !*s.FQRecordHistory
	a.fqSidecarURL = strings.TrimSpace(s.FQSidecarURL)
	a.fqSidecarAllowRemote = s.FQSidecarAllowRemote
	a.fqSidecarChapterPath = strings.TrimSpace(s.FQSidecarChapterPath)
	a.applyFQTTSSettings(s.FQTTS)
	a.applyTikTokRegion(s.TikTokRegion)
	if s.ProxyURL != "" {
		if err := a.applyProxySetting(s.ProxyURL); err != nil {
			a.toast = "代理设置无效：" + err.Error()
		}
	}
	a.backup.dav = loadWebDAV(webdavFile(file))
	a.backup.saved = a.backup.dav
	a.settingsSave.setUnknown(unknown)
	a.settingsSave.setLoadBlocked(loadBlocked, file)
	a.settingsSave.setPath(file)
	a.settingsFile, a.saved = file, a.current()
	if a.win != nil {
		a.syncDMWatch()
	}
	a.syncTray()
}

// current is the settings as they are now.
func (a *app) current() settings {
	hgDirect := a.hgDirect
	dm := a.danmakuStyle()
	region := a.ttRegion
	if region == "" || region == "US" {
		region = ""
	}
	var subs, subTr, dmMerge, nextSeason, fqRecHist *bool
	if a.dmMergeOff {
		f := false
		dmMerge = &f
	}
	if a.hgNextSeasonOff {
		f := false
		nextSeason = &f
	}
	if a.subtitlesOff {
		f := false
		subs = &f
	}
	if a.subTranslateOff {
		f := false
		subTr = &f
	}
	if a.fqRecordHistoryOff {
		f := false
		fqRecHist = &f
	}
	var fqCachePtr *int
	if lim := a.fqCacheLimitMBValue(); lim != fq.DefaultCacheLimitMB {
		v := lim
		fqCachePtr = &v
	}
	fqFont := a.fqFontSizeValue()
	fqLine := a.fqLineHeightPctValue()
	fqWidth := a.fqPageWidthValue()
	comicWebtoonWidth := a.comicWebtoonWidthPctValue()
	fqTheme := a.fqPaperThemeValue()
	fqMode := a.fqPageModeValue()
	fqSpineStyle := a.fqSpineStyleValue()
	fqTapTurn := a.fqTapTurnValue()
	fqCommentsLayout := a.fqCommentsLayoutValue()
	var fqParaBubbles *bool
	if a.fqParaBubblesOffValue() {
		f := false
		fqParaBubbles = &f
	}
	var aiSubCfg *aisub.Config
	if norm := a.aiSub.cfg.Normalized(); !norm.IsZero() {
		aiSubCfg = &norm
	}
	dynamicDensity := normalizeBiliDynamicGridDensity(a.biliDynamicGridDensity)
	boostRate := a.boostRateValue()
	modeOrder, hiddenModes := a.modes.names()
	dockOrder, hiddenDock := a.dyDock.names()
	biliOrder, hiddenBili := a.biliSidebar.names()
	compMode := a.comp.effectiveMode()
	playbackSpeed := a.playSpeed()
	if def := a.defaultSpeedOf(a.mode); def > 0 {
		playbackSpeed = def
	}
	var (
		browserSavedTabs   []browserSavedTab
		browserSavedGroups []browserSavedGroup
		browserSavedActive int
	)
	if a.browser.on && a.browser.restoreSession {
		browserSavedTabs, browserSavedGroups, browserSavedActive = a.browserExportSavedSession()
	}
	return settings{
		AutoNext:            a.autoNext,
		BiliAutoNext:        new(a.biliAutoNext),
		ReverseNext:         a.reverseNext,
		FollowLatest:        a.followLatest,
		SearchVideos:        a.searchVideos,
		IsolatedSearch:      maps.Clone(a.isolatedSearch),
		SearchRetentionDays: a.effectiveSearchRetentionDays(),
		SkipLive:            a.skipLive,
		LiveStay:            a.liveStay,
		SkipAds:             a.skipAds,
		DouyinFilter:        a.dyf.rules,
		QuietLikes:          a.quietLikes,
		HideDouyinHot:       a.hideDouyinHot,
		HideDouyinGuess:     a.hideGuess,
		LoudnessNorm:        a.loudnessNorm,
		Danmaku:             !a.dmOff,
		DanmakuByMode:       negated(a.dmOffBy),
		DanmakuSpeed:        dm.Speed,
		DanmakuSize:         dm.Size,
		DanmakuWeight:       dm.Weight,
		DanmakuStroke:       dm.Stroke,
		DanmakuOpacity:      dm.Opacity,
		DanmakuArea:         dm.Area,
		DanmakuMerge:        dmMerge,
		DanmakuMergeText:    a.dmMergeText,
		DanmakuOverBars:     a.dmOverBars,
		DanmakuBlock:        a.dmBlock,
		Quality:             a.quality,
		LiveQuality:         a.liveQuality,
		Volume:              a.volume,
		PlaybackSpeed:       playbackSpeed,
		SystemMediaControls: func() *bool {
			if !a.systemMediaControlsOff {
				return nil
			}
			off := false
			return &off
		}(),
		DouyinDoubleClick:     a.douyinDoubleClick,
		DoubleSpaceLike:       onOff(a.doubleSpaceLikeEnabled(), (*bool)(nil), new(false)),
		DouyinDefaultSpeed:    a.defaultSpeedOf(modeDouyin),
		BiliDefaultSpeed:      a.defaultSpeedOf(modeBili),
		BiliAudioQuality:      bili.NormalizeAudioTier(a.biliAudioQuality),
		ModeSpeeds:            a.modeSpeeds(),
		VolumeStepPercent:     a.volumeStep(),
		WheelVolumeStepPct:    a.wheelVolumeStep(),
		SeekStepSec:           seekStepOf(a.seekStepSec),
		HoldForward:           onOff(a.holdForward == holdSeek, holdForwardSeekID, ""),
		VolumeBoost:           a.volumeBoost,
		VolumeMax:             a.volumeMaxPct,
		SpeedStep:             a.playSpeedStep(),
		BoostRate:             onOff(boostRate == defaultBoostRate, 0, boostRate),
		Muted:                 a.muted,
		AutoUpdate:            a.upd.auto,
		AutoDownloadUpdate:    a.upd.autoDownload,
		Theme:                 a.orbit.theme,
		Mode:                  a.mode.String(),
		StartPage:             a.launchPage,
		ModeOrder:             modeOrder,
		HiddenModes:           hiddenModes,
		DockOrder:             dockOrder,
		HiddenDock:            hiddenDock,
		HiddenDouyinPickTabs:  slices.Clone(a.hiddenPickTabs),
		PickLayout:            string(a.pickLayout),
		PickPreview:           string(a.gridPreview),
		DyCoverPreviewOff:     a.dyPreview.off,
		DyCoverPreviewMouse:   a.dyPreview.mouseZoom,
		FeedView:              onOff(a.feedGrid(), "grid", ""),
		FeedCardRatio:         a.feedRatio,
		BiliDockOrder:         biliOrder,
		HiddenBiliDock:        hiddenBili,
		EdgeDockOff:           a.dockOff,
		HGDirect:              &hgDirect,
		HGSignerURL:           strings.TrimSpace(a.hgSignerURL),
		HGSignerToken:         strings.TrimSpace(a.hgSignerToken),
		HGNewKind:             int(a.settingsSave.hgNewKind),
		HGRankContent:         a.settingsSave.hgRankContent,
		HGOrbitSource:         int(a.settingsSave.hgOrbitSource),
		HGFeedScope:           a.hgFeedScope,
		HGFeedEpisodes:        a.hgFeedEpisodes,
		HGWheelAction:         onOff(a.hgWheelVolume, "volume", "episode"),
		HGNextSeason:          nextSeason,
		HGSourceReader:        a.hgSourceReader,
		HGDenseGrid:           a.hgDenseGrid,
		HGTrackWaterfall:      a.hgTrackWaterfallValue(),
		ExtPlayer:             a.ext.id,
		ExtPlayerPath:         a.ext.path,
		ExtPlayerArgs:         a.ext.args,
		ExtEnhance:            normalizeExtEnhance(a.ext.enhance),
		ExtLocalDefault:       a.ext.localDefault,
		DownloadDir:           customDownloadDir(),
		DownloadCover:         a.dl.saveCover,
		DownloadDanmakuSub:    a.dl.saveDanmakuSub,
		DownloadDanmakuFormat: a.dl.danmakuFormat,
		SubtitleSidebar:       a.subPanel.sidebar,
		DownloadWithSubtitles: a.subPanel.dlSubs,
		AISubAutoCache:        a.subPanel.aiCache,
		ProxyURL:              a.proxyURL,
		TikTokRegion:          region,
		TikTokAutoTranslate:   onOff(!a.ttAutoTransSet || a.ttAutoTranslate, (*bool)(nil), new(false)),
		Subtitles:             subs,
		SubTranslate:          subTr,
		SubtitleSize:          a.subSize,
		SeeThrough:            a.seeThrough,
		PipShape:              a.pipShape,
		CloseToTray:           a.closeToTray,
		MinimizeToTray:        a.minimizeToTray,
		AlwaysShowTray:        a.alwaysShowTray,
		TrayKeepsPlaying:      a.trayKeepsPlaying,
		BlurAction:            a.blurAction,
		BiliRightClick:        string(a.biliRight[0]),
		BiliRightDouble:       string(a.biliRight[1]),
		KeepOverlays:          a.keepOverlay,
		RevealOnSwitch:        a.revealOnSwitch,
		KeepIdleCaption:       a.keepIdleCaption,
		ClearScreen:           a.clear,
		ClearDanmaku:          a.clearDanmaku,
		LiveChatHidden:        a.liveChatHidden,
		LiveDanmakuOff:        a.liveDanmakuOff,
		LiveHideGifts:         a.liveHideGifts,
		TurnToastsOff:         a.turnToastsOff,
		WorksStepOff:          a.worksStepOff,
		DramaAutoLineOff:      a.dramaAutoLineOff,
		CommentFind:           a.commentFindPrefs,
		KeyHintsOff:           a.keyHintsOff,
		KeyHintKey:            keyHintTriggerIDs[a.keyHintTrigger],
		CommentsBelow:         a.commentsBelow,
		CommentsHeight:        a.commentsH,
		CommentsWidth:         a.commentsW,
		ThreeCol:              a.threeCol,
		ThreeColLeftWidth:     a.threeColLeftW,
		BiliDrawerWidth:       a.biliDrawerW,
		DockLabels:            a.dockLabels,
		DockAway:              a.dockAwayMode != dockAwayOff,
		DockAwayMode:          string(a.dockAwayMode),
		SoftwareRender:        a.softwareRender,
		FullScreenMaximized:   a.fullScreenMaximized,
		RightClickFullScreen:  a.pictureButtonAction(1) == pictureFullScreen,
		RightClickAction:      string(a.pictureButtonAction(1)),
		MiddleClickAction:     string(a.middleClick),
		StageWheel:            string(a.stageWheel),
		StageClock:            string(a.stageClock),
		StageClockLeft:        a.stageClockLeft,
		StageClockSeconds:     a.stageClockSeconds,
		StageClockDate:        a.stageClockDate,
		StageClockHideYear:    a.stageClockHideYear,
		StageClockTZ:          onOff(a.stageClockTZ == "" || a.stageClockTZ == stageClockTZDefault, "", a.stageClockTZ),
		Companion:             compMode == companionModeServer,
		CompanionMode:         onOff(compMode == companionModeOff, "", compMode),
		UIScale:               onOff(a.uiScale == 1, 0, a.uiScale),
		WindowBounds:          a.savedMainWindowBounds(),
		WheelZoom:             a.wheelZoom,
		Incognito:             a.incognito,
		RefreshOnEnter:        a.refreshOnEnter,
		RefreshSavesProgress:  a.refreshSavesProgress,
		EscapeRefresh:         a.escapeRefresh,
		DefaultVideoPanel:     normalizeDefaultVideoPanel(a.defaultVideoPanel),
		MouseGestures:         a.mouseGestures,
		MouseSideNavigation:   onOff(a.sideNavigationEnabled(), (*bool)(nil), new(false)),
		WheelZoomStep:         a.wheelZoomStep,
		WheelZoomMin:          a.wheelZoomMin,
		WheelZoomMax:          a.wheelZoomMax,
		UIFont:                strings.TrimSpace(a.uiFont),
		YTQuality:             a.ytQuality,
		YTTheater:             a.ytTheater,
		AISub:                 aiSubCfg,
		AISubAuto:             a.aiSub.autoEnable,
		Lang:                  uiLang(),
		KeyBindings:           a.keyOverrides,
		MutedVideos:           a.videoMutes.ids,
		HiddenDMs:             a.hiddenDMs,
		DMNotifications:       a.dmPrefs.withDefaults(),

		BiliGridDensity:        normalizeBiliGridDensity(a.biliGridDensity),
		BiliDynamicGridDensity: onOff(dynamicDensity == "medium", "", dynamicDensity),

		BiliWatchLayout:       normalizeBiliWatchLayout(a.biliWatchLayout),
		BiliWindowMode:        a.biliWindowModeValue(),
		BiliFocusMainOnReturn: a.settingsSave.biliFocusMainOnReturn,
		BiliNoHoverPreview:    a.settingsSave.biliNoHoverPreview,
		BiliReplyAutoLoad:     a.settingsSave.biliReplyAutoLoad,
		LiveWindowSize:        a.settingsSave.liveWindowSize,
		LiveRoomDelays:        normalizeLiveRoomDelays(a.settingsSave.liveRoomDelays),
		BiliWindowSize:        a.settingsSave.biliWindowSize,

		BiliSponsor:       a.sponsor.on,
		BiliSponsorServer: strings.TrimSpace(a.sponsor.server),
		BiliSponsorPolicy: cloneSponsorPolicy(a.sponsor.policy),

		FQFontSize:             onOff(fqFont == fqDefaultFontSize, 0, fqFont),
		FQCommentScale:         onOff(normalizeFQCommentScale(a.fqCommentScalePct) == 100, 0, normalizeFQCommentScale(a.fqCommentScalePct)),
		FQLineHeight:           onOff(fqLine == fqDefaultLineHeightPct, 0, fqLine),
		FQPageWidth:            onOff(fqWidth == fqDefaultPageWidth, 0, fqWidth),
		ComicWebtoonWidthPct:   onOff(comicWebtoonWidth == comicWebtoonWidthDefaultPct, 0, comicWebtoonWidth),
		FQPaperTheme:           onOff(fqTheme == fqDefaultPaperTheme, "", fqTheme),
		FQReaderFont:           a.fqReaderFont,
		FQPageAnimation:        a.fqPageAnimation,
		FQPageMode:             onOff(fqMode == fqDefaultPageMode, "", fqMode),
		FQSpineStyle:           onOff(fqSpineStyle == fqDefaultSpineStyle, "", fqSpineStyle),
		FQTapTurn:              onOff(fqTapTurn == fqDefaultTapTurn, "", fqTapTurn),
		FQCommentsLayout:       onOff(fqCommentsLayout == fqDefaultCommentsLayout, "", fqCommentsLayout),
		FQParaBubbles:          fqParaBubbles,
		FQCacheLimitMB:         fqCachePtr,
		FQRecordHistory:        fqRecHist,
		FQSidecarURL:           strings.TrimSpace(a.fqSidecarURL),
		FQSidecarAllowRemote:   a.fqSidecarAllowRemote,
		FQSidecarChapterPath:   strings.TrimSpace(a.fqSidecarChapterPath),
		FQTTS:                  a.exportFQTTSSettings(),
		PluginMarketURLs:       slices.Clone(a.pluginMarketURLs),
		PluginAutoUpdate:       a.pluginAutoUpdate,
		PluginInputPrefs:       normalizePluginInputPrefs(a.pluginInputPrefs),
		PluginThemes:           normalizePluginThemes(a.pluginThemes),
		BrowserMode:            a.browser.on,
		BrowserTabLayout:       onOff(a.browserLayout() == browserTabsTop, "", string(a.browserLayout())),
		BrowserTabOpenPosition: onOff(a.browserTabOpenPosition() == browserTabsAfterActive, "", string(a.browserTabOpenPosition())),
		BrowserWheelSwitchKey:  string(a.browser.wheelKey),
		BrowserWheelReverse:    a.browser.wheelReverse,
		BrowserSideCollapsed:   a.browser.sideCollapsed,
		BrowserRestoreSession:  onOff(a.browser.restoreSession, (*bool)(nil), new(false)),
		BrowserAutoPip:         a.browser.autoPip,
		BrowserSleepMinutes:    normalizeBrowserSleepMinutes(a.browser.sleepMinutes),
		BrowserDirectPreview:   a.browser.dyDirectPreview,
		BrowserSavedTabs:       browserSavedTabs,
		BrowserSavedGroups:     browserSavedGroups,
		BrowserSavedActive:     browserSavedActive,
	}
}

type settingsWriter struct {
	mu          sync.Mutex
	writeMu     sync.Mutex
	pending     *settings
	unknown     map[string]json.RawMessage
	path        string
	baseDir     string
	writtenPath string
	timer       *time.Timer
	timerGen    uint64
	loadBlocked bool
	blockedPath string

	// Reader comment preferences held per-app before ensureFQ initializes a.fq.
	fqCommentsLayout string
	fqParaBubblesOff bool

	// Hongguo preferences available before ensureHG initializes a.hg.
	hgNewKind        hgNewKindFilter
	hgRankContent    string
	hgOrbitSource    hgOrbitSource
	hgTrackWaterfall bool

	// Hold-forward temporary playback speed persisted across restarts (#518).
	boostRate float64

	// Bilibili video window mode persisted across restarts (#541).
	biliWindowMode        string
	biliFocusMainOnReturn bool
	biliNoHoverPreview    bool
	biliReplyAutoLoad     bool
	liveWindowSize        [2]int
	liveRoomDelays        map[string]int
	biliWindowSize        [2]int
}

func existingAncestorDir(dir string) string {
	for cur := filepath.Clean(dir); cur != ""; {
		if info, err := os.Stat(cur); err == nil && info.IsDir() {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func (w *settingsWriter) setPathLocked(path string) {
	if w.path == path && w.baseDir != "" {
		return
	}
	w.path = path
	if path == "" {
		w.baseDir = ""
		return
	}
	w.baseDir = existingAncestorDir(filepath.Dir(path))
}

func (w *settingsWriter) setPath(path string) {
	w.mu.Lock()
	w.setPathLocked(path)
	w.mu.Unlock()
}

func (w *settingsWriter) cancel() {
	w.mu.Lock()
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.timerGen++
	w.pending = nil
	w.mu.Unlock()
}

func (w *settingsWriter) setUnknown(fields map[string]json.RawMessage) {
	w.mu.Lock()
	w.unknown = cloneRawJSONMap(fields)
	w.mu.Unlock()
}

func (w *settingsWriter) setLoadBlocked(blocked bool, path string) {
	w.mu.Lock()
	w.loadBlocked = blocked && path != ""
	if w.loadBlocked {
		w.blockedPath = path
		if w.timer != nil {
			w.timer.Stop()
			w.timer = nil
		}
		w.pending = nil
	} else {
		w.blockedPath = ""
	}
	w.mu.Unlock()
}

// saveSettings queues the latest changed settings at the end of a frame.
func (a *app) saveSettings() {
	if a.settingsFile == "" {
		return
	}
	w := &a.settingsSave
	w.mu.Lock()
	blocked := w.loadBlocked && w.blockedPath == a.settingsFile
	w.mu.Unlock()
	if blocked {
		return
	}
	s := a.current()
	if s.equal(a.saved) {
		w.mu.Lock()
		w.setPathLocked(a.settingsFile)
		needsPathSync := w.writtenPath != "" && w.writtenPath != a.settingsFile && w.pending == nil
		w.mu.Unlock()
		if !needsPathSync {
			return
		}
	}
	s.DanmakuBlock = slices.Clone(s.DanmakuBlock)
	s.KeyBindings = maps.Clone(s.KeyBindings)
	s.MutedVideos = slices.Clone(s.MutedVideos)
	s.LiveRoomDelays = maps.Clone(s.LiveRoomDelays)
	s.BrowserSavedTabs = slices.Clone(s.BrowserSavedTabs)
	s.BrowserSavedGroups = slices.Clone(s.BrowserSavedGroups)
	a.saved = s
	w.mu.Lock()
	defer w.mu.Unlock()
	w.setPathLocked(a.settingsFile)
	w.pending = &s
	if w.timer == nil {
		win := a.win
		w.timerGen++
		gen := w.timerGen
		w.timer = time.AfterFunc(settingsSaveDelay, func() {
			if err := w.write("", gen); err != nil && win != nil {
				win.Update(func() { a.toast = "设置没存上：" + err.Error() })
			}
		})
	}
}

func (a *app) flushSettings() error {
	a.saveSettings()
	return a.settingsSave.write(a.settingsFile, 0)
}

func (w *settingsWriter) write(path string, timerGen uint64) error {
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	w.mu.Lock()
	if path == "" {
		path = w.path
	}
	if w.loadBlocked && w.blockedPath == path {
		w.pending = nil
		if w.timer != nil {
			w.timer.Stop()
			w.timer = nil
		}
		w.timerGen++
		w.mu.Unlock()
		return nil
	}
	if timerGen != 0 && (w.timer == nil || w.timerGen != timerGen) || w.pending == nil || path == "" {
		w.mu.Unlock()
		return nil
	}
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.timerGen++
	s := w.pending
	unknown := cloneRawJSONMap(w.unknown)
	baseDir := w.baseDir
	w.pending = nil
	w.mu.Unlock()

	if timerGen != 0 && baseDir != "" {
		if _, err := os.Stat(baseDir); errors.Is(err, os.ErrNotExist) {
			return nil
		}
	}

	err := writeSettingsWithUnknown(path, s, unknown)
	w.mu.Lock()
	if err != nil {
		if w.pending == nil {
			w.pending = s
		}
	} else {
		w.writtenPath = path
	}
	w.mu.Unlock()
	return err
}

func writeSettings(path string, s *settings) error {
	return writeSettingsWithUnknown(path, s, nil)
}

func writeSettingsWithUnknown(path string, s *settings, extra map[string]json.RawMessage) error {
	known := knownSettingsJSONKeys()
	var unknown map[string]json.RawMessage
	addUnknown := func(src map[string]json.RawMessage) {
		for k, v := range src {
			if _, ok := known[k]; ok {
				continue
			}
			if unknown == nil {
				unknown = make(map[string]json.RawMessage, len(src))
			}
			unknown[k] = slices.Clone(v)
		}
	}
	addUnknown(extra)
	var prevValid []byte
	if existing, err := readFileWithRetry(path); err == nil {
		addUnknown(extractUnknownSettingsFields(existing))
		if isValidSettingsJSONObject(existing) {
			prevValid = existing
		}
	}

	var (
		b   []byte
		err error
	)
	if len(unknown) == 0 {
		b, err = json.MarshalIndent(s, "", "  ")
	} else {
		rawKnown, mErr := json.Marshal(s)
		if mErr != nil {
			return mErr
		}
		merged := make(map[string]json.RawMessage, len(unknown)+32)
		if uErr := json.Unmarshal(rawKnown, &merged); uErr != nil {
			return uErr
		}
		for k, v := range unknown {
			merged[k] = v
		}
		b, err = json.MarshalIndent(merged, "", "  ")
	}
	if err != nil {
		return err
	}
	bakPath := settingsBackupPath(path)
	if len(prevValid) > 0 {
		if curBak, bErr := os.ReadFile(bakPath); bErr != nil || !bytes.Equal(curBak, prevValid) {
			if err := writeFileAtomicSynced(bakPath, prevValid, 0o644); err != nil {
				log.Printf("settings: backup %s failed: %v", bakPath, err)
			}
		}
	}
	if err := writeFileAtomicSynced(path, b, 0o644); err != nil {
		return err
	}
	if len(prevValid) == 0 {
		if curBak, bErr := os.ReadFile(bakPath); bErr != nil || !isValidSettingsJSONObject(curBak) {
			if err := writeFileAtomicSynced(bakPath, b, 0o644); err != nil {
				log.Printf("settings: initial backup %s failed: %v", bakPath, err)
			}
		}
	}
	return nil
}

// liveQualityChoices are 聚合直播's default quality choices in settings.
var liveQualityChoices = []string{"智能", "原画", "蓝光", "超清", "高清"}

// settingsPage is a page of the settings, which the dialog's side lists.
type settingsPage int

const (
	settingsModes settingsPage = iota
	settingsChannels
	settingsPlugins
	settingsWatch
	settingsLook
	settingsNetwork
	settingsKeys
	settingsAbout
)

var settingsPageNames = [...]string{
	settingsModes:    "各模式专属",
	settingsChannels: "频道与账号",
	settingsPlugins:  "插件市场",
	settingsWatch:    "播放与弹幕",
	settingsLook:     "外观与窗口",
	settingsNetwork:  "网络与互联",
	settingsKeys:     "快捷键",
	settingsAbout:    "备份与关于",
}

var settingsNavSections = []struct {
	title string
	pages []settingsPage
}{
	{"模式与频道", []settingsPage{settingsModes, settingsChannels, settingsPlugins}},
	{"全局体验", []settingsPage{settingsWatch, settingsLook, settingsNetwork, settingsKeys, settingsAbout}},
}

var settingsModeGroupLabels = [modeGroupCount]string{
	modeGroupShort:   "短视频",
	modeGroupHongguo: "红果",
	modeGroupVideo:   "视频社区",
	modeGroupVOD:     "影视剧集",
	modeGroupLive:    "聚合直播",
	modeGroupRead:    "阅读听书",
	modeGroupPlugin:  "插件",
}

var settingsKeyScopes = []struct {
	id, label string
}{
	{"all", "全部"},
	{"window", "全局与切模式"},
	{"player", "通用播放"},
	{"short", "抖音 · TikTok"},
	{"hongguo", "红果短剧"},
	{"bili", "哔哩哔哩"},
	{"fanqie", "番茄阅读"},
}

// keyNote is what 快捷键 says under action id: what a key taken system wide
// does, or why it could not be taken.
func (a *app) keyNote(id keyActionID) string {
	switch id {
	case actBoss:
		return onOff(a.bossErr != "", a.bossErr, "暂停并藏起窗口，再按一次回来；在别的程序里也能按")
	case actStealth:
		return onOff(a.stealth.keyErr != "", a.stealth.keyErr, stealthKeyNote)
	case actGlobalPlay:
		return onOff(a.globalPlayErr != "", a.globalPlayErr, globalPlayKeyNote)
	case actGlobalMute:
		return onOff(a.globalMuteErr != "", a.globalMuteErr, globalMuteKeyNote)
	case actAppMute:
		return appMuteKeyNote
	case actBrowserNextTab, actBrowserPrevTab:
		return "右侧面板显示标签时，与右侧面板切换标签页相同的键归面板"
	case actModeGroup1, actModeGroup2, actModeGroup3, actModeGroup4, actModeGroup5, actModeGroup6:
		return "同组再按切换子频道"
	case actWindowPin, actSeeThroughDown, actSeeThroughUp:
		return "浏览器标签页模式下优先响应标签页快捷键"
	}
	return ""
}

func keyGroupScope(title string) string {
	switch title {
	case "窗口", "浏览器标签页", "快速打开分区 / 模式":
		return "window"
	case "静音":
		return "player"
	case "播放":
		return "player"
	case "抖音 / TikTok", "本地视频":
		return "short"
	case "红果短剧":
		return "hongguo"
	case "哔哩哔哩":
		return "bili"
	case "番茄小说阅读":
		return "fanqie"
	default:
		return "other"
	}
}

var (
	iconSettingsWatch    = strokeIcon(`<polygon points="6 3 20 12 6 21 6 3"/>`)
	iconSettingsLook     = strokeIcon(`<rect x="3" y="4" width="18" height="14" rx="2"/><path d="M8 21h8"/><path d="M12 18v3"/>`)
	iconSettingsChannels = strokeIcon(`<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>`)
	iconSettingsPlugins  = strokeIcon(`<path d="M12 2v4M12 18v4M4.93 4.93l2.83 2.83M16.24 16.24l2.83 2.83M2 12h4M18 12h4M4.93 19.07l2.83-2.83M16.24 7.76l2.83-2.83"/><circle cx="12" cy="12" r="3.5"/>`)
	iconSettingsNetwork  = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M3.6 9h16.8M3.6 15h16.8M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>`)
	iconSettingsKeys     = strokeIcon(`<rect x="2" y="5" width="20" height="14" rx="2"/><path d="M6 9h.01M10 9h.01M14 9h.01M18 9h.01M6 13h.01M18 13h.01M9 15h6"/>`)
	iconChevronUp        = strokeIcon(`<path d="m18 15-6-6-6 6"/>`)
)

var settingsPageIcons = [...]*ui.SVG{
	settingsModes:    iconSettingsChannels,
	settingsChannels: iconSettingsChannels,
	settingsPlugins:  iconSettingsPlugins,
	settingsWatch:    iconSettingsWatch,
	settingsLook:     iconSettingsLook,
	settingsNetwork:  iconSettingsNetwork,
	settingsKeys:     iconSettingsKeys,
	settingsAbout:    iconSettings,
}

// openSettings opens the settings on page p and clears any active search query.
func (a *app) openSettings(p settingsPage) {
	a.settingsOpen, a.settingsWasOpen, a.settingsPage = true, true, p
	a.settingsQuery = ""
}

// openModeSettings opens 各模式专属 pre-selected to m's mode group.
func (a *app) openModeSettings(m appMode) {
	a.settingsModeGroup = modeGroupOf(m)
	a.openSettings(settingsModes)
}

// openAISubSettings opens 播放与弹幕 with the AI 实时字幕接口 panel expanded.
func (a *app) openAISubSettings() {
	a.settingsAISubOpen = true
	a.openSettings(settingsWatch)
}

// openTVEngineSettings opens 各模式专属 → 影视剧集 with MyTV's TMDB & Android engine panel expanded.
func (a *app) openTVEngineSettings() {
	a.settingsTVAdvOpen = true
	a.openModeSettings(modeTVBox)
}

// settingsDialog is the settings overlay: 7 pages under 2 quiet nav sections
// with a global search box on the left, a single-row 6-group bar inside
// 各模式专属 (zero secondary sub-tabs), and grouped cards on the right.
func (a *app) settingsDialog(c *ui.Context) {
	if a.settingsOpen && !a.settingsWasOpen {
		a.settingsPage = settingsModes
		a.settingsModeGroup = modeGroupOf(a.mode)
		a.settingsQuery = ""
	}
	// The signer's fields apply as they lose focus, the page or the dialog
	// closing with them.
	urlFocused, tokFocused := c.Focused(a.hgSignerURLBox), c.Focused(a.hgSignerTokenBox)
	if (a.hgSignerURLFocused && !urlFocused || a.hgSignerTokenFocused && !tokFocused) && a.hg != nil && a.hgConfig() != a.hg.cfg {
		a.reconfigureHG()
	}
	a.hgSignerURLFocused, a.hgSignerTokenFocused = urlFocused, tokFocused
	panelW, panelH, topPad := dialogSafeSize(c, 820, 600, 32, 48)
	navW := min(float32(204), max(float32(136), panelW*0.30))
	searching := strings.TrimSpace(a.settingsQuery) != ""
	ui.DialogBase(c.Key("settings"), &a.settingsOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		if topPad > 0 {
			back.Padding(topPad, 0, 16, 0)
		}
		panel.Width(panelW).Height(panelH).Radius(14).Clip().Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl("设置"))
		// Window theme leaves Background transparent for the native video hole;
		// restore an opaque background inside the dialog so ui.Select popups do
		// not render transparent over the rows behind them.
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).Grow(1).Background(ui.Transparent).Children(func() {
			if a.upd.changelogOpen {
				a.changelogSettingsView(c)
				return
			}
			ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c.Key("settings-nav")).Width(navW).Padding(16, 12, 12, 12).Gap(4).
					Background(onOff(pal.dark, pal.raised, pal.bg)).Role(ui.RoleTabList).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Padding(0, 6, 8, 8).Gap(6).Children(func() {
						ui.Text(c, tl("设置")).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1).Shrink(1).MinWidth(0).SingleLine()
						curBadge := ui.ButtonBase(c.Key("settings-nav-cur-mode")).Row().Height(22).PaddingX(7).Gap(4).Radius(6).
							AlignItems(ui.Center).FocusRing(false).Background(pal.press).Label(tl("当前模式"))
						curBadge.Children(func() {
							if bmp := a.modeLogo(a.mode); bmp != nil {
								ui.Image(c, bmp).Size(13, 13).Radius(3)
							}
							ui.Text(c, tl(a.modeAboutOf(a.mode).short)).FontSize(11).FontWeight(500).TextColor(pal.text).SingleLine()
						})
						if curBadge.Clicked() {
							a.openModeSettings(a.mode)
						}
					})
					ui.Row(c.Key("settings-search-wrap")).Height(30).PaddingX(9).Gap(5).Radius(8).Margin(0, 2, 6, 2).AlignItems(ui.Center).
						Background(pal.searchTint).Border(1, onOff(c.Focused(a.settingsSearchBox), pal.focusBorder, pal.searchBorder)).Children(func() {
						ui.Icon(c, iconSearch).Size(13, 13).TextColor(pal.muted)
						ui.TextInputBase(c.Key("settings-search"), &a.settingsQuery).Bind(&a.settingsSearchBox).Grow(1).MinWidth(0).
							Placeholder(tl("搜索设置项…")).FontSize(12).Label(tl("搜索设置项"))
						if a.settingsQuery != "" {
							if iconButton(c.Key("settings-search-clear"), iconClose, 11, pal.muted, "清空搜索").Clicked() {
								a.settingsQuery = ""
							}
						}
					})
					for secIdx, sec := range settingsNavSections {
						topMargin := float32(8)
						if secIdx == 0 {
							topMargin = 2
						}
						ui.Text(c, tl(sec.title)).FontSize(11).FontWeight(600).TextColor(pal.faint).Padding(topMargin, 10, 3, 10).SingleLine()
						for _, p := range sec.pages {
							name := settingsPageNames[p]
							on := !searching && p == a.settingsPage
							b := ui.ButtonBase(c.Key("settings-nav-"+name)).Role(ui.RoleTab).AccessSelected(on).Label(tl(name)).
								Row().Height(35).Padding(0, 10, 0, 0).Gap(9).Radius(8).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false)
							switch {
							case on:
								b.Background(pal.press)
							case b.Hovered() || b.FocusVisible():
								b.Background(pal.hover)
							}
							b.Children(func() {
								ui.Box(c).Width(3).Height(17).Radius(2).Background(onOff(on, pal.accent, ui.Transparent))
								if p == settingsModes {
									if bmp := a.modeLogo(a.mode); bmp != nil {
										ui.Image(c, bmp).Size(15, 15).Radius(3)
									} else {
										ui.Icon(c, settingsPageIcons[p]).Size(15, 15).TextColor(onOff(on, pal.strong, pal.muted))
									}
								} else {
									ui.Icon(c, settingsPageIcons[p]).Size(15, 15).TextColor(onOff(on, pal.strong, pal.muted))
								}
								ui.Text(c, tl(name)).FontSize(13).FontWeight(onOff(on, 600, 500)).TextColor(onOff(on, pal.strong, pal.muted)).Grow(1).Shrink(1).MinWidth(0).SingleLine()
								if p == settingsPlugins && a.pluginUpdateCount() > 0 {
									ui.Box(c.Key("settings-nav-plg-dot")).Size(6, 6).Radius(3).Background(pal.accent)
								}
							})
							if b.Clicked() {
								a.settingsQuery = ""
								a.settingsPage = p
								if p != settingsKeys {
									a.keyRec = nil
								}
							}
						}
					}
					ui.Spacer(c)
					ui.Box(c).Height(1).Margin(6, 4, 6, 4).Background(pal.hairline)
					verTag := "开发版"
					if v := mygo.App.Version(); v != "" {
						verTag = "v" + v
					}
					vb := ui.ButtonBase(c.Key("settings-nav-version")).Row().Height(30).PaddingX(10).Gap(6).Radius(7).
						AlignItems(ui.Center).FocusRing(false).Label(tl("关于与更新"))
					if vb.Hovered() || vb.FocusVisible() {
						vb.Background(pal.hover)
					}
					vb.Children(func() {
						ui.Text(c, "MyDouyin").FontSize(12).TextColor(pal.muted).Grow(1)
						if a.upd.found != nil || a.upd.ready {
							ui.Box(c).Size(6, 6).Radius(3).Background(pal.accent)
						}
						ui.Text(c, tl(verTag)).FontSize(12).TextColor(pal.muted).SingleLine()
					})
					if vb.Clicked() {
						a.settingsQuery = ""
						a.settingsPage = settingsAbout
						a.keyRec = nil
					}
				})
				ui.Box(c).Width(1).Background(pal.hairline)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Row(c).Height(54).AlignItems(ui.Center).Padding(0, 18, 0, 24).Gap(8).Children(func() {
						headerTitle := settingsPageNames[a.settingsPage]
						if searching {
							headerTitle = "搜索结果"
						}
						ui.Text(c, tl(headerTitle)).FontSize(15).FontWeight(700).TextColor(pal.strong).Grow(1).Shrink(1).MinWidth(0).SingleLine()
						if !searching && a.settingsPage != settingsModes {
							jb := ui.ButtonBase(c.Key("settings-jump-mode")).Row().Height(28).PaddingX(10).Gap(6).Radius(8).
								AlignItems(ui.Center).FocusRing(false).Border(1, pal.hairline).Label(tl("当前模式设置"))
							jb.Background(onOff(jb.Hovered() || jb.FocusVisible(), pal.press, pal.hover))
							jb.Children(func() {
								if bmp := a.modeLogo(a.mode); bmp != nil {
									ui.Image(c, bmp).Size(15, 15).Radius(3)
								}
								ui.Text(c, tl(a.modeAboutOf(a.mode).short+" 设置")).FontSize(12).FontWeight(500).TextColor(pal.text).SingleLine()
							})
							if jb.Clicked() {
								a.openModeSettings(a.mode)
							}
						}
						if !searching && a.settingsPage == settingsPlugins {
							refLbl := onOff(a.pluginMarketLoading, "刷新中…", "刷新市场")
							if ui.Button(c.Key("plg-mkt-refresh"), tl(refLbl)).Disabled(a.pluginMarketLoading).Clicked() {
								a.refreshPluginMarket(true)
							}
						}
						if !searching && a.settingsPage == settingsKeys {
							rst := ui.Button(c.Key("keys-reset"), tl("恢复默认"))
							if a.keyOverrides == nil {
								rst.Disabled(true)
							} else if rst.Clicked() {
								a.resetKeys()
							}
						}
						if iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭设置").Clicked() {
							a.settingsOpen = false
						}
					})
					ui.Box(c).Height(1).Background(pal.hairline)
					if !searching && a.settingsPage == settingsModes {
						// Strict single-row 6-group capsule bar (zero secondary sub-tabs below).
						ui.Row(c.Key("settings-mode-groups")).Padding(10, 20, 10, 20).Gap(6).AlignItems(ui.Center).Children(func() {
							for i := range modeGroupCount {
								def := modeGroupDefs[i]
								gModes := a.groupModes(def.id)
								if len(gModes) == 0 { // 插件 with none installed
									continue
								}
								on := def.id == a.settingsModeGroup
								label := settingsModeGroupLabels[def.id]
								b := ui.ButtonBase(c.Key("settings-mode-grp-" + def.id.String())).Role(ui.RoleTab).AccessSelected(on).
									Label(tl(label)).Row().Grow(1).Shrink(1).MinWidth(0).Height(34).PaddingX(6).Gap(4).Radius(9).
									AlignItems(ui.Center).Justify(ui.Center).FocusRing(false)
								switch {
								case on:
									b.Background(pal.accent.Alpha(0.14)).Border(1, pal.accent.Alpha(0.45))
								case b.Hovered() || b.FocusVisible():
									b.Background(pal.press).Border(1, pal.hairline)
								default:
									b.Background(pal.hover).Border(1, pal.hairline)
								}
								logoMode := gModes[0]
								if slices.Contains(gModes, a.mode) {
									logoMode = a.mode
								}
								b.Children(func() {
									if bmp := a.modeLogo(logoMode); bmp != nil {
										ui.Image(c, bmp).Size(14, 14).Radius(3)
									}
									ui.Text(c, tl(label)).FontSize(11.5).FontWeight(onOff(on, 600, 500)).
										TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
								})
								if b.Clicked() {
									a.settingsModeGroup = def.id
								}
							}
						})
						ui.Box(c).Height(1).Background(pal.hairline)
					}
					scrollKey := fmt.Sprint("settings-page", a.settingsPage)
					if searching {
						scrollKey = "settings-search-results"
					} else if a.settingsPage == settingsModes {
						scrollKey = "settings-mode-" + a.settingsModeGroup.String()
					}
					ui.Scroll(c.Key(scrollKey)).Grow(1).Padding(12, 24, 24, 24).Children(func() {
						a.settingsBody(c)
					})
				})
			})
		})
	})
	if a.settingsWasOpen && !a.settingsOpen {
		a.upd.changelogOpen = false
		a.keyRec = nil
		a.hgSignerURLFocused, a.hgSignerTokenFocused = false, false
		if a.hg != nil && a.hgConfig() != a.hg.cfg {
			a.reconfigureHG()
		}
		if err := a.saveWebDAV(); err != nil {
			a.toast = err.Error()
		}
	}
	a.settingsWasOpen = a.settingsOpen
}

type settingsItemKind uint8

const (
	settingsItemRow settingsItemKind = iota
	settingsItemDisclosure
)

type settingsCollectedItem struct {
	kind    settingsItemKind
	key     string
	label   string
	note    string
	pill    string
	pillOK  bool
	open    *bool
	control func()
	body    func()
}

// settingsUI renders settings cards directly in normal mode, or collects and
// filters matching rows/disclosures across pages in global search mode.
type settingsUI struct {
	c          *ui.Context
	query      string // lowercased trimmed search query; "" for normal mode
	breadcrumb string // active section prefix in search mode
	rows       int
	groupIdx   int
	searchHits int
	collecting bool
	pending    []settingsCollectedItem
}

func (s *settingsUI) searching() bool { return s.query != "" }

func settingsTextMatches(q string, parts ...string) bool {
	if q == "" {
		return true
	}
	for _, p := range parts {
		if p == "" {
			continue
		}
		if strings.Contains(strings.ToLower(p), q) || strings.Contains(strings.ToLower(english(p)), q) {
			return true
		}
	}
	return false
}

func (s *settingsUI) renderRow(label, note string, control func()) {
	if s.rows > 0 {
		ui.Box(s.c).Height(1).Margin(0, 16, 0, 16).Background(pal.hairline)
	}
	s.rows++
	ui.Row(s.c).Gap(16).AlignItems(ui.Center).MinHeight(52).Padding(11, 16, 11, 16).Children(func() {
		ui.Column(s.c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(s.c, tl(label)).FontSize(13.5).FontWeight(500).TextColor(pal.text)
			if note != "" {
				ui.Text(s.c, tl(note)).FontSize(12).TextColor(pal.muted)
			}
		})
		if control != nil {
			control()
		}
	})
}

func (s *settingsUI) renderDisclosure(key, title, note, pill string, pillOK bool, open *bool, body func()) {
	if s.rows > 0 {
		ui.Box(s.c).Height(1).Margin(0, 16, 0, 16).Background(pal.hairline)
	}
	s.rows++
	hdr := ui.ButtonBase(s.c.Key(key+"-toggle")).Row().Gap(12).AlignItems(ui.Center).
		MinHeight(50).Padding(10, 16, 10, 16).FocusRing(false).Label(tl(title))
	if hdr.Hovered() || hdr.FocusVisible() {
		hdr.Background(pal.hover)
	}
	hdr.Children(func() {
		ui.Column(s.c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(s.c, tl(title)).FontSize(13.5).FontWeight(500).TextColor(pal.text)
			if note != "" {
				ui.Text(s.c, tl(note)).FontSize(12).TextColor(pal.muted)
			}
		})
		if pill != "" {
			bg := onOff(pillOK, tvOKColor.Alpha(0.14), pal.press)
			fg := onOff(pillOK, tvOKColor, pal.muted)
			ui.Row(s.c).Height(22).PaddingX(8).Radius(6).AlignItems(ui.Center).Background(bg).Children(func() {
				ui.Text(s.c, tl(pill)).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
			})
		}
		ui.Icon(s.c, onOff(*open, iconChevronDown, iconNext)).Size(14, 14).TextColor(pal.muted)
	})
	if hdr.Clicked() {
		*open = !*open
	}
	if *open {
		ui.Box(s.c).Height(1).Background(pal.hairline)
		ui.Column(s.c.Key(key + "-body")).Background(onOff(pal.dark, ui.RGBA(0, 0, 0, 0.16), ui.RGBA(17, 20, 30, 0.025))).Children(func() {
			saved := s.rows
			s.rows = 0
			body()
			s.rows = saved
		})
	}
}

func (s *settingsUI) group(title string, body func()) {
	if !s.searching() {
		if title != "" {
			top := float32(18)
			if s.groupIdx == 0 {
				top = 4
			}
			ui.Text(s.c, tl(title)).FontSize(12).FontWeight(600).TextColor(pal.muted).Margin(top, 4, 8, 4)
		} else if s.groupIdx > 0 {
			ui.Box(s.c).Height(14)
		}
		s.groupIdx++
		ui.Column(s.c).Radius(12).Background(pal.hover).Border(1, pal.hairline).Clip().Children(func() {
			s.rows = 0
			body()
		})
		return
	}

	s.collecting = true
	s.pending = nil
	body()
	items := s.pending
	s.pending = nil
	s.collecting = false

	groupMatches := settingsTextMatches(s.query, s.breadcrumb, title)
	var matched []settingsCollectedItem
	for _, it := range items {
		if groupMatches || settingsTextMatches(s.query, it.label, it.note) {
			matched = append(matched, it)
		}
	}
	if len(matched) == 0 {
		return
	}
	s.searchHits += len(matched)
	heading := s.breadcrumb
	if title != "" && !strings.Contains(heading, title) {
		if heading != "" {
			heading = heading + " · " + title
		} else {
			heading = title
		}
	}
	top := float32(18)
	if s.groupIdx == 0 {
		top = 4
	}
	ui.Text(s.c, tl(heading)).FontSize(12).FontWeight(600).TextColor(pal.muted).Margin(top, 4, 8, 4)
	s.groupIdx++
	ui.Column(s.c).Radius(12).Background(pal.hover).Border(1, pal.hairline).Clip().Children(func() {
		s.rows = 0
		for _, it := range matched {
			switch it.kind {
			case settingsItemRow:
				s.renderRow(it.label, it.note, it.control)
			case settingsItemDisclosure:
				s.renderDisclosure(it.key, it.label, it.note, it.pill, it.pillOK, it.open, it.body)
			}
		}
	})
}

func (s *settingsUI) row(label, note string, control func()) {
	if s.collecting {
		s.pending = append(s.pending, settingsCollectedItem{
			kind:    settingsItemRow,
			label:   label,
			note:    note,
			control: control,
		})
		return
	}
	s.renderRow(label, note, control)
}

func (s *settingsUI) disclosure(key, title, note, pill string, pillOK bool, open *bool, body func()) {
	if s.collecting {
		s.pending = append(s.pending, settingsCollectedItem{
			kind:   settingsItemDisclosure,
			key:    key,
			label:  title,
			note:   note,
			pill:   pill,
			pillOK: pillOK,
			open:   open,
			body:   body,
		})
		return
	}
	s.renderDisclosure(key, title, note, pill, pillOK, open, body)
}

func (s *settingsUI) seg(key, label, cur string, opts []string, onPick func(string)) {
	segmented(s.c, key, label, cur, opts, onPick)
}

// pictureActionSeg chooses a pictureAction: 无, 切换全屏 or 切换网页全屏.
// fullScreenName, if given, names the 切换全屏 button.
func (s *settingsUI) pictureActionSeg(key, label, fullScreenName string, cur pictureAction, onPick func(pictureAction)) {
	opts := make([]string, 0, len(pictureActions))
	for _, p := range pictureActions {
		opts = append(opts, p.label)
	}
	names := map[string]string{pictureActionLabel(pictureFullScreen): fullScreenName}
	segmentedNamed(s.c, key, label, pictureActionLabel(cur), opts, names, func(v string) {
		for _, p := range pictureActions {
			if p.label == v {
				onPick(p.action)
			}
		}
	})
}

func segmented(c *ui.Context, key, label, cur string, opts []string, onPick func(string)) {
	segmentedNamed(c, key, label, cur, opts, nil, onPick)
}

// segmentedNamed is segmented whose names[opt], where given, names opt's
// button in place of opt.
func segmentedNamed(c *ui.Context, key, label, cur string, opts []string, names map[string]string, onPick func(string)) {
	ui.Row(c.Key(key)).Padding(3).Gap(2).Radius(9).AlignItems(ui.Center).
		Background(onOff(pal.dark, ui.RGBA(0, 0, 0, 0.28), ui.RGBA(17, 20, 30, 0.06))).
		Border(1, pal.hairline).Label(tl(label)).Children(func() {
		for _, opt := range opts {
			on := opt == cur
			b := ui.ButtonBase(c.Key(key + ":" + opt)).Height(26).PaddingX(10).Radius(6).Center().FocusRing(false).
				AccessSelected(on).Label(tl(cmp.Or(names[opt], opt)))
			switch {
			case on:
				b.Background(onOff(pal.dark, ui.Hex("#2c2e38"), ui.Hex("#ffffff")))
			case b.Hovered() || b.FocusVisible():
				b.Background(pal.hover)
			}
			b.Children(func() {
				ui.Text(c, tl(opt)).FontSize(12).FontWeight(onOff(on, 600, 500)).
					TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
			})
			if b.Clicked() && !on {
				onPick(opt)
			}
		}
	})
}

func (a *app) settingsHGField(c *ui.Context, key string, box *ui.Handle, text *string, placeholder, label string) {
	ui.Row(c.Key(key+"-wrap")).Width(220).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
		Background(pal.searchTint).Border(1, onOff(c.Focused(*box), pal.focusBorder, pal.searchBorder)).Children(func() {
		in := ui.TextInputBase(c.Key(key), text).Bind(box).Grow(1).Placeholder(tl(placeholder)).FontSize(12.5).Label(tl(label))
		if in.Submitted() {
			a.reconfigureHG()
			a.toast = "已应用红果签名配置"
		}
	})
}

// settingsBody renders the chosen settings page (or cross-page search results).
func (a *app) settingsBody(c *ui.Context) {
	q := strings.ToLower(strings.TrimSpace(a.settingsQuery))
	s := &settingsUI{c: c, query: q}
	if q != "" {
		a.settingsSearchResults(s)
		return
	}
	switch a.settingsPage {
	case settingsModes:
		a.settingsModeGroupBody(s, a.settingsModeGroup)
	case settingsChannels:
		a.settingsChannelsBody(s, true)
	case settingsPlugins:
		a.settingsPluginsBody(s)
	case settingsWatch:
		a.settingsWatchBody(s)
	case settingsLook:
		a.settingsLookBody(s)
	case settingsNetwork:
		a.settingsNetworkBody(s)
	case settingsKeys:
		a.settingsKeysBody(s)
	case settingsAbout:
		a.settingsAboutBody(s)
	}
}

func (a *app) settingsSearchResults(s *settingsUI) {
	// Search across all 6 mode groups (all 10 mode cards).
	for i := range modeGroupCount {
		a.settingsModeGroupBody(s, modeGroupID(i))
	}
	// Search across all global pages (skipping duplicated account overview in channels).
	s.breadcrumb = "频道与账号"
	a.settingsChannelsBody(s, false)
	s.breadcrumb = "插件市场"
	a.settingsPluginsBody(s)
	s.breadcrumb = "播放与弹幕"
	a.settingsWatchBody(s)
	s.breadcrumb = "外观与窗口"
	a.settingsLookBody(s)
	s.breadcrumb = "网络与互联"
	a.settingsNetworkBody(s)
	s.breadcrumb = "备份与关于"
	a.settingsAboutBody(s)
	if s.searchHits == 0 {
		ui.Text(s.c, tl("没有匹配的设置项")).FontSize(13).TextColor(pal.muted).Padding(24, 0, 24, 0)
	}
}

func (a *app) isModeCollapsed(m appMode) bool {
	if m.isPlugin() {
		return a.settingsCollapsedPlugins != nil && a.settingsCollapsedPlugins[a.resolvePluginID(m)]
	}
	if int(m) >= 0 && int(m) < len(a.settingsCollapsedMode) {
		return a.settingsCollapsedMode[m]
	}
	return false
}

func (a *app) toggleModeCollapsed(m appMode) bool {
	if m.isPlugin() {
		if a.settingsCollapsedPlugins == nil {
			a.settingsCollapsedPlugins = map[string]bool{}
		}
		id := a.resolvePluginID(m)
		a.settingsCollapsedPlugins[id] = !a.settingsCollapsedPlugins[id]
		return a.settingsCollapsedPlugins[id]
	}
	if int(m) >= 0 && int(m) < len(a.settingsCollapsedMode) {
		a.settingsCollapsedMode[m] = !a.settingsCollapsedMode[m]
		return a.settingsCollapsedMode[m]
	}
	return false
}

func (a *app) settingsModeHeader(s *settingsUI, m appMode, title string, isCurrent, collapsible bool) bool {
	collapsed := collapsible && a.isModeCollapsed(m)
	top := float32(18)
	if s.groupIdx == 0 {
		top = 4
	}
	hdrRow := func() {
		if bmp := a.modeLogo(m); bmp != nil {
			ui.Image(s.c, bmp).Size(15, 15).Radius(3)
		}
		ui.Text(s.c, tl(title)).FontSize(12.5).FontWeight(600).TextColor(onOff(isCurrent, pal.strong, pal.muted)).Grow(1).Shrink(1).MinWidth(0).SingleLine()
		if isCurrent {
			ui.Row(s.c).Height(20).PaddingX(7).Radius(5).AlignItems(ui.Center).Background(pal.accent.Alpha(0.14)).Children(func() {
				ui.Text(s.c, tl("当前正在使用")).FontSize(11).FontWeight(600).TextColor(pal.accent).SingleLine()
			})
		} else if collapsible {
			ui.Row(s.c).Gap(3).AlignItems(ui.Center).Children(func() {
				ui.Text(s.c, tl(onOff(collapsed, "展开", "收起"))).FontSize(11.5).TextColor(pal.muted).SingleLine()
				ui.Icon(s.c, onOff(collapsed, iconNext, iconChevronDown)).Size(12, 12).TextColor(pal.muted)
			})
		}
	}
	if collapsible {
		btn := ui.ButtonBase(s.c.Key("settings-mode-collapse-"+m.String())).Row().Gap(7).AlignItems(ui.Center).
			Margin(top, 2, 8, 2).Padding(4, 6, 4, 4).Radius(7).FocusRing(false).Label(tl(title))
		if btn.Hovered() || btn.FocusVisible() {
			btn.Background(pal.hover)
		}
		btn.Children(hdrRow)
		if btn.Clicked() {
			collapsed = a.toggleModeCollapsed(m)
		}
	} else {
		ui.Row(s.c).Gap(7).AlignItems(ui.Center).Margin(top, 4, 8, 4).Children(hdrRow)
	}
	return collapsed
}

func (a *app) settingsModeCard(s *settingsUI, m appMode, title string, isCurrent, collapsible bool, body func()) {
	if s.searching() {
		s.breadcrumb = "各模式专属 · " + a.modeAboutOf(m).short
		s.group(title, body)
		return
	}
	if a.settingsModeHeader(s, m, title, isCurrent, collapsible) {
		s.groupIdx++
		return
	}
	s.groupIdx++
	ui.Column(s.c).Radius(12).Background(pal.hover).Border(1, pal.hairline).Clip().Children(func() {
		s.rows = 0
		body()
	})
}

func (a *app) settingsModeGroupBody(s *settingsUI, gid modeGroupID) {
	modes := slices.Clone(a.groupModes(gid))
	// Place currently active mode FIRST in multi-mode groups.
	if len(modes) > 1 {
		if idx := slices.Index(modes, a.mode); idx > 0 {
			modes[0], modes[idx] = modes[idx], modes[0]
		}
	}
	isDual := len(modes) > 1
	for _, m := range modes {
		isCurrent := m == a.mode
		collapsible := isDual && !isCurrent
		a.settingsModeSection(s, m, isCurrent, collapsible)
	}
}

func (a *app) settingsModeSection(s *settingsUI, m appMode, isCurrent, collapsible bool) {
	c := s.c
	switch m {
	case modeDouyin:
		a.settingsModeCard(s, modeDouyin, "抖音（MyDouyin）", isCurrent, collapsible, func() {
			a.douyinAccountRow(c, s.row)
			s.disclosure("pick-tabs", "精选分类管理", "选择精选页顶部显示的分类，至少保留一个", "", false, &a.settingsPickTabsOpen, func() {
				for _, tab := range dy.Tabs {
					s.row(tab.Name, "", func() {
						shown := !slices.Contains(a.hiddenPickTabs, tab.ID)
						last := shown && len(a.hiddenPickTabs) == len(dy.Tabs)-1
						if ui.Switch(c.Key(fmt.Sprintf("pick-tab-%d", tab.ID)), &shown).Label(tl("显示 " + tab.Name)).Disabled(last).Changed() {
							if shown {
								a.setHiddenPickTabs(slices.DeleteFunc(slices.Clone(a.hiddenPickTabs), func(id int) bool { return id == tab.ID }))
							} else {
								a.setHiddenPickTabs(append(a.hiddenPickTabs, tab.ID))
							}
						}
					})
				}
				if len(a.hiddenPickTabs) > 0 {
					s.row("显示全部精选分类", "", func() {
						if ui.Button(c.Key("pick-tabs-reset"), tl("恢复默认")).Clicked() {
							a.setHiddenPickTabs(nil)
						}
					})
				}
			})
			a.dmNotificationRows(s)
			s.row("点赞不计入通知红点", "通知铃铛的未读数只算评论、回复与关注，下次启动生效", func() {
				ui.Switch(c.Key("quietLikes"), &a.quietLikes).Label(tl("点赞不计入通知红点开关"))
			})
			s.row("抖音启动页", "进入抖音时优先打开的页面，下次启动生效", func() {
				labels, cur := make([]string, len(launchPages)), ""
				for i, l := range launchPages {
					labels[i] = l.label
					if l.value == a.launchPage {
						cur = l.label
					}
				}
				s.seg("startPage", "抖音启动页选择", cur, labels, func(v string) {
					a.launchPage = launchPages[slices.Index(labels, v)].value
				})
			})
			a.defaultSpeedRow(s, modeDouyin, "douyinDefaultSpeed", "抖音全局倍速选择", "每条视频起播时的默认倍速，临时调速仅对当前视频生效，直播保持原速")
			s.row("跳过直播间", "推荐与关注流自动跳过直播，直播页不受影响", func() {
				on := a.skipLive
				if ui.Switch(c.Key("skipLive"), &on).Label(tl("跳过直播开关")).Changed() {
					a.setSkipLive(on)
				}
			})
			s.row("连播刷到直播间", "未跳过直播间时，推荐与关注流开启连播刷到直播间后怎么做", func() {
				s.seg("liveStay", "连播刷到直播间选择", liveStayLabels[a.liveStay], []string{liveStayLabels[false], liveStayLabels[true]}, func(v string) {
					a.liveStay = v == liveStayLabels[true]
				})
			})
			s.row("跳过广告带货", "推荐流自动跳过广告与带货推广", func() {
				on := a.skipAds
				if ui.Switch(c.Key("skipAds"), &on).Label(tl("跳过广告带货开关")).Changed() {
					a.setSkipAds(on)
				}
			})
			a.dyFilterSettings(s)
			a.commentFindSettings(s)
			qualityRow := func(key, title, label, cur string, choices []string, set func(string)) {
				s.row(title, "所选档位不可用时优先选择较低档位，播放栏显示实际档位", func() {
					if cur == "" {
						cur = "智能"
					}
					if trSelect(c.Key(key), &cur, choices).Width(140).Label(tl(label)).Changed() {
						set(cur)
					}
				})
			}
			qualityRow("douyinQuality", "视频清晰度", "视频清晰度选择", a.quality, qualityChoices, a.setQuality)
			qualityRow("douyinLiveQuality", "直播清晰度", "直播清晰度选择", a.liveQuality, dyLiveQualityChoices, a.setLiveQuality)
			s.row("双击视频画面", "仅影响鼠标左键，双击空格仍为点赞", func() {
				labels := []string{doubleLike: "点赞", doubleFullscreen: "全屏", doublePlayPause: "播放/暂停", doubleNone: "无"}
				s.seg("douyinDoubleClick", "双击视频画面", labels[a.douyinDoubleClick], labels, func(v string) {
					a.douyinDoubleClick = dyDoubleClick(slices.Index(labels, v))
				})
			})
			s.row("关注默认排序", "打开关注页时默认使用的视频排序方式", func() {
				cur := onOff(a.followLatest, "最新发布", "综合排序")
				s.seg("followLatest", "关注默认排序选择", cur, []string{"综合排序", "最新发布"}, func(v string) {
					a.followLatest = v == "最新发布"
				})
			})
			s.row("搜索默认范围", "在抖音搜索时默认展示综合结果或仅视频", func() {
				cur := onOff(a.searchVideos, "视频", "综合")
				s.seg("searchVideos", "搜索默认范围选择", cur, []string{"综合", "视频"}, func(v string) {
					a.searchVideos = v == "视频"
				})
			})
			s.row("隐藏抖音热搜", "搜索框下与引力场不再展示热搜榜，输入时的联想词照常", func() {
				on := a.hideDouyinHot
				if ui.Switch(c.Key("hideDouyinHot"), &on).Label(tl("隐藏抖音热搜开关")).Changed() {
					a.setHideDouyinHot(on)
				}
			})
			s.row("隐藏抖音猜你想搜", "搜索框下不再展示按你的观看与搜索推荐的搜索词，也不再请求；与「隐藏抖音热搜」互不影响", func() {
				on := a.hideGuess
				if ui.Switch(c.Key("hideDouyinGuess"), &on).Label(tl("隐藏抖音猜你想搜开关")).Changed() {
					a.setHideDouyinGuess(on)
				}
			})
			a.gridLayoutRows(s)
			for _, dir := range a.lv.store.Folders {
				s.row(dir, "本地视频目录", func() {
					if ui.Button(c.Key("local-remove:"+dir), tl("移除")).Clicked() {
						a.removeLocalFolder(dir)
					}
				})
			}
			s.row("本地视频文件夹", "抖音左侧栏「本地」读取的视频目录（含子文件夹）", func() {
				if ui.Button(c.Key("local-settings-add"), tl("选择…")).Disabled(a.lv.picking).Clicked() {
					a.pickLocalFolders()
				}
			})
		})
		if s.searching() || !(collapsible && a.isModeCollapsed(modeDouyin)) {
			if s.searching() {
				s.breadcrumb = "各模式专属 · 抖音"
			}
			a.dyDockSettings(c, s)
		}

	case modeTikTok:
		a.settingsModeCard(s, modeTikTok, "TikTok（MyTikTok）", isCurrent, collapsible, func() {
			a.tiktokAccountRow(c, s.row)
			curRegion, ok := normalizeTikTokRegion(a.ttRegion)
			if !ok {
				curRegion = "US"
			}
			isCustomRegion := !isPresetTikTokRegion(curRegion)
			regionChoice := tiktokRegionOptionFor(curRegion)
			if a.ttRegionCustomOpen {
				regionChoice = tiktokRegionCustomChoice
			}
			s.row("TikTok 区域", "告诉 TikTok 你偏好的地区和语言", func() {
				if tiktokRegionSelect(c.Key("ttRegion"), &regionChoice).Width(176).Label(tl("TikTok 区域选择")).Changed() {
					if regionChoice == tiktokRegionCustomChoice {
						a.ttRegionCustomOpen = true
						if strings.TrimSpace(a.ttRegionDraft) == "" {
							a.ttRegionDraft = curRegion
						}
					} else if code, ok := tiktokRegionCodeFromOption(regionChoice); ok {
						a.ttRegionCustomOpen = false
						a.ttRegionDraft = ""
						a.applyTikTokRegion(code)
						if a.isTikTok() && a.ttFeed != nil {
							a.refresh(a.ttFeed)
						}
					}
				}
			})
			if a.ttRegionCustomOpen || isCustomRegion {
				if strings.TrimSpace(a.ttRegionDraft) == "" && isCustomRegion {
					a.ttRegionDraft = curRegion
				}
				applyCustomRegion := func() {
					code, valid := normalizeTikTokRegion(a.ttRegionDraft)
					if !valid {
						a.toast = "请输入两位英文字母国家/地区代码（如 NL、SE、NZ）"
						return
					}
					a.ttRegionDraft = code
					a.ttRegionCustomOpen = !isPresetTikTokRegion(code)
					a.applyTikTokRegion(code)
					if a.isTikTok() && a.ttFeed != nil {
						a.refresh(a.ttFeed)
					}
					a.toast = fmt.Sprintf("TikTok 区域已切换为 %s", code)
				}
				s.row("自定义地区码", "输入两位 ISO 国家/地区代码（如 NL、SE、NZ），不区分大小写", func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						in := ui.TextInput(c.Key("ttRegionCustom"), &a.ttRegionDraft).Width(96).
							Placeholder(tl("例如 NL")).Label(tl("自定义地区码输入框"))
						if in.Submitted() {
							applyCustomRegion()
						}
						if ui.Button(c.Key("ttRegionApply"), tl("应用")).Clicked() {
							applyCustomRegion()
						}
					})
				})
			}
			subOn := !a.subtitlesOff
			s.row("显示外语字幕", "TikTok 与 YouTube 自动加载多语言字幕", func() {
				if ui.Switch(c.Key("tt-subtitles"), &subOn).Label(tl("显示字幕开关")).Changed() {
					a.subtitlesOff = !subOn
				}
			})
			trOn := !a.subTranslateOff
			s.row("外语字幕自动译为中文", "外语字幕自动翻译为中文显示", func() {
				if ui.Switch(c.Key("tt-subTranslate"), &trOn).Label(tl("字幕自动译为中文开关")).Changed() {
					a.subTranslateOff = !trOn
				}
			})
			autoTr := a.ttAutoTranslate
			s.row("标题与评论自动翻译", "在 TikTok 视频标题栏与评论区直接显示外语内容的译文，无需逐条点击翻译", func() {
				if ui.Switch(c.Key("tt-autoTranslate"), &autoTr).Label(tl("TikTok 标题与评论自动翻译开关")).Changed() {
					a.setTTAutoTranslate(autoTr)
				}
			})
			proxyNote := "自动（系统代理）"
			if strings.TrimSpace(a.proxyURL) != "" {
				proxyNote = a.proxyURL
			}
			s.row("海外网络代理", proxyNote, func() {
				if ui.Button(c.Key("tt-jump-network"), tl("前往网络设置")).Clicked() {
					a.openSettings(settingsNetwork)
				}
			})
		})

	case modeHongguo:
		a.settingsModeCard(s, modeHongguo, "红果短剧 · 播放与浏览", isCurrent, false, func() {
			a.hgAccountSettingsRow(c, s.row)
			s.row("播放页鼠标滚轮", "按住 Alt 滚动可临时切换操作", func() {
				cur := onOff(a.hgWheelVolume, "音量调节", "上下集切换")
				s.seg("hgWheelAction", "播放页鼠标滚轮", cur, []string{"上下集切换", "音量调节"}, func(v string) {
					a.hgWheelVolume = v == "音量调节"
				})
			})
			nextSeason := !a.hgNextSeasonOff
			s.row("自动连播下一季", "多季短剧播完末集后自动续播下一季第 1 集", func() {
				if ui.Switch(c.Key("hgNextSeason"), &nextSeason).Label(tl("自动连播下一季开关")).Changed() {
					a.hgNextSeasonOff = !nextSeason
				}
			})
			s.row("紧凑海报网格", "发现与分类页同屏展示更多短剧封面卡片", func() {
				ui.Switch(c.Key("hgDenseGrid"), &a.hgDenseGrid).Label(tl("紧凑海报网格开关"))
			})
		})
		if s.searching() {
			s.breadcrumb = "各模式专属 · 红果"
		}
		s.group("红果网络与签名", func() {
			s.row("红果绕过系统代理", "浏览和播放红果短剧时不使用系统代理", func() {
				if ui.Switch(c.Key("hgDirect"), &a.hgDirect).Label(tl("红果直连开关")).Changed() {
					a.reconfigureHG()
				}
			})
			s.row("红果匿名设备", "短剧加载失败时，可尝试重置匿名设备标识", func() {
				b := ui.Button(c.Key("hg-reset-device"), tl(onOff(a.hgResetBusy, "重置中…", "重置")))
				if a.hgResetBusy {
					b.Disabled(true)
				} else if b.Clicked() {
					a.resetHGDevice()
				}
			})
			s.row("红果签名服务地址", "留空使用内置签名", func() {
				a.settingsHGField(c, "hgSignerURL", &a.hgSignerURLBox, &a.hgSignerURL, "https://...", "红果签名服务地址")
			})
			s.row("红果签名 Token", "可选", func() {
				a.settingsHGField(c, "hgSignerToken", &a.hgSignerTokenBox, &a.hgSignerToken, "Token", "红果签名服务 Token")
			})
		})

	case modeBili:
		a.settingsModeCard(s, modeBili, "哔哩哔哩（MyBili）", isCurrent, collapsible, func() {
			a.biliAccountRow(c, s.row)
			s.row("窗口模式", "多窗口模式下，点击 B 站视频会独立弹出播放窗口，可同时观看多个视频", func() {
				cur := onOff(a.biliMultiWindow(), "多窗口", "单窗口")
				s.seg("biliWindowMode", "窗口模式选择", cur, []string{"单窗口", "多窗口"}, func(v string) {
					a.setBiliWindowMode(onOff(v == "多窗口", biliWindowModeMulti, biliWindowModeSingle))
				})
			})
			if a.biliMultiWindow() {
				s.row("自动聚焦播放窗口", "多窗口模式下，切回 B 站时聚焦最近活跃的播放窗口，关闭后聚焦主窗口", func() {
					cur := onOff(a.settingsSave.biliFocusMainOnReturn, "关", "开")
					s.seg("biliFocusPlayerOnReturn", "自动聚焦播放窗口", cur, []string{"关", "开"}, func(v string) {
						a.settingsSave.biliFocusMainOnReturn = v == "关"
					})
				})
			}
			a.defaultSpeedRow(s, modeBili, "biliDefaultSpeed", "B 站全局倍速选择", "每条视频、分 P 与剧集起播时的默认倍速，临时调速仅对当前视频生效，直播保持原速")
			s.row("默认最高音质", "不支持杜比解码的设备可选「无损」或「192K」，也可在每个视频播放栏单独切换音质", func() {
				labels := []string{"最高（含杜比）", "无损", "192K", "132K", "64K"}
				tiers := []string{bili.AudioTierHighest, bili.AudioTierFLAC, bili.AudioTier192K, bili.AudioTier132K, bili.AudioTier64K}
				cur := labels[slices.Index(tiers, bili.NormalizeAudioTier(a.biliAudioQuality))]
				s.seg("biliAudioQuality", "默认最高音质", cur, labels, func(v string) {
					a.biliAudioQuality = tiers[slices.Index(labels, v)]
				})
			})
			s.row("观看页布局", "经典宽屏把简介与三连放视频下方，沉浸布局视频全高展示", func() {
				cur := onOff(a.biliImmersiveWatch(), "沉浸", "经典宽屏")
				s.seg("biliWatchLayout", "观看页布局选择", cur, []string{"经典宽屏", "沉浸"}, func(v string) {
					a.biliWatchLayout = onOff(v == "沉浸", "immersive", "")
				})
			})
			density := func(scope, key, label string) {
				labels := make([]string, len(biliGridSpecs))
				cur := ""
				norm := normalizeBiliGridDensity(a.biliDensity(scope))
				for i, spec := range biliGridSpecs {
					labels[i] = spec.label
					if spec.key == norm {
						cur = spec.label
					}
				}
				s.seg(key, label, cur, labels, func(v string) {
					a.setBiliDensity(scope, biliGridSpecs[slices.Index(labels, v)].key)
				})
			}
			s.row("首页卡片密度", "控制 B 站首页与热门页每行视频卡片列数", func() {
				density("home", "biliGridDensity", "首页卡片密度选择")
			})
			s.row("动态卡片密度", "控制 B 站关注动态页每行卡片列数（默认 4 列）", func() {
				density("dynamic", "biliDynamicGridDensity", "动态卡片密度选择")
			})
			a.biliCDNSection(s)
			s.row("视频卡片悬停预览", "鼠标停在封面上时静音播放视频片段", func() {
				on := !a.settingsSave.biliNoHoverPreview
				if ui.Switch(c.Key("biliHoverPreview"), &on).Label(tl("视频卡片悬停预览开关")).Changed() {
					a.settingsSave.biliNoHoverPreview = !on
					if !on && a.bili != nil {
						a.bili.stopPreview()
					}
				}
			})
			s.row("楼中楼回复自动加载", "展开评论的回复后滚到底自动加载下一页；关闭时点「加载更多回复」一次加载一页，一级评论不受影响", func() {
				on := a.settingsSave.biliReplyAutoLoad
				if ui.Switch(c.Key("biliReplyAutoLoad"), &on).Label(tl("楼中楼回复自动加载开关")).Changed() {
					a.settingsSave.biliReplyAutoLoad = on
				}
			})
			for i, what := range [2]struct{ key, title, note string }{
				{"biliRightClick", "B 站画面右键单击", "在 B 站视频画面上按一下鼠标右键"},
				{"biliRightDouble", "B 站画面右键双击", "设了双击时，单击会稍等片刻确认不是双击"},
			} {
				s.row(what.title, what.note, func() {
					labels, cur := make([]string, len(biliRightActions)), ""
					for j, r := range biliRightActions {
						labels[j] = r.label
						if r.value == a.biliRight[i] {
							cur = r.label
						}
					}
					s.seg(what.key, what.title, cur, labels, func(v string) {
						a.biliRight[i] = biliRightActions[slices.Index(labels, v)].value
					})
				})
			}
			sponsorPill := onOff(a.sponsor.ready(), "已开启", "未开启")
			s.disclosure("sponsor", "B 站空降助手", "按社区标注跳过广告、片头片尾，兼容 SponsorBlock 协议", sponsorPill, a.sponsor.ready(), &a.settingsSponsorOpen, func() {
				a.sponsorRows(c, s.row, s.seg)
			})
		})

		if s.searching() || !(collapsible && a.isModeCollapsed(modeBili)) {
			a.biliLayout().settings(c, s, "bili-dock", "B 站侧栏", "恢复 B 站侧栏的默认顺序并显示所有入口", nil, a.leaveHiddenBiliPage)
		}

	case modeYouTube:
		a.settingsModeCard(s, modeYouTube, "YouTube（MyYouTube）", isCurrent, collapsible, func() {
			a.ytAccountRow(c, s.row)
			s.row("YouTube 默认画质", "视频没有所选画质时，自动选用最接近的较低画质", func() {
				labels := make([]string, len(ytQualities))
				label := ""
				for i, h := range ytQualities {
					labels[i] = yt.QualityLabel(h, 0)
					if h == a.ytQuality {
						label = labels[i]
					}
				}
				if trSelect(c.Key("ytQuality"), &label, labels).Width(116).Label(tl("YouTube 固定画质")).Changed() {
					a.ytSetQuality(ytQualities[slices.Index(labels, label)])
				}
			})
			s.row("YouTube 默认剧场模式", "打开视频自动铺满窗口并收起侧栏", func() {
				ui.Switch(c.Key("ytTheater"), &a.ytTheater).Label(tl("默认剧场模式开关"))
			})
			a.ytBlockedRow(c, s.row)
			s.row("YouTube 空降助手", "按 SponsorBlock 社区标注跳过赞助、片头片尾，各类别的处理与 B 站空降助手共用", func() {
				prefs := readYTPrefs(a.ytDir()) // before YouTube has opened
				if a.yt != nil {
					prefs = a.yt.prefs
				}
				if ui.Switch(c.Key("yt-sponsor"), &prefs.Sponsor).Label(tl("YouTube 空降助手开关")).Changed() {
					a.ensureYT()
					a.ytSetPrefs(prefs)
				}
			})
			subOn := !a.subtitlesOff
			s.row("显示外语字幕", "TikTok 与 YouTube 自动加载多语言字幕", func() {
				if ui.Switch(c.Key("yt-subtitles"), &subOn).Label(tl("YouTube 显示字幕开关")).Changed() {
					a.subtitlesOff = !subOn
				}
			})
			trOn := !a.subTranslateOff
			s.row("外语字幕自动译为中文", "外语字幕自动翻译为中文显示", func() {
				if ui.Switch(c.Key("yt-subTranslate"), &trOn).Label(tl("YouTube 字幕译中开关")).Changed() {
					a.subTranslateOff = !trOn
				}
			})
		})

	case modeRenren:
		a.settingsModeCard(s, modeRenren, "人人视频（MyRenren）", isCurrent, collapsible, func() {
			a.rrAccountRow(c, s.row)
		})

	case modeTVBox:
		a.settingsModeCard(s, modeTVBox, "MyTV 影视（TVBox 订阅与网盘）", isCurrent, collapsible, func() {
			a.tvChannelRows(c, s.row)
			s.disclosure("tv-adv", "MyTV 高级 · TMDB 与安卓源引擎", "TMDB 密钥与本地安卓源引擎（T3 / Jar）", "", false, &a.settingsTVAdvOpen, func() {
				if a.tv == nil && a.mode != modeTVBox {
					s.row("MyTV 尚未启动", "切换到 MyTV 后可配置 TMDB 密钥与安卓源引擎", func() {
						if ui.Button(c.Key("tv-adv-enter"), tl("进入 MyTV")).Clicked() {
							a.switchMode(modeTVBox)
							a.openTVEngineSettings()
						}
					})
					return
				}
				a.tvAdvancedSettings(c, &s.rows)
			})
		})

	case modeLive:
		a.settingsModeCard(s, modeLive, "聚合直播（MyLive）", isCurrent, false, func() {
			s.row("五平台直播状态", a.liveAccountsSummary(), func() {
				if ui.Button(c.Key("live-manage-auth"), tl("管理直播登录")).Clicked() {
					a.settingsOpen = false
					a.switchMode(modeLive)
					a.liveOpenAuthDialog("")
				}
			})
			s.row("直播默认清晰度", "打开直播间时默认优先选择的清晰度档位", func() {
				cur := a.liveQuality
				if cur == "" || !slices.Contains(liveQualityChoices, cur) {
					cur = "智能"
				}
				s.seg("liveQuality", "直播默认清晰度选择", cur, liveQualityChoices, func(v string) {
					a.setLiveQuality(onOff(v == "智能", "", v))
				})
			})
		})

	case modeFanqie:
		if s.searching() {
			s.breadcrumb = "各模式专属 · 番茄"
			a.fqSettingsSection(c, s.group, s.row, s.seg, s.disclosure)
			return
		}
		if a.settingsModeHeader(s, modeFanqie, "番茄小说（MyFanqie）", isCurrent, collapsible) {
			s.groupIdx++
			return
		}
		s.groupIdx++
		a.fqSettingsSection(c, func(title string, body func()) {
			if title != "" && title != "番茄小说" {
				ui.Text(c, tl(title)).FontSize(12).FontWeight(600).TextColor(pal.muted).Margin(14, 4, 8, 4)
			}
			ui.Column(c).Radius(12).Background(pal.hover).Border(1, pal.hairline).Clip().Children(func() {
				s.rows = 0
				body()
			})
		}, s.row, s.seg, s.disclosure)

	case modeXimalaya:
		a.settingsModeCard(s, modeXimalaya, "喜马拉雅（MyXimalaya）", isCurrent, collapsible, func() {
			a.xmAccountRow(c, s.row)
			s.row("跨模式底部迷你播放器", "切到番茄小说或其他模式时有声书在底栏继续后台播放，其他模式播放视频时自动暂停", nil)
		})

	default:
		if m.isPlugin() {
			pm, ok := a.lookupPluginManifest(a.resolvePluginID(m))
			if !ok {
				return
			}
			cardTitle := fmt.Sprintf("%s（%s）", pluginDisplayLabel(pm), pluginDisplayTitle(pm))
			a.settingsModeCard(s, m, cardTitle, isCurrent, collapsible, func() {
				a.pluginAccountRow(c, pm, s.row)
				a.pluginThemeSettingRow(s, pm.ID)
				if pm.HasCapability(plugin.CapReader) {
					s.row("书架与阅读", "首页同步书架，点书直接阅读；字号和行距在阅读页顶部调整", nil)
				} else if pm.ID == "dongpian" || pm.HasCapability(plugin.CapAISearch) {
					s.row("AI 智能找片与多线路解析", "支持自然语言剧情搜索、竖屏短剧直播与官方 1080P/4K + 直连备份线路切换", nil)
				} else {
					s.row("影视插件与多线路播放", "浏览片单、按分类筛选和选集播放，观看记录保存在本机", nil)
				}
			})
		}
	}
}

func (a *app) settingsChannelsBody(s *settingsUI, includeAccounts bool) {
	c := s.c
	a.modeSettings(c, s.group, s.row, s.seg)
	s.group("观看记录", func() {
		s.row("无痕模式（停止并隐藏观看记录）", "开启后不再记录观看进度，观看记录与继续观看暂时隐藏；已有记录不会删除，关闭后恢复显示", func() {
			if ui.Switch(c.Key("incognito"), &a.incognito).Label(tl("无痕模式开关")).Changed() {
				a.applyIncognito()
			}
		})
	})
	s.group("搜索历史", func() {
		a.settingsSearchRetentionRows(s)
		s.disclosure("isolated-search", "独立搜索历史", "开启后只显示本模式的搜索记录，也不向其他模式共享", "", false, &a.hubUI.isolationOpen, func() {
			for _, src := range a.allHubSources() {
				label := a.hubSourceLabel(src)
				s.row(label, "", func() {
					on := a.isolatedSearch[src]
					if ui.Switch(c.Key("isolated-search:"+string(src)), &on).Label(tl(fmt.Sprintf("%s 独立搜索历史", label))).Changed() {
						a.toggleSearchIsolation(src)
					}
				})
			}
		})
	})
	if includeAccounts {
		s.group("平台账号总览", func() {
			a.allAccountsRows(c, s.row)
		})
	}
}

func (a *app) settingsWatchBody(s *settingsUI) {
	c := s.c
	s.group("通用播放", func() {
		s.row("进入时刷新新内容", "开启后每次切到抖音、TikTok 或红果短剧都刷新推荐，从新内容开始播放；关闭则接着上次看到的位置", func() {
			ui.Switch(c.Key("refreshOnEnter"), &a.refreshOnEnter).Label(tl("进入时刷新新内容开关"))
		})
		s.row("刷新时保存之前浏览进度", "刷新前保存当前列表和位置，按后退侧键可恢复，最多保留最近 5 次", func() {
			if ui.Switch(c.Key("refreshSavesProgress"), &a.refreshSavesProgress).Label(tl("刷新时保存之前浏览进度开关")).Changed() && !a.refreshSavesProgress {
				a.clearRefreshHistories()
			}
		})
		s.row("播完自动连播", "抖音、TikTok 等短视频与 B 站分 P、合集、播放列表各自开关", func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("抖音")).FontSize(13).TextColor(pal.muted)
				ui.Switch(c.Key("autoNext"), &a.autoNext).Label(tl("连播开关"))
				ui.Text(c, tl("B 站")).FontSize(13).TextColor(pal.muted)
				ui.Switch(c.Key("biliAutoNext"), &a.biliAutoNext).Label(tl("B 站连播开关"))
			})
		})
		s.row("影视剧集自动换线路", "动片等影视插件、人人视频与 MyTV 点播：当前线路解析失败、播放出错，或播放 5 秒仍无画面时，自动按顺序换到下一条线路，每条只试一次；暂停时不计时，手动选线路或选集后重新开始。关闭后线路不通时停在原线路，由你手动切换", func() {
			on := a.dramaAutoLine()
			if ui.Switch(c.Key("dramaAutoLine"), &on).Label(tl("影视剧集自动换线路开关")).Changed() {
				a.dramaAutoLineOff = !on
			}
		})
		s.row("音量均衡", "自动平衡不同视频和直播间的响度差异", func() {
			on := a.loudnessNorm
			if ui.Switch(c.Key("loudnessNorm"), &on).Label(tl("音量均衡开关")).Changed() {
				a.setLoudnessNorm(on)
			}
		})
		s.row("音量步进", "每次按音量快捷键增减的百分比，不影响滚轮", func() {
			step := float64(a.volumeStep())
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if ui.Slider(c.Key("volumeStep"), &step, 1, maxVolumeStep).Step(1).Width(150).Label(tl("音量快捷键步进")).Changed() {
					a.volumeStepPct = int(step)
				}
				ui.Text(c, fmt.Sprintf("%d%%", a.volumeStep())).FontSize(13).TextColor(pal.muted).Width(36)
			})
		})
		s.row("滚轮音量步进", "鼠标滚轮在喇叭、音量弹窗和播放画面上每格增减的百分比", func() {
			step := float64(a.wheelVolumeStep())
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if ui.Slider(c.Key("wheelVolumeStep"), &step, 1, maxVolumeStep).Step(1).Width(150).Label(tl("鼠标滚轮音量步进")).Changed() {
					a.wheelStepPct = int(step)
				}
				ui.Text(c, fmt.Sprintf("%d%%", a.wheelVolumeStep())).FontSize(13).TextColor(pal.muted).Width(36)
			})
		})
		s.row("调速步进", "按 [ / ] 快捷键增减倍速的幅度", func() {
			labels := make([]string, len(speedSteps))
			for i, step := range speedSteps {
				labels[i] = fmt.Sprintf("%gx", step)
			}
			cur := fmt.Sprintf("%gx", a.playSpeedStep())
			s.seg("speedStep", "调速步进选择", cur, labels, func(v string) {
				a.speedStep = speedSteps[slices.Index(labels, v)]
			})
		})
		s.row("快进 / 快退步进", "每次按快进、快退快捷键跳转的秒数，按住快退时每步同样秒数", func() {
			step := float64(seekStepOf(a.seekStepSec))
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if ui.Slider(c.Key("seekStep"), &step, 1, maxSeekStep).Step(1).Width(150).Label(tl("快进快退快捷键步进")).Changed() {
					a.seekStepSec = int(step)
				}
				ui.Text(c, tl(fmt.Sprintf("%d 秒", seekStepOf(a.seekStepSec)))).FontSize(13).TextColor(pal.muted).Width(44)
			})
		})
		s.row("长按前进倍速", "按住 → 时的临时倍速", func() {
			labels := make([]string, len(boostRates))
			for i, r := range boostRates {
				labels[i] = fmt.Sprintf("%gx", r)
			}
			cur := fmt.Sprintf("%gx", a.boostRateValue())
			s.seg("boostRate", "长按前进倍速选择", cur, labels, func(v string) {
				if idx := slices.Index(labels, v); idx >= 0 {
					a.setBoostRate(boostRates[idx])
				}
			})
		})
		s.row("长按前进键行为", "按住 → 时临时倍速播放，或像按住 ← 一样按快进步进连续快进；「按住临时倍速播放」快捷键始终可用", func() {
			s.seg("holdForward", "长按前进键行为选择", holdForwardLabels[a.holdForward], holdForwardLabels[:], func(v string) {
				if i := slices.Index(holdForwardLabels[:], v); i >= 0 {
					a.holdForward = holdForward(i)
				}
			})
		})
		a.extPlayerRow(c, s.row)
		s.disclosure("ext-adv", "外部播放器高级选项（4K 超分 / 插帧）", "本地视频与 MyTV 默认外部打开、mpv 超分 / 画面增强 / 60·90·120 补帧与启动参数", "", false, &a.settingsExtAdvOpen, func() {
			a.extPlayerAdvRows(c, s.row, s.seg)
		})
		s.row("超 100% 音量增益", "所有播放器的音量可调到上限，超出 100% 的部分经软限幅防爆音；部分音源受系统播放器限制仍为 100%", func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if a.volumeBoost {
					labels := make([]string, len(volumeMaxSteps))
					for i, pct := range volumeMaxSteps {
						labels[i] = fmt.Sprintf("%d%%", pct)
					}
					cur := fmt.Sprintf("%d%%", normalizeVolumeMax(a.volumeMaxPct))
					s.seg("volumeMax", "音量上限选择", cur, labels, func(v string) {
						a.setVolumeBoost(true, volumeMaxSteps[slices.Index(labels, v)])
					})
				}
				on := a.volumeBoost
				if ui.Switch(c.Key("volumeBoost"), &on).Label(tl("超 100% 音量增益开关")).Changed() {
					a.setVolumeBoost(on, a.volumeMaxPct)
				}
			})
		})
	})

	s.group("画面与交互", func() {
		s.row("沉浸播放", "鼠标静止 2.5 秒后自动隐藏控制栏与按钮", func() {
			on := !a.keepOverlay
			if ui.Switch(c.Key("immersive"), &on).Label(tl("沉浸播放开关")).Changed() {
				a.keepOverlay = !on
			}
		})
		if !a.keepOverlay {
			s.row("切换视频时显示文案", "沉浸播放时切到新视频，先显示文案与控制栏，鼠标不动 2.5 秒后再隐藏", func() {
				ui.Switch(c.Key("revealOnSwitch"), &a.revealOnSwitch).Label(tl("切换视频时显示文案开关"))
			})
			s.row("空闲时保留标题", "控制栏隐藏后，在底部保留单行作者与标题，不显示简介和遮罩", func() {
				ui.Switch(c.Key("keepIdleCaption"), &a.keepIdleCaption).Label(tl("空闲时保留标题开关"))
			})
		}
		s.row("默认展开抖音直播互动面板", "在直播间手动开关面板也会更新此设置", func() {
			on := !a.liveChatHidden
			if ui.Switch(c.Key("liveChat"), &on).Label(tl("默认展开抖音直播互动面板开关")).Changed() {
				a.setLiveChatHidden(!on)
			}
		})
		s.row("双击空格点赞", "关闭后连按空格只播放 / 暂停，单按立即响应且不会点赞", func() {
			on := a.doubleSpaceLikeEnabled()
			if ui.Switch(c.Key("doubleSpaceLike"), &on).Label(tl("双击空格点赞开关")).Changed() {
				a.doubleSpaceLikeConfigured = true
				a.doubleSpaceLike = on
			}
		})
		s.row("打开视频后默认展开右侧面板", "打开新视频时自动展开评论区、TA 的作品或相关推荐，清屏和直播不受影响", func() {
			labels := []string{"关闭", "评论区", "TA 的作品", "相关推荐"}
			values := []string{"", "comments", "author", "related"}
			cur := labels[slices.Index(values, normalizeDefaultVideoPanel(a.defaultVideoPanel))]
			s.seg("defaultVideoPanel", "打开视频后默认展开右侧面板选择", cur, labels, func(v string) {
				if i := slices.Index(labels, v); i >= 0 {
					a.defaultVideoPanel = values[i]
				}
			})
		})
		s.row("屏蔽直播礼物消息", "直播互动栏不再显示「送出礼物」消息，普通弹幕照常显示；与直播间互动栏顶部的「屏蔽礼物」同步", func() {
			ui.Switch(c.Key("liveHideGifts"), &a.liveHideGifts).Label(tl("屏蔽直播礼物消息开关"))
		})
		s.row("点赞 / 收藏操作提示", "抖音点赞、收藏及取消时弹出「已点赞」「已收藏」等提示；关闭后图标与数量照常变化，操作失败仍会提示", func() {
			on := !a.turnToastsOff
			if ui.Switch(c.Key("turnToasts"), &on).Label(tl("点赞 / 收藏操作提示开关")).Changed() {
				a.turnToastsOff = !on
			}
		})
		s.row("打开「TA的作品」时优先切换作者作品", "右侧显示「TA的作品」时，在画面上滚动滚轮或按上一个 / 下一个，沿作者作品切换，无需先点「正在播放」；关闭面板或切到其它标签后，回到原来的推荐 / 精选接着切换", func() {
			on := !a.worksStepOff
			if ui.Switch(c.Key("worksStep"), &on).Label(tl("打开「TA的作品」时优先切换作者作品开关")).Changed() {
				a.worksStepOff = !on
			}
		})
		s.row("播放画面鼠标右键单击", "在播放画面上单击右键进入或退出全屏 / 网页全屏，画面上的右键菜单不再弹出；B 站另设了「B 站画面右键单击 / 双击」时以 B 站设置为准", func() {
			s.pictureActionSeg("rightClickAction", "鼠标右键动作选择", "鼠标右键切换全屏开关", a.pictureButtonAction(1), a.setRightClick)
		})
		s.row("主界面按 Esc 退无可退时自动刷新", "关闭弹窗、面板和子页后，在模式主界面根页再次按 Esc 刷新当前列表", func() {
			ui.Switch(c.Key("escapeRefresh"), &a.escapeRefresh).Label(tl("主界面 Esc 自动刷新开关"))
		})
		s.row("启用鼠标手势", "按住右键拖动后松开：← 返回上一层，→ 前进 / 下一个，↑ 回到顶部 / 上一个，↓ 刷新；浏览器标签页里返回、前进、刷新作用于当前标签页。拖动不足 36 像素仍是普通右键单击，拖回起点或按 Esc 取消", func() {
			ui.Switch(c.Key("mouseGestures"), &a.mouseGestures).Label(tl("鼠标手势开关"))
		})
		s.row("鼠标侧键作为浏览器前进 / 后退", "开启后鼠标后退键和前进键操作当前页面历史，经典单窗口与多标签页都支持；关闭后侧键交给系统或其它快捷键，不再由 MyDouyin 拦截", func() {
			on := a.sideNavigationEnabled()
			if ui.Switch(c.Key("mouseSideNavigation"), &on).Label(tl("鼠标侧键导航开关")).Changed() {
				a.mouseSideNavigationConfigured = true
				a.mouseSideNavigation = on
				a.saveSettings()
			}
		})
		s.row("播放画面鼠标中键（滚轮键）单击", "在播放画面上按一下滚轮键进入或退出全屏 / 网页全屏", func() {
			s.pictureActionSeg("middleClickAction", "鼠标中键动作选择", "", a.middleClick, func(v pictureAction) { a.middleClick = v })
		})
		s.row("封面快捷预览右键 / 中键放大", "开启后，在抖音封面快捷预览中右键单击切换窗口内铺满，中键单击切换系统全屏放大；滚轮缩放、拖拽平移与双击还原始终可用", func() {
			ui.Switch(c.Key("dyCoverPreviewMouse"), &a.dyPreview.mouseZoom).Label(tl("封面快捷预览右键中键放大开关"))
		})
		s.row("播放画面鼠标滚轮", "抖音与 TikTok 播放画面上滚动滚轮的作用，左右分控以画面中线为界；按住 Alt 滚动临时改为另一种操作，评论区等画面外的区域照常滚动", func() {
			labels := make([]string, len(stageWheels))
			for i, w := range stageWheels {
				labels[i] = w.label
			}
			cur := a.stageWheel.label()
			if trSelect(c.Key("stageWheel"), &cur, labels).Width(190).Label(tl("播放画面鼠标滚轮选择")).Changed() {
				for _, w := range stageWheels {
					if w.label == cur {
						a.stageWheel = w.wheel
					}
				}
			}
		})
		a.stageClockRows(s)
		s.row("互动面板位置", "评论区和直播互动展开的位置，下方支持拖动调高", func() {
			cur := onOff(a.commentsBelow, "下方", "右侧")
			s.seg("commentsBelow", "互动面板位置选择", cur, []string{"右侧", "下方"}, func(v string) {
				a.commentsBelow = v == "下方"
			})
		})
		s.row("竖屏宽屏三栏布局", "抖音窗口足够宽且播放竖屏视频时，左栏常驻相关推荐或合集、右栏常驻评论区，点头像或按 F 在右栏原位切到 TA的作品；横屏视频、窗口变窄或互动面板在下方时收起左栏", func() {
			ui.Switch(c.Key("threeCol"), &a.threeCol).Label(tl("竖屏宽屏三栏布局开关"))
		})
	})

	s.group("弹幕与 AI 字幕", func() {
		s.row("弹幕字体大小", "调整播放画面中弹幕的字号，与播放栏「弹幕设置」中的字号同步", func() {
			st := a.danmakuStyle()
			size := float64(st.Size)
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if ui.Slider(c.Key("danmakuSize"), &size, dmMinSize, dmMaxSize).Step(1).Width(150).Label(tl("弹幕字体大小调节")).Changed() {
					st.Size = float32(size)
					a.setDanmakuStyle(st)
				}
				ui.Text(c, fmt.Sprintf("%dpx", int(math.Round(float64(a.danmakuStyle().Size))))).FontSize(13).TextColor(pal.muted).Width(44)
			})
		})
		merge := !a.dmMergeOff
		s.row("合并重复弹幕", "刷屏内容折叠为单条，如「来了×12」", func() {
			if ui.Switch(c.Key("dmMerge"), &merge).Label(tl("合并重复弹幕开关")).Changed() {
				a.dmMergeOff = !merge
			}
		})
		if merge {
			s.row("合并计数样式", "彩色角标「来了×12」，或同色括号「来了(12)」", func() {
				s.seg("dmMergeText", "合并计数样式", onOff(a.dmMergeText, "同色括号", "彩色角标"), []string{"彩色角标", "同色括号"}, func(v string) {
					a.dmMergeText = v == "同色括号"
				})
			})
		}
		s.row("弹幕屏蔽词", "含以下词的弹幕不显示，仅保存在本机", func() {
			ui.Row(c.Key("dmBlock-wrap")).Width(210).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
				Background(pal.searchTint).Border(1, onOff(c.Focused(a.dmBlockBox), pal.focusBorder, pal.searchBorder)).Children(func() {
				in := ui.TextInputBase(c.Key("dmBlock"), &a.dmBlockText).Bind(&a.dmBlockBox).Grow(1).Placeholder(tl("输入词，回车添加")).FontSize(12.5).Label(tl("添加屏蔽词"))
				if in.Submitted() && strings.TrimSpace(a.dmBlockText) != "" {
					a.setDanmakuBlock(append(slices.Clone(a.dmBlock), a.dmBlockText))
					a.dmBlockText = ""
				}
			})
		})
		if !s.searching() && len(a.dmBlock) > 0 {
			ui.Row(c.Key("dmBlock-list")).Wrap().Gap(6).Padding(0, 16, 12, 16).Children(func() {
				for i, w := range a.dmBlock {
					b := ui.ButtonBase(c.Key("dmBlock:"+w)).Row().Height(24).PaddingX(10).Gap(5).Radius(12).AlignItems(ui.Center).
						FocusRing(false).Label(tl("移除屏蔽词 "+w)).Border(1, pal.hairline)
					b.Background(onOff(b.Hovered() || b.FocusVisible(), pal.press, pal.pillBg))
					b.Children(func() {
						ui.Text(c, tl(w)).FontSize(12).TextColor(pal.text).SingleLine()
						ui.Icon(c, iconClose).Size(10, 10).TextColor(pal.muted)
					})
					if b.Clicked() {
						a.setDanmakuBlock(slices.Delete(slices.Clone(a.dmBlock), i, i+1))
					}
				}
			})
		}
		aiReady := a.aiSub.cfg.Ready()
		aiPill := onOff(aiReady, "已配置", "未配置")
		s.row("启用侧栏字幕列表", "播放器侧栏显示「字幕」，列出全部字幕，可搜索、点击跳转", func() {
			ui.Switch(c.Key("subtitleSidebar"), &a.subPanel.sidebar).Label(tl("启用侧栏字幕列表开关"))
		})
		s.row("AI 字幕识别完成后自动缓存为本地 .srt", "视频播放到结尾且识别完整时保存，再次播放直接载入，不再重复识别", func() {
			ui.Switch(c.Key("aiSubAutoCache"), &a.subPanel.aiCache).Label(tl("AI 字幕自动缓存开关"))
		})
		s.disclosure("aisub", "AI 实时字幕接口", "语音识别与翻译可使用 API 或本地模型", aiPill, aiReady, &a.settingsAISubOpen, func() {
			a.aiSubRows(c, s.row)
		})
	})

	s.group("下载与媒体库", func() {
		a.downloadDirRow(c, s.row)
		a.portableModeRow(c, s.row)
		s.row("下载时保存封面", "剧集与合集目录保存 poster.jpg，单视频保存同名 .jpg，适配 Emby / Jellyfin / Plex 媒体库", func() {
			ui.Switch(c.Key("downloadCover"), &a.dl.saveCover).Label(tl("下载时保存封面开关"))
		})
		s.row("下载时保存字幕与弹幕", "同时保存可用的 .srt 字幕与 .ass / .xml 弹幕到视频同目录，获取失败不影响视频下载", func() {
			ui.Switch(c.Key("downloadDanmakuSub"), &a.dl.saveDanmakuSub).Label(tl("下载时保存字幕与弹幕开关"))
		})
		s.row("下载视频时同步下载可用字幕", "抖音、TikTok 与 B 站视频有字幕时，同时保存同名 .srt 到视频旁，不含弹幕", func() {
			ui.Switch(c.Key("downloadWithSubtitles"), &a.subPanel.dlSubs).Label(tl("下载视频时同步下载可用字幕开关"))
		})
		s.row("弹幕保存格式", "ASS 可被 PotPlayer / MPV / VLC / Jellyfin / Emby 自动加载，XML 供内置离线播放与归档工具使用", func() {
			cur := "ASS + XML"
			switch normalizeDanmakuFormat(a.dl.danmakuFormat) {
			case danmakuFormatASS:
				cur = "仅 ASS"
			case danmakuFormatXML:
				cur = "仅 XML"
			}
			s.seg("downloadDanmakuFormat", "弹幕保存格式选择", cur, []string{"ASS + XML", "仅 ASS", "仅 XML"}, func(v string) {
				switch v {
				case "仅 ASS":
					a.dl.danmakuFormat = danmakuFormatASS
				case "仅 XML":
					a.dl.danmakuFormat = danmakuFormatXML
				default:
					a.dl.danmakuFormat = danmakuFormatBoth
				}
			})
		})
		s.row("批量转换已有弹幕", "将当前下载目录中已有的 .xml 弹幕批量转换为 .ass，已存在同名 .ass 时自动跳过", func() {
			b := ui.Button(c.Key("dl-convert-xml-ass"), tl(onOff(a.dl.convertingASS, "转换中…", "转换 XML 为 ASS")))
			if a.dl.convertingASS {
				b.Disabled(true)
			} else if b.Clicked() {
				a.startBatchConvertDanmakuASS()
			}
		})
	})
	if !s.searching() {
		ui.Text(c, tl("倍速、清晰度、清屏与弹幕样式请在播放栏实时调整")).FontSize(12).TextColor(pal.muted).Margin(10, 4, 0, 4)
	}
}

func (a *app) settingsLookBody(s *settingsUI) {
	c := s.c
	s.group("界面外观", func() {
		s.row("主题模式", "切换界面的明暗外观", func() {
			cur := "跟随系统"
			switch a.orbit.theme {
			case "dark":
				cur = "深色"
			case "light":
				cur = "浅色"
			}
			s.seg("appTheme", "主题模式选择", cur, []string{"跟随系统", "深色", "浅色"}, func(v string) {
				switch v {
				case "深色":
					a.orbit.theme = "dark"
				case "浅色":
					a.orbit.theme = "light"
				default:
					a.orbit.theme = ""
				}
				a.applyThemeSource()
			})
		})
		s.row("界面语言 · Language", "界面菜单与提示文字语言", func() {
			langSegmented(c)
		})
		s.row("界面缩放", "文字与按钮整体缩放，也可按 "+zoomKeyName, func() {
			labels := make([]string, len(uiScales))
			cur := ""
			for i, sc := range uiScales {
				labels[i] = fmt.Sprintf("%d%%", int(math.Round(float64(sc)*100)))
				if sc == a.zoomScale() {
					cur = labels[i]
				}
			}
			s.seg("uiScale", "界面大小选择", cur, labels, func(v string) {
				a.uiScale = uiScales[slices.Index(labels, v)]
			})
			if cur == "" { // a wheel's step between them (#965)
				ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(float64(a.zoomScale())*100)))).FontSize(13).TextColor(pal.muted).Margin(0, 0, 0, 8)
			}
		})
		a.wheelZoomRows(s)
		fontDesc := "优化文字显示清晰度，支持选择常用字体或输入系统已安装的自定义字体"
		if res := a.resolveCurrentUIFont(); res.missing {
			fontDesc = "未安装所选字体，暂用系统字体。安装后重启应用即可使用"
		} else if a.uiFont == "" && res.matched != "" {
			fontDesc = fmt.Sprintf("已自动选择 %s。想用系统字体，请选「跟随系统」", res.matched)
		} else if res.matched != "" {
			fontDesc = fmt.Sprintf("当前使用的字体：%s", res.matched)
		}
		s.row("界面字体", fontDesc, func() {
			labels := make([]string, 0, len(uiFontPresets)+1)
			for _, p := range uiFontPresets {
				labels = append(labels, p.label)
			}
			labels = append(labels, uiFontCustomLabel)
			choice := a.uiFontSelectLabel()
			if trSelect(c.Key("uiFont"), &choice, labels).Width(176).Label(tl("界面字体选择")).Changed() {
				if choice == uiFontCustomLabel {
					a.uiFontCustom = true
					if strings.TrimSpace(a.uiFontDraft) == "" && a.uiFont != "" {
						a.uiFontDraft = a.uiFont
					}
				} else {
					for _, p := range uiFontPresets {
						if p.label == choice {
							a.setUIFont(p.value)
							if p.value != "" {
								if res := a.resolveCurrentUIFont(); res.missing {
									a.toast = fmt.Sprintf("系统未安装「%s」，已回退到系统默认字体", p.label)
								}
							}
							break
						}
					}
				}
			}
		})
		if a.uiFontCustom || s.searching() {
			s.row("自定义字体", "输入已安装的字体名称，多个字体用逗号分隔，按顺序尝试。留空恢复默认", func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					in := ui.TextInput(c.Key("uiFontCustom"), &a.uiFontDraft).Bind(&a.uiFontBox).Width(176).Height(28).
						Placeholder(tl("例如 Sarasa Gothic SC")).Label(tl("自定义字体名称"))
					if in.Submitted() {
						a.applyCustomUIFont(a.uiFontDraft)
					}
					if ui.Button(c.Key("uiFontApply"), tl("应用")).Clicked() {
						a.applyCustomUIFont(a.uiFontDraft)
					}
				})
			})
		}
		s.row("侧栏显示文字", "左侧栏图标下方常驻名称，宽度不变", func() {
			ui.Switch(c.Key("dockLabels"), &a.dockLabels).Label(tl("侧栏显示文字开关"))
		})
		s.row("自动隐藏侧栏", "左侧栏收起让内容用满宽度，鼠标移到窗口左边缘时滑出", func() {
			modes := []dockAwayMode{dockAwayOff, dockAwayPlaying, dockAwayAlways}
			labels := []string{onOff(uiEnglish.Load(), "Off", "关闭"), "仅播放", "始终"}
			cur := labels[slices.Index(modes, a.dockAwayMode)]
			s.seg("dockAway", "自动隐藏侧栏选择", cur, labels, func(v string) {
				a.dockAwayMode = modes[slices.Index(labels, v)]
			})
		})
	})

	s.group("窗口行为", func() {
		s.row("切走窗口时", "切到其他程序或最小化窗口时的播放行为（小窗仅抖音、TikTok、红果与 B 站支持）", func() {
			labels, cur := make([]string, len(blurActions)), ""
			for i, b := range blurActions {
				labels[i] = b.label
				if b.value == a.blurAction {
					cur = b.label
				}
			}
			s.seg("blurAction", "切走窗口时选择", cur, labels, func(v string) {
				a.blurAction, a.blurResume, a.blurPip = blurActions[slices.Index(labels, v)].value, nil, false
			})
		})
		s.row("关闭窗口时缩到托盘", "关窗后应用留在托盘，默认暂停播放。点击托盘图标恢复窗口，右键可退出", func() {
			ui.Switch(c.Key("closeToTray"), &a.closeToTray).Label(tl("关闭窗口时缩到托盘"))
		})
		s.row("最小化窗口时缩到托盘", "最小化时可按设置暂停或打开小窗。缩到托盘后，任务栏图标会隐藏，第三方 Dock 也可能不再显示窗口", func() {
			ui.Switch(c.Key("minimizeToTray"), &a.minimizeToTray).Label(tl("最小化窗口时缩到托盘"))
		})
		s.row("托盘图标常驻", "启动后始终在系统托盘显示图标，关闭或恢复窗口后仍保持常驻", func() {
			on := a.alwaysShowTray
			if ui.Switch(c.Key("alwaysShowTray"), &on).Label(tl("托盘图标常驻开关")).Changed() {
				a.setAlwaysShowTray(on)
			}
		})
		s.row("缩到托盘时继续播放", "适合听音乐。关闭或最小化到托盘后继续在后台播放，不会自动暂停或打开小窗", func() {
			ui.Switch(c.Key("trayKeepsPlaying"), &a.trayKeepsPlaying).Label(tl("缩到托盘时继续播放"))
		})
		s.row("小窗方向", "自动跟随视频横竖；固定后换视频不再翻转窗口，画面加黑边完整显示，小窗底栏也能切换", func() {
			labels, cur := make([]string, len(pipShapes)), ""
			for i, p := range pipShapes {
				labels[i] = p.label
				if p.value == a.pipShape {
					cur = p.label
				}
			}
			s.seg("pipShape", "小窗方向选择", cur, labels, func(v string) {
				a.setPipShape(pipShapes[slices.Index(labels, v)].value)
			})
		})
		s.row("透明度", "调节主窗口与小窗透明度，也可按 "+seeThroughKeyName+" 或右键置顶按钮", func() {
			tenths := math.Round(a.seeThrough * 10) // whole steps: a step of 0.1 snaps 0.7 down to 0.6
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if ui.Slider(c.Key("seeThrough"), &tenths, 0, maxSeeThrough*10).Step(1).Width(150).Label(tl("窗口透明度")).Changed() {
					a.setSeeThrough(tenths / 10)
				}
				ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(a.seeThrough*100)))).FontSize(13).TextColor(pal.muted).Width(36)
			})
		})
		if runtime.GOOS == "windows" {
			s.row("兼容渲染模式（禁用 GPU 界面渲染）", "遇到画面泛白、过曝、花屏或与游戏监控叠加层冲突时开启，重启后生效", func() {
				if ui.Switch(c.Key("softwareRender"), &a.softwareRender).Label(tl("兼容渲染模式开关")).Changed() {
					a.toast = tl(onOff(a.softwareRender, "已开启兼容渲染模式，重启 MyDouyin 后生效", "已恢复 GPU 加速渲染，重启 MyDouyin 后生效"))
				}
			})
			s.row("全屏时使用最大化窗口形态", "下次进入全屏时，仍可从屏幕顶边呼出灵动岛、顶部状态栏等工具", func() {
				ui.Switch(c.Key("fullScreenMaximized"), &a.fullScreenMaximized).Label(tl("全屏时使用最大化窗口形态"))
			})
		}
		s.row("启用系统媒体控制", "向 Windows SMTC、macOS Now Playing 与 Linux MPRIS 上报正在播放信息，并响应多媒体键。关闭后立即清理系统媒体会话", func() {
			on := !a.systemMediaControlsOff
			if ui.Switch(c.Key("systemMediaControls"), &on).Label(tl("系统媒体控制开关")).Changed() {
				a.setSystemMediaControls(on)
			}
		})
	})

	s.group("浏览器标签页模式", func() {
		s.row("启用浏览器标签页模式", "开启多标签工作区，支持顶部或侧边标签栏与快捷新标签页", func() {
			on := a.browser.on
			if ui.Switch(c.Key("browserMode"), &on).Label(tl("启用浏览器标签页模式开关")).Changed() {
				a.setBrowserMode(on)
			}
		})
		s.row("标签栏布局", "选择经典顶部水平标签栏，或 Arc 风格左侧竖向标签栏", func() {
			cur := onOff(a.browserLayout() == browserTabsSide, "左侧竖向标签栏", "顶部水平标签栏")
			s.seg("browserTabLayout", "标签栏布局选择", cur, []string{"顶部水平标签栏", "左侧竖向标签栏"}, func(v string) {
				a.setBrowserTabLayout(onOff(v == "左侧竖向标签栏", browserTabsSide, browserTabsTop))
			})
		})
		s.row("新标签页打开位置", "选择中键、Ctrl + 左键、Ctrl + T 与快速打开模式快捷键创建新标签页的位置", func() {
			cur := onOff(a.browserTabOpenPosition() == browserTabsEnd, "标签栏末尾", "当前标签右侧")
			s.seg("browserTabOpenPosition", "新标签页打开位置选择", cur, []string{"当前标签右侧", "标签栏末尾"}, func(v string) {
				a.setBrowserTabOpenPosition(onOff(v == "标签栏末尾", browserTabsEnd, browserTabsAfterActive))
			})
		})
		a.browserWheelSwitchRows(s)
		s.row("收起左侧竖向标签栏", "将左侧标签栏收起以获得更宽画面，可点击左上角展开按钮、按快捷键或移至左边缘呼出", func() {
			collapsed := a.browser.sideCollapsed
			if ui.Switch(c.Key("browserSideCollapsed"), &collapsed).Label(tl("收起左侧竖向标签栏开关")).Changed() {
				a.browser.sideCollapsed = collapsed
				if !collapsed {
					a.browser.sidePeek = false
				}
				a.saveSettings()
				a.redraw()
			}
		})
		s.row("启动时恢复上次的标签页", "重新打开 MyDouyin 时恢复上次未关闭的标签页与分组，后台标签将休眠以节省内存", func() {
			on := a.browser.restoreSession
			if ui.Switch(c.Key("browserRestoreSession"), &on).Label(tl("启动时恢复上次的标签页开关")).Changed() {
				a.browser.restoreSession = on
				a.saveSettings()
				a.redraw()
			}
		})
		s.row("切走播放标签时自动弹出小窗", "切换到其他标签页时，自动将当前正在播放的视频弹出为悬浮小窗", func() {
			on := a.browser.autoPip
			if ui.Switch(c.Key("browserAutoPip"), &on).Label(tl("切走播放标签时自动弹出小窗开关")).Changed() {
				a.browser.autoPip = on
				a.saveSettings()
				a.redraw()
			}
		})
		s.row("后台空闲标签自动休眠", "释放长时间未访问的后台标签解码器与内存，点击即可瞬间唤醒", func() {
			s.seg("browserSleepMinutes", "后台空闲标签自动休眠选择", a.browserSleepChoice(), []string{"关闭", "15 分钟", "30 分钟", "60 分钟", "自定义"}, func(v string) {
				if v == "自定义" {
					a.browser.sleepCustom = true
					a.browser.sleepDraft = browserSleepDraft(a.browser.sleepMinutes)
				} else {
					a.browser.sleepCustom = false
					a.browser.sleepMinutes = parseBrowserSleepMinutesLabel(v)
					a.saveSettings()
				}
				a.redraw()
			})
		})
		if a.browserSleepChoice() == "自定义" {
			s.row("自定义休眠分钟数", "1–1440 分钟，后台标签空闲这么久后自动休眠", func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					in := ui.TextInput(c.Key("browserSleepCustom"), &a.browser.sleepDraft).Width(72).Height(28).
						Placeholder("1–1440").Label(tl("自定义休眠分钟数输入框"))
					ui.Text(c, tl("分钟")).FontSize(12.5).TextColor(pal.muted)
					if ui.Button(c.Key("browserSleepCustomApply"), tl("应用")).Clicked() || in.Submitted() {
						a.applyBrowserSleepDraft()
					}
				})
			})
		}
	})
}

func (a *app) settingsNetworkBody(s *settingsUI) {
	c := s.c
	s.group("海外网络分流", func() {
		s.row("海外网络代理", "TikTok、YouTube 与 MyTV 共用，留空自动检测系统代理，支持 http:// 与 socks5://", func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("proxyUrl"), &a.proxyDraft).Width(172).Height(28).
					Placeholder(tl("自动（系统代理）")).Label(tl("海外网络代理"))
				if ui.Button(c.Key("proxyApply"), tl("应用")).Clicked() {
					if err := a.applyProxySetting(a.proxyDraft); err != nil {
						a.toast = err.Error()
					} else if a.proxyURL == "" {
						a.toast = "海外代理改回自动检测系统代理"
					} else {
						a.toast = "海外代理已生效：" + a.proxyURL
					}
				}
			})
		})
		s.row("代理生效范围", "在 TikTok、YouTube 和 MyTV 浏览和播放海外内容时使用代理", func() {
			ui.Row(c).Height(22).PaddingX(8).Radius(6).AlignItems(ui.Center).Background(pal.accent.Alpha(0.14)).Children(func() {
				ui.Text(c, tl("走代理")).FontSize(11.5).FontWeight(500).TextColor(pal.accent).SingleLine()
			})
		})
		s.row("国内直连模式", "抖音 · 红果短剧 · 哔哩哔哩 · 人人视频 · 聚合直播 · 番茄小说 · 喜马拉雅", func() {
			ui.Row(c).Height(22).PaddingX(8).Radius(6).AlignItems(ui.Center).Background(tvOKColor.Alpha(0.14)).Children(func() {
				ui.Text(c, tl("直连")).FontSize(11.5).FontWeight(500).TextColor(tvOKColor).SingleLine()
			})
		})
	})

	s.group("跨设备协同", func() {
		compPill, compPillOK := a.companionStatusPill()
		s.disclosure("companion", "客厅电视伴侣", "在同一局域网内，与电视或其他伴侣设备同步订阅、登录信息和观看记录", compPill, compPillOK, &a.settingsCompOpen, func() {
			a.companionRows(c, s.row, s.seg)
		})
	})
}

func (a *app) settingsKeysBody(s *settingsUI) {
	c := s.c
	s.group("", func() {
		preset := a.keyPreset()
		note := map[keyPreset]string{
			presetMerged: "WASD 与 ↑↓←→ 同为切换视频与快退 / 快进",
			presetSplit:  "W / S 切换视频，A / D 快退 / 快进（按住 D 倍速）；↑ / ↓ 调音量，← / → 调倍速",
			presetCustom: "已单独修改其中的键；选一个方案可整体重设",
		}[preset]
		s.row("WASD 与方向键方案", note, func() {
			if preset == presetCustom {
				ui.Text(c, tl(keyPresetLabels[presetCustom])).FontSize(12).FontWeight(600).TextColor(pal.accent).SingleLine()
			}
			opts := []string{keyPresetLabels[presetMerged], keyPresetLabels[presetSplit]}
			s.seg("keys-preset", "WASD 与方向键方案", keyPresetLabels[preset], opts, func(v string) {
				a.applyKeyPreset(keyPreset(slices.Index(opts, v)))
			})
		})
		s.row("界面快捷键提示浮层", "按住触发键，在按钮和入口旁显示它们当前的快捷键，松开即收起；点按仍打开本页，输入文字时不占用这些键", func() {
			on := !a.keyHintsOff
			if ui.Switch(c.Key("keyHints"), &on).Label(tl("界面快捷键提示浮层开关")).Changed() {
				a.keyHintsOff = !on
			}
		})
		if !a.keyHintsOff {
			s.row("提示触发键", "仅 ? 时 / 不显示提示；仅 / 时 ? 仍直接打开本页；有动作绑定了 / 时，/ 归该动作", func() {
				opts := keyHintTriggerLabels[:]
				s.seg("keyHintKey", "提示触发键", keyHintTriggerLabels[a.keyHintTrigger], opts, func(v string) {
					a.keyHintTrigger = keyHintTrigger(slices.Index(opts, v))
				})
			})
		}
	})
	ui.Box(c).Height(12)
	ui.Row(c.Key("keys-search-wrap")).Height(34).PaddingX(12).Gap(8).Radius(9).Margin(0, 0, 10, 0).AlignItems(ui.Center).
		Background(pal.searchTint).Border(1, onOff(c.Focused(a.settingsKeyBox), pal.focusBorder, pal.searchBorder)).Children(func() {
		ui.TextInputBase(c.Key("keys-search"), &a.settingsKeyQuery).Bind(&a.settingsKeyBox).Grow(1).
			Placeholder(tl("搜索快捷键，如「老板键」「清屏」「点赞」")).FontSize(12.5).Label(tl("搜索快捷键"))
		if a.settingsKeyQuery != "" {
			if iconButton(c.Key("keys-search-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
				a.settingsKeyQuery = ""
			}
		}
	})
	activeScope := a.settingsKeyScope
	if activeScope == "" {
		activeScope = "all"
	}
	ui.Row(c.Key("keys-scope-bar")).Wrap().Gap(6).Margin(0, 0, 12, 0).AlignItems(ui.Center).Children(func() {
		for _, sc := range settingsKeyScopes {
			on := sc.id == activeScope
			b := ui.ButtonBase(c.Key("keys-scope-" + sc.id)).Height(26).PaddingX(10).Radius(13).Center().FocusRing(false).
				AccessSelected(on).Label(tl(sc.label))
			switch {
			case on:
				b.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.45))
			case b.Hovered() || b.FocusVisible():
				b.Background(pal.press).Border(1, pal.hairline)
			default:
				b.Background(pal.hover).Border(1, pal.hairline)
			}
			b.Children(func() {
				ui.Text(c, tl(sc.label)).FontSize(11.5).FontWeight(onOff(on, 600, 500)).
					TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
			})
			if b.Clicked() {
				a.settingsKeyScope = sc.id
			}
		}
	})
	pill := func(e ui.Element, name string, color ui.Color) {
		e.Height(26).PaddingX(10).Radius(6).AlignItems(ui.Center).Background(pal.raised).Border(1, color).Children(func() {
			ui.Text(c, tl(name)).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine()
		})
	}
	q := strings.ToLower(strings.TrimSpace(a.settingsKeyQuery))
	matches := func(parts ...string) bool {
		return settingsTextMatches(q, parts...)
	}
	matchedAny := false
	for _, g := range keyGroups {
		if activeScope != "all" && keyGroupScope(g.title) != activeScope {
			continue
		}
		var fixed []fixedKey
		for _, k := range g.fixed {
			if matches(g.title, k.what, k.name) {
				fixed = append(fixed, k)
			}
		}
		var acts []keyActionID
		for _, id := range g.acts {
			if matches(g.title, keyActions[id].what, a.keyNote(id), a.bound(id).name) {
				acts = append(acts, id)
			}
		}
		if len(fixed) == 0 && len(acts) == 0 {
			continue
		}
		matchedAny = true
		s.group(g.title, func() {
			for _, k := range fixed {
				s.row(k.what, "", func() { pill(ui.Row(c), k.name, pal.hairline) })
			}
			for _, id := range acts {
				act := keyActions[id]
				r := a.keyRec
				if r == nil || r.id != id {
					s.row(act.what, a.keyNote(id), func() {
						a.keyPills(c, id, pill)
					})
					continue
				}
				s.row(act.what, r.note, func() {
					// It holds the focus, so that Escape comes to it before 设置,
					// which would close.
					rec := ui.Row(c.Key("key-rec")).Wrap().Gap(8).AlignItems(ui.Center).Justify(ui.End).Shrink(1).MinWidth(0).MaxWidth(360).Focusable().FocusRing(false).Label(tl("录制" + act.what + "的快捷键")).ObserveInput(a.recordKey)
					rec.OnShortcut(0, ui.KeyEscape, func() { a.keyRec = nil })
					if r.focus {
						rec.Focus()
						r.focus = false
					} else if rec.FocusLeft() {
						a.keyRec = nil
					}
					rec.Children(func() {
						if r.other == actNone {
							pill(ui.Row(c), "按下新的快捷键或鼠标侧键，Esc 取消，⌫ 清除", pal.accent)
							a.keyModToggles(c, r)
							return
						}
						if ui.Button(c.Key("key-swap"), tl("交换")).Clicked() {
							a.bindKey(id, r.slot, r.combo)
							a.keyRec = nil
						}
						if ui.Button(c.Key("key-cancel"), tl("取消")).Clicked() {
							a.keyRec = nil
						}
					})
				})
			}
		})
	}
	if activeScope == "all" {
		if manifests := a.pluginManifests(); len(manifests) > 0 && matches("插件快捷键与滚轮", "为已安装的插件单独设置播放时的 ↑/↓ 方向键与画面滚轮行为，默认跟随插件与全局设置") {
			matchedAny = true
			s.group("插件快捷键与滚轮", func() {
				for _, m := range manifests {
					m := m
					s.row(pluginDisplayLabel(m), "为已安装的插件单独设置播放时的 ↑/↓ 方向键与画面滚轮行为，默认跟随插件与全局设置", func() {
						a.pluginInputControlRow(c, "keys-plg-in-"+m.ID, m.ID)
					})
				}
			})
		}
	}
	if !matchedAny {
		ui.Text(c, tl("没有匹配的快捷键")).FontSize(13).TextColor(pal.muted).Padding(24, 0, 24, 0)
	}
}

// keyPills are action id's keys in 快捷键, one pill each: a click records a
// key in its place, × takes it away and + records one more (#1209).
func (a *app) keyPills(c *ui.Context, id keyActionID, pill func(ui.Element, string, ui.Color)) {
	act := keyActions[id]
	keys := a.bound(id).combos
	record := func(slot int) { a.keyRec = &keyRecording{id: id, slot: slot, focus: true, other: actNone} }
	// It wraps, each key with its ×, rather than push past the row.
	ui.Row(c.Key("keys-" + act.id)).Wrap().Gap(4).AlignItems(ui.Center).Justify(ui.End).Shrink(1).MinWidth(0).MaxWidth(360).Children(func() {
		if len(keys) == 0 {
			b := ui.ButtonBase(c.Key("key-" + act.id)).FocusRing(false).Label(tl("修改" + act.what + "的快捷键"))
			pill(b, "未设置", onOff(b.Hovered(), pal.accent, pal.hairline))
			if b.Clicked() {
				record(0)
			}
			return
		}
		for i, k := range keys {
			label := "修改" + act.what + "的快捷键"
			if i > 0 {
				label = "修改" + act.what + "的备用快捷键 " + k.label()
			}
			ui.Row(c.Key(fmt.Sprintf("key-pair-%s:%d", act.id, i))).AlignItems(ui.Center).Children(func() {
				b := ui.ButtonBase(c.Key(fmt.Sprintf("key-%s:%d", act.id, i))).FocusRing(false).Label(tl(label))
				pill(b, k.label(), onOff(b.Hovered(), pal.accent, pal.hairline))
				if b.Clicked() {
					record(i)
				}
				if iconButton(c.Key(fmt.Sprintf("key-del-%s:%d", act.id, i)), iconClose, 9, pal.faint, "删除"+act.what+"的快捷键 "+k.label()).Clicked() {
					a.unbindKey(id, i)
				}
			})
		}
		if iconButton(c.Key("key-add-"+act.id), iconPlus, 12, pal.muted, "为"+act.what+"添加备用快捷键").Clicked() {
			record(len(keys))
		}
	})
}

// keyModToggles tick Ctrl, Alt, Shift and Win (⌘) by hand while 快捷键
// records, held with the next key pressed: a combo the system takes first,
// as one with Win, still gets in (#1210). A matching F13–F24 picker lets
// keyboards without physical F13–F24 keys choose one directly. All keep focus.
func (a *app) keyModToggles(c *ui.Context, r *keyRecording) {
	ui.Row(c.Key("key-mods")).Wrap().Gap(4).AlignItems(ui.Center).Justify(ui.End).Shrink(1).MinWidth(0).MaxWidth(360).Children(func() {
		for _, m := range modNames {
			on := r.mods&m.mod != 0
			t := ui.Box(c.Key("key-mod-" + m.id)).Height(24).PaddingX(8).Radius(6).Center().Cursor(ui.CursorPointer).
				Label(tl("手动按住 " + m.label)).AccessSelected(on).KeepFocus()
			t.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
					r.mods ^= m.mod
					return true
				}
				return false
			})
			switch {
			case on:
				t.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.45))
			case t.Hovered():
				t.Background(pal.press).Border(1, pal.hairline)
			default:
				t.Border(1, pal.hairline)
			}
			t.Children(func() {
				ui.Text(c, tl(m.label)).FontSize(11.5).FontWeight(onOff(on, 600, 500)).TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
			})
		}
		ft := ui.Box(c.Key("key-f13-toggle")).Height(24).PaddingX(8).Radius(6).Center().Cursor(ui.CursorPointer).
			Label(tl("展开 F13–F24 按键选择")).AccessSelected(r.fKeys).KeepFocus()
		ft.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
				r.fKeys = !r.fKeys
				return true
			}
			return false
		})
		switch {
		case r.fKeys:
			ft.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.45))
		case ft.Hovered():
			ft.Background(pal.press).Border(1, pal.hairline)
		default:
			ft.Border(1, pal.hairline)
		}
		ft.Children(func() {
			ui.Text(c, rawStr("F13–F24")).FontSize(11.5).FontWeight(onOff(r.fKeys, 600, 500)).TextColor(onOff(r.fKeys, pal.strong, pal.muted)).SingleLine()
		})
	})
	if !r.fKeys {
		return
	}
	ui.Row(c.Key("key-f13-24")).Wrap().Gap(4).AlignItems(ui.Center).Justify(ui.End).Shrink(1).MinWidth(0).MaxWidth(360).Children(func() {
		for k := ui.KeyF13; k <= ui.KeyF24; k++ {
			name := fmt.Sprintf("F%d", k-ui.KeyF1+1)
			chip := ui.Box(c.Key("key-pick-" + name)).Height(24).PaddingX(7).Radius(6).Center().Cursor(ui.CursorPointer).
				Label(tl("选择按键 " + name)).KeepFocus()
			chip.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
					a.recordKey(ui.InputEvent{Kind: ui.InputKeyDown, Key: k})
					return true
				}
				return false
			})
			chip.Background(onOff(chip.Hovered(), pal.press, ui.Color{})).Border(1, pal.hairline)
			chip.Children(func() {
				ui.Text(c, rawStr(name)).FontSize(11.5).TextColor(pal.text).SingleLine()
			})
		}
	})
}

func (a *app) settingsAboutBody(s *settingsUI) {
	c := s.c
	s.group("备份与同步", func() {
		a.backupInlineRows(c, s.row, s.disclosure)
		a.sessionVaultSettingsRow(c, s.row)
	})
	s.group("关于与更新", func() {
		a.updateRows(c, s.row)
	})
}

type dmNotificationSettings struct {
	Enabled bool   `json:"enabled"`
	Quiet   bool   `json:"quiet"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

func (p dmNotificationSettings) withDefaults() dmNotificationSettings {
	if p.Start == "" {
		p.Start = "23:00"
	}
	if p.End == "" {
		p.End = "08:00"
	}
	return p
}

func (p *dmNotificationSettings) normalize() {
	if _, err := time.Parse("15:04", p.Start); err != nil || len(p.Start) != 5 {
		p.Start = ""
	}
	if _, err := time.Parse("15:04", p.End); err != nil || len(p.End) != 5 {
		p.End = ""
	}
	*p = p.withDefaults()
}

func (p dmNotificationSettings) quietAt(now time.Time) bool {
	if !p.Quiet || p.Start == p.End {
		return false
	}
	t := now.Format("15:04")
	if p.Start < p.End {
		return p.Start <= t && t < p.End
	}
	return t >= p.Start || t < p.End
}

func (a *app) dmNotificationRows(s *settingsUI) {
	c, p := s.c, &a.dmPrefs
	s.row("抖音私信桌面通知", "未在前台查看该会话时，显示新消息预览和托盘未读提示", func() {
		if ui.Switch(c.Key("dmNotifications"), &p.Enabled).Label(tl("抖音私信桌面通知开关")).Changed() {
			a.syncTray()
		}
	})
	if !p.Enabled {
		return
	}
	s.row("私信免打扰时段", "仅保留托盘未读提示，不弹出桌面通知", func() {
		ui.Switch(c.Key("dmQuiet"), &p.Quiet).Label(tl("私信免打扰开关"))
	})
	if !p.Quiet {
		return
	}
	s.row("免打扰时间", "按本地时间，可跨午夜。起止时间相同时不静音", func() {
		input := func(key, label string, value *string) {
			t, _ := time.Parse("15:04", *value)
			if ui.TimeInput(c.Key(key), &t).Label(tl(label)).Changed() {
				*value = t.Format("15:04")
			}
		}
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			input("dmQuietStart", "免打扰开始时间", &p.Start)
			ui.Text(c, "–").TextColor(pal.muted)
			input("dmQuietEnd", "免打扰结束时间", &p.End)
		})
	})
}

func (a *app) douyinAccountState() (signedIn bool, name string) {
	if !a.isTikTok() {
		return a.signedIn, a.me.Name
	}
	if a.dySnap != nil {
		return a.dySnap.signedIn, a.dySnap.me.Name
	}
	if a.c != nil && a.c.SignedIn() {
		return true, ""
	}
	return false, ""
}

func (a *app) tiktokAccountState() (signedIn bool, name string) {
	if a.isTikTok() {
		return a.signedIn, a.me.Name
	}
	if a.ttSnap != nil {
		return a.ttSnap.signedIn, a.ttSnap.me.Name
	}
	if a.tt != nil && a.tt.HasSession() {
		return true, ""
	}
	return false, ""
}

func (a *app) douyinAccountRow(c *ui.Context, row func(string, string, func())) {
	signedIn, name := a.douyinAccountState()
	who := "没登录"
	if signedIn {
		who = name
		if who == "" {
			who = "已登录"
		}
	}
	row("抖音账号", who, func() {
		if a.isTikTok() {
			if !signedIn {
				if ui.Button(c.Key("dy-switch-login"), tl("切换到抖音登录")).Clicked() {
					a.settingsOpen = false
					a.switchMode(modeDouyin)
					if a.c != nil {
						a.openLogin()
					}
				}
			} else if ui.Button(c.Key("dy-switch-manage"), tl("切换到抖音管理")).Clicked() {
				a.switchMode(modeDouyin)
				a.openModeSettings(modeDouyin)
			}
			return
		}
		if a.c == nil {
			return
		}
		if !signedIn {
			if ui.Button(c.Key("login"), tl("扫码登录")).Clicked() {
				a.settingsOpen = false
				a.openLogin()
			}
		} else if ui.Button(c.Key("logout"), tl("退出登录")).Clicked() {
			a.settingsOpen = false
			a.logout()
		}
	})
}

func (a *app) tiktokAccountRow(c *ui.Context, row func(string, string, func())) {
	signedIn, name := a.tiktokAccountState()
	who := "没登录"
	if signedIn {
		who = name
		if who == "" {
			who = "已登录"
		}
	}
	row("TikTok 账号", who, func() {
		if !a.isTikTok() {
			if !signedIn {
				if ui.Button(c.Key("tt-login"), tl("登录 TikTok")).Clicked() {
					a.settingsOpen = false
					a.switchMode(modeTikTok)
					a.openTikTokLogin()
				}
			} else if ui.Button(c.Key("tt-manage"), tl("切换到 TikTok 管理")).Clicked() {
				a.switchMode(modeTikTok)
				a.openModeSettings(modeTikTok)
			}
			return
		}
		if !signedIn {
			if ui.Button(c.Key("tt-login"), tl("登录 TikTok")).Clicked() {
				a.settingsOpen = false
				a.openTikTokLogin()
			}
		} else if ui.Button(c.Key("tt-logout"), tl("退出登录")).Clicked() {
			a.settingsOpen = false
			if a.tt != nil {
				_ = a.tt.Logout()
				go clearOverseasCookies(a.overseas.session, "tiktok.com")
				a.signedIn = false
				a.me = dy.User{}
				a.mine = nil
				a.mineTab = ""
				a.ttFollows, a.ttFollowMsg = nil, ""
				a.ttWeb.destroy()
				a.toast = "已退出 TikTok"
			}
		}
	})
}

func (a *app) biliAccountRow(c *ui.Context, row func(string, string, func())) {
	who := "没登录"
	signedIn := false
	if a.bili != nil && a.bili.signedIn {
		signedIn = true
		who = biliFirstNonEmpty(a.bili.account.Name, "已登录")
	}
	row("哔哩哔哩账号", who, func() {
		if !signedIn {
			if ui.Button(c.Key("bili-settings-login"), tl("登录 B 站")).Clicked() {
				a.settingsOpen = false
				a.ensureBili()
				a.biliOpenLogin()
			}
		} else if ui.Button(c.Key("bili-settings-logout"), tl("退出登录")).Clicked() {
			a.settingsOpen = false
			a.biliLogout()
		}
	})
}

func (a *app) ytAccountRow(c *ui.Context, row func(string, string, func())) {
	ytWho := "没登录"
	ytSignedIn := false
	if a.yt != nil && a.yt.signedIn {
		ytSignedIn = true
		ytWho = ytFirstNonEmpty(a.yt.account.Name, a.yt.account.Handle, "已登录")
	}
	row("YouTube 账号", ytWho, func() {
		if !ytSignedIn {
			if ui.Button(c.Key("yt-settings-login"), tl("登录 YouTube")).Clicked() {
				a.settingsOpen = false
				a.ensureYT()
				a.ytOpenLogin()
			}
		} else if ui.Button(c.Key("yt-settings-logout"), tl("退出登录")).Clicked() {
			a.settingsOpen = false
			a.ytLogout()
		}
	})
}

func (a *app) rrAccountRow(c *ui.Context, row func(string, string, func())) {
	rrWho := "没登录"
	rrSignedIn := false
	if a.rr != nil && a.rr.signedIn {
		rrSignedIn = true
		rrWho = rrFirstNonEmpty(a.rr.account.Nickname, "已登录")
		if a.rr.account.IsVIP {
			rrWho += " · VIP"
		}
	}
	row("人人视频账号", rrWho, func() {
		if !rrSignedIn {
			if ui.Button(c.Key("rr-settings-login"), tl("登录人人视频")).Clicked() {
				a.settingsOpen = false
				a.ensureRR()
				a.rrOpenLogin()
			}
		} else if ui.Button(c.Key("rr-settings-logout"), tl("退出登录")).Clicked() {
			a.settingsOpen = false
			a.rrLogout()
		}
	})
}

func (a *app) fqAccountSummaryRow(c *ui.Context, row func(string, string, func())) {
	// Never call ensureFQ() passively during settings rendering so opening
	// settings never touches the OS Keychain.
	who := "未登录（免费章节可直接阅读）"
	signedOrExpired := false
	if a.fq != nil && a.fq.svc != nil {
		st := a.fq.authStatus
		signedOrExpired = st.Authenticated || st.Expired
		switch {
		case st.Expired:
			who = "登录态已过期，请重新登录"
		case st.Authenticated && st.IsVIP:
			who = "已登录（SVIP 会员）"
		case st.Authenticated:
			who = "已登录"
		}
	}
	row("番茄小说账号", who, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c.Key("fq-acct-auth"), tl("登录 / 管理")).Clicked() {
				a.fqOpenAuthDialog()
			}
			if signedOrExpired {
				if ui.Button(c.Key("fq-acct-logout"), tl("退出")).Clicked() {
					a.fqLogout()
				}
			}
		})
	})
}

func (a *app) xmAccountRow(c *ui.Context, row func(string, string, func())) {
	// Passive read only: never call ensureXM() while rendering settings.
	who := "没登录"
	signedIn := false
	if a.xm != nil && a.xm.signedIn {
		signedIn = true
		who = xmFirstNonEmpty(a.xm.session.Nickname, "已登录")
	}
	row("喜马拉雅账号", who, func() {
		if !signedIn {
			if ui.Button(c.Key("xm-settings-login"), tl("登录喜马拉雅")).Clicked() {
				a.settingsOpen = false
				a.switchMode(modeXimalaya)
				a.xmOpenLogin()
			}
		} else if ui.Button(c.Key("xm-settings-logout"), tl("退出登录")).Clicked() {
			a.settingsOpen = false
			a.xmLogout()
		}
	})
}

func (a *app) liveAccountsSummary() string {
	huyaIn := a.ml != nil && a.livePlatformLoggedIn(a.ml, livepkg.PlatformHuya)
	douyuIn := a.ml != nil && a.livePlatformLoggedIn(a.ml, livepkg.PlatformDouyu)
	biliIn := a.bili != nil && (a.bili.signedIn || (a.bili.svc != nil && a.bili.svc.LoggedIn()))
	dyIn, _ := a.douyinAccountState()
	ytIn := a.yt != nil && a.yt.svc != nil && a.yt.svc.HasSession()
	n := 0
	for _, ok := range []bool{huyaIn, douyuIn, biliIn, dyIn, ytIn} {
		if ok {
			n++
		}
	}
	return fmt.Sprintf("虎牙 / 斗鱼 / B站 / 抖音 / YouTube · 已登录 %d / 5 平台", n)
}

// allAccountsRows lists all platform accounts in one place under 频道与账号.
func (a *app) allAccountsRows(c *ui.Context, row func(string, string, func())) {
	a.douyinAccountRow(c, row)
	a.tiktokAccountRow(c, row)
	a.biliAccountRow(c, row)
	a.ytAccountRow(c, row)
	a.hgAccountSettingsRow(c, row)
	a.rrAccountRow(c, row)
	a.fqAccountSummaryRow(c, row)
	a.xmAccountRow(c, row)
	for _, pm := range a.pluginManifests() {
		a.pluginAccountRow(c, pm, row)
	}
}

// updateRows renders the version, auto-update toggle and diagnostics in 备份与关于.
func (a *app) updateRows(c *ui.Context, row func(string, string, func())) {
	version := "开发版"
	if v := mygo.App.Version(); v != "" {
		version = "版本 " + v
	}
	diag := func() {
		row("诊断信息", "反馈问题时附上：版本、系统、显卡、最近的日志和闪退记录", func() {
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c.Key("diag-folder"), tl("打开文件夹")).Clicked() {
					if err := mygo.Shell.OpenPath(logDir()); err != nil {
						a.toast = "打不开日志文件夹：" + err.Error()
					}
				}
				if ui.Button(c.Key("diag-copy"), tl("复制")).Clicked() {
					a.copyDiagnostics()
				}
				if ui.Button(c.Key("diag-issue"), tl("一键反馈")).Clicked() {
					a.openFeedbackIssue()
				}
				if ui.Button(c.Key("github-home"), tl("GitHub 主页")).Clicked() {
					a.openInBrowser("https://github.com/margbug01/MyDouyin")
				}
			})
		})
		row("赞助开发", "MyDouyin 免费开源，喜欢的话可以在爱发电支持开发", func() {
			if ui.Button(c.Key("sponsor"), tl("爱发电")).Clicked() {
				a.openInBrowser(sponsorURL)
			}
		})
	}
	u := &a.upd
	if u.check == nil {
		row(version, "这个版本不是正式打包的，不能自动更新", nil)
		a.changelogSettingsRow(c, row)
		diag()
		return
	}
	status := ""
	switch {
	case u.checking:
		status = "正在检查…"
	case u.busy && u.progress < 1:
		status = "正在下载 " + percent(u.progress)
	case u.busy:
		status = "正在安装"
	case u.ready:
		status = "v" + u.found.Version + " 已下载好，重启后生效"
	case u.err != "":
		status = u.err
	case u.found != nil:
		status = "发现新版本 v" + u.found.Version
	case u.checkErr != "":
		status = u.checkErr
	case u.latest:
		status = "已是最新版本"
	}
	row(version, status, func() {
		checkBtn := func() {
			b := ui.Button(c.Key("check"), tl("检查更新"))
			if u.checking || u.busy {
				b.Disabled(true)
			} else if b.Clicked() {
				a.checkUpdate(true)
			}
		}
		if u.ready {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				checkBtn()
				if ui.Button(c.Key("relaunch"), tl("立即重启")).Clicked() {
					a.relaunchUpdated()
				}
			})
			return
		}
		if u.found != nil && !u.busy {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				checkBtn()
				if ui.Button(c.Key("install"), tl("查看更新")).Clicked() {
					a.settingsOpen = false
					a.openUpdateDialog()
				}
			})
			return
		}
		checkBtn()
	})
	row("自动检查更新", "启动时及每 6 小时", func() {
		ui.Switch(c.Key("autoUpdate"), &u.auto).Label(tl("自动检查更新"))
	})
	dlNote := "发现新版本就在后台下载好，只需点「重启更新」"
	if !u.auto {
		dlNote = "自动检查已关，只在手动检查到新版本时下载"
	}
	row("自动下载更新", dlNote, func() {
		if ui.Switch(c.Key("autoDownloadUpdate"), &u.autoDownload).Label(tl("自动下载更新开关")).Changed() {
			a.autoDownloadUpdate() // a version already found starts now
		}
	})
	a.changelogSettingsRow(c, row)
	diag()
}

// defaultSpeedOptions are the choices for per-mode 全局倍速 (#576).
var defaultSpeedOptions = []struct {
	value float64
	label string
}{
	{0, "记住上次"},
	{0.75, "0.75x"},
	{1, "1x"},
	{1.25, "1.25x"},
	{1.5, "1.5x"},
	{1.75, "1.75x"},
	{2, "2x"},
	{2.5, "2.5x"},
	{3, "3x"},
}

func (a *app) defaultSpeedRow(s *settingsUI, m appMode, key, a11y, note string) {
	c := s.c
	s.row("全局倍速", note, func() {
		curVal := a.defaultSpeedOf(m)
		labels := make([]string, len(defaultSpeedOptions))
		cur := defaultSpeedOptions[0].label
		for i, opt := range defaultSpeedOptions {
			labels[i] = opt.label
			if curVal == opt.value {
				cur = opt.label
			}
		}
		if curVal > 0 && cur == defaultSpeedOptions[0].label {
			cur = fmt.Sprintf("%gx", curVal)
			labels = append(labels, cur)
		}
		if trSelect(c.Key(key), &cur, labels).Width(108).Label(tl(a11y)).Changed() {
			for _, opt := range defaultSpeedOptions {
				if opt.label == cur {
					a.setDefaultSpeed(m, opt.value)
					break
				}
			}
		}
	})
}

// modeSpeeds is each mode's speed as the settings keep it: nil while every
// mode plays at 1x.
func (a *app) modeSpeeds() map[string]float64 {
	var out map[string]float64
	for i := range modeCount {
		m := appMode(i)
		sp := a.speedOf(m)
		if def := a.defaultSpeedOf(m); def > 0 {
			sp = def
		}
		if sp != 1 {
			if out == nil {
				out = map[string]float64{}
			}
			out[m.String()] = sp
		}
	}
	for id, raw := range a.pluginSpeeds {
		if sp := clampSpeed(raw); sp != 1 {
			if out == nil {
				out = map[string]float64{}
			}
			out[id] = sp
		}
	}
	return out
}
