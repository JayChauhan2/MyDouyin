// Package dy talks to Douyin's web API without a browser: requests are signed
// with a_bogus (internal/sign) and carry the cookies saved by the login step.
package dy

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"douyin/internal/media"
	"douyin/internal/sign"
)

// ua and the browser_version in baseQuery must agree; the signature carries the UA.
const ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"

const baseQuery = "device_platform=webapp&aid=6383&channel=channel_pc_web&pc_client_type=1&version_code=190500&version_name=19.5.0&cookie_enabled=true&screen_width=1920&screen_height=1080&browser_language=zh-CN&browser_platform=Win32&browser_name=Chrome&browser_version=130.0.0.0&browser_online=true&engine_name=Blink&engine_version=130.0.0.0&os_name=Windows&os_version=10&cpu_core_num=8&device_memory=8&platform=PC"

type Client struct {
	http         *http.Client
	signer       *sign.Signer
	configDir    string
	login        atomic.Pointer[login] // the cookies, which the app's page renews as it writes
	anonMu       sync.Mutex
	needAnon     atomic.Bool
	cookieSaveMu sync.Mutex
	savedCookies []byte       // last JSON written to cookies.json, to skip unchanged writes
	web          Web          // the app's Douyin page, which writes go through (write.go)
	imSeq        atomic.Int32 // the IM requests' sequence
	imRefreshFor string       // session whose next manual send needs fresh identity, under writeGate
	refresh      atomic.Int32 // the feed's page, which two lists of it share
	// replyPageUntil holds a UnixNano deadline while Replies routes through
	// pageGet, and reads Douyin holds back for verification go to the page:
	// after the page passed it, or answered replies the client could not.
	replyPageUntil atomic.Int64
	// generalVerifyUntil holds a UnixNano deadline after /general/search/single/
	// returned ErrVerify so SearchGeneralElseVideos goes straight to /search/item/
	// instead of repeatedly poking the more strictly rate-limited general endpoint.
	generalVerifyUntil atomic.Int64
	replyCooldown      time.Duration
	nowFunc            func() time.Time

	liveTTWIDMu  sync.Mutex
	liveTTWID    string
	liveTTWIDExp time.Time
}

const replyPageCooldown = 10 * time.Minute

func (c *Client) now() time.Time {
	if c.nowFunc != nil {
		return c.nowFunc()
	}
	return time.Now()
}

func (c *Client) cooldown() time.Duration {
	if c.replyCooldown > 0 {
		return c.replyCooldown
	}
	return replyPageCooldown
}

// KeepReplyPage routes Replies through pageGet for the cooldown window, and
// reads held back for verification to the page, e.g. after completing page
// verification: Douyin keeps holding back the client's then, not the page's.
func (c *Client) KeepReplyPage() {
	c.replyPageUntil.Store(c.now().Add(c.cooldown()).UnixNano())
	c.generalVerifyUntil.Store(0)
}

// onPage tells whether reads go through the page (KeepReplyPage). Out of
// it, a read held back for verification is ErrVerify without asking the
// page: its hidden view, 0x0, would bring up the captcha at that size,
// which Douyin's captcha keeps and fails as [5014][502] (#34). The app's
// verification asks it from a page laid out instead.
func (c *Client) onPage() bool { return c.now().UnixNano() < c.replyPageUntil.Load() }

// ResetReplyPage lets the next Replies call try the direct Go client again.
func (c *Client) ResetReplyPage() {
	c.replyPageUntil.Store(0)
	c.generalVerifyUntil.Store(0)
}

func (c *Client) generalBlocked() bool {
	return !c.onPage() && c.now().UnixNano() < c.generalVerifyUntil.Load()
}

// GeneralBlocked reports whether 综合 search is currently on verify cooldown.
func (c *Client) GeneralBlocked() bool {
	return c.generalBlocked()
}

func (c *Client) markGeneralVerify() {
	c.generalVerifyUntil.Store(c.now().Add(c.cooldown()).UnixNano())
}

// Video is one entry of a feed: a playable video, a live room (Live), or a
// 图文 post (Album), which has pictures and maybe music in place of PlayURL.
type Video struct {
	ID, Desc, Author string
	Public           bool   // explicit public visibility for the personal works filter
	AuthorID         string // sec_uid, which Posts takes
	AuthorUID        string // the numeric ID, which Watched takes
	AuthorHandle     string // uniqueId / @handle (TikTok profile fallback)
	AuthorFollow     int    // 0: not following, 1: following, 2: mutual
	Size             int64
	PlayURL          string   // carries audio unless ReplayAudioURLs supplies a separate track
	PlayBackupURLs   []string // backup HTTP(S) CDN addresses for PlayURL, tried on preflight failure
	ReplayAudioURLs  []string // audio track and backups for a fragmented live replay
	W, H             int
	Duration         time.Duration
	Likes, Comments  int
	Collects, Shares int
	Cover, Avatar    string // image addresses: the video's cover as the list it came in crops it, the author's picture
	Poster           string // its cover at the video's own proportions, 360p: what shows in its place before it plays
	WideCover        string // a 16:9 cover of 1760×990, which 精选 has for most of its videos; "" elsewhere
	Mix              Mix    // the series the video is an episode of, if any
	Live             *Live  // a live room in the list, which has no PlayURL
	Ad               bool   // Douyin marks it a paid ad (is_ads): 千川's 带货 promotions, games' and apps' ads
	Commerce         bool   // 挂车带货 or 商单 without is_ads: a product anchor, promotions, 星图 (#909)
	Created          time.Time
	Pinned           bool // the author pinned it atop their posts

	Liked, Saved bool // whether the user logged in has liked it and saved it (收藏)
	Recommended  bool // whether the user logged in has recommended it to friends

	AwemeType int         // Douyin's aweme_type: 0 a video, 68 (legacy 2) a 图文 post; the writes about it pass it on
	Album     *PhotoAlbum // a 图文 post's pictures and music; nil for a video or a live room

	Qualities []Quality       // the definitions to choose from, finest first; PlayURL is Douyin's 智能 pick
	Subtitles []SubtitleTrack // optional WebVTT caption tracks (e.g. TikTok subtitleInfos)

	CommentSearch SearchPrompt // the 大家都在搜 word Douyin shows atop the video's comments, if any

	Mentions []Mention // the @某人 in Desc that Douyin names, each with their sec_uid

	CoCreators []CoCreator // the 共创 Douyin names beside the author, in its order; nil for most videos
	AuthorRole string      // the author's own part in a 共创 (策划…), where co_creators names them too; "" otherwise

	Chapters []Chapter     // the 章节 Douyin marks on the progress bar, by time; nil for most videos
	Thumbs   *media.Frames // the frames shown over the progress bar where the pointer is, if Douyin gave them (big_thumbs)

	Loudness media.LoudnessMeta // the integrated loudness and peak the service measured, if it gave them
}

// CoCreator is a 共创 of a video: someone besides its author that Douyin
// names as making it, with their part in it (出镜, 后期…).
type CoCreator struct {
	User
	Role string
}

// Chapter is one 章节 of a video, as chapter_list gives it: where it starts
// and its title, the white dots on Douyin's progress bar.
type Chapter struct {
	At    time.Duration
	Title string
}

// ChapterAt is the chapter playing at t: the last one starting at or before
// it. ok is false before the first one, or when v has none.
func (v Video) ChapterAt(t time.Duration) (Chapter, bool) {
	i := sort.Search(len(v.Chapters), func(i int) bool { return v.Chapters[i].At > t })
	if i == 0 {
		return Chapter{}, false
	}
	return v.Chapters[i-1], true
}

// Mention covers a byte range in Video.Desc and identifies the tagged account.
type Mention struct {
	Start, End int
	SecUID     string
}

// IsAlbum reports whether v is a 图文 post, its pictures in place of a video.
func (v Video) IsAlbum() bool { return v.Album != nil && len(v.Album.Photos) > 0 }

// HasLivePhoto reports whether v is a 图文 post with a 实况 picture.
func (v Video) HasLivePhoto() bool {
	return v.IsAlbum() && slices.ContainsFunc(v.Album.Photos, Photo.IsLive)
}

// PageURL is v's page on Douyin: live.douyin.com for a live room,
// /vsdetail/ for a replay, /note/ for a 图文 post, /video/ otherwise.
func (v Video) PageURL() string {
	if id, ok := strings.CutPrefix(v.ID, replayPrefix); ok {
		return "https://www.douyin.com/vsdetail/" + id
	}
	if v.Live != nil {
		if v.Live.WebRID == "" {
			return ""
		}
		return "https://live.douyin.com/" + v.Live.WebRID
	}
	if v.IsAlbum() {
		return "https://www.douyin.com/note/" + v.ID
	}
	return "https://www.douyin.com/video/" + v.ID
}

// PhotoAlbum is a 图文 post: its pictures, shown one after another, and the
// music under them, if it has any.
type PhotoAlbum struct {
	Photos     []Photo
	MusicURL   string        // "" for a silent post
	MusicTitle string        // as Douyin names the music
	MusicStart time.Duration // the part of the music the post plays, from image_album_music_info;
	MusicEnd   time.Duration // MusicEnd 0 for all of it
	// MusicVolume is image_album_music_info.volume, 1 to 100; 0 where
	// Douyin gave none (a video's -1). Every 图文 post read on 2026-12-03
	// had 100.
	MusicVolume int
}

// MusicGain is the share of the player's volume the music plays at: all of
// it unless Douyin turned the music down.
func (al PhotoAlbum) MusicGain() float64 {
	if al.MusicVolume > 0 && al.MusicVolume < 100 {
		return float64(al.MusicVolume) / 100
	}
	return 1
}

// Photo is one picture of a 图文 post, its addresses on Douyin's CDN.
type Photo struct {
	URL         string // WebP, the first of url_list
	FallbackURL string // the JPEG of url_list, for a WebP that does not decode
	DownloadURL string // watermark-free download: watermark_free_download_url_list, else the JPEG of url_list
	W, H        int
	// LiveVideoURL is a 实况 (live photo) picture's short clip, if it has
	// one: an H.264 MP4 of 1.4–3 s whose sound track is silent (26 clips
	// measured on 2026-12-03), the post's music its sound.
	LiveVideoURL string
	LiveDuration time.Duration
}

// IsLive reports whether p is a 实况 picture, a clip to play over it.
func (p Photo) IsLive() bool { return p.LiveVideoURL != "" }

// silentMusic is the placeholder Douyin puts in video.play_addr of a 图文
// post without music (2026-12-02): it is no music.
const silentMusic = "images_no_sound_volume_audio_file"

// SearchPrompt is a word Douyin suggests searching, with the label it shows before it.
type SearchPrompt struct {
	Hint string // e.g. 大家都在搜, without a trailing colon
	Word string
}

const searchPromptHint = "大家都在搜"

// SubtitleTrack describes one WebVTT caption track attached to a video.
type SubtitleTrack struct {
	ID       string // optional TikTok claSubtitleID used for native subtitle translation
	Lang     string // normalized BCP-47 / TikTok language code, e.g. "zh-Hant", "en", "ja"
	Label    string // human-readable display label, e.g. "中文 (繁體)", "English"
	URL      string
	Format   string // e.g. "webvtt"
	Original bool   // true when this track is the video's original spoken-language caption
}

// Quality is a video stream with audio. Resolutions above 1080P can use
// HEVC MP4 when the machine has a decoder (#127).
type Quality struct {
	Name       string
	URL        string
	Size       int64
	BackupURLs []string
}

// login holds the formatted cookie header and tokens extracted from cookies.json.
type login struct {
	cookie, uifid, msToken, verifyFp string
	signedIn                         bool
}

func loginFromCookies(cs []Cookie) login {
	l := login{signedIn: LoggedIn(cs)}
	parts := make([]string, len(cs))
	for i, ck := range cs {
		parts[i] = ck.Name + "=" + ck.Value
		switch ck.Name {
		case "UIFID":
			l.uifid = ck.Value
		case "msToken":
			l.msToken = ck.Value
		case "s_v_web_id":
			if ck.Value != "" {
				l.verifyFp = ck.Value
			}
		}
	}
	l.cookie = strings.Join(parts, "; ")
	return l
}

func (c *Client) cookies() login {
	if l := c.login.Load(); l != nil {
		return *l
	}
	return login{}
}

func (c *Client) requestCookies() login {
	c.ensureAnonymous(context.Background())
	return c.cookies()
}

// ErrLiveEnded reports that a live room is no longer on air.
var ErrLiveEnded = errors.New("主播已下播")

// LiveStream is one quality variant advertised for a live room.
type LiveStream struct {
	Name      string // e.g. "原画", "蓝光", "超清", "高清", "标清"
	SDKKey    string // e.g. "origin", "uhd", "hd", "sd", "ld", "md"
	URL       string // primary https HLS URL
	BackupURL string // backup https HLS URL, if advertised
	// FLV and BackupFLV are the same variant as HTTP-FLV, which comes a few
	// seconds nearer the live edge than the HLS (#41).
	FLV, BackupFLV string
	// OriginalFLV is the anchor's own push, where this variant (原画) is
	// Douyin's H.264 re-encode of it: an anchor pushing HEVC gets one as
	// the web's origin, which smears as the picture moves (#888). Only a
	// player decoding HEVC plays it; the re-encode backs it up.
	OriginalFLV string
	Codec       string // normalized video codec ("h264", "hevc", or "")
	H264        bool
	Level       int
}

// Live is a room broadcasting now: its stream as HLS, which AVFoundation
// plays, over https, which an app's transport security allows.
type Live struct {
	RoomID, WebRID string // WebRID is the room's address on live.douyin.com
	OwnerID        string // numeric account ID of the host
	HLS            string
	H264HLS        string // AVPlayer-compatible HLS variant, when advertised
	DefaultQuality string
	Ended          bool
	Streams        []LiveStream // finest first
	Viewers        string       // as Douyin says it, 41 or 1.2万
	FetchedAt      time.Time    // when the stream URLs were parsed or refreshed
}

type rawStreamURL struct {
	HLS            string            `json:"hls_pull_url"`
	HLSMap         map[string]string `json:"hls_pull_url_map"`
	FLVMap         map[string]string `json:"flv_pull_url"`
	ResolutionName map[string]string `json:"resolution_name"`
	SDK            struct {
		Pull struct {
			Options struct {
				DefaultQuality struct {
					Name   string `json:"name"`
					SDKKey string `json:"sdk_key"`
				} `json:"default_quality"`
				Qualities []struct {
					Name    string `json:"name"`
					SDKKey  string `json:"sdk_key"`
					Level   int    `json:"level"`
					Disable int    `json:"disable"`
				} `json:"qualities"`
			} `json:"options"`
			Data string `json:"stream_data"`
		} `json:"pull_data"`
	} `json:"live_core_sdk_data"`
}

func httpsURL(u string) string {
	if strings.HasPrefix(u, "http://") {
		return "https://" + u[len("http://"):]
	}
	return u
}

// liveStreamName is a live URL's file name less its extension: the stream
// and its variant, which its HLS and FLV share.
func liveStreamName(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	base := path.Base(p.Path)
	return strings.TrimSuffix(base, path.Ext(base))
}

func liveKeyRank(key string) int {
	switch strings.ToLower(key) {
	case "origin", "origion":
		return 6
	case "uhd", "full_hd1":
		return 5
	case "hd", "hd1":
		return 4
	case "sd", "sd2":
		return 3
	case "ld", "sd1":
		return 2
	case "md":
		return 1
	default:
		return 0
	}
}

func liveSDKName(key string) string {
	switch strings.ToLower(key) {
	case "origin":
		return "原画"
	case "uhd":
		return "蓝光"
	case "hd":
		return "超清"
	case "sd":
		return "高清"
	case "ld":
		return "标清"
	case "md":
		return "流畅"
	default:
		return ""
	}
}

func liveMapName(key string, res map[string]string) string {
	if name := res[key]; name != "" {
		return name
	}
	switch strings.ToUpper(key) {
	case "ORIGION", "ORIGIN":
		return "原画"
	case "FULL_HD1":
		return "蓝光"
	case "HD1":
		return "超清"
	case "SD2":
		return "高清"
	case "SD1":
		return "标清"
	default:
		return ""
	}
}

func sdkParamsCodec(paramsJSON string) (codec string, isH264 bool) {
	if paramsJSON == "" {
		return "", false
	}
	var params struct {
		VCodec string `json:"VCodec"`
	}
	if json.Unmarshal([]byte(paramsJSON), &params) != nil {
		return "", false
	}
	vc := strings.ToLower(strings.TrimSpace(params.VCodec))
	switch {
	case vc == "":
		return "", false
	case strings.Contains(vc, "264") || strings.Contains(vc, "avc"):
		return "h264", true
	case strings.Contains(vc, "265") || strings.Contains(vc, "hevc") || strings.Contains(vc, "bytevc1"):
		return "hevc", false
	default:
		return vc, false
	}
}

func sdkParamsH264(paramsJSON string) bool {
	_, ok := sdkParamsCodec(paramsJSON)
	return ok
}

// liveOriginalFLV is the anchor's own push, from the room's sound-only
// variant (ao): the push's FLV with only_audio=1, which douyin.com's feed
// lists without it as 原画. The rest of the signed query stays as given.
func liveOriginalFLV(aoFLVs ...string) string {
	for _, u := range aoFLVs {
		base, query, ok := strings.Cut(u, "?")
		if !ok {
			continue
		}
		var kept []string
		audioOnly := false
		for _, kv := range strings.Split(query, "&") {
			if k, _, _ := strings.Cut(kv, "="); k == "only_audio" {
				audioOnly = true
				continue
			}
			kept = append(kept, kv)
		}
		if audioOnly {
			return httpsURL(base + "?" + strings.Join(kept, "&"))
		}
	}
	return ""
}

func parseLiveStreams(stream rawStreamURL) (streams []LiveStream, qualities []Quality, defaultQuality, hls, h264 string) {
	type rawVariant struct {
		HLS    string `json:"hls"`
		FLV    string `json:"flv"`
		Params string `json:"sdk_params"`
	}
	var sdk struct {
		Data map[string]struct {
			Main   rawVariant `json:"main"`
			Backup rawVariant `json:"backup"`
		} `json:"data"`
	}
	if stream.SDK.Pull.Data != "" {
		_ = json.Unmarshal([]byte(stream.SDK.Pull.Data), &sdk)
	}
	// flvOf is the FLV of the variant whose HLS is hls, as flv_pull_url lists
	// it: the same stream name, .flv for .m3u8.
	flvOf := func(hls string) string {
		name := liveStreamName(hls)
		for _, u := range stream.FLVMap {
			if name != "" && liveStreamName(u) == name {
				return httpsURL(u)
			}
		}
		return ""
	}
	makeStream := func(name, key string, level int, main, backup rawVariant) (LiveStream, bool) {
		primary, secondary := httpsURL(main.HLS), httpsURL(backup.HLS)
		if primary == "" && secondary == "" {
			return LiveStream{}, false
		}
		codec, isH264 := sdkParamsCodec(main.Params)
		if primary == "" {
			primary, secondary = secondary, ""
			bakCodec, bakH264 := sdkParamsCodec(backup.Params)
			if codec == "" {
				codec = bakCodec
			}
			if !isH264 {
				isH264 = bakH264
			}
		} else {
			if codec == "" {
				codec, _ = sdkParamsCodec(backup.Params)
			}
			if secondary == primary {
				secondary = ""
			}
		}
		flv, backupFLV := cmp.Or(httpsURL(main.FLV), flvOf(primary)), cmp.Or(httpsURL(backup.FLV), flvOf(secondary))
		if flv == "" || flv == backupFLV {
			flv, backupFLV = backupFLV, ""
		}
		return LiveStream{
			Name:      name,
			SDKKey:    key,
			URL:       primary,
			BackupURL: secondary,
			FLV:       flv,
			BackupFLV: backupFLV,
			Codec:     codec,
			H264:      isH264,
			Level:     level,
		}, true
	}

	original := liveOriginalFLV(sdk.Data["ao"].Main.FLV, sdk.Data["ao"].Backup.FLV)
	if len(stream.SDK.Pull.Options.Qualities) > 0 && len(sdk.Data) > 0 {
		for _, q := range stream.SDK.Pull.Options.Qualities {
			if strings.EqualFold(q.SDKKey, "ao") || q.Disable == 1 {
				continue
			}
			d, ok := sdk.Data[q.SDKKey]
			if !ok {
				continue
			}
			name := q.Name
			if name == "" {
				name = liveSDKName(q.SDKKey)
			}
			if name == "" {
				name = q.SDKKey
			}
			if st, ok := makeStream(name, q.SDKKey, q.Level, d.Main, d.Backup); ok {
				streams = append(streams, st)
			}
		}
	}
	if len(streams) == 0 && len(sdk.Data) > 0 {
		for key, d := range sdk.Data {
			if strings.EqualFold(key, "ao") {
				continue
			}
			name := liveSDKName(key)
			if name == "" {
				name = key
			}
			if st, ok := makeStream(name, key, liveKeyRank(key), d.Main, d.Backup); ok {
				streams = append(streams, st)
			}
		}
	}
	if len(streams) == 0 && len(stream.HLSMap) > 0 {
		for key, u := range stream.HLSMap {
			if u == "" || strings.EqualFold(key, "ao") {
				continue
			}
			name := liveMapName(key, stream.ResolutionName)
			if name == "" {
				name = key
			}
			streams = append(streams, LiveStream{
				Name:   name,
				SDKKey: key,
				URL:    httpsURL(u),
				FLV:    flvOf(httpsURL(u)),
				Level:  liveKeyRank(key),
			})
		}
	}

	for i := range streams {
		st := &streams[i]
		if strings.EqualFold(st.SDKKey, "origin") && original != "" && st.FLV != "" && liveStreamName(st.FLV) != liveStreamName(original) {
			st.OriginalFLV = original
		}
	}

	sort.SliceStable(streams, func(i, j int) bool {
		if streams[i].Level != streams[j].Level {
			return streams[i].Level > streams[j].Level
		}
		ri, rj := liveKeyRank(streams[i].SDKKey), liveKeyRank(streams[j].SDKKey)
		if ri != rj {
			return ri > rj
		}
		return streams[i].Name < streams[j].Name
	})

	dedup := streams[:0]
	seen := make(map[string]int, len(streams))
	for _, st := range streams {
		if idx, ok := seen[st.Name]; ok {
			if !dedup[idx].H264 && st.H264 {
				dedup[idx] = st
			}
			continue
		}
		seen[st.Name] = len(dedup)
		dedup = append(dedup, st)
	}
	streams = dedup

	if len(streams) > 0 {
		qualities = make([]Quality, len(streams))
		for i, st := range streams {
			qualities[i] = Quality{Name: st.Name, URL: st.URL}
		}
	}

	defOpt := stream.SDK.Pull.Options.DefaultQuality
	if defOpt.Name != "" || defOpt.SDKKey != "" {
		for _, st := range streams {
			if (defOpt.Name != "" && st.Name == defOpt.Name) || (defOpt.SDKKey != "" && st.SDKKey == defOpt.SDKKey) {
				defaultQuality = st.Name
				hls = st.URL
				break
			}
		}
		if defaultQuality == "" {
			defaultQuality = defOpt.Name
		}
	}

	for _, st := range streams {
		if st.H264 && st.URL != "" {
			h264 = st.URL
			break
		}
	}
	if h264 == "" {
		h264 = liveH264(stream.SDK.Pull.Data)
	}

	if hls == "" {
		hls = stream.HLS
		for _, q := range []string{"SD2", "HD1"} { // HD1 last: the finest a 1080p screen needs
			if u := stream.HLSMap[q]; u != "" {
				hls = u
			}
		}
		hls = httpsURL(hls)
	}
	if hls == "" && len(streams) > 0 {
		hls = streams[0].URL
	}
	if hls == "" {
		hls = h264
	}
	return streams, qualities, defaultQuality, hls, h264
}

// room decodes a live room. A feed's entry may be a room that has ended,
// whose status is not 2; the live list's say 0 and are all on air.
func room(raw []byte, onAir bool) (Video, bool) {
	v, ok := decodeRoom(raw, onAir)
	if !ok || v.Live.HLS == "" {
		return Video{}, false
	}
	return v, true
}

// decodeRoom also accepts room previews without a stream. Clicking them
// fetches the current stream by WebRID through LiveRoom.
func decodeRoom(raw []byte, onAir bool) (v Video, ok bool) {
	var r struct {
		ID     string `json:"id_str"`
		Status int
		Title  string
		WebRID flexID `json:"web_rid"`
		Cover  addr
		Owner  struct {
			ID       string `json:"id_str"`
			Nickname string
			SecUID   string `json:"sec_uid"`
			WebRID   flexID `json:"web_rid"`
			Avatar   addr   `json:"avatar_thumb"`
			Follow   struct {
				Status int `json:"follow_status"`
			} `json:"follow_info"`
		}
		Stats struct {
			Viewers string `json:"user_count_str"`
		}
		Stream rawStreamURL `json:"stream_url"`
	}
	if json.Unmarshal(raw, &r) != nil || (r.Status != 2 && !(onAir && r.Status == 0)) {
		return v, false
	}
	webRID := firstNonEmpty(string(r.Owner.WebRID), string(r.WebRID))
	streams, qualities, defaultQuality, hls, h264 := parseLiveStreams(r.Stream)
	return Video{ID: "live:" + r.ID, Desc: r.Title, Author: r.Owner.Nickname, AuthorID: r.Owner.SecUID,
		AuthorUID: r.Owner.ID, AuthorFollow: r.Owner.Follow.Status,
		Cover: r.Cover.first(), Poster: r.Cover.first(), Avatar: r.Owner.Avatar.first(), Qualities: qualities,
		Live: &Live{RoomID: r.ID, WebRID: webRID, OwnerID: r.Owner.ID,
			HLS: hls, H264HLS: h264, DefaultQuality: defaultQuality, Streams: streams, Viewers: r.Stats.Viewers,
			FetchedAt: time.Now()}}, true
}

func liveH264(streamData string) string {
	var sdk struct {
		Data map[string]struct {
			Main struct {
				HLS    string
				Params string `json:"sdk_params"`
			}
			Backup struct {
				HLS    string
				Params string `json:"sdk_params"`
			}
		}
	}
	if json.Unmarshal([]byte(streamData), &sdk) != nil {
		return ""
	}
	// Douyin often sends HEVC in MPEG-TS, which AVPlayer treats as audio-only.
	// The SDK lists the video codec per quality. The "ao" variant is audio-only.
	for _, q := range []string{"origin", "uhd", "hd", "sd", "ld", "md"} {
		d, ok := sdk.Data[q]
		if !ok {
			continue
		}
		if d.Main.HLS != "" && sdkParamsH264(d.Main.Params) {
			return httpsURL(d.Main.HLS)
		}
		if d.Backup.HLS != "" && (sdkParamsH264(d.Backup.Params) || sdkParamsH264(d.Main.Params)) {
			return httpsURL(d.Backup.HLS)
		}
	}
	return ""
}

// Mix is a series of videos an author groups (合集), and the episode a video is of it.
type Mix struct {
	ID, Name         string
	Episode, Updated int  // this video's episode, and how many there are so far
	IsSeries         bool // true for official Douyin short dramas (/aweme/v1/web/series/*)
}

// New loads the cookies the login step saved; without them the client is anonymous.
func New() (*Client, error) {
	dir, err := defaultConfigDir()
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{}
	if dt, ok := http.DefaultTransport.(*http.Transport); ok && dt != nil {
		tr = dt.Clone()
	}
	return NewAt(dir, tr)
}

func NewAt(configDir string, tr *http.Transport) (*Client, error) {
	tr.MaxIdleConns = 32
	tr.MaxIdleConnsPerHost = 16
	c := &Client{http: &http.Client{Timeout: 60 * time.Second, Transport: tr}, signer: sign.New(ua), configDir: configDir}
	err := c.ReloadCookies()
	if err == nil {
		return c, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		log.Print("dy: startup cookies.json missing")
	} else {
		log.Printf("dy: ignore unreadable cookies.json (%T)", err)
	}
	if !c.loadCachedDevice() {
		c.needAnon.Store(true)
	}
	return c, nil
}

func defaultConfigDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Douyin"), nil
}

// cookieFile is where the login's cookies are kept, as the app's page has them.
func cookieFile() (string, error) {
	dir, err := defaultConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "cookies.json"), nil
}

func (c *Client) cookieFilePath() (string, error) {
	if c.configDir != "" {
		return filepath.Join(c.configDir, "cookies.json"), nil
	}
	return cookieFile()
}

// SignedIn reports whether the client holds a saved user login session.
func (c *Client) SignedIn() bool {
	if c == nil {
		return false
	}
	return c.cookies().signedIn
}

// SavedCookies returns the unexpired cookies of the active profile. Keep the
// domain, path and security flags for restoring the same WebView session.
func (c *Client) SavedCookies() ([]Cookie, error) {
	path, err := c.cookieFilePath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cookies []Cookie
	if err := json.Unmarshal(raw, &cookies); err != nil {
		return nil, err
	}
	count, hadSession := len(cookies), LoggedIn(cookies)
	now := time.Now().Unix()
	cookies = slices.DeleteFunc(cookies, func(ck Cookie) bool { return ck.Expires > 0 && ck.Expires <= now })
	state := "missing"
	if LoggedIn(cookies) {
		state = "present"
	} else if hadSession {
		state = "expired"
	}
	log.Printf("dy: cookies.json count=%d expired=%d session=%s", count, count-len(cookies), state)
	return cookies, nil
}

// ReloadCookies reads the login's cookies again, as SaveCookies leaves them.
func (c *Client) ReloadCookies() error {
	cookies, err := c.SavedCookies()
	if err != nil {
		return err
	}
	l := loginFromCookies(cookies)
	c.login.Store(&l)
	c.needAnon.Store(l.cookie == "")
	return nil
}

// ttwidRegister is where a logged-out client gets its device cookie.
var ttwidRegister = "https://ttwid.bytedance.com/ttwid/union/register/"

// device is the device cookie a logged-out client keeps from run to run. The
// recommend feed leaves out what it already served a device: on a new device
// each run, 35 of 45 videos were ones the run before had, on the same one
// none (#147, 2026-12-05, 8 pages each).
type device struct {
	TTWID   string    `json:"ttwid"`
	Expires time.Time `json:"expires"`
}

func (c *Client) deviceFilePath() (string, error) {
	dir := c.configDir
	if dir == "" {
		var err error
		if dir, err = defaultConfigDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "device.json"), nil
}

const anonRegisterTimeout = 10 * time.Second

func (c *Client) loadCachedDevice() bool {
	file, err := c.deviceFilePath()
	if err != nil {
		return false
	}
	var d device
	if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &d) == nil && d.TTWID != "" && time.Until(d.Expires) > 24*time.Hour {
		c.login.CompareAndSwap(nil, &login{cookie: "ttwid=" + d.TTWID})
		c.needAnon.Store(false)
		return true
	}
	return false
}

// ensureAnonymous lazily registers a device cookie (ttwid) on the first
// request when startup had neither cookies.json nor a cached device.json.
func (c *Client) ensureAnonymous(ctx context.Context) {
	if !c.needAnon.Load() || c.http == nil {
		return
	}
	c.anonMu.Lock()
	defer c.anonMu.Unlock()
	if !c.needAnon.Load() || c.cookies().cookie != "" {
		c.needAnon.Store(false)
		return
	}
	if c.loadCachedDevice() {
		return
	}
	c.registerAnonymous(ctx, nil)
}

// refreshAnonymous shares a single registration across requests refused on the same device.
func (c *Client) refreshAnonymous(stale login) {
	c.anonMu.Lock()
	defer c.anonMu.Unlock()
	previous := c.login.Load()
	if previous != nil && previous.cookie != stale.cookie {
		return
	}
	c.registerAnonymous(context.Background(), previous)
}

func (c *Client) registerAnonymous(parent context.Context, previous *login) {
	ctx, cancel := context.WithTimeout(parent, anonRegisterTimeout)
	defer cancel()
	body := `{"region":"cn","aid":1768,"needFid":false,"service":"www.ixigua.com","migrate_info":{"ticket":"","source":"node"},"cbUrlProtocol":"https","union":true}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ttwidRegister, strings.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return
	}
	resp.Body.Close()
	for _, ck := range resp.Cookies() {
		if ck.Name != "ttwid" || ck.Value == "" {
			continue
		}
		// A QR login can finish while the registration request is in flight.
		if !c.login.CompareAndSwap(previous, &login{cookie: "ttwid=" + ck.Value}) {
			return
		}
		c.needAnon.Store(false)
		expires := ck.Expires
		if ck.MaxAge > 0 {
			expires = time.Now().Add(time.Duration(ck.MaxAge) * time.Second)
		}
		if file, err := c.deviceFilePath(); err == nil && !expires.IsZero() {
			b, _ := json.Marshal(device{TTWID: ck.Value, Expires: expires})
			writePrivate(file, b) // not kept, the next run registers anew
		}
		return
	}
}

func randString(n int, set string) string {
	b := make([]byte, n)
	for i := range b {
		x, _ := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		b[i] = set[x.Int64()]
	}
	return string(b)
}

const (
	alnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	token = alnum + "-_"
)

// Get calls a GET endpoint of www.douyin.com with extra (already encoded) query
// parameters, and returns the body.
func (c *Client) Get(path, extra string) ([]byte, error) {
	return c.call("GET", path, extra, "")
}

// call is Get with any method and a form body, which a_bogus signs too, and
// any headers more.
func (c *Client) call(method, path, extra, body string, more ...http.Header) ([]byte, error) {
	return c.callWithLogin(c.requestCookies(), method, path, extra, body, more...)
}

func (c *Client) callJSONContext(ctx context.Context, method, path, extra, body string, v interface{ code() int }) error {
	c.ensureAnonymous(ctx)
	b, err := c.callWithLoginContext(ctx, c.cookies(), method, path, extra, body)
	return decodeReply(path, b, err, v)
}

func (c *Client) callWithLogin(l login, method, path, extra, body string, more ...http.Header) ([]byte, error) {
	return c.callWithLoginContext(context.Background(), l, method, path, extra, body, more...)
}

func (c *Client) callWithLoginContext(ctx context.Context, l login, method, path, extra, body string, more ...http.Header) ([]byte, error) {
	q := baseQuery
	// The IM sticker and strategy catalogs use the Douyin app ID. Trending GIFs use the web ID.
	if path == "/aweme/v1/web/im/strategy/config" || path == "/aweme/v1/web/im/resource/list/aggregation/" {
		q = strings.Replace(q, "&aid=6383&", "&aid=1128&", 1)
	}
	if len(more) == 0 {
		// A request signed with the ticket guard (guard.go) comes back empty with a made-up verifyFp.
		fp := l.verifyFp
		if fp == "" {
			fp = "verify_" + strconv.FormatInt(time.Now().UnixMilli(), 36) + "_" + randString(8, alnum) + "_" + randString(4, alnum) + "_" + randString(4, alnum) + "_" + randString(4, alnum) + "_" + randString(12, alnum)
		}
		q += "&verifyFp=" + url.QueryEscape(fp) + "&fp=" + url.QueryEscape(fp)
	}
	if extra != "" {
		q += "&" + extra
	}
	ms := l.msToken
	if ms == "" {
		ms = randString(107, token)
	}
	q += "&msToken=" + url.QueryEscape(ms)
	q += "&a_bogus=" + url.QueryEscape(c.signer.Sign(q, body))
	req, err := http.NewRequestWithContext(ctx, method, "https://www.douyin.com"+path+"?"+q, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	if method == "POST" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", "https://www.douyin.com/")
	req.Header.Set("Cookie", l.cookie)
	if l.uifid != "" {
		// Douyin's gateway (ArgusSecurityPlugin) refuses a user's posts with 403
		// "Uifid Not Found" without uifid, then "Signature Not Found" without x-tt-argus.
		// shortcut: the gateway does not check x-tt-argus's value yet (as MediaCrawler
		// found); once it does, compute x-secsdk-web-signature instead.
		req.Header.Set("uifid", l.uifid)
		req.Header.Set("x-tt-argus", "1")
	}
	for _, h := range more {
		for k, v := range h {
			req.Header[k] = v
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if path == imUploadConfigPath {
		if pe := passportDecision(resp.Header.Get("X-Tt-Verify-Passport-Decision")); pe != nil {
			return nil, pe
		}
	}
	b, err := io.ReadAll(resp.Body)
	switch {
	case err != nil:
	case resp.StatusCode == http.StatusForbidden && path == videoDetailPath:
		err = &VideoForbiddenError{SignedIn: hasLoggedInOrTicketGuardCookie(l.cookie)}
	case resp.StatusCode == http.StatusForbidden:
		err = &GatewayForbiddenError{Path: path, Status: resp.Status}
	case resp.StatusCode != 200:
		if path == "/aweme/v1/web/user/profile/self/" {
			log.Printf("dy: login profile HTTP %d", resp.StatusCode)
		}
		err = fmt.Errorf("dy: %s %s", path, resp.Status)
	case resp.Header.Get("X-Vc-Bdturing-Parameters") != "":
		err = ErrVerify
	}
	return b, err
}

// CheckLogin asks Douyin over HTTP whether cs holds a live login, without
// opening a browser page. A non-nil error means the check was inconclusive.
func (c *Client) CheckLogin(cs []Cookie) (bool, error) {
	b, err := c.callWithLogin(loginFromCookies(cs), "GET", "/aweme/v1/web/user/profile/self/", "", "")
	if err != nil {
		return false, err
	}
	if len(b) == 0 {
		log.Print("dy: empty login check reply")
		return false, errors.New("dy: empty login check reply")
	}
	var r struct {
		Code *int `json:"status_code"`
		User *struct {
			SecUID string `json:"sec_uid"`
		} `json:"user"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return false, err
	}
	if r.Code == nil {
		return false, errors.New("dy: login check missing status_code")
	}
	switch {
	case *r.Code == 0 && r.User != nil && r.User.SecUID != "":
		return true, nil
	case *r.Code == 8 || (*r.Code == 0 && (r.User == nil || r.User.SecUID == "")):
		return false, nil
	default:
		log.Printf("dy: login check status %d", *r.Code)
		return false, fmt.Errorf("dy: login check status %d", *r.Code)
	}
}

// ErrVerify is an answer held back until the device passes Douyin's
// verification, a captcha its page shows (X-Vc-Bdturing-Parameters, of
// type verify; comment replies got it, 2026-11-17): neither signing again
// nor logging in again passes it. The answer is empty, or, as search's
// after some ten searches in a row, status 0 with nothing found
// (search_nil_type verify_check, 2026-11-29).
var ErrVerify = errors.New("抖音要求先完成验证")

// VerifyError is ErrVerify with the read Douyin held back, as a page asks
// it: fetched from a Douyin page the user can see, it brings the
// verification up there to pass (#761).
type VerifyError struct{ URL string }

func (e *VerifyError) Error() string { return ErrVerify.Error() }
func (e *VerifyError) Unwrap() error { return ErrVerify }

// heldBack names the read in an ErrVerify.
func heldBack(err error, path, query string) error {
	if _, ok := errors.AsType[*VerifyError](err); ok || !errors.Is(err, ErrVerify) {
		return err
	}
	return &VerifyError{URL: "https://www.douyin.com" + pagePath(path, query)}
}

type addr struct {
	URLs []string `json:"url_list"`
	W    int      `json:"width"`
	H    int      `json:"height"`
	Size int64    `json:"data_size"`
}

type qualityClass struct {
	name      string
	minShort  int
	minLong   int
	allowH265 bool
}

var qualityClasses = []qualityClass{
	{name: "8K", minShort: 4320, minLong: 7680, allowH265: true},
	{name: "4K", minShort: 2000, minLong: 3840, allowH265: true},
	{name: "2K", minShort: 1400, minLong: 2560, allowH265: true},
	{name: "1080P", minShort: 1080},
	{name: "720P", minShort: 720},
	{name: "540P", minShort: 540},
}

func matchQualityClass(w, h int) (qualityClass, bool) {
	short, long := min(w, h), max(w, h)
	for _, cl := range qualityClasses {
		if short >= cl.minShort || (cl.minLong > 0 && long >= cl.minLong) {
			return cl, true
		}
	}
	return qualityClass{}, false
}

// playURL is the address of an H.264 stream with audio for 智能, plus the
// selectable definitions (8K through 540P). The top play_addr can
// be 1080p and 100 MB+ for a long video, so 智能 picks the smallest H.264 mp4
// of at least 540p; dash gears have no audio. 2K and up accept muxed H.265 mp4
// when no H.264 gear exists for that resolution and hevc says this machine
// decodes it: without a decoder Windows fails it with 0xc00d5212 (#127).
func playURL(top addr, gears []struct {
	Name   string `json:"gear_name"`
	H265   int    `json:"is_h265"`
	Format string // "dash" for a picture without its sound
	Addr   addr   `json:"play_addr"`
}, hevc bool) (u string, best addr, qs []Quality) {
	find := func(a addr) string {
		for _, u := range a.URLs {
			if strings.Contains(u, "aweme/v1/play") {
				return u
			}
		}
		return ""
	}
	smaller := func(cand, have addr) bool {
		if have.Size == 0 {
			return cand.Size > 0
		}
		return cand.Size > 0 && cand.Size < have.Size
	}
	bestSize := int64(0)
	h264ByClass := map[string]addr{}
	h265ByClass := map[string]addr{}
	for _, g := range gears {
		// A dash gear is the picture alone without audio.
		if g.Format == "dash" || find(g.Addr) == "" {
			continue
		}
		cl, ok := matchQualityClass(g.Addr.W, g.Addr.H)
		if !ok {
			continue
		}
		if g.H265 == 0 {
			if strings.HasPrefix(g.Name, "adapt") {
				continue
			}
			if bestSize == 0 || (g.Addr.Size > 0 && g.Addr.Size < bestSize) {
				best, bestSize = g.Addr, g.Addr.Size
			}
			if have, exists := h264ByClass[cl.name]; !exists || smaller(g.Addr, have) {
				h264ByClass[cl.name] = g.Addr
			}
		} else if hevc && cl.allowH265 && g.Format == "mp4" {
			if have, exists := h265ByClass[cl.name]; !exists || smaller(g.Addr, have) {
				h265ByClass[cl.name] = g.Addr
			}
		}
	}
	if bestSize == 0 {
		best = top
	}
	for _, cl := range qualityClasses {
		if a, ok := h264ByClass[cl.name]; ok {
			pu := find(a)
			qs = append(qs, Quality{Name: cl.name, URL: pu, Size: a.Size, BackupURLs: playBackupURLs(a, pu)})
		} else if a, ok := h265ByClass[cl.name]; ok {
			pu := find(a)
			qs = append(qs, Quality{Name: cl.name, URL: pu, Size: a.Size, BackupURLs: playBackupURLs(a, pu)})
		}
	}
	return find(best), best, qs
}

func playBackupURLs(a addr, primary string) []string {
	var out []string
	seen := map[string]bool{strings.TrimSpace(primary): true}
	for _, raw := range a.URLs {
		u := strings.TrimSpace(raw)
		if u == "" || seen[u] {
			continue
		}
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

type aweme struct {
	ID   string `json:"aweme_id"`
	Room *struct {
		Raw string `json:"rawdata"`
	} `json:"cell_room"` // a live room, in place of a video
	Visibility struct {
		Private flexID `json:"private_status"`
		Part    flexID `json:"part_see"`
	} `json:"status"`
	Type   int  `json:"aweme_type"`
	Ads    bool `json:"is_ads"`
	Images []struct {
		addr                    // url_list: WebP, WebP, JPEG (2026-12-02, 470 of 470)
		CleanDownload []string  `json:"watermark_free_download_url_list"`
		Video         *struct { // a 实况 picture's clip
			PlayAddr addr `json:"play_addr"`
			Duration int  `json:"duration"`
			Gears    []struct {
				H265    int  `json:"is_h265"`
				ByteVC1 int  `json:"is_bytevc1"`
				Addr    addr `json:"play_addr"`
			} `json:"bit_rate"`
		} `json:"video"`
	} `json:"images"` // a 图文 post's pictures
	Music *struct {
		Title   string
		PlayURL addr `json:"play_url"`
	} `json:"music"`
	AlbumMusic *struct {
		Begin  int `json:"begin_time"` // ms
		End    int `json:"end_time"`
		Volume int `json:"volume"` // 100 on 图文 posts, -1 on videos
	} `json:"image_album_music_info"`
	Desc        string
	Created     int64 `json:"create_time"`
	Digged      int   `json:"user_digged"`
	Saved       int   `json:"collect_stat"`
	Recommended int   `json:"user_recommend_status"` // 2: recommended by the signed-in user
	Top         int   `json:"is_top"`
	Author      struct {
		Nickname     string
		UID          string `json:"uid"`
		SecUID       string `json:"sec_uid"`
		Avatar       addr   `json:"avatar_thumb"`
		FollowStatus int    `json:"follow_status"`
	}
	Video struct {
		Duration int    `json:"duration"`
		Meta     string `json:"meta"` // JSON in a string; see parseVideoMetaLoudness
		Cover    addr   `json:"cover"`
		Origin   addr   `json:"origin_cover"`
		Wide     addr   `json:"universal_cover_horizontal169_big"`
		PlayAddr addr   `json:"play_addr"`
		Gears    []struct {
			Name   string `json:"gear_name"`
			H265   int    `json:"is_h265"`
			Format string
			Addr   addr `json:"play_addr"`
		} `json:"bit_rate"`
		Thumbs []media.BigThumb `json:"big_thumbs"` // read 2026-12-07: a 5:57 video had 119 frames of 136×240 every 3.003 s on 5 sheets of 5×5
	}
	Mix *struct {
		ID     string `json:"mix_id"`
		Name   string `json:"mix_name"`
		Statis struct {
			Episode int `json:"current_episode"`
			Updated int `json:"updated_to_episode"`
		} `json:"statis"`
	} `json:"mix_info"`
	Series *struct {
		ID    flexID `json:"series_id"`
		Name  string `json:"series_name"`
		Stats struct {
			Episode int `json:"current_episode"`
			Updated int `json:"updated_to_episode"`
		} `json:"stats"`
	} `json:"series_info"`
	Stats struct {
		Likes    int `json:"digg_count"`
		Comments int `json:"comment_count"`
		Collects int `json:"collect_count"`
		Shares   int `json:"share_count"`
	} `json:"statistics"`
	SuggestWords struct {
		List []struct {
			Hint  string `json:"hint_text"`
			Scene string
			Words []struct{ Word string }
		} `json:"suggest_words"`
	} `json:"suggest_words"`

	Extra []commentExtra `json:"text_extra"` // the #话题 and @某人 spans of Desc, as a comment's

	ChapterList []struct {
		Desc      string `json:"desc"`
		Timestamp int64  `json:"timestamp"` // ms from the start
	} `json:"chapter_list"` // null on a video without chapters (2026-12-07)

	Cooperation struct { // read 2026-12-15 from the feed: the author is not among them
		CoCreators []struct {
			UID          string `json:"uid"`
			SecUID       string `json:"sec_uid"`
			Nickname     string
			Avatar       addr   `json:"avatar_thumb"`
			Role         string `json:"role_title"`
			FollowStatus int    `json:"follow_status"`
		} `json:"co_creators"`
	} `json:"cooperation_info"`

	commerceMarks // 挂车带货 and 商单 marks beyond is_ads (#909)
}

// coCreators are a's 共创 with an account to open, each once, and the
// author's own part in it. The author stays out of the list should Douyin
// name them too, by sec_uid or by uid: they are the video's author, never a
// 共创 beside themselves (#1055).
func (a aweme) coCreators() (out []CoCreator, authorRole string) {
	seen := map[string]bool{a.Author.SecUID: true}
	for _, x := range a.Cooperation.CoCreators {
		if x.SecUID != "" && x.SecUID == a.Author.SecUID || x.UID != "" && x.UID == a.Author.UID {
			authorRole = cmp.Or(authorRole, strings.TrimSpace(x.Role))
			continue
		}
		if x.SecUID == "" || seen[x.SecUID] {
			continue
		}
		seen[x.SecUID] = true
		out = append(out, CoCreator{
			User: User{ID: x.SecUID, UID: x.UID, Name: x.Nickname, Avatar: x.Avatar.first(), FollowStatus: x.FollowStatus},
			Role: strings.TrimSpace(x.Role),
		})
	}
	return out, authorRole
}

// chapters is a's chapter_list in order of time, the untitled left out.
func (a aweme) chapters() []Chapter {
	var out []Chapter
	for _, c := range a.ChapterList {
		if t := strings.TrimSpace(c.Desc); t != "" && c.Timestamp >= 0 {
			out = append(out, Chapter{At: time.Duration(c.Timestamp) * time.Millisecond, Title: t})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

// commentSearchPrompt is the word suggested atop the comments (scene
// comment_top_rec), else the first one labelled 大家都在搜.
func (a aweme) commentSearchPrompt() SearchPrompt {
	var fallback SearchPrompt
	for _, s := range a.SuggestWords.List {
		var p SearchPrompt
		for _, w := range s.Words {
			if p.Word = strings.TrimSpace(w.Word); p.Word != "" {
				break
			}
		}
		if p.Word == "" {
			continue
		}
		p.Hint = firstNonEmpty(strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s.Hint), "：:")), searchPromptHint)
		if s.Scene == "comment_top_rec" {
			return p
		}
		if fallback.Word == "" && strings.Contains(s.Hint, searchPromptHint) {
			fallback = p
		}
	}
	return fallback
}

// first is an address's first URL, or "".
func (a addr) first() string {
	if len(a.URLs) == 0 {
		return ""
	}
	return a.URLs[0]
}

// mentions lists the @某人 in a's caption, each with the sec_uid Douyin gives
// it, so a mention opens the person named rather than whoever shares the
// nickname. Its offsets count UTF-16 units of Desc, as comments' text_extra
// do, and an offset inside a surrogate pair names no one.
func (a *aweme) mentions() []Mention {
	if len(a.Extra) == 0 || a.Desc == "" {
		return nil
	}
	offsets := make([]int, 0, len(a.Desc)+1)
	for i, r := range a.Desc {
		offsets = append(offsets, i)
		if r > 0xffff {
			offsets = append(offsets, -1)
		}
	}
	offsets = append(offsets, len(a.Desc))
	var out []Mention
	for _, x := range a.Extra {
		if x.Type != 0 || x.SecUID == "" || x.Start < 0 || x.End <= x.Start || x.End >= len(offsets) {
			continue
		}
		start, end := offsets[x.Start], offsets[x.End]
		if start < 0 || end <= start {
			continue
		}
		if a.Desc[start] == '@' && strings.TrimSpace(a.Desc[start+1:end]) != "" {
			out = append(out, Mention{Start: start, End: end, SecUID: x.SecUID})
		}
	}
	return out
}

// videos keeps the entries that play: videos with a play address, 图文
// posts and live rooms; ads have none.
func videos(list []aweme) []Video {
	var out []Video
	for _, a := range list {
		if a.Room != nil {
			if v, ok := room([]byte(a.Room.Raw), false); ok {
				out = append(out, v)
			}
			continue
		}
		var mix Mix
		if a.Mix != nil {
			mix = Mix{ID: a.Mix.ID, Name: a.Mix.Name, Episode: a.Mix.Statis.Episode, Updated: a.Mix.Statis.Updated}
		} else if a.Series != nil && a.Series.ID != "" {
			mix = Mix{ID: string(a.Series.ID), Name: a.Series.Name, Episode: a.Series.Stats.Episode, Updated: a.Series.Stats.Updated, IsSeries: true}
		}
		public := a.Visibility.Private == "0" && (a.Visibility.Part == "" || a.Visibility.Part == "0" || a.Visibility.Part == "false")
		v := Video{Mix: mix, Public: public, ID: a.ID, AwemeType: a.Type, Ad: a.Ads, Desc: a.Desc, Author: a.Author.Nickname, AuthorID: a.Author.SecUID, AuthorUID: a.Author.UID, AuthorFollow: a.Author.FollowStatus,
			Likes: a.Stats.Likes, Comments: a.Stats.Comments, Collects: a.Stats.Collects, Shares: a.Stats.Shares,
			Cover: a.Video.Cover.first(), Poster: firstNonEmpty(a.Video.Origin.first(), a.Video.Cover.first()), WideCover: a.Video.Wide.first(),
			Avatar: a.Author.Avatar.first(), Created: time.Unix(a.Created, 0),
			Liked: a.Digged == 1, Saved: a.Saved == 1, Recommended: a.Recommended == 2, Pinned: a.Top == 1, CommentSearch: a.commentSearchPrompt(),
			Mentions: a.mentions(), Chapters: a.chapters(), Thumbs: media.BigThumbFrames(a.Video.Thumbs),
			Commerce: a.commerce()}
		v.CoCreators, v.AuthorRole = a.coCreators()
		if album := a.album(); album != nil {
			first := album.Photos[0]
			v.Album, v.W, v.H = album, first.W, first.H
			v.Cover, v.Poster = firstNonEmpty(v.Cover, first.URL), firstNonEmpty(v.Poster, first.URL)
			out = append(out, v)
			continue
		}
		play, pa, qs := playURL(a.Video.PlayAddr, a.Video.Gears, media.SupportsHEVCHardware())
		if play == "" {
			continue
		}
		v.PlayURL, v.PlayBackupURLs, v.W, v.H, v.Size, v.Qualities = play, playBackupURLs(pa, play), pa.W, pa.H, pa.Size, qs
		v.Duration = time.Duration(a.Video.Duration) * time.Millisecond
		v.Loudness = parseVideoMetaLoudness(a.Video.Meta)
		out = append(out, v)
	}
	return out
}

// album is a's pictures and music if it is a 图文 post (images non-empty),
// else nil. A post without music (music null) has Douyin's silent
// placeholder in video.play_addr, which is no music either.
func (a aweme) album() *PhotoAlbum {
	var photos []Photo
	for _, im := range a.Images {
		if len(im.URLs) == 0 {
			continue
		}
		p := Photo{URL: im.URLs[0], W: im.W, H: im.H, FallbackURL: im.URLs[len(im.URLs)-1]}
		for _, u := range im.URLs {
			if strings.Contains(u, ".jpeg") || strings.Contains(u, ".jpg") {
				p.FallbackURL = u
				break
			}
		}
		// download_url_list carries Douyin's watermark (~tplv-dy-water-v10);
		// url_list's JPEG is watermark-free at full resolution.
		p.DownloadURL = firstNonEmpty(append(slices.Clone(im.CleanDownload), p.FallbackURL, p.URL)...)
		// A 实况 picture is one with a clip: live_photo_type, 1 on most, is
		// missing on some (clip_type 3), which tells nothing more.
		if im.Video != nil {
			p.LiveVideoURL = im.Video.PlayAddr.first()
			for _, g := range im.Video.Gears { // H.264 first, as videos play it: HEVC needs hardware Windows may lack
				if g.H265 == 0 && g.ByteVC1 == 0 && g.Addr.first() != "" {
					p.LiveVideoURL = g.Addr.first()
					break
				}
			}
			p.LiveDuration = time.Duration(im.Video.Duration) * time.Millisecond
		}
		photos = append(photos, p)
	}
	if len(photos) == 0 {
		return nil
	}
	al := &PhotoAlbum{Photos: photos}
	if a.Music != nil {
		al.MusicTitle = a.Music.Title
		for _, u := range slices.Concat(a.Music.PlayURL.URLs, a.Video.PlayAddr.URLs) {
			if u != "" && !strings.Contains(u, silentMusic) {
				al.MusicURL = u
				break
			}
		}
	}
	if m := a.AlbumMusic; m != nil && al.MusicURL != "" {
		if m.End > m.Begin && m.Begin >= 0 {
			al.MusicStart, al.MusicEnd = time.Duration(m.Begin)*time.Millisecond, time.Duration(m.End)*time.Millisecond
		}
		if m.Volume > 0 && m.Volume <= 100 {
			al.MusicVolume = m.Volume
		}
	}
	return al
}

// metaFloat is a number Douyin sends bare or in a string ("-11.7"); ok tells
// a value that came from one that was absent or unreadable.
type metaFloat struct {
	v  float64
	ok bool
}

func (f *metaFloat) UnmarshalJSON(b []byte) error {
	if v, err := strconv.ParseFloat(strings.Trim(string(b), `"`), 64); err == nil {
		*f = metaFloat{v, true}
	}
	return nil
}

func (f metaFloat) or(g metaFloat) metaFloat {
	if f.ok {
		return f
	}
	return g
}

// parseVideoMetaLoudness reads the loudness Douyin measured from video.meta,
// which the feed sends as JSON in a string, with numbers in strings:
//
//	{"loudness":"-11.7","peak":"1","volume_info":"{\"Loudness\":-11.7,\"Peak\":1,\"Metrics\":{\"Loudness\":{\"Integrated\":-11.66}}}"}
//
// volume_info, JSON in a string or an object, is the finer measure and wins.
// Its Metrics.RMSStats.Peak is on another scale and is not read.
func parseVideoMetaLoudness(raw string) media.LoudnessMeta {
	if !strings.Contains(raw, "oudness") { // loudness, Loudness
		return media.LoudnessMeta{}
	}
	var m struct {
		Loudness   metaFloat       `json:"loudness"`
		Peak       metaFloat       `json:"peak"`
		VolumeInfo json.RawMessage `json:"volume_info"`
	}
	if json.Unmarshal([]byte(raw), &m) != nil {
		return media.LoudnessMeta{}
	}
	var vi struct {
		Loudness metaFloat `json:"Loudness"`
		Peak     metaFloat `json:"Peak"`
		Metrics  struct {
			Loudness struct {
				Integrated metaFloat `json:"Integrated"`
			} `json:"Loudness"`
		} `json:"Metrics"`
	}
	if b := m.VolumeInfo; len(b) > 0 {
		if b[0] == '"' {
			var s string
			if json.Unmarshal(b, &s) == nil {
				b = []byte(s)
			}
		}
		_ = json.Unmarshal(b, &vi) // a broken volume_info leaves the top-level fields
	}
	lufs := vi.Metrics.Loudness.Integrated.or(vi.Loudness).or(m.Loudness)
	if !lufs.ok {
		return media.LoudnessMeta{}
	}
	return media.NewLoudnessMeta(lufs.v, vi.Peak.or(m.Peak).v)
}

// getJSON calls Get and decodes the body into v, which must carry status_code.
func (c *Client) getJSON(path, extra string, v interface{ code() int }) error {
	return c.callJSON("GET", path, extra, "", v)
}

// getJSONOrPage is getJSON that asks the app's page (pageGet) when the client
// is answered empty, refused by Douyin's gateway for a signed-in login lacking
// page cookies (e.g. Android WebView sign-in without UIFID, #862/#1324), or
// held back for Douyin's verification while reads go through the page (onPage).
func (c *Client) getJSONOrPage(path, q string, v interface{ code() int }) error {
	_, err := c.getJSONOrPageTracked(path, q, v)
	return err
}

func (c *Client) getJSONOrPageTracked(path, q string, v interface{ code() int }) (usedPage bool, err error) {
	l := c.requestCookies()
	b, err := c.callWithLogin(l, "GET", path, q, "")
	_, forbidden := errors.AsType[*VideoForbiddenError](err)
	_, gateway := errors.AsType[*GatewayForbiddenError](err)
	empty := err == nil && len(b) == 0
	blocked := forbidden || errors.Is(err, ErrVerify)
	verified := c.web != nil && c.onPage()
	switch {
	case verified && (blocked || empty):
		usedPage = true
		b, err = c.pageGet(path, q)
	case (gateway || (forbidden && hasLoggedInOrTicketGuardCookie(l.cookie))) && c.web != nil:
		// The gateway refuses a login whose cookies lack what the official
		// page adds (UIFID on an Android WebView sign-in, #862); the page
		// signs and sends its own cookies.
		usedPage = true
		b, err = c.pageGet(path, q)
	case path == videoDetailPath && (blocked || empty) && !hasLoggedInOrTicketGuardCookie(l.cookie):
		c.refreshAnonymous(l)
		b, err = c.callWithLogin(c.cookies(), "GET", path, q, "")
	case empty && c.web != nil:
		usedPage = true
		b, err = c.pageGet(path, q)
	}
	if err == nil && path == videoDetailPath && len(b) == 0 {
		return usedPage, ErrVerify
	}
	return usedPage, decodeReply(path, b, err, v)
}

// callJSON calls an endpoint with a form body, if any, and decodes the reply into v.
func (c *Client) callJSON(method, path, extra, body string, v interface{ code() int }) error {
	b, err := c.call(method, path, extra, body)
	return decodeReply(path, b, err, v)
}

func decodeReply(path string, b []byte, err error, v interface{ code() int }) error {
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return fmt.Errorf("dy: %s: empty reply (signature or login refused)", path)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("dy: %s: %w", path, err)
	}
	if s := v.code(); s != 0 {
		return fmt.Errorf("dy: %s: status %d", path, s)
	}
	return nil
}

type status struct {
	Code int `json:"status_code"`
}

func (s status) code() int { return s.Code }

type awemeList struct {
	status
	List []aweme `json:"aweme_list"`
}

// CommentSearchPrompt asks Douyin for a word to suggest atop a video's
// comments, for a video whose feed entry carried none. The reply has no
// status_code, which decodes as 0.
func (c *Client) CommentSearchPrompt(videoID string) (SearchPrompt, error) {
	var r struct {
		status
		Data []struct{ Words []struct{ Word string } }
	}
	if err := c.getJSON("/aweme/v1/web/api/suggest_words/", fmt.Sprintf("business_id=30068&from_group_id=%s&count=5", url.QueryEscape(videoID)), &r); err != nil {
		return SearchPrompt{}, err
	}
	for _, d := range r.Data {
		for _, w := range d.Words {
			if word := strings.TrimSpace(w.Word); word != "" {
				return SearchPrompt{Hint: searchPromptHint, Word: word}, nil
			}
		}
	}
	return SearchPrompt{}, nil
}

// Feed returns the next page of the recommend feed: about 6 videos when
// logged in, 2 on the first call. Ads come in it, marked Ad. It carries no 图文
// posts, whatever video_type_select says: Douyin's own page gets none either
// (#69).
func (c *Client) Feed() ([]Video, error) {
	n := c.refresh.Add(1)
	var r awemeList
	if err := c.getJSON("/aweme/v1/web/tab/feed/", fmt.Sprintf("count=10&refresh_index=%d&video_type_select=1&aweme_pc_rec_raw_data=%%7B%%7D&globalwid=&pull_type=0", n), &r); err != nil {
		return nil, err
	}
	return videos(r.List), nil
}

// A Pager returns the next page of a list each call, and an empty page after
// the last. Pages are fetched until one has an entry, as ads and photo posts
// are dropped and can make up a whole page.
type Pager[T any] func() ([]T, error)

// pager makes a Pager of fetch, which returns a page and whether more follow.
func pager[T any](fetch func() ([]T, bool, error)) Pager[T] {
	done := false
	return func() ([]T, error) {
		for !done {
			page, more, err := fetch()
			if err != nil {
				return nil, err
			}
			done = !more
			if len(page) > 0 {
				return page, nil
			}
		}
		return nil, nil
	}
}

const searchPath = "/aweme/v1/web/search/item/"

// statusSearchNeedsLogin is the status Search gets with no login's cookies
// (seen 2026-11-30: the same search with them returns videos).
const statusSearchNeedsLogin = 2483

// SearchFilterRow is a row of the search page's 筛选: the query key it sets
// and its options, each its label and the value Douyin's page sends; the
// first is 不限. Always rows go in 综合's filter_selected even at 不限.
type SearchFilterRow struct {
	Label, Key  string
	Options     [][2]string
	Always      bool
	GeneralOnly bool // 综合's only, which 视频 has none of
}

// SearchFilterRows are 筛选's rows as Douyin's search page has them, their
// values as its page sent them (seen 2026-12-16, #858).
var SearchFilterRows = [...]SearchFilterRow{
	{Label: "排序依据", Key: "sort_type", Always: true, Options: [][2]string{{"综合排序", "0"}, {"最新发布", "2"}, {"最多点赞", "1"}}},
	{Label: "发布时间", Key: "publish_time", Always: true, Options: [][2]string{{"不限", "0"}, {"一天内", "1"}, {"一周内", "7"}, {"半年内", "180"}}},
	{Label: "视频时长", Key: "filter_duration", Options: [][2]string{{"不限", ""}, {"1分钟以下", "0-1"}, {"1-5分钟", "1-5"}, {"5分钟以上", "5-10000"}}},
	{Label: "搜索范围", Key: "search_range", Options: [][2]string{{"不限", "0"}, {"关注的人", "3"}, {"最近看过", "1"}, {"还未看过", "2"}}},
	{Label: "内容形式", Key: "content_type", GeneralOnly: true, Options: [][2]string{{"不限", "0"}, {"视频", "1"}, {"图文", "2"}}},
}

// SearchFilter is what 筛选 picked: for each of SearchFilterRows, the index
// of its option. The zero SearchFilter filters nothing.
type SearchFilter [len(SearchFilterRows)]int

// query is f as a search asks it: 综合 as one JSON filter_selected, 视频
// each row its own key, without 内容形式.
func (f SearchFilter) query(general bool) string {
	var set bool
	for i, r := range SearchFilterRows {
		set = set || f[i] != 0 && (general || !r.GeneralOnly)
	}
	if !set {
		return "is_filter_search=0"
	}
	if !general {
		q := url.Values{"is_filter_search": {"1"}}
		for i, r := range SearchFilterRows {
			if !r.GeneralOnly {
				q.Set(r.Key, r.Options[f[i]][1])
			}
		}
		return q.Encode()
	}
	var sel []string
	for i, r := range SearchFilterRows {
		if r.Always || f[i] != 0 {
			sel = append(sel, strconv.Quote(r.Key)+":"+strconv.Quote(r.Options[f[i]][1]))
		}
	}
	return "is_filter_search=1&filter_selected=" + url.QueryEscape("{"+strings.Join(sel, ",")+"}")
}

func searchQuery(keyword string, f SearchFilter, offset int) string {
	return fmt.Sprintf("search_channel=aweme_video_web&keyword=%s&search_source=normal_search&query_correct_type=1&%s&offset=%d&count=10", url.QueryEscape(keyword), f.query(false), offset)
}

// SearchVerifyPath is Search's first page as the app's page asks it, to pass
// Douyin's verification on when Search gives ErrVerify.
func SearchVerifyPath(keyword string, f SearchFilter) string {
	return pagePath(searchPath, searchQuery(keyword, f, 0))
}

// Search pages through the videos found for keyword, as the search page's
// 视频 tab lists them, filtered by f. Held back for Douyin's verification, it
// asks the app's page, as Comments does, and is ErrVerify while the page is
// held back too.
func (c *Client) Search(keyword string, f SearchFilter) Pager[Video] {
	return searchPager(c, searchPath, func(offset int) string { return searchQuery(keyword, f, offset) }, searchVideos)
}

const generalSearchPath = "/aweme/v1/web/general/search/single/"

func generalSearchQuery(keyword string, f SearchFilter, offset int) string {
	first := 0
	if offset == 0 {
		first = 1
	}
	return fmt.Sprintf("search_channel=aweme_general&enable_history=%d&keyword=%s&search_source=normal_search&query_correct_type=1&%s&from_group_id=&offset=%d&count=10&need_filter_settings=%d&list_type=single", first, url.QueryEscape(keyword), f.query(true), offset, first)
}

// SearchGeneralVerifyPath is SearchGeneral's first page as the app's page asks it.
func SearchGeneralVerifyPath(keyword string, f SearchFilter) string {
	return pagePath(generalSearchPath, generalSearchQuery(keyword, f, 0))
}

// SearchGeneral pages through what the search page's 综合 tab finds for
// keyword, Douyin's own default and better matched than 视频 (#358): its
// videos and 图文, and those of the 合集 cards among them. Its cards of
// accounts and related words are left out: SearchUsers has the accounts. It
// needs no more than Search does and passes verification as Search does
// (seen 2026-12-08). f filters it as 筛选 does.
func (c *Client) SearchGeneral(keyword string, f SearchFilter) Pager[Video] {
	return searchPager(c, generalSearchPath, func(offset int) string { return generalSearchQuery(keyword, f, offset) }, searchVideos)
}

// searchGeneralMinYield is the minimum number of videos expected from
// SearchGeneral before SearchGeneralElseVideos tops up from /search/item/
// when general search runs out early after non-video cards are stripped.
const searchGeneralMinYield = 10

// SearchGeneralElseVideos is SearchGeneral for those that cannot show Douyin's
// verification, which 综合 asks for sooner than 视频 does (seen 2026-12-08:
// 视频 answered while 综合 was held back). When 综合 hits ErrVerify (on any page),
// it puts 综合 on cooldown so consecutive searches go straight to Search without
// poking the throttled endpoint again, and seamlessly continues via Search
// without duplicating already-returned video IDs. If 综合 fails on its first
// page with a non-login error or runs dry after yielding too few videos, it
// also falls back to Search.
func (c *Client) SearchGeneralElseVideos(keyword string) Pager[Video] {
	usingVideos := c.generalBlocked()
	var next Pager[Video]
	if usingVideos {
		next = c.Search(keyword, SearchFilter{})
	} else {
		next = c.SearchGeneral(keyword, SearchFilter{})
	}
	first := true
	yielded := 0
	seen := map[string]bool{}
	filter := func(vs []Video) []Video {
		out := make([]Video, 0, len(vs))
		for _, v := range vs {
			if v.ID != "" {
				if seen[v.ID] {
					continue
				}
				seen[v.ID] = true
			}
			out = append(out, v)
			if !v.IsAlbum() {
				yielded++
			}
		}
		return out
	}
	return func() ([]Video, error) {
		for {
			vs, err := next()
			if !usingVideos {
				switch {
				case errors.Is(err, ErrVerify):
					c.markGeneralVerify()
					first = false
					usingVideos = true
					next = c.Search(keyword, SearchFilter{})
					continue
				case first && err != nil && !errors.Is(err, ErrNeedLogin):
					first = false
					usingVideos = true
					next = c.Search(keyword, SearchFilter{})
					continue
				case err == nil && len(vs) == 0 && (first || yielded < searchGeneralMinYield):
					first = false
					usingVideos = true
					next = c.Search(keyword, SearchFilter{})
					continue
				}
			}
			first = false
			if err != nil || len(vs) == 0 {
				return nil, err
			}
			if out := filter(vs); len(out) > 0 {
				return out, nil
			}
		}
	}
}

// searchEntry is a search's entry: a video (type 1), a 合集 card of some
// (type 16, 综合 only), or grouped sub-cards carrying aweme items; others
// have none.
type searchEntry struct {
	Aweme *aweme  `json:"aweme_info"`
	List  []aweme `json:"aweme_list"`
	Mix   struct {
		Items []aweme `json:"mix_items"`
	} `json:"aweme_mix_info"`
	SubCards []struct {
		CardInfo *struct {
			Aweme *aweme `json:"aweme_info"`
		} `json:"card_info"`
	} `json:"sub_card_list"`
}

func searchVideos(es []searchEntry) []Video {
	var list []aweme
	seen := map[string]bool{}
	add := func(a aweme) {
		if a.ID != "" {
			if seen[a.ID] {
				return
			}
			seen[a.ID] = true
		}
		list = append(list, a)
	}
	for _, e := range es {
		if e.Aweme != nil {
			add(*e.Aweme)
		}
		for _, a := range e.List {
			add(a)
		}
		for _, a := range e.Mix.Items {
			add(a)
		}
		for _, sc := range e.SubCards {
			if sc.CardInfo != nil && sc.CardInfo.Aweme != nil {
				add(*sc.CardInfo.Aweme)
			}
		}
	}
	return videos(list)
}

const liveSearchPath = "/aweme/v1/web/live/search/"

func liveSearchQuery(keyword string, offset int) string {
	return fmt.Sprintf("search_channel=aweme_live&keyword=%s&search_source=normal_search&query_correct_type=1&is_filter_search=0&from_group_id=&offset=%d&count=15&list_type=single", url.QueryEscape(keyword), offset)
}

// SearchLiveVerifyPath is SearchLive's first page as the app's page asks it.
func SearchLiveVerifyPath(keyword string) string {
	return pagePath(liveSearchPath, liveSearchQuery(keyword, 0))
}

// SearchLive pages through the rooms on air found for keyword, as the search
// page's 直播 tab lists them: each entry's rawdata is the room as the live
// list has it, stream_url included (seen 2026-12-03). It needs a login and
// passes verification as Search does.
func (c *Client) SearchLive(keyword string) Pager[Video] {
	type entry struct {
		Type  int
		Lives struct {
			Raw string `json:"rawdata"`
		}
	}
	next := searchPager(c, liveSearchPath, func(offset int) string { return liveSearchQuery(keyword, offset) }, func(es []entry) []Video {
		var out []Video
		for _, e := range es {
			if e.Type != 1 {
				continue
			}
			if v, ok := room([]byte(e.Lives.Raw), false); ok {
				out = append(out, v)
			}
		}
		return out
	})
	checked := false
	return func() ([]Video, error) {
		if !checked {
			checked = true
			if cur := c.cookies(); cur.verifyFp == "" {
				c.refreshLiveSearchLogin(cur)
			}
		}
		before := c.cookies()
		vs, err := next()
		if errors.Is(err, ErrVerify) && c.refreshLiveSearchLogin(before) {
			return next()
		}
		return vs, err
	}
}

// refreshLiveSearchLogin refreshes the client's active session from the live
// web page or cookies.json when SearchLive lacks verifyFp or hits verify_check.
// Keeping Cookie and verifyFp as one atomic snapshot avoids mixing tokens
// across accounts or leaking disk cookies into explicit-login calls.
func (c *Client) refreshLiveSearchLogin(prev login) bool {
	if after := c.cookies(); after.cookie != "" && (after.verifyFp != prev.verifyFp || (after.signedIn && after.cookie != prev.cookie)) {
		return true
	}
	if c.web != nil {
		c.SyncCookies()
		if after := c.cookies(); after.cookie != "" && (after.verifyFp != prev.verifyFp || after.cookie != prev.cookie) {
			return true
		}
	}
	if c.configDir == "" {
		return false
	}
	cur := c.login.Load()
	cookies, err := c.SavedCookies()
	if err != nil || len(cookies) == 0 {
		return false
	}
	l := loginFromCookies(cookies)
	if l.verifyFp == prev.verifyFp && l.cookie == prev.cookie {
		return false
	}
	if !c.login.CompareAndSwap(cur, &l) {
		after := c.cookies()
		return after.cookie != "" && (after.verifyFp != prev.verifyFp || after.cookie != prev.cookie)
	}
	c.needAnon.Store(false)
	return true
}

const maxEmptySearchPages = 2

// searchPager pages through a search endpoint by the cursor each page gives
// the next; later pages carry the search_id the first one returned. keep
// turns a page's entries into what it shows.
func searchPager[T any](c *Client, path string, query func(offset int) string, keep func([]T) []Video) Pager[Video] {
	offset, id, empty := 0, "", 0
	return pager(func() ([]Video, bool, error) {
		var r struct {
			status
			Data    []T
			HasMore int `json:"has_more"`
			Cursor  int `json:"cursor"`
			Extra   struct {
				LogID string `json:"logid"`
			}
			Nil struct {
				Type string `json:"search_nil_type"`
				Item string `json:"search_nil_item"`
			} `json:"search_nil_info"`
		}
		q := query(offset)
		if id != "" {
			q += "&search_id=" + url.QueryEscape(id)
		}
		if err := c.getJSONOrPage(path, q, &r); err != nil {
			if r.Code == statusSearchNeedsLogin {
				return nil, false, ErrNeedLogin
			}
			return nil, false, err
		}
		switch {
		case r.Nil.Type == "verify_check" || r.Nil.Item == "verify_check":
			return nil, false, ErrVerify
		case r.Nil.Type == "need_login":
			return nil, false, ErrNeedLogin
		}
		out := keep(r.Data)
		if len(out) == 0 {
			empty++
		} else {
			empty = 0
		}
		more := r.HasMore != 0 && r.Cursor > offset && empty < maxEmptySearchPages
		offset = r.Cursor
		if id == "" {
			id = r.Extra.LogID
		}
		return out, more, nil
	})
}

// SearchUsers returns the first accounts found for keyword, as 综合's row of
// users atop the videos. Because Douyin's search index can lag behind live
// start by 10+ minutes, top offline-looking matches are cross-checked against
// real-time user profile status (#1301).
func (c *Client) SearchUsers(keyword string) ([]User, error) {
	users, _, err := c.searchUsers(keyword)
	if err != nil || len(users) == 0 {
		return users, err
	}
	return c.enrichSearchUsersLive(context.Background(), keyword, users), nil
}

// SearchMention resolves an unstructured mention only when the search returned
// a complete set and exactly one distinct account has the requested nickname.
func (c *Client) SearchMention(name string) (User, error) {
	users, complete, err := c.searchUsers(name)
	if err != nil || !complete {
		return User{}, err
	}
	var match User
	for _, u := range users {
		if !strings.EqualFold(u.Name, name) {
			continue
		}
		if u.ID == "" || (match.ID != "" && match.ID != u.ID) {
			return User{}, nil
		}
		match = u
	}
	return match, nil
}

func (c *Client) searchUsers(keyword string) ([]User, bool, error) {
	var r struct {
		status
		HasMore json.RawMessage `json:"has_more"`
		List    []struct {
			U profile `json:"user_info"`
		} `json:"user_list"`
		Nil struct {
			Type string `json:"search_nil_type"`
			Item string `json:"search_nil_item"`
		} `json:"search_nil_info"`
	}
	q := "search_channel=aweme_user_web&search_source=normal_search&query_correct_type=1&is_filter_search=0&from_group_id=&offset=0&count=10&keyword=" + url.QueryEscape(keyword)
	if err := c.getJSONOrPage("/aweme/v1/web/discover/search/", q, &r); err != nil {
		if r.Code == statusSearchNeedsLogin {
			return nil, false, ErrNeedLogin
		}
		return nil, false, err
	}
	switch {
	case r.Nil.Type == "verify_check" || r.Nil.Item == "verify_check":
		return nil, false, ErrVerify
	case r.Nil.Type == "need_login":
		return nil, false, ErrNeedLogin
	}
	out := make([]User, len(r.List))
	for i, x := range r.List {
		out[i] = x.U.user()
	}
	complete := string(r.HasMore) == "0" || string(r.HasMore) == "false"
	return out, complete, nil
}

// Suggest returns what the search box suggests for what is typed in it.
func (c *Client) Suggest(keyword string) ([]string, error) {
	var r struct {
		status
		List []struct{ Content string } `json:"sug_list"`
	}
	if err := c.getJSON("/aweme/v1/web/search/sug/", "source=aweme_video_web&history_list=&keyword="+url.QueryEscape(keyword), &r); err != nil {
		return nil, err
	}
	var out []string
	for _, s := range r.List {
		if s.Content != "" {
			out = append(out, s.Content)
		}
	}
	return out, nil
}

// Profile reads the account with the given sec_uid: its counts, 抖音号 and region.
func (c *Client) Profile(secUID string) (User, error) {
	return c.ProfileContext(context.Background(), secUID)
}

// ProfileContext is Profile with a request context.
func (c *Client) ProfileContext(ctx context.Context, secUID string) (User, error) {
	var r struct {
		status
		User profile
	}
	q := "publish_video_strategy_type=2&source=channel_pc_web&personal_center_strategy=1&sec_user_id=" + url.QueryEscape(secUID)
	if err := c.callJSONContext(ctx, "GET", "/aweme/v1/web/user/profile/other/", q, "", &r); err != nil {
		return User{}, err
	}
	if r.User.SecUID == "" {
		return User{}, errors.New("dy: no such account")
	}
	u := r.User.user()
	if r.User.LiveStatus == 1 && u.Live == nil && r.User.RoomID != "" && r.User.RoomID != "0" {
		if v, err := c.liveRoomReflowPreview(ctx, r.User.RoomID, u.ID); err == nil {
			v.Author = firstNonEmpty(v.Author, u.Name)
			v.AuthorID = firstNonEmpty(v.AuthorID, u.ID)
			v.AuthorUID = firstNonEmpty(v.AuthorUID, u.UID)
			v.Avatar = firstNonEmpty(v.Avatar, u.Avatar)
			v.AuthorFollow = max(v.AuthorFollow, u.FollowStatus)
			u.Live = &v
		}
	}
	return u, nil
}

// profile is an account as the profile and the user search give it.
type profile struct {
	SecUID       string `json:"sec_uid"`
	Nickname     string
	Signature    string
	Avatar       addr `json:"avatar_thumb"`
	Following    int  `json:"following_count"`
	Followers    int  `json:"follower_count"`
	Liked        int  `json:"total_favorited"`
	Works        int  `json:"aweme_count"`
	Saves        int  `json:"favoriting_count"`
	UID          string
	UniqueID     string          `json:"unique_id"`
	ShortID      string          `json:"short_id"`
	Place        string          `json:"ip_location"`
	FollowStatus int             `json:"follow_status"`
	LiveStatus   int             `json:"live_status"`
	RoomID       string          `json:"room_id_str"`
	RoomData     json.RawMessage `json:"room_data"`
}

func (p profile) user() User {
	handle := p.UniqueID
	if handle == "" {
		handle = p.ShortID
	}
	u := User{ID: p.SecUID, Name: p.Nickname, Signature: p.Signature, Avatar: p.Avatar.first(), Works: p.Works, Saves: p.Saves,
		Following: p.Following, Followers: p.Followers, Liked: p.Liked, UID: p.UID,
		Handle: handle, Place: strings.TrimPrefix(p.Place, "IP属地："), FollowStatus: p.FollowStatus}
	if p.LiveStatus != 1 || len(p.RoomData) == 0 {
		return u
	}
	raw := bytes.TrimSpace([]byte(p.RoomData))
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return u
	}
	if raw[0] == '"' {
		var data string
		if json.Unmarshal(raw, &data) != nil {
			return u
		}
		raw = bytes.TrimSpace([]byte(data))
		if len(raw) == 0 {
			return u
		}
	}
	if v, ok := decodeRoom(raw, true); ok && v.Live.WebRID != "" {
		if v.Live.RoomID == "" && p.RoomID != "0" {
			v.Live.RoomID = p.RoomID
		}
		v.ID = "live:" + firstNonEmpty(v.Live.RoomID, v.Live.WebRID)
		v.Author, v.AuthorID, v.AuthorUID, v.Avatar = u.Name, u.ID, u.UID, u.Avatar
		v.AuthorFollow = u.FollowStatus
		u.Live = &v
	}
	return u
}

// Posts pages through a user's videos, with their pinned posts first.
func (c *Client) Posts(secUID string) Pager[Video] { return c.PostsFrom(secUID, 0) }

// PostsFrom is Posts begun at cursor rather than at the newest, 0 being the
// newest. Douyin's cursor is a publish time in ms, the videos published
// before it coming next, so one page reaches a video hundreds down, where
// Posts pages to it 18 at a time.
func (c *Client) PostsFrom(secUID string, cursor int64) Pager[Video] {
	return c.posts(secUID, "&publish_video_strategy_type=2", cursor)
}

// MyPostsFrom is MyPosts begun at cursor, as PostsFrom.
func (c *Client) MyPostsFrom(secUID string, cursor int64) Pager[Video] {
	return c.posts(secUID, "", cursor)
}

// PostsNewer pages upward from afterMs (a publish time in ms) toward newer
// videos, stopping at ceilMs (inclusive of its second when > 0) or at the
// author's newest videos (including pinned posts when ceilMs == 0). Each call
// returns a contiguous newest-first batch immediately newer than the previous
// boundary and reports whether more newer videos may remain above it.
// hintSpanMs hints the time span of one page around afterMs (0 uses a default).
func (c *Client) PostsNewer(secUID string, afterMs, ceilMs, hintSpanMs int64) func() ([]Video, bool, error) {
	return c.postsNewer(secUID, "&publish_video_strategy_type=2", afterMs, ceilMs, hintSpanMs)
}

// MyPostsNewer is MyPosts paged upward from afterMs, as PostsNewer.
func (c *Client) MyPostsNewer(secUID string, afterMs, ceilMs, hintSpanMs int64) func() ([]Video, bool, error) {
	return c.postsNewer(secUID, "", afterMs, ceilMs, hintSpanMs)
}

// MyPosts pages through the logged-in user's own videos, whose secUID it
// takes: with the strategy the web page asks others' with, they come back
// none (8 against 0 on 2026-11-16).
func (c *Client) MyPosts(secUID string) Pager[Video] { return c.MyPostsFrom(secUID, 0) }

func (c *Client) posts(secUID, strategy string, cursor int64) Pager[Video] {
	return pager(func() ([]Video, bool, error) {
		var r struct {
			awemeList
			HasMore int   `json:"has_more"`
			Cursor  int64 `json:"max_cursor"`
		}
		q := fmt.Sprintf("sec_user_id=%s&max_cursor=%d&count=18&locate_query=false&show_live_replay_strategy=1&need_time_list=1&time_list_query=0&whale_cut_token=&cut_version=1%s", url.QueryEscape(secUID), cursor, strategy)
		if err := c.getJSONOrPage("/aweme/v1/web/aweme/post/", q, &r); err != nil {
			return nil, false, err
		}
		cursor = r.Cursor
		return videos(r.List), r.HasMore != 0, nil
	})
}

const (
	newerPostsDefaultSpanSec = 14 * 24 * 3600 // 14 days when no cadence hint is available
	newerPostsMinSpanSec     = 60
	newerPostsMaxSpanSec     = 365 * 24 * 3600
	newerPostsTargetBatch    = 12 // target ~4 grid rows per upward batch so one call fits has_more=0
	newerPostsMinBatch       = 6  // top up sparse windows to at least 2 grid rows when possible
	newerPostsMaxProbes      = 32 // bounds worst-case binary search across years to a 1-second window
)

// postsNewer walks Douyin's post timeline upward using bounded (min_cursor, max_cursor)
// windows: /aweme/v1/web/aweme/post/ returns up to 18 videos strictly between
// min_cursor/1000 and max_cursor/1000 in descending order, with has_more=0 once
// every video in the window fits in one page (guaranteeing zero gap to min_cursor).
func (c *Client) postsNewer(secUID, strategy string, afterMs, ceilMs, hintSpanMs int64) func() ([]Video, bool, error) {
	afterSec := afterMs / 1000
	loSec := afterSec
	hasCeil := ceilMs > 0
	ceilSec := c.now().Unix() + 86400
	if hasCeil {
		ceilSec = ceilMs/1000 + 1
	}
	spanSec := hintSpanMs / 1000
	if spanSec <= 0 {
		spanSec = newerPostsDefaultSpanSec
	}
	spanSec = max(newerPostsMinSpanSec, min(spanSec, newerPostsMaxSpanSec))

	seen := make(map[string]bool)
	done := false
	escapedUID := url.QueryEscape(secUID)

	fetchRange := func(minMs, maxMs int64) ([]Video, bool, int64, error) {
		var r struct {
			awemeList
			HasMore int   `json:"has_more"`
			Cursor  int64 `json:"max_cursor"`
		}
		var q string
		if maxMs == 0 {
			q = fmt.Sprintf("sec_user_id=%s&max_cursor=0&count=18&locate_query=false&show_live_replay_strategy=1&need_time_list=1&time_list_query=0&whale_cut_token=&cut_version=1%s", escapedUID, strategy)
		} else {
			q = fmt.Sprintf("sec_user_id=%s&max_cursor=%d&min_cursor=%d&count=18&locate_query=false&show_live_replay_strategy=1&need_time_list=0&time_list_query=0&whale_cut_token=&cut_version=1%s", escapedUID, maxMs, minMs, strategy)
		}
		if err := c.getJSONOrPage("/aweme/v1/web/aweme/post/", q, &r); err != nil {
			return nil, false, 0, err
		}
		return videos(r.List), r.HasMore != 0, r.Cursor, nil
	}

	prependUnique := func(acc *[]Video, batch []Video) int {
		var fresh []Video
		for _, v := range batch {
			if v.ID != "" && seen[v.ID] {
				continue
			}
			if v.ID != "" {
				seen[v.ID] = true
			}
			fresh = append(fresh, v)
		}
		if len(fresh) == 0 {
			return 0
		}
		*acc = append(fresh, *acc...)
		return len(fresh)
	}

	finishTop := func(acc *[]Video) error {
		if hasCeil {
			done = true
			return nil
		}
		top, _, _, err := fetchRange(0, 0)
		if err != nil {
			return err
		}
		var keep []Video
		for _, v := range top {
			if v.Pinned || (!v.Created.IsZero() && v.Created.Unix() > afterSec) {
				keep = append(keep, v)
			}
		}
		prependUnique(acc, keep)
		done = true
		return nil
	}

	return func() ([]Video, bool, error) {
		if done {
			return nil, false, nil
		}
		var acc []Video
		var upper, nextHi int64
		probes := 0
		for !done && probes < newerPostsMaxProbes {
			if loSec >= ceilSec-1 {
				if err := finishTop(&acc); err != nil {
					if len(acc) > 0 {
						return acc, true, nil
					}
					return nil, false, err
				}
				break
			}
			var hiSec int64
			if upper > 0 {
				hiSec = max(loSec+2, min(nextHi, upper))
			} else {
				hiSec = min(loSec+max(spanSec, 2), ceilSec)
				if hiSec < loSec+2 {
					hiSec = loSec + 2
				}
			}
			vs, hasMore, rMax, err := fetchRange(loSec*1000, hiSec*1000)
			probes++
			if err != nil {
				if len(acc) > 0 {
					return acc, true, nil
				}
				return nil, false, err
			}
			if !hasMore || len(vs) == 0 {
				n := prependUnique(&acc, vs)
				window := hiSec - loSec
				loSec = hiSec - 1
				if n == 0 {
					grow := min(max(spanSec, window)*4, newerPostsMaxSpanSec)
					if upper > 0 && loSec < upper-1 {
						nextHi = min(loSec+max(grow, 2), upper)
					} else {
						upper = 0
						spanSec = max(newerPostsMinSpanSec, grow)
					}
				} else {
					upper = 0
					est := window * newerPostsTargetBatch / int64(n)
					spanSec = max(newerPostsMinSpanSec, min(est, newerPostsMaxSpanSec))
				}
				if loSec >= ceilSec-1 {
					continue
				}
				if len(acc) >= newerPostsMinBatch || (len(acc) > 0 && probes >= 4) {
					break
				}
				continue
			}

			// More than one page lies in (loSec, hiSec): narrow below the oldest
			// item returned so the next probe converges on items contiguous with loSec.
			oldestMs := rMax
			if oldestMs <= 0 || oldestMs >= hiSec*1000 {
				oldestMs = vs[len(vs)-1].Created.UnixMilli()
			}
			oldestSec := oldestMs / 1000
			if oldestSec <= loSec+1 || hiSec <= loSec+2 {
				// >18 videos share a single second (or the server ignored narrowing):
				// drain downward inside (loSec, hiSec) within the remaining probe budget.
				sameSec := append([]Video(nil), vs...)
				cur := rMax
				for hasMore && probes < newerPostsMaxProbes && cur > 0 && cur < hiSec*1000 {
					moreVS, hm, nextC, err := fetchRange(loSec*1000, cur)
					probes++
					if err != nil || len(moreVS) == 0 {
						break
					}
					sameSec = append(sameSec, moreVS...)
					if !hm || nextC <= 0 || nextC >= cur {
						break
					}
					cur, hasMore = nextC, hm
				}
				prependUnique(&acc, sameSec)
				loSec = hiSec - 1
				upper = 0
				if loSec < ceilSec-1 && len(acc) >= newerPostsMinBatch {
					break
				}
				continue
			}

			pageSpan := hiSec - oldestSec
			cand := loSec + (oldestSec-loSec)/2
			if pageSpan > 0 {
				if est := loSec + max(pageSpan*newerPostsTargetBatch/int64(len(vs)), 2); est < cand {
					cand = est
				}
			}
			cand = max(loSec+2, min(cand, oldestSec))
			if cand >= hiSec {
				cand = max(loSec+2, loSec+(hiSec-loSec)/2)
			}
			upper = oldestSec
			nextHi = cand
			spanSec = max(newerPostsMinSpanSec, cand-loSec)
		}
		if !done && loSec >= ceilSec-1 {
			if err := finishTop(&acc); err != nil && len(acc) == 0 {
				return nil, false, err
			}
		}
		return acc, !done, nil
	}
}

// User is an account in a list such as the ones a user follows.
type User struct {
	ID, Name, Signature string // ID is the sec_uid
	Avatar              string // the picture's address

	Following, Followers, Liked int    // the counts of a profile, which Self and Profile fill in
	Works, Saves                int    // its videos and its 收藏, which the same fill in
	UID                         string // the numeric ID, which Self and Profile fill in
	Handle, Place               string // 抖音号 and IP属地, which the same fill in
	FollowStatus                int    // 0: not following, 1: following, 2: mutual
	Live                        *Video // a room the account is broadcasting in now

	// Nickname is, in a chat, the account's own name, where Name is the
	// user's remark for it if they gave one (#830).
	Nickname string
}

// Self returns the logged-in user.
func (c *Client) Self() (User, error) {
	var r struct {
		status
		User profile // the same profile another account's is read from
	}
	if err := c.getJSON("/aweme/v1/web/user/profile/self/", "", &r); err != nil {
		return User{}, err
	}
	if r.User.SecUID == "" {
		return User{}, ErrNeedLogin
	}
	return r.User.user(), nil
}

// Following pages through the accounts secUID follows.
func (c *Client) Following(secUID string) Pager[User] {
	offset := 0
	return pager(func() ([]User, bool, error) {
		var r struct {
			status
			List    []profile `json:"followings"`
			HasMore bool      `json:"has_more"`
		}
		q := fmt.Sprintf("user_id=&sec_user_id=%s&offset=%d&min_time=0&max_time=0&count=20&source_type=4&gps_access=0&address_book_access=0", url.QueryEscape(secUID), offset)
		if err := c.getJSONOrPage("/aweme/v1/web/user/following/list/", q, &r); err != nil {
			return nil, false, err
		}
		out := make([]User, len(r.List))
		for i, u := range r.List {
			out[i] = u.user()
		}
		offset += len(out)
		return out, r.HasMore && len(out) > 0, nil
	})
}

// Followers pages through the accounts following secUID, newest first, each
// page from the min_time the last one answered. The first page can come back
// empty with more to come (seen 2026-12-02): its min_time is where the list
// starts.
func (c *Client) Followers(secUID string) Pager[User] {
	var maxTime int64
	sourceType := 2
	return pager(func() ([]User, bool, error) {
		var r struct {
			status
			List    []profile `json:"followers"`
			HasMore bool      `json:"has_more"`
			MinTime int64     `json:"min_time"`
		}
		q := fmt.Sprintf("user_id=&sec_user_id=%s&offset=0&min_time=0&max_time=%d&count=20&source_type=%d&gps_access=0&address_book_access=0", url.QueryEscape(secUID), maxTime, sourceType)
		if err := c.getJSONOrPage("/aweme/v1/web/user/follower/list/", q, &r); err != nil {
			return nil, false, err
		}
		out := make([]User, len(r.List))
		for i, p := range r.List {
			out[i] = p.user()
		}
		more := r.HasMore && r.MinTime != 0 && r.MinTime != maxTime
		maxTime, sourceType = r.MinTime, 1
		return out, more, nil
	})
}

// CommentPic is a picture or sticker carried by a comment.
type CommentPic struct {
	Thumb                 string // medium or thumbnail URL for the comment list
	Origin                string // full-resolution (or animated) URL for viewing
	Sticker               bool
	StickerID, StickerURI string
	StickerType           int
}

// Full returns Origin if present, otherwise Thumb.
func (p CommentPic) Full() string {
	if p.Origin != "" {
		return p.Origin
	}
	return p.Thumb
}

// Comment is a comment on a video, or a reply to one.
type Comment struct {
	ID, Author, Text, Place string // Place is the region Douyin shows, as 广东
	AuthorID                string // the commenter's sec_uid, for opening their profile
	AuthorHandle            string // uniqueId / @handle (TikTok profile fallback)
	Avatar                  string // the author's picture
	ReplyTo                 string // in a reply to a reply, whom it answers
	ReplyToID               string // the answered user's sec_uid, when Douyin includes it
	Likes, Replies          int
	Time                    time.Time
	Liked                   bool         // the user logged in has liked it
	Pics                    []CommentPic // pictures it carries, its images then its sticker; Text has its [表情] (Emojis)
	Links                   []CommentLink
	// Replies the list shows under a top-level comment: a reply insert_ids
	// asks for comes under its thread's comment, the only place a liked
	// reply's notice leads to its thread (#1160).
	Shown []string
}

// comment is a comment as the lists give it.
type comment struct {
	CID   flexID
	Text  string
	Extra []commentExtra `json:"text_extra"`
	User  struct {
		Nickname string
		SecUID   string `json:"sec_uid"`
		Avatar   addr   `json:"avatar_thumb"`
	}
	Likes         int    `json:"digg_count"`
	Replies       int    `json:"reply_comment_total"`
	Time          int64  `json:"create_time"`
	Place         string `json:"ip_label"`
	ReplyTo       string `json:"reply_to_username"`
	ReplyToSecUID string `json:"reply_to_user_sec_id"`
	Digged        int    `json:"user_digged"`
	Images        []struct {
		Medium addr `json:"medium_url"`
		Thumb  addr `json:"thumb_url"`
		Origin addr `json:"origin_url"`
	} `json:"image_list"`
	Sticker *DMSticker
	Shown   []struct{ CID flexID } `json:"reply_comment"`
}

func (x comment) comment() Comment {
	cm := Comment{ID: string(x.CID), Author: x.User.Nickname, AuthorID: x.User.SecUID, Avatar: x.User.Avatar.first(), Text: x.Text, Place: x.Place,
		ReplyTo: x.ReplyTo, ReplyToID: x.ReplyToSecUID,
		Likes: x.Likes, Replies: x.Replies, Time: time.Unix(x.Time, 0), Liked: x.Digged != 0, Links: x.links()}
	for _, r := range x.Shown {
		cm.Shown = append(cm.Shown, string(r.CID))
	}
	for _, im := range x.Images {
		thumb := firstNonEmpty(im.Medium.first(), im.Thumb.first(), im.Origin.first())
		origin := firstNonEmpty(im.Origin.first(), thumb)
		if thumb != "" {
			cm.Pics = append(cm.Pics, CommentPic{Thumb: thumb, Origin: origin})
		}
	}
	if x.Sticker != nil {
		s := x.Sticker
		static, animated := firstNonEmpty(s.Static.URLs...), firstNonEmpty(s.Animated.URLs...)
		thumb, origin := firstNonEmpty(static, animated), firstNonEmpty(animated, static)
		if thumb != "" {
			cm.Pics = append(cm.Pics, CommentPic{Thumb: thumb, Origin: origin, Sticker: true, StickerID: s.stickerID(), StickerURI: s.Static.URI, StickerType: s.StickerType})
		}
	}
	return cm
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

// Emoji is a Douyin inline text emoji, as [微笑], in official display order.
type Emoji struct {
	Name string
	URL  string
}

// EmojiList returns Douyin's emojis in official order.
func (c *Client) EmojiList() ([]Emoji, error) {
	var r struct {
		status
		List []struct {
			Name string `json:"display_name"`
			URL  addr   `json:"emoji_url"`
		} `json:"emoji_list"`
	}
	const path = "/aweme/v1/web/emoji/list"
	if c.web != nil && c.onPage() {
		// Right after its verification, Douyin answers the page that passed
		// it, not the client: asking it directly would be held back (#761).
		b, err := c.pageGet(path, "")
		if err := decodeReply(path, b, err, &r); err != nil {
			return nil, err
		}
	} else if err := c.getJSON(path, "", &r); err != nil {
		return nil, err
	}
	out := make([]Emoji, 0, len(r.List))
	seen := make(map[string]bool, len(r.List))
	for _, e := range r.List {
		if u := e.URL.first(); e.Name != "" && u != "" && !seen[e.Name] {
			seen[e.Name] = true
			out = append(out, Emoji{Name: e.Name, URL: u})
		}
	}
	return out, nil
}

// Emojis are Douyin's emoji, the pictures of the names comments write them
// with, as [微笑].
func (c *Client) Emojis() (map[string]string, error) {
	list, err := c.EmojiList()
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(list))
	for _, e := range list {
		m[e.Name] = e.URL
	}
	return m, nil
}

// Comments pages through a video's comments, as Douyin orders them.
func (c *Client) Comments(videoID string) Pager[Comment] {
	return c.CommentsAt(videoID, "")
}

// CommentsAt requests a specific comment on the first page. The server may
// omit it, for example after deletion. Later pages use the usual cursor.
func (c *Client) CommentsAt(videoID, target string) Pager[Comment] {
	const path = "/aweme/v1/web/comment/list/"
	cursor := 0
	return pager(func() (_ []Comment, _ bool, err error) {
		var r struct {
			status
			List    []comment `json:"comments"`
			Cursor  int       `json:"cursor"`
			HasMore int       `json:"has_more"`
		}
		id := ""
		if cursor == 0 {
			id = target
		}
		q := fmt.Sprintf("aweme_id=%s&cursor=%d&count=20&item_type=0&insert_ids=%s&whale_cut_token=&cut_version=1&rcFT=", url.QueryEscape(videoID), cursor, url.QueryEscape(id))
		defer func() { err = heldBack(err, path, q) }()
		if err := c.getJSONOrPage(path, q, &r); err != nil {
			return nil, false, err
		}
		out := make([]Comment, len(r.List))
		for i, x := range r.List {
			out[i] = x.comment()
		}
		more := r.HasMore != 0 && r.Cursor > cursor
		cursor = r.Cursor
		return out, more, nil
	})
}

// Replies pages through the replies to a comment of a video. Their endpoint
// wants the ticket guard's headers (guard.go): without the material, or
// with it gone stale (an empty answer), the app's page gives it again and
// the endpoint is asked once more; if it still answers empty, it falls back
// to pageGet in the WebView. Held back for verification, it is ErrVerify
// (onPage).
func (c *Client) Replies(videoID, commentID string) Pager[Comment] {
	return c.RepliesAt(videoID, commentID, "")
}

// RepliesAt asks for target within commentID's thread on the first page.
func (c *Client) RepliesAt(videoID, commentID, target string) Pager[Comment] {
	const path = "/aweme/v1/web/comment/list/reply/"
	cursor := 0
	return pager(func() (_ []Comment, _ bool, err error) {
		q := fmt.Sprintf("item_id=%s&comment_id=%s&cut_version=1&cursor=%d&count=20&item_type=0", url.QueryEscape(videoID), url.QueryEscape(commentID), cursor)
		if cursor == 0 && target != "" {
			q += "&insert_ids=" + url.QueryEscape(target)
		}
		defer func() { err = heldBack(err, path, q) }()
		var b []byte
		usedPage := false
		for try := 0; try < 2 && len(b) == 0; try++ {
			if c.onPage() {
				var err error
				if b, err = c.pageGet(path, q); err != nil {
					return nil, false, err
				}
				usedPage = true
				break
			}
			h, err := c.guardHeaders(path, c.now())
			if err == nil {
				if b, err = c.call("GET", path, q, "", h); err != nil {
					_, gateway := errors.AsType[*GatewayForbiddenError](err)
					if (!errors.Is(err, ErrVerify) && !gateway) || c.web == nil {
						return nil, false, err
					}
					// Douyin holds back every reply the client asks once it wants
					// its verification (2026-12-06: 6 of 6, verifyFp or not), and
					// refuses logins lacking UIFID with 403 (#862), while giving
					// them to the page that passed it: the page is asked, and only
					// held back there too is it ErrVerify, the verification shown
					// (#256, #1325). KeepReplyPage is set only once the page answers.
					if b, err = c.pageGet(path, q); err != nil {
						return nil, false, err
					}
					usedPage = true
					break
				}
			} else if !errors.Is(err, errNoGuard) {
				return nil, false, err
			}
			if len(b) == 0 && try == 0 {
				if err := c.RefreshGuard(); err != nil {
					if c.web != nil {
						if b, err = c.pageGet(path, q); err != nil {
							return nil, false, err
						}
						usedPage = true
						break
					}
					return nil, false, err
				}
			}
		}
		if len(b) == 0 && c.web != nil {
			var err error
			if b, err = c.pageGet(path, q); err != nil {
				return nil, false, err
			}
			usedPage = true
		}
		if len(b) == 0 {
			return nil, false, errors.New("抖音没给回复，可能要重新扫码登录")
		}
		var r struct {
			status
			List       []comment       `json:"comments"`
			Cursor     int             `json:"cursor"`
			HasMore    int             `json:"has_more"`
			VerifyData json.RawMessage `json:"verify_data"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, false, fmt.Errorf("dy: %s: %w", path, err)
		}
		if hasVerifyData(r.VerifyData) || r.Code == 2154 {
			return nil, false, ErrVerify
		}
		if r.Code != 0 {
			return nil, false, fmt.Errorf("dy: %s: status %d", path, r.Code)
		}
		if usedPage {
			c.KeepReplyPage()
		}
		out := make([]Comment, len(r.List))
		for i, x := range r.List {
			out[i] = x.comment()
		}
		more := r.HasMore != 0 && r.Cursor > cursor
		cursor = r.Cursor
		return out, more, nil
	})
}

func hasVerifyData(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	switch s {
	case "", "null", `""`, "false", "0", "{}", "[]":
		return false
	default:
		return true
	}
}

// Tab is a category of 精选, as its row of tabs names them.
type Tab struct {
	ID   int
	Name string
}

// Tabs are 精选's categories, in the page's order: the page has them in its
// code, with no endpoint to ask.
// shortcut: copied from www.douyin.com/jingxuan on 2026-11-15; read them from the page if they change often.
var Tabs = []Tab{{0, "全部"}, {100000, "公开课"}, {300205, "游戏"}, {300206, "二次元"}, {300209, "音乐"},
	{300215, "影视"}, {300204, "美食"}, {300213, "知识"}, {300214, "小剧场"}, {300216, "生活vlog"},
	{300207, "体育"}, {300221, "旅行"}, {300217, "亲子"}, {300220, "动物"}, {300219, "三农"},
	{300218, "汽车"}, {300222, "美妆穿搭"}}

// NormalizeHiddenTabs keeps known IDs in catalog order. A settings file that
// hides every category still leaves the first one available.
func NormalizeHiddenTabs(hidden []int) ([]int, error) {
	var ids []int
	for _, tab := range Tabs {
		if slices.Contains(hidden, tab.ID) {
			ids = append(ids, tab.ID)
		}
	}
	if len(ids) == len(Tabs) {
		return ids[1:], errors.New("至少保留一个精选分类")
	}
	for _, id := range hidden {
		if !slices.Contains(ids, id) {
			return ids, fmt.Errorf("未知精选分类：%d", id)
		}
	}
	return ids, nil
}

// VisibleTabs returns the 精选 categories in display order.
func VisibleTabs(hidden []int) []Tab {
	if len(hidden) == 0 {
		return Tabs
	}
	tabs := slices.DeleteFunc(slices.Clone(Tabs), func(t Tab) bool { return slices.Contains(hidden, t.ID) })
	if len(tabs) == 0 {
		return Tabs[:1]
	}
	return tabs
}

// Picks pages through 精选's videos of the tab with the given ID, 0 for all.
func (c *Client) Picks(tab int) Pager[Video] {
	n := 0
	return pager(func() ([]Video, bool, error) {
		n++
		q := fmt.Sprintf("module_id=3003101&count=20&refresh_index=%d&refer_type=10&pull_type=%d&awemePcRecRawData=%%7B%%22is_client%%22%%3Afalse%%7D", n, min(n-1, 1)*2)
		if tab != 0 {
			q += "&tag_id=" + strconv.Itoa(tab)
		}
		var r struct {
			awemeList
			HasMore int `json:"has_more"`
		}
		if err := c.callJSON("POST", "/aweme/v2/web/module/feed/", q, "", &r); err != nil {
			return nil, false, err
		}
		return videos(r.List), r.HasMore != 0, nil
	})
}

// Danmaku is a bullet comment, shown At into its video.
type Danmaku struct {
	At   time.Duration
	Text string
}

// Danmaku returns the bullet comments of the video with the given ID and
// length that show from from to to; Douyin's page asks 32 seconds at a time.
func (c *Client) Danmaku(videoID string, length, from, to time.Duration) ([]Danmaku, error) {
	var r struct {
		status
		List []struct {
			Offset int64 `json:"offset_time"` // ms
			Text   string
		} `json:"danmaku_list"`
	}
	q := fmt.Sprintf("app_name=aweme&format=json&group_id=%s&item_id=%s&start_time=%d&end_time=%d&duration=%d",
		videoID, videoID, from.Milliseconds(), to.Milliseconds(), length.Milliseconds())
	if err := c.getJSON("/aweme/v1/web/danmaku/get_v2/", q, &r); err != nil {
		return nil, err
	}
	var out []Danmaku
	for _, d := range r.List {
		// The reply strays past the window now and then, which the next window brings again.
		if at := time.Duration(d.Offset) * time.Millisecond; at >= from && at < to {
			out = append(out, Danmaku{at, d.Text})
		}
	}
	return out, nil
}

// Notice is something someone did to the logged-in user: liked, commented,
// replied or followed. Text is what they wrote, or what they liked.
type Notice struct {
	ID            string
	Kind          NoticeKind
	User          User
	Others        []User // a like's other likers, as Douyin folds them into one notice
	Action        string // as Douyin words it: 赞了你的作品, 关注了你…
	Text          string
	VideoID       string
	CommentID     string
	RootCommentID string // top-level comment of a reply, empty for a top-level comment
	Time          time.Time
}

// NoticeKind is what a notification is about, by Douyin's notice type.
type NoticeKind uint8

const (
	NoticeComment NoticeKind = iota + 1 // a comment on a work or a reply to a comment (type 31)
	NoticeLike                          // a like of a work or a comment (type 41)
	NoticeFollow                        // a new follower (type 33)
)

type noticeUser struct {
	SecUID   string `json:"sec_uid"`
	Nickname string
	Avatar   addr `json:"avatar_thumb"`
}

type noticeComment struct {
	CID       flexID `json:"cid"`
	CommentID flexID `json:"comment_id"`
	// A reply's top-level comment, "0" for a top-level comment; a reply to
	// a reply names the reply it answers in reply_to_reply_id, which is not
	// its thread.
	ReplyID  flexID `json:"reply_id"`
	RootID   flexID `json:"root_comment_id"` // as comment lists name a reply's thread
	ParentID flexID `json:"parent_id"`
	VideoID  flexID `json:"aweme_id"`
	Text     string
	User     noticeUser
}

// noticeThread is the top-level comment whose thread holds comment id of
// video, cm as the notice gives it; "" where it is a top-level comment.
// Douyin's web notices name the thread in level1_comment, in the comment's
// root_comment_id or reply_id, or only in parent_id (#867), which is the
// video for a top-level comment; failing those, in the comment it replies
// to. A liked reply's notice may name none of them: Douyin's own page
// opens it by its cid alone, and so does the app (Comment.Shown, #1160).
func noticeThread(video, id string, cm, root, reply noticeComment, parent flexID) string {
	notVideo := func(p flexID) flexID {
		if string(p) == video {
			return ""
		}
		return p
	}
	thread := noticeID(root.CID, root.CommentID, cm.RootID, cm.ReplyID, notVideo(parent), notVideo(cm.ParentID), reply.ReplyID, reply.CID, reply.CommentID)
	if thread == id {
		return ""
	}
	return thread
}

func noticeID(ids ...flexID) string {
	for _, id := range ids {
		if id != "" && id != "0" {
			return string(id)
		}
	}
	return ""
}

func (u noticeUser) user() User {
	return User{ID: u.SecUID, Name: u.Nickname, Avatar: u.Avatar.first()}
}

// Notices pages through the logged-in user's notifications, newest first,
// leaving them unread.
func (c *Client) Notices() Pager[Notice] { return c.notices(false) }

// NoticesRead pages through the logged-in user's notifications, newest first,
// marking the initial page read on Douyin's server (is_mark_read=1).
func (c *Client) NoticesRead() Pager[Notice] { return c.notices(true) }

func (c *Client) notices(markRead bool) Pager[Notice] {
	var before int64 // 0: from now
	return pager(func() ([]Notice, bool, error) {
		var r struct {
			status
			List []struct {
				NIDStr    string `json:"nid_str"`
				NID       int64  `json:"nid"`
				Type      int    `json:"type"`
				Time      int64  `json:"create_time"`
				VideoID   flexID `json:"aweme_id"`
				CommentID flexID `json:"comment_id"`
				Digg      struct {
					Type    int          `json:"digg_type"` // 1 a video, 3 a comment
					From    []noticeUser `json:"from_user"`
					Comment noticeComment
					// A liked reply's thread, as a comment notice names it (#1031).
					Root     noticeComment `json:"level1_comment"`
					Reply    noticeComment `json:"reply_comment"`
					ParentID flexID        `json:"parent_id"`
					Aweme    struct {
						ID   flexID `json:"aweme_id"`
						Desc string
					}
				}
				Comment struct {
					Type      int    `json:"comment_type"` // 2 a reply
					CommentID flexID `json:"comment_id"`
					Comment   noticeComment
					Root      noticeComment `json:"level1_comment"`
					Reply     noticeComment `json:"reply_comment"`
					// A reply's top-level comment, or the video for a top-level
					// comment; Douyin's notices send no reply_id, and no cid in
					// level1_comment or reply_comment (#867).
					ParentID flexID `json:"parent_id"`
					Aweme    struct {
						ID flexID `json:"aweme_id"`
					}
				}
				Follow struct {
					From noticeUser `json:"from_user"`
				}
			} `json:"notice_list_v2"`
			HasMore int   `json:"has_more"`
			MaxTime int64 `json:"max_time"` // the oldest here: the next page's start
		}
		readFlag := 0
		if markRead && before == 0 {
			readFlag = 1
		}
		q := fmt.Sprintf("is_new_notice=1&is_mark_read=%d&notice_group=960&count=20&min_time=0&max_time=%d", readFlag, before)
		if err := c.getJSON("/aweme/v1/web/notice/", q, &r); err != nil {
			return nil, false, err
		}
		var out []Notice
		for _, x := range r.List {
			id := x.NIDStr
			if id == "" && x.NID != 0 {
				id = strconv.FormatInt(x.NID, 10)
			}
			n := Notice{ID: id, VideoID: noticeID(x.VideoID), Time: time.Unix(x.Time, 0)}
			switch x.Type {
			case 41:
				n.Kind = NoticeLike
				for i, u := range x.Digg.From {
					if i == 0 {
						n.User = u.user()
					} else {
						n.Others = append(n.Others, u.user())
					}
				}
				n.Action, n.Text = "赞了你的作品", x.Digg.Aweme.Desc
				if x.Digg.Type == 3 {
					cm := x.Digg.Comment
					n.Action, n.Text = "赞了你的评论", cm.Text
					n.VideoID = noticeID(x.VideoID, cm.VideoID, x.Digg.Aweme.ID)
					n.CommentID = noticeID(cm.CID, cm.CommentID, x.CommentID)
					n.RootCommentID = noticeThread(n.VideoID, n.CommentID, cm, x.Digg.Root, x.Digg.Reply, x.Digg.ParentID)
				}
			case 31:
				n.Kind = NoticeComment
				cm, root, reply := x.Comment.Comment, x.Comment.Root, x.Comment.Reply
				n.User, n.Text = cm.User.user(), cm.Text
				n.VideoID = noticeID(x.VideoID, cm.VideoID, x.Comment.Aweme.ID, root.VideoID, reply.VideoID)
				n.CommentID = noticeID(cm.CID, cm.CommentID, x.Comment.CommentID, x.CommentID)
				n.RootCommentID = noticeThread(n.VideoID, n.CommentID, cm, root, reply, x.Comment.ParentID)
				n.Action = "评论了你的作品"
				if x.Comment.Type == 2 || n.RootCommentID != "" {
					n.Action = "回复了你的评论"
				}
			case 33:
				n.Kind, n.User, n.Action = NoticeFollow, x.Follow.From.user(), "关注了你"
			default: // others (mentions, system notices) wait until a client shows them
				continue
			}
			out = append(out, n)
		}
		more := r.HasMore != 0 && r.MaxTime != 0 && (before == 0 || r.MaxTime < before)
		before = r.MaxTime
		return out, more, nil
	})
}

// Unread counts the notifications not yet seen.
func (c *Client) Unread() (int, error) {
	var r struct {
		status
		Groups []struct{ Count int } `json:"notice_count"`
	}
	if err := c.getJSON("/aweme/v1/web/notice/count/", "is_new_notice=1&need_social_count=1", &r); err != nil {
		return 0, err
	}
	n := 0
	for _, g := range r.Groups {
		n += g.Count
	}
	return n, nil
}

// Hot is a term of Douyin's hot search list, and how hot it is; the list's
// first, pinned, has none.
type Hot struct {
	Word  string
	Value int
}

// HotSearch returns the hot search list, hottest first.
func (c *Client) HotSearch() ([]Hot, error) {
	var r struct {
		status
		Data struct {
			Words []struct {
				Word  string
				Value float64 `json:"hot_value"`
			} `json:"word_list"`
		}
	}
	if err := c.getJSON("/aweme/v1/web/hot/search/list/", "detail_list=1&source=6&main_billboard_count=5", &r); err != nil {
		return nil, err
	}
	out := make([]Hot, len(r.Data.Words))
	for i, w := range r.Data.Words {
		out[i] = Hot{w.Word, int(w.Value)}
	}
	return out, nil
}

// GuessSearch returns 猜你想搜: up to ten search terms Douyin picks for the
// account, another ten each call (#1188). The reply has no status_code.
func (c *Client) GuessSearch() ([]string, error) {
	var r struct {
		status
		Data []struct{ Words []struct{ Word string } }
	}
	if err := c.getJSON("/aweme/v1/web/api/suggest_words/", "business_id=10006&query=&count=10&from_group_id=", &r); err != nil {
		return nil, err
	}
	var out []string
	for _, d := range r.Data {
		for _, w := range d.Words {
			if word := strings.TrimSpace(w.Word); word != "" && !slices.Contains(out, word) {
				out = append(out, word)
			}
		}
	}
	return out, nil
}

// Liked pages through the videos the user with the given sec_uid has liked,
// the latest first: the logged-in user's own, or anyone's who shows them.
func (c *Client) Liked(secUID string) Pager[Video] {
	var cursor int64
	return pager(func() ([]Video, bool, error) {
		var r struct {
			awemeList
			Cursor  int64 `json:"max_cursor"`
			HasMore int   `json:"has_more"`
		}
		q := fmt.Sprintf("sec_user_id=%s&max_cursor=%d&min_cursor=0&whale_cut_token=&cut_version=1&count=18&publish_video_strategy_type=2", url.QueryEscape(secUID), cursor)
		if err := c.getJSONOrPage("/aweme/v1/web/aweme/favorite/", q, &r); err != nil {
			return nil, false, err
		}
		more := r.HasMore != 0 && r.Cursor != cursor
		cursor = r.Cursor
		return videos(r.List), more, nil
	})
}

// Related pages through the videos Douyin relates to the one with the given ID.
func (c *Client) Related(videoID string) Pager[Video] {
	var seen []string // asked not to come again
	n := 0
	return pager(func() ([]Video, bool, error) {
		n++
		var r struct {
			awemeList
			HasMore int `json:"has_more"`
		}
		q := fmt.Sprintf("aweme_id=%s&count=20&filterGids=%s&awemePcRecRawData=%%7B%%7D&sub_channel_id=0&refresh_index=%d",
			videoID, url.QueryEscape(strings.Join(seen, ",")), n)
		if err := c.getJSON("/aweme/v1/web/aweme/related/", q, &r); err != nil {
			return nil, false, err
		}
		vs := videos(r.List)
		for _, v := range vs {
			seen = append(seen, v.ID)
		}
		return vs, r.HasMore != 0 && len(r.List) > 0 && n < 10, nil
	})
}

type CollectedMix struct {
	Mix
	Cover, Author, AuthorID string
	Total                   int
	CurrentEpisode          int
	HasUpdatedEpisode       int
}

// CollectedMixes pages through the signed-in account's saved series.
func (c *Client) CollectedMixes() Pager[CollectedMix] {
	var cursor int64
	seen := make(map[flexID]bool)
	return pager(func() ([]CollectedMix, bool, error) {
		var r struct {
			status
			Cursor  int64  `json:"cursor"`
			HasMore flexID `json:"has_more"`
			List    []struct {
				ID     flexID `json:"mix_id"`
				Name   string `json:"mix_name"`
				Cover  addr   `json:"cover_url"`
				Author struct {
					Nickname string `json:"nickname"`
					SecUID   string `json:"sec_uid"`
				} `json:"author"`
				Statis struct {
					Updated           int `json:"updated_to_episode"`
					Total             int `json:"total_episode"`
					CurrentEpisode    int `json:"current_episode"`
					WatchedEpisode    int `json:"watched_episode"`
					HasUpdatedEpisode int `json:"has_updated_episode"`
				} `json:"statis"`
				Total          int `json:"total_episode"`
				CurrentEpisode int `json:"current_episode"`
				WatchedEpisode int `json:"watched_episode"`
			} `json:"mix_infos"`
		}
		q := fmt.Sprintf("cursor=%d&count=20", cursor)
		if err := c.getJSONOrPage("/aweme/v1/web/mix/listcollection/", q, &r); err != nil {
			return nil, false, err
		}
		var out []CollectedMix
		for _, m := range r.List {
			if m.ID == "" || seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			out = append(out, CollectedMix{
				Mix:               Mix{ID: string(m.ID), Name: m.Name, Updated: m.Statis.Updated},
				Cover:             m.Cover.first(),
				Author:            m.Author.Nickname,
				AuthorID:          m.Author.SecUID,
				Total:             max(m.Total, m.Statis.Total),
				CurrentEpisode:    max(m.Statis.CurrentEpisode, m.Statis.WatchedEpisode, m.CurrentEpisode, m.WatchedEpisode),
				HasUpdatedEpisode: m.Statis.HasUpdatedEpisode,
			})
		}
		more := (r.HasMore == "1" || r.HasMore == "true") && r.Cursor != cursor && r.Cursor != 0
		cursor = r.Cursor
		return out, more, nil
	})
}

// MixVideos pages through a series' videos, from its first episode.
func (c *Client) MixVideos(mixID string) Pager[Video] { return c.MixVideosFrom(mixID, 0) }

// MixVideosFrom pages through a series' videos from cursor, the number of
// episodes to skip.
func (c *Client) MixVideosFrom(mixID string, cursor int64) Pager[Video] {
	cursor = max(cursor, 0)
	return pager(func() ([]Video, bool, error) {
		var r struct {
			awemeList
			Cursor  int64 `json:"cursor"`
			HasMore int   `json:"has_more"`
		}
		q := fmt.Sprintf("mix_id=%s&cursor=%d&count=20", url.QueryEscape(mixID), cursor)
		if err := c.getJSONOrPage("/aweme/v1/web/mix/aweme/", q, &r); err != nil {
			return nil, false, err
		}
		more := r.HasMore != 0 && r.Cursor > cursor
		cursor = r.Cursor
		return videos(r.List), more, nil
	})
}

// ResolveShortLink is where a v.douyin.com share link points, read off its
// redirects without loading the page at their end.
func (c *Client) ResolveShortLink(ctx context.Context, rawURL string) (string, error) {
	hc := *c.http
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	u := rawURL
	for range 5 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", ua)
		resp, err := hc.Do(req)
		if err != nil {
			return "", err
		}
		resp.Body.Close()
		loc := resp.Header.Get("Location")
		if resp.StatusCode < 300 || resp.StatusCode >= 400 || loc == "" {
			return u, nil
		}
		next, err := resp.Request.URL.Parse(loc)
		if err != nil {
			return "", err
		}
		if u = next.String(); !IsShortLink(u) {
			return u, nil
		}
	}
	return u, nil
}

// IsShortLink reports whether raw is a Douyin share short link (v.douyin.com).
func IsShortLink(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && strings.EqualFold(u.Host, "v.douyin.com")
}

const videoDetailPath = "/aweme/v1/web/aweme/detail/"

// VideoForbiddenError records which session the detail request used.
type VideoForbiddenError struct{ SignedIn bool }

func (*VideoForbiddenError) Error() string { return "抖音拒绝了视频详情请求（403）" }

// GatewayForbiddenError is Douyin's gateway refusing a read with HTTP 403.
type GatewayForbiddenError struct{ Path, Status string }

func (e *GatewayForbiddenError) Error() string { return "dy: " + e.Path + " " + e.Status }

// Video reads one video as it is now, the user's like and save of it included.
func (c *Client) Video(id string) (Video, error) {
	if episodeID, ok := strings.CutPrefix(id, replayPrefix); ok {
		e, err := c.replayEpisode(episodeID)
		if err != nil {
			return Video{}, err
		}
		v, playable := e.video(User{})
		if !playable {
			return Video{}, errors.New("dy: no playable replay")
		}
		return v, nil
	}
	type detailResp struct {
		status
		Aweme *aweme `json:"aweme_detail"`
	}
	q := "aweme_id=" + url.QueryEscape(id)
	var r detailResp
	usedPage, err := c.getJSONOrPageTracked(videoDetailPath, q, &r)
	if !usedPage && c.web != nil && hasLoggedInOrTicketGuardCookie(c.cookies().cookie) {
		_, forbidden := errors.AsType[*VideoForbiddenError](err)
		if (err == nil && r.Aweme == nil) || (err != nil && !errors.Is(err, ErrVerify) && !forbidden) {
			if pb, perr := c.pageGet(videoDetailPath, q); perr == nil {
				var pr detailResp
				if decodeReply(videoDetailPath, pb, nil, &pr) == nil && pr.Aweme != nil {
					r, err = pr, nil
				}
			} else if errors.Is(perr, ErrVerify) {
				err = perr
			}
		}
	}
	if err != nil {
		return Video{}, heldBack(err, videoDetailPath, q)
	}
	if r.Aweme == nil {
		return Video{}, fmt.Errorf("dy: video %s not found", id)
	}
	vs := videos([]aweme{*r.Aweme})
	if len(vs) == 0 {
		return Video{}, fmt.Errorf("dy: video %s has nothing to play", id)
	}
	return vs[0], nil
}

// FollowFeed pages through the videos of the accounts the user follows, the
// latest first, as 关注 shows them.
func (c *Client) FollowFeed() Pager[Video] {
	return c.socialFeed("GET", "/aweme/v1/web/follow/feed/",
		"level=1&count=20&pull_type=0&aweme_ids=&room_ids=&webcast_sdk_version=170400&webcast_version_code=170400")
}

// NewestFirst pages through next's videos the newest first, as 关注 sorted
// by when each came out (#227): Douyin gives its follow feed in an order of
// its own, so it reads ahead till it holds hold videos past those it gives,
// and gives the newest. What it gave stays given, so a list only grows; a
// video that comes more than hold behind its place goes at the top of the
// page it comes in.
func NewestFirst(next Pager[Video], hold int) Pager[Video] {
	var held []Video
	done := false
	return func() ([]Video, error) {
		for !done && len(held) <= hold {
			vs, err := next()
			if err != nil {
				return nil, err
			}
			done = len(vs) == 0
			held = append(held, vs...)
		}
		slices.SortStableFunc(held, func(x, y Video) int { return y.Created.Compare(x.Created) })
		n := len(held)
		if !done {
			n -= hold
		}
		out := slices.Clone(held[:n])
		held = slices.Delete(held, 0, n)
		return out, nil
	}
}

// FriendFeed pages through the videos of the user's friends, those who
// follow back, as 朋友 shows them.
// shortcut: its entries are read as 关注's are (data[].aweme); the account it was mapped on had no friends' videos to show the shape.
func (c *Client) FriendFeed() Pager[Video] {
	return c.socialFeed("POST", "/aweme/v1/web/familiar/feed/", "level=1&pull_type=0&address_book_access=2&gps_access=2")
}

// socialFeed pages through a feed of entries that each hold a video, by
// the cursor each page gives the next.
func (c *Client) socialFeed(method, path, query string) Pager[Video] {
	var cursor int64
	empty := 0
	return pager(func() ([]Video, bool, error) {
		var r struct {
			status
			Data []struct {
				Aweme    *aweme
				CellRoom *struct {
					Raw string `json:"rawdata"`
				} `json:"cell_room"`
			}
			Cursor  int64
			HasMore int `json:"has_more"`
		}
		if err := c.callJSON(method, path, fmt.Sprintf("cursor=%d&%s", cursor, query), "", &r); err != nil {
			return nil, false, err
		}
		var list []aweme
		for _, d := range r.Data {
			if d.Aweme != nil {
				list = append(list, *d.Aweme)
			} else if d.CellRoom != nil && d.CellRoom.Raw != "" {
				list = append(list, aweme{Room: d.CellRoom})
			}
		}
		// A page can come empty with more said to come; a few of those in a row is the end.
		if len(list) == 0 {
			empty++
		} else {
			empty = 0
		}
		more := r.HasMore != 0 && r.Cursor != cursor && empty < 3
		cursor = r.Cursor
		return videos(list), more, nil
	})
}

// WatchLater pages through the videos the user put in 稍后再看, the latest
// first.
func (c *Client) WatchLater() Pager[Video] {
	offset := 0
	return pager(func() ([]Video, bool, error) {
		var r struct {
			status
			Items   []aweme
			HasMore bool `json:"has_more"`
		}
		if err := c.getJSON("/aweme/v1/web/watchlater/list/", fmt.Sprintf("offset=%d&list_type=0&operate_type=0", offset), &r); err != nil {
			return nil, false, err
		}
		offset += len(r.Items)
		return videos(r.Items), r.HasMore && len(r.Items) > 0, nil
	})
}

// Collected pages through the videos the user saved (收藏), the latest first.
func (c *Client) Collected() Pager[Video] {
	var cursor int64
	return pager(func() ([]Video, bool, error) {
		var r struct {
			awemeList
			Cursor  int64
			HasMore int `json:"has_more"`
		}
		if err := c.callJSON("POST", "/aweme/v1/web/aweme/listcollection/", "publish_video_strategy_type=2", fmt.Sprintf("count=10&cursor=%d", cursor), &r); err != nil {
			return nil, false, err
		}
		more := r.HasMore != 0 && r.Cursor != cursor
		cursor = r.Cursor
		return videos(r.List), more, nil
	})
}

// History pages through the videos the user watched (观看历史), the latest first.
func (c *Client) History() Pager[Video] {
	var cursor int64
	return pager(func() ([]Video, bool, error) {
		var r struct {
			awemeList
			Cursor  int64 `json:"max_cursor"`
			HasMore int   `json:"has_more"`
		}
		if err := c.getJSONOrPage("/aweme/v1/web/history/read/", fmt.Sprintf("max_cursor=%d&count=20", cursor), &r); err != nil {
			return nil, false, err
		}
		more := r.HasMore != 0 && r.Cursor != cursor
		cursor = r.Cursor
		return videos(r.List), more, nil
	})
}

const (
	liveACNonce   = "__ac_nonce=0123407cc00a9e438deb4"
	liveTTWIDTTL  = 30 * time.Minute
	liveMobileUA  = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
	maxShareHops  = 8
	maxShareBytes = 512 << 10
)

func hasLoggedInOrTicketGuardCookie(raw string) bool {
	for part := range strings.SplitSeq(raw, ";") {
		kv := strings.TrimSpace(part)
		if kv == "" {
			continue
		}
		name, _, _ := strings.Cut(kv, "=")
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "sessionid" || name == "sessionid_ss" || name == "sid_tt" || name == "uid_tt" ||
			strings.HasPrefix(name, "bd_ticket_guard_") || strings.HasPrefix(name, "passport_") {
			return true
		}
	}
	return false
}

func extractCookiePair(raw, wantName string) string {
	for part := range strings.SplitSeq(raw, ";") {
		kv := strings.TrimSpace(part)
		name, val, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(strings.TrimSpace(name), wantName) && strings.TrimSpace(val) != "" {
			return "ttwid=" + strings.TrimSpace(val)
		}
	}
	return ""
}

func (c *Client) fetchFreshLiveTTWID(ctx context.Context) string {
	if c == nil || c.http == nil {
		return ""
	}
	tctx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
	defer cancel()

	for _, method := range []string{http.MethodHead, http.MethodGet} {
		req, err := http.NewRequestWithContext(tctx, method, "https://live.douyin.com/", nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", ua)
		resp, err := c.http.Do(req)
		if err != nil {
			continue
		}
		var found string
		for _, ck := range resp.Cookies() {
			if ck.Name == "ttwid" && ck.Value != "" {
				found = "ttwid=" + ck.Value
				break
			}
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if found != "" {
			return found
		}
	}
	return ""
}

// liveAnonTTWID returns an anonymous "ttwid=..." cookie pair suitable for
// live.douyin.com endpoints, never reusing cookies from a logged-in or
// bd_ticket_guard-tainted session. refused is a pair live.douyin.com just
// turned away, "" for none: it is replaced by a fresh one, unless another
// request replaced it already.
func (c *Client) liveAnonTTWID(ctx context.Context, refused string) string {
	now := c.now()
	c.liveTTWIDMu.Lock()
	defer c.liveTTWIDMu.Unlock()

	forceRefresh := refused != "" && c.liveTTWID == refused
	if !forceRefresh && c.liveTTWID != "" && now.Before(c.liveTTWIDExp) {
		return c.liveTTWID
	}
	if !forceRefresh && refused == "" {
		if raw := c.cookies().cookie; raw != "" && !hasLoggedInOrTicketGuardCookie(raw) {
			if pair := extractCookiePair(raw, "ttwid"); pair != "" {
				c.liveTTWID = pair
				c.liveTTWIDExp = now.Add(liveTTWIDTTL)
				return pair
			}
		}
	}
	if fresh := c.fetchFreshLiveTTWID(ctx); fresh != "" {
		c.liveTTWID = fresh
		c.liveTTWIDExp = c.now().Add(liveTTWIDTTL)
		return fresh
	}
	return ""
}

const liveWebQuery = "aid=6383&app_name=douyin_web&live_id=1&device_platform=web&language=zh-CN"

// liveRefusedError is live.douyin.com answering with a status other than 200.
type liveRefusedError struct{ path, status string }

func (e *liveRefusedError) Error() string { return "dy: " + e.path + " " + e.status }

// liveWebGet reads path of live.douyin.com anonymously. Douyin answers a
// ttwid it does not know with an empty body, and one it throttles, after a
// burst of room checks, with HTTP 444 for minutes; a fresh ttwid is let
// through at once (#947), so either is retried once with one.
func (c *Client) liveWebGet(ctx context.Context, path, encoded, referer string) ([]byte, error) {
	get := func(ttwid string) ([]byte, error) {
		sig := ""
		if c.signer != nil {
			sig = c.signer.Sign(encoded, "")
		}
		address := "https://live.douyin.com" + path + "?" + encoded
		if sig != "" {
			address += "&a_bogus=" + url.QueryEscape(sig)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Referer", "https://live.douyin.com/"+referer)
		cookie := liveACNonce
		if ttwid != "" {
			cookie = ttwid + "; " + liveACNonce
		}
		req.Header.Set("Cookie", cookie)
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			return nil, &liveRefusedError{path, resp.Status}
		}
		return bytes.TrimSpace(b), nil
	}

	ttwid := c.liveAnonTTWID(ctx, "")
	b, err := get(ttwid)
	var refused *liveRefusedError
	if err == nil && len(b) == 0 || errors.As(err, &refused) {
		b, err = get(c.liveAnonTTWID(ctx, ttwid))
	}
	if err == nil && len(b) == 0 {
		err = fmt.Errorf("dy: %s: empty reply", path)
	}
	return b, err
}

// LiveRoom fetches fresh live room details and H.264 HLS streams for webRID
// from live.douyin.com/webcast/room/web/enter/. A room the web will not show
// (viewers on mic, a mode only the app plays) comes back on air with no
// stream_url; its streams are then read from the app's share page API.
func (c *Client) LiveRoom(ctx context.Context, webRID string) (Video, error) {
	if webRID == "" {
		return Video{}, errors.New("dy: empty live web_rid")
	}
	encoded := liveWebQuery + "&enter_from=web_live&cookie_enabled=true&screen_width=1920&screen_height=1080&browser_language=zh-CN&browser_platform=Win32&browser_name=Chrome&browser_version=130.0.0.0&web_rid=" + url.QueryEscape(webRID)
	b, err := c.liveWebGet(ctx, "/webcast/room/web/enter/", encoded, webRID)
	if err != nil {
		return Video{}, err
	}
	var r struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			RoomStatus int               `json:"room_status"`
			Data       []json.RawMessage `json:"data"`
			User       struct {
				SecUID string `json:"sec_uid"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return Video{}, fmt.Errorf("dy: /webcast/room/web/enter/: %w", err)
	}
	if r.StatusCode != 0 {
		return Video{}, fmt.Errorf("dy: /webcast/room/web/enter/: status %d", r.StatusCode)
	}
	if r.Data.RoomStatus != 0 {
		return Video{Live: &Live{WebRID: webRID, Ended: true}}, ErrLiveEnded
	}
	if len(r.Data.Data) == 0 {
		return Video{}, errors.New("dy: /webcast/room/web/enter/: missing room data")
	}
	var st struct {
		ID     string `json:"id_str"`
		Status int    `json:"status"`
		Owner  struct {
			SecUID string `json:"sec_uid"`
		} `json:"owner"`
	}
	if err := json.Unmarshal(r.Data.Data[0], &st); err != nil {
		return Video{}, fmt.Errorf("dy: /webcast/room/web/enter/: %w", err)
	}
	if st.Status != 2 {
		return Video{Live: &Live{WebRID: webRID, Ended: true}}, ErrLiveEnded
	}
	v, ok := room(r.Data.Data[0], true)
	if !ok {
		if st.ID == "" {
			return Video{}, errors.New("dy: /webcast/room/web/enter/: no playable stream")
		}
		var err error
		if v, err = c.liveRoomReflow(ctx, st.ID, cmp.Or(st.Owner.SecUID, r.Data.User.SecUID)); err != nil {
			return Video{}, fmt.Errorf("dy: room %s has no web stream, app stream failed: %w", webRID, err)
		}
	}
	if v.Live.WebRID == "" {
		v.Live.WebRID = webRID
	}
	return v, nil
}

// liveReflowURL is the API behind the app's live share page. It answers
// without a login or a signature and carries the room's app streams.
var liveReflowURL = "https://webcast.amemv.com/webcast/room/reflow/info/"

func liveReflowAddress(roomID, secUID string) string {
	q := "type_id=0&live_id=1&version_code=99.99.99&app_id=1128&room_id=" + url.QueryEscape(roomID)
	if secUID != "" {
		q += "&sec_user_id=" + url.QueryEscape(secUID)
	}
	return liveReflowURL + "?" + q
}

// liveRoomReflow reads room roomID's streams as the app's share page does.
// Given the owner's secUID it lists one more quality.
func (c *Client) liveRoomReflow(ctx context.Context, roomID, secUID string) (Video, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, liveReflowAddress(roomID, secUID), nil)
	if err != nil {
		return Video{}, err
	}
	req.Header.Set("User-Agent", liveMobileUA)
	resp, err := c.http.Do(req)
	if err != nil {
		return Video{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Video{}, fmt.Errorf("reflow %s", resp.Status)
	}
	var r struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			Room json.RawMessage `json:"room"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxShareBytes)).Decode(&r); err != nil {
		return Video{}, fmt.Errorf("reflow: %w", err)
	}
	if r.StatusCode != 0 || len(r.Data.Room) == 0 {
		return Video{}, fmt.Errorf("reflow: status %d", r.StatusCode)
	}
	v, ok := room(r.Data.Room, true)
	if !ok {
		return Video{}, errors.New("reflow: no playable stream")
	}
	return v, nil
}

var (
	dyShareURLRe        = regexp.MustCompile(`https?://[^\s"'<>]+`)
	dyShareTitleRe      = regexp.MustCompile(`【([^】]+)】`)
	dyLiveWebRIDPathRe  = regexp.MustCompile(`(?i)live\.douyin\.com/(\d+)`)
	dyLiveWebRIDQueryRe = regexp.MustCompile(`(?i)[?&]web_rid=(\d+)`)
	dyLiveReflowPathRe  = regexp.MustCompile(`(?i)/(?:reflow|share/live)/(\d+)`)
	dyLiveRoomIDQueryRe = regexp.MustCompile(`(?i)[?&]room_id=(\d+)`)
	dyLiveHTMLWebRIDRe  = regexp.MustCompile(`"web_rid"\s*:\s*"(\d+)"|web_rid=(\d+)`)
)

// ResolveLiveShare resolves a Douyin live share link or short URL (including
// offline rooms that redirect through /reflow/{room_id} to live.douyin.com/)
// into a canonical web_rid and streamer nickname.
func ResolveLiveShare(ctx context.Context, rawURL string) (webRID, nickname string, err error) {
	return resolveLiveShareWithClient(ctx, http.DefaultClient, rawURL)
}

// ResolveLiveShare resolves a Douyin live share link or short URL using c's HTTP transport.
func (c *Client) ResolveLiveShare(ctx context.Context, rawURL string) (webRID, nickname string, err error) {
	hc := http.DefaultClient
	if c != nil && c.http != nil {
		hc = c.http
	}
	return resolveLiveShareWithClient(ctx, hc, rawURL)
}

func resolveLiveShareWithClient(ctx context.Context, baseHC *http.Client, rawInput string) (string, string, error) {
	s := strings.TrimSpace(rawInput)
	if s == "" {
		return "", "", errors.New("dy: empty live share URL")
	}
	var fallbackNick string
	if m := dyShareTitleRe.FindStringSubmatch(s); len(m) == 2 {
		fallbackNick = strings.TrimSpace(m[1])
	}
	startURL := dyShareURLRe.FindString(s)
	if startURL == "" {
		if strings.HasPrefix(strings.ToLower(s), "live.douyin.com/") || strings.HasPrefix(strings.ToLower(s), "v.douyin.com/") {
			startURL = "https://" + s
		} else {
			return "", "", errors.New("dy: no URL in live share input")
		}
	}
	startURL = strings.TrimRight(startURL, ".,;，。！!）)]】")

	if m := dyLiveWebRIDPathRe.FindStringSubmatch(startURL); len(m) == 2 &&
		!dyLiveReflowPathRe.MatchString(startURL) && !dyLiveRoomIDQueryRe.MatchString(startURL) {
		return m[1], fallbackNick, nil
	}

	if baseHC == nil {
		baseHC = http.DefaultClient
	}
	noRedirectHC := *baseHC
	noRedirectHC.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	visited := []string{startURL}
	curURL := startURL
	var htmlBody string
	for range maxShareHops {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, curURL, nil)
		if err != nil {
			break
		}
		req.Header.Set("User-Agent", liveMobileUA)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		resp, err := noRedirectHC.Do(req)
		if err != nil {
			if len(visited) == 1 {
				return "", "", err
			}
			break
		}
		loc := strings.TrimSpace(resp.Header.Get("Location"))
		if resp.StatusCode >= 300 && resp.StatusCode < 400 && loc != "" {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			base, perr := url.Parse(curURL)
			if perr != nil {
				break
			}
			next, perr := base.Parse(loc)
			if perr != nil {
				break
			}
			curURL = next.String()
			visited = append(visited, curURL)
			continue
		}
		rawHTML, _ := io.ReadAll(io.LimitReader(resp.Body, maxShareBytes))
		resp.Body.Close()
		htmlBody = string(rawHTML)
		break
	}

	var webRID, roomID string
	// Scan visited URLs (reverse order prefers most specific room URL while ignoring live.douyin.com/ plaza root).
	for i := len(visited) - 1; i >= 0; i-- {
		u := visited[i]
		if webRID == "" {
			if m := dyLiveWebRIDQueryRe.FindStringSubmatch(u); len(m) == 2 {
				webRID = m[1]
			} else if m := dyLiveWebRIDPathRe.FindStringSubmatch(u); len(m) == 2 {
				webRID = m[1]
			}
		}
		if roomID == "" {
			if m := dyLiveReflowPathRe.FindStringSubmatch(u); len(m) == 2 {
				roomID = m[1]
			} else if m := dyLiveRoomIDQueryRe.FindStringSubmatch(u); len(m) == 2 {
				roomID = m[1]
			}
		}
	}

	nickname := fallbackNick
	if roomID != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, liveReflowAddress(roomID, ""), nil)
		if err == nil {
			req.Header.Set("User-Agent", liveMobileUA)
			if resp, derr := baseHC.Do(req); derr == nil {
				rawInfo, _ := io.ReadAll(io.LimitReader(resp.Body, maxShareBytes))
				resp.Body.Close()
				var info struct {
					Data struct {
						Room struct {
							Owner struct {
								WebRID   json.RawMessage `json:"web_rid"`
								Nickname string          `json:"nickname"`
							} `json:"owner"`
						} `json:"room"`
					} `json:"data"`
				}
				if json.Unmarshal(rawInfo, &info) == nil {
					if wr := strings.Trim(strings.TrimSpace(string(info.Data.Room.Owner.WebRID)), `"`); wr != "" && wr != "null" && wr != "0" {
						webRID = wr
					}
					if nn := strings.TrimSpace(info.Data.Room.Owner.Nickname); nn != "" {
						nickname = nn
					}
				}
			}
		}
	}

	if webRID == "" && htmlBody != "" {
		if m := dyLiveHTMLWebRIDRe.FindStringSubmatch(htmlBody); len(m) >= 3 {
			webRID = cmp.Or(m[1], m[2])
		}
	}
	if webRID == "" {
		return "", "", errors.New("dy: unable to resolve live web_rid from share link")
	}
	return webRID, nickname, nil
}

// FollowLive returns the live room previews shown above the followed feed.
func (c *Client) FollowLive() ([]Video, error) {
	return c.FollowLiveContext(context.Background())
}

func (c *Client) FollowLiveContext(ctx context.Context) ([]Video, error) {
	var r struct {
		status
		Data []struct {
			WebRID string          `json:"web_rid"`
			Room   json.RawMessage `json:"data"`
		}
	}
	const body = "follow_session_id=0&need_pinned_info=0&enter_source=homepage_pc_followtop&source_key=web_homepage_follow_top&need_map=1"
	if err := c.callJSONContext(ctx, "POST", "/webcast/feed/follow_top/", "webcast_sdk_version=170400&webcast_version_code=170400", body, &r); err != nil {
		return nil, err
	}
	var rooms []Video
	seen := make(map[string]bool, len(r.Data))
	for _, entry := range r.Data {
		v, ok := decodeRoom(entry.Room, true)
		if !ok {
			continue
		}
		v.Live.WebRID = firstNonEmpty(entry.WebRID, v.Live.WebRID)
		if v.Live.WebRID == "" || v.Author == "" || seen[v.Live.WebRID] {
			continue
		}
		seen[v.Live.WebRID] = true
		v.ID = "live:" + firstNonEmpty(v.Live.RoomID, v.Live.WebRID)
		v.AuthorFollow = max(v.AuthorFollow, 1)
		rooms = append(rooms, v)
	}
	return rooms, nil
}

// LiveRooms pages through the rooms on air that the live list recommends.
// Each page is a fresh pick, which may repeat a room shown before; those
// are left out. Logged in, each page of 20 is all new; with no login the
// picks keep coming back to one pool and bring 1 to 6 new rooms a page
// (measured 2026-12-03), so a page of repeats does not end the list: three
// in a row do.
func (c *Client) LiveRooms() Pager[Video] {
	return c.LiveRoomsContext(context.Background())
}

func (c *Client) LiveRoomsContext(ctx context.Context) Pager[Video] {
	seen := map[string]bool{}
	stale := 0
	return pager(func() ([]Video, bool, error) {
		var r struct {
			status
			Data []struct {
				Type   int
				Pseudo bool            `json:"is_pseudo_living"`
				Room   json.RawMessage `json:"data"`
			}
		}
		q := "app_name=douyin_web&live_id=1&request_tag_from=web&need_map=1&liveid=1&is_draw=1&inner_from_drawer=0&custom_count=30" +
			"&action=load_more&action_type=loadmore&enter_source=web_homepage_hot_web_live_card&source_key=web_homepage_hot_web_live_card&maxtime=0"
		if err := c.callJSONContext(ctx, "GET", "/webcast/feed/", q, "", &r); err != nil {
			return nil, false, err
		}
		var out []Video
		for _, d := range r.Data {
			if d.Type != 1 || d.Pseudo {
				continue
			}
			if v, ok := room(d.Room, true); ok && !seen[v.ID] {
				seen[v.ID] = true
				out = append(out, v)
			}
		}
		if len(out) > 0 {
			stale = 0
		} else {
			stale++
		}
		return out, stale < 3, nil
	})
}

// Image fetches a picture Douyin serves (a cover, an avatar), whose CDN wants
// the page's Referer as its videos' does.
func (c *Client) Image(u string) ([]byte, error) {
	return c.FetchMedia(context.Background(), u, 8<<20)
}

// FetchMedia downloads a Douyin CDN media asset (cover or direct DM video)
// using the client's transport and required Referer/User-Agent headers.
func (c *Client) FetchMedia(ctx context.Context, u string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", "https://www.douyin.com/")
	var tr http.RoundTripper
	if c.http != nil {
		tr = c.http.Transport
	}
	client := &http.Client{Timeout: 60 * time.Second, Transport: tr}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("dy: media %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// Download saves a video to dst, telling progress, when not nil, how much
// of total (-1 unknown) it has. The CDN refuses a request without the
// Referer.
func (c *Client) Download(u, dst string, progress func(done, total int64)) error {
	return c.DownloadContext(context.Background(), u, dst, progress)
}

// DownloadContext is Download, stopped, its .part removed, once ctx is done.
func (c *Client) DownloadContext(ctx context.Context, u, dst string, progress func(done, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", "https://www.douyin.com/")
	var tr http.RoundTripper
	if c.http != nil {
		tr = c.http.Transport
	}
	resp, err := (&http.Client{Timeout: 5 * time.Minute, Transport: tr}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("dy: download %s", resp.Status)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}
	_, err = CopyProgress(f, resp.Body, resp.ContentLength, progress)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst + ".part")
		return err
	}
	return os.Rename(dst+".part", dst)
}

// CopyProgress copies src to dst as io.Copy does, telling progress, when not
// nil, how much of total it has copied after each write.
func CopyProgress(dst io.Writer, src io.Reader, total int64, progress func(done, total int64)) (int64, error) {
	if progress == nil {
		return io.Copy(dst, src)
	}
	return io.Copy(io.MultiWriter(dst, &progressWriter{total: total, progress: progress}), src)
}

type progressWriter struct {
	done, total int64
	progress    func(done, total int64)
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.done += int64(len(p))
	w.progress(w.done, w.total)
	return len(p), nil
}
