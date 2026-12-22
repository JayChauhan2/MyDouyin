package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hub"
	"douyin/internal/media"
)

// A failed page keeps its cursor: the retry gets the page, not 列表已过期 (#267).
func TestCursorPageRetriesAfterAFailedFetch(t *testing.T) {
	calls := 0
	start := func() dy.Pager[int] {
		return func() ([]int, error) {
			calls++
			if calls == 2 {
				return nil, errors.New("offline")
			}
			return []int{calls}, nil
		}
	}
	p := newCursorPages[int]()
	ctx := context.Background()
	first, next, err := p.page(ctx, "feed", "", start)
	if err != nil || len(first) != 1 || next == "" {
		t.Fatalf("first page = %v, %q, %v", first, next, err)
	}
	if _, _, err := p.page(ctx, "feed", next, start); err == nil {
		t.Fatal("second page should fail")
	}
	got, _, err := p.page(ctx, "feed", next, start)
	if err != nil || len(got) != 1 || got[0] != 3 {
		t.Fatalf("retry = %v, %v; want [3]", got, err)
	}
}

func TestVodQualityPicksTheNamedElseTheFinestBelowElseSmart(t *testing.T) {
	v := dy.Video{PlayURL: "smart", Qualities: []dy.Quality{{Name: "2K", URL: "2k"}, {Name: "720P", URL: "720"}, {Name: "540P", URL: "540"}}}
	for _, tc := range []struct{ want, got string }{
		{"720P", "720"},
		{"4K", "2k"},
		{"1080P", "720"},
		{"", ""},
		{smartQuality, ""},
		{"原画", ""},
	} {
		q, ok := vodQuality(v, tc.want)
		if q.URL != tc.got || ok != (tc.got != "") {
			t.Errorf("vodQuality(%q) = %+v, %v; want %q", tc.want, q, ok, tc.got)
		}
	}
	if _, ok := vodQuality(dy.Video{Qualities: []dy.Quality{{Name: "1080P", URL: "1080"}}}, "540P"); ok {
		t.Error("nothing at or below 540P should fall back to 智能")
	}
}

func TestDouyinPlayAfterTrimAndDetailRefusal(t *testing.T) {
	cdn := fakeCDN(t)
	dir := t.TempDir()
	var details atomic.Int32
	tr := &http.Transport{}
	tr.RegisterProtocol("https", roundTripFunc(func(r *http.Request) (*http.Response, error) {
		h := make(http.Header)
		status, body := http.StatusOK, ""
		switch r.URL.Path {
		case "/ttwid/union/register/":
			h.Set("Set-Cookie", "ttwid=guest; Path=/")
		case "/aweme/v1/web/tab/feed/":
			body = fmt.Sprintf(`{"aweme_list":[{"aweme_id":"42","video":{"play_addr":{"url_list":["%s/ok/aweme/v1/play/42"]}}}]}`, cdn.URL)
		case "/aweme/v1/web/aweme/detail/":
			details.Add(1)
			status = http.StatusForbidden
		default:
			return nil, fmt.Errorf("unexpected path %s", r.URL.Path)
		}
		return &http.Response{StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	c, err := dy.NewAt(dir, tr)
	if err != nil {
		t.Fatal(err)
	}
	m := &dyMode{e: &env{profileDir: dir, settings: openSettings(filepath.Join(dir, "settings.json"))}, c: c,
		pages: newCursorPages[dy.Video](), notes: newCursorPages[dy.Comment](), videos: newVideoCache(), users: newUserCache()}
	t.Cleanup(m.Close)
	// Load the visible card just before the cache rolls over.
	for i := range keepVideos - 1 {
		id := fmt.Sprintf("old-%d", i)
		m.videos.put(id, dy.Video{ID: id})
	}
	page, err := m.Feed(t.Context(), FeedQuery{Channel: "recommend"})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("feed items=%d err=%v", len(page.Items), err)
	}
	scope := newScope(m.e)
	t.Cleanup(scope.release)
	play := func(id string) (PlaySession, error) {
		return m.Play(t.Context(), scope, PlayRequest{Source: ModeDouyin, ID: id})
	}
	m.videos.put("next", dy.Video{ID: "next"})
	m.Trim()
	s, err := play(page.Items[0].ID)
	if err != nil || details.Load() != 0 || httpGet(t, s.StreamURL) != "FAKE-VIDEO:/ok/aweme/v1/play/42" {
		t.Fatalf("play after trim: detail requests=%d, err=%v", details.Load(), err)
	}
	_, err = play("43")
	if details.Load() != 2 || err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "刷新") || strings.Contains(err.Error(), "/aweme/") {
		t.Fatalf("guest: detail requests=%d, err=%v", details.Load(), err)
	}
	if err := c.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "test"}}); err != nil {
		t.Fatal(err)
	}
	_, err = play("44")
	if details.Load() != 3 || err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "重新扫码") || strings.Contains(err.Error(), "/aweme/") {
		t.Fatalf("signed in: detail requests=%d, err=%v", details.Load(), err)
	}
}

func TestDouyinVODGainEvenWhenNormalizationDisabled(t *testing.T) {
	cdn := fakeCDN(t)
	dir := t.TempDir()
	settings := openSettings(filepath.Join(dir, "settings.json"))
	if _, _, err := settings.Patch([]byte(`{"loudnessNorm":false}`)); err != nil {
		t.Fatal(err)
	}
	m := &dyMode{e: &env{profileDir: dir, settings: settings}, videos: newVideoCache()}
	for _, tc := range []struct {
		id   string
		meta media.LoudnessMeta
		want float64
	}{
		{"loud", media.NewLoudnessMeta(-7, 1), 0.446683592},
		{"quiet", media.NewLoudnessMeta(-22, 0.2), 2.511886432},
		{"peak", media.NewLoudnessMeta(-22, 0.8), 0.89125 / 0.8},
		{"unknown", media.LoudnessMeta{}, 0},
	} {
		m.videos.put(tc.id, dy.Video{ID: tc.id, PlayURL: cdn.URL + "/ok/video.mp4", Loudness: tc.meta})
		scope := newScope(m.e)
		t.Cleanup(scope.release)
		s, err := m.Play(t.Context(), scope, PlayRequest{Source: ModeDouyin, ID: tc.id})
		if err != nil || math.Abs(s.VolumeGain-tc.want) > 1e-8 {
			t.Errorf("%s: gain = %v, want %v, err = %v", tc.id, s.VolumeGain, tc.want, err)
		}
	}
}

// Settings.PreferredQuality picks a Douyin video's definition unless the
// player names one (#267); a live room keeps its own.
func TestPreferredQualityPlaysDouyinVideosOnly(t *testing.T) {
	cdn := fakeCDN(t)
	path := filepath.Join(t.TempDir(), "settings.json")
	if _, _, err := openSettings(path).Patch([]byte(`{"preferredQuality":"1080P"}`)); err != nil {
		t.Fatal(err)
	}
	settings := openSettings(path)
	if got := settings.Get().PreferredQuality; got != "1080P" {
		t.Fatalf("saved preference read back as %q", got)
	}
	if _, _, err := settings.Patch([]byte(`{"preferredQuality":"8K"}`)); err == nil {
		t.Fatal("an unknown definition was accepted")
	}
	m := &dyMode{e: &env{profileDir: t.TempDir(), settings: settings}, videos: newVideoCache()}
	m.videos.put("v1", dy.Video{ID: "v1", PlayURL: cdn.URL + "/ok/smart.mp4", Qualities: []dy.Quality{
		{Name: "4K", URL: cdn.URL + "/ok/4k.mp4"}, {Name: "720P", URL: cdn.URL + "/ok/720.mp4"},
	}})
	hls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXTINF:2,\nseg.ts\n")
	}))
	t.Cleanup(hls.Close)
	// Named as a video's definitions are, so the preference would match one if it reached a room.
	m.videos.put("live:1", dy.Video{ID: "live:1", Live: &dy.Live{RoomID: "1", Streams: []dy.LiveStream{
		{Name: "720P", URL: hls.URL + "/720.m3u8"}, {Name: "1080P", URL: hls.URL + "/1080.m3u8"},
	}}})
	play := func(id, quality string) (PlaySession, string) {
		t.Helper()
		scope := newScope(m.e)
		t.Cleanup(scope.release)
		s, err := m.Play(t.Context(), scope, PlayRequest{Source: ModeDouyin, ID: id, Quality: quality})
		if err != nil {
			t.Fatalf("play %s %q: %v", id, quality, err)
		}
		active := ""
		for _, q := range s.Qualities {
			if q.Active {
				active += q.ID
			}
		}
		return s, active
	}

	if s, active := play("v1", ""); active != "720P" || httpGet(t, s.StreamURL) != "FAKE-VIDEO:/ok/720.mp4" {
		t.Fatalf("preferred 1080P played %q (qualities %+v)", active, s.Qualities)
	}
	if s, active := play("v1", "4K"); active != "4K" || httpGet(t, s.StreamURL) != "FAKE-VIDEO:/ok/4k.mp4" {
		t.Fatalf("a quality picked in the player played %q", active)
	}
	if s, active := play("v1", smartQuality); active != smartQuality || httpGet(t, s.StreamURL) != "FAKE-VIDEO:/ok/smart.mp4" {
		t.Fatalf("智能 picked in the player played %q", active)
	}
	if s, active := play("live:1", ""); active != "720P" {
		t.Fatalf("a live room played %q (qualities %+v)", active, s.Qualities)
	}
}

// 最高画质 plays a video's finest definition and a room's finest stream, and
// Settings.DouyinLiveQuality picks a room's stream unless the player names
// one, the finest at or below it where the room lacks it (#835).
func TestDouyinBestQualityAndLiveQualityPreference(t *testing.T) {
	v := dy.Video{PlayURL: "smart", Qualities: []dy.Quality{{Name: "8K", URL: "8k"}, {Name: "2K", URL: "2k"}, {Name: "720P", URL: "720"}}}
	if q, ok := vodQuality(v, bestQuality); !ok || q.URL != "8k" {
		t.Fatalf("最高画质 = %+v, %v", q, ok)
	}
	if _, ok := vodQuality(dy.Video{PlayURL: "smart"}, bestQuality); ok {
		t.Fatal("a video without definitions plays Douyin's pick")
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	settings := openSettings(path)
	for _, bad := range []string{`{"douyinLiveQuality":"1080P"}`, `{"douyinLiveQuality":"智能"}`} {
		if _, _, err := settings.Patch([]byte(bad)); err == nil {
			t.Fatalf("%s was accepted", bad)
		}
	}
	if _, _, err := settings.Patch([]byte(`{"preferredQuality":"最高画质","douyinLiveQuality":"蓝光"}`)); err != nil {
		t.Fatal(err)
	}
	if got := openSettings(path).Get(); got.PreferredQuality != bestQuality || got.DouyinLiveQuality != "蓝光" {
		t.Fatalf("saved preferences read back as %q / %q", got.PreferredQuality, got.DouyinLiveQuality)
	}

	hls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXTINF:2,\nseg.ts\n")
	}))
	t.Cleanup(hls.Close)
	m := &dyMode{e: &env{profileDir: t.TempDir(), settings: settings}, videos: newVideoCache()}
	m.videos.put("live:1", dy.Video{ID: "live:1", Live: &dy.Live{RoomID: "1", Streams: []dy.LiveStream{
		{Name: "原画", URL: hls.URL + "/origin.m3u8"}, {Name: "超清", URL: hls.URL + "/uhd.m3u8"}, {Name: "高清", URL: hls.URL + "/hd.m3u8"},
	}}})
	active := func(quality string) string {
		t.Helper()
		scope := newScope(m.e)
		t.Cleanup(scope.release)
		s, err := m.Play(t.Context(), scope, PlayRequest{Source: ModeDouyin, ID: "live:1", Quality: quality})
		if err != nil {
			t.Fatalf("play %q: %v", quality, err)
		}
		for _, q := range s.Qualities {
			if q.Active {
				return q.ID
			}
		}
		return ""
	}
	if got := active(""); got != "超清" {
		t.Fatalf("蓝光 preferred in a room without it played %q, want 超清", got)
	}
	if got := active("高清"); got != "高清" {
		t.Fatalf("a stream picked in the player played %q", got)
	}
	if _, _, err := settings.Patch([]byte(`{"douyinLiveQuality":"最高画质"}`)); err != nil {
		t.Fatal(err)
	}
	if got := active(""); got != "原画" {
		t.Fatalf("最高画质 played %q", got)
	}
}

func TestShortCommentImages(t *testing.T) {
	e := &env{apiBase: "http://127.0.0.1:43210"}
	pics := []dy.CommentPic{
		{Thumb: "https://cdn/thumb", Origin: "https://cdn/full"}, {}, {Thumb: "https://cdn/sticker", Sticker: true},
	}
	for _, mode := range []Mode{ModeDouyin, ModeTikTok} {
		page := shortComments(e, mode, []dy.Comment{{ID: "1", Pics: pics}}, "")
		want := []string{e.ImageURL(mode, "https://cdn/full"), e.ImageURL(mode, "https://cdn/sticker")}
		if len(page.Items) != 1 || !slices.Equal(page.Items[0].Images, want) {
			t.Errorf("%s: expected full-size photo followed by sticker fallback", mode)
		}
	}
}

type fakeDYAPI struct {
	chats           []dy.Chat
	chatsCalls      int
	recommend       []dy.Video
	picksPages      map[int][][]dy.Video
	picksErr        error
	picksCalls      []int
	followPages     [][]dy.Video
	followErr       error
	followLive      []dy.Video
	followLiveEr    error
	historyPages    [][]dy.Video
	historyErr      error
	selfUser        dy.User
	selfErr         error
	selfCalls       int
	followingPages  map[string][][]dy.User
	followingErr    error
	likedPages      map[string][][]dy.Video
	likedErr        error
	collectedPages  [][]dy.Video
	collectedErr    error
	watchLaterPages [][]dy.Video
	watchLaterErr   error
	myPostPages     map[string][][]dy.Video
	myPostErr       error
	liveRooms       map[string]dy.Video
	liveRoomErr     error
	videoPages      [][]dy.Video
	videoErr        error
	livePages       [][]dy.Video
	liveErr         error
	users           []dy.User
	usersErr        error
	profiles        map[string]dy.User
	profileErr      error
	postPages       map[string][][]dy.Video
	postErr         error

	published []dy.PublishCommentReq

	shareFriends    []dy.Sharee
	shareFriendsErr error
	shareToErr      error
	shareToCalls    []struct {
		v   dy.Video
		to  dy.Sharee
		dry bool
	}
	sendDMErr   error
	sendDMCalls []struct {
		chat dy.Chat
		text string
	}

	profileCalls  int
	liveRoomCalls int
	followCalls   []struct {
		uid, sec string
		on       bool
	}
}

func slicePager(pages [][]dy.Video, err error) dy.Pager[dy.Video] {
	idx := 0
	return func() ([]dy.Video, error) {
		if err != nil {
			return nil, err
		}
		if idx >= len(pages) {
			return nil, nil
		}
		p := pages[idx]
		idx++
		return p, nil
	}
}

func sliceUserPager(pages [][]dy.User, err error) dy.Pager[dy.User] {
	idx := 0
	return func() ([]dy.User, error) {
		if err != nil {
			return nil, err
		}
		if idx >= len(pages) {
			return nil, nil
		}
		p := pages[idx]
		idx++
		return p, nil
	}
}

func (f *fakeDYAPI) Feed() ([]dy.Video, error) { return f.recommend, nil }

func (f *fakeDYAPI) Picks(tab int) dy.Pager[dy.Video] {
	f.picksCalls = append(f.picksCalls, tab)
	return slicePager(f.picksPages[tab], f.picksErr)
}

func (f *fakeDYAPI) FollowFeed() dy.Pager[dy.Video] {
	return slicePager(f.followPages, f.followErr)
}

func (f *fakeDYAPI) FollowLive() ([]dy.Video, error) {
	return f.followLive, f.followLiveEr
}

func (f *fakeDYAPI) History() dy.Pager[dy.Video] {
	return slicePager(f.historyPages, f.historyErr)
}

func (f *fakeDYAPI) Self() (dy.User, error) {
	f.selfCalls++
	if f.selfErr != nil {
		return dy.User{}, f.selfErr
	}
	return f.selfUser, nil
}

func (f *fakeDYAPI) Following(secUID string) dy.Pager[dy.User] {
	return sliceUserPager(f.followingPages[secUID], f.followingErr)
}

func (f *fakeDYAPI) Liked(secUID string) dy.Pager[dy.Video] {
	return slicePager(f.likedPages[secUID], f.likedErr)
}

func (f *fakeDYAPI) CollectedMixes() dy.Pager[dy.CollectedMix] { return nil }
func (f *fakeDYAPI) MixVideos(string) dy.Pager[dy.Video]       { return slicePager(nil, nil) }

func (f *fakeDYAPI) Collected() dy.Pager[dy.Video] {
	return slicePager(f.collectedPages, f.collectedErr)
}

func (f *fakeDYAPI) WatchLater() dy.Pager[dy.Video] {
	return slicePager(f.watchLaterPages, f.watchLaterErr)
}

func (f *fakeDYAPI) MyPosts(secUID string) dy.Pager[dy.Video] {
	return slicePager(f.myPostPages[secUID], f.myPostErr)
}

func (f *fakeDYAPI) LiveRoom(_ context.Context, webRID string) (dy.Video, error) {
	f.liveRoomCalls++
	if f.liveRoomErr != nil {
		return dy.Video{}, f.liveRoomErr
	}
	if v, ok := f.liveRooms[webRID]; ok {
		return v, nil
	}
	return dy.Video{}, dy.ErrLiveEnded
}

func (f *fakeDYAPI) SearchGeneralElseVideos(string) dy.Pager[dy.Video] {
	return slicePager(f.videoPages, f.videoErr)
}

func (f *fakeDYAPI) SearchLive(string) dy.Pager[dy.Video] {
	return slicePager(f.livePages, f.liveErr)
}

func (f *fakeDYAPI) SearchUsers(string) ([]dy.User, error) {
	return f.users, f.usersErr
}

func (f *fakeDYAPI) Profile(secUID string) (dy.User, error) {
	f.profileCalls++
	if f.profileErr != nil {
		return dy.User{}, f.profileErr
	}
	u, ok := f.profiles[secUID]
	if !ok {
		return dy.User{}, errors.New("not found")
	}
	return u, nil
}

func (f *fakeDYAPI) Posts(secUID string) dy.Pager[dy.Video] {
	return slicePager(f.postPages[secUID], f.postErr)
}

func (f *fakeDYAPI) SetFollowed(uid, secUID string, on bool) (int, error) {
	if uid == "" {
		return 0, errors.New("missing uid")
	}
	f.followCalls = append(f.followCalls, struct {
		uid, sec string
		on       bool
	}{uid, secUID, on})
	if on {
		return 1, nil
	}
	return 0, nil
}

func (f *fakeDYAPI) Chats() ([]dy.Chat, error) {
	f.chatsCalls++
	return f.chats, nil
}

func (f *fakeDYAPI) ShareFriends() ([]dy.Sharee, error) {
	if f.shareFriendsErr != nil {
		return nil, f.shareFriendsErr
	}
	return f.shareFriends, nil
}

func (f *fakeDYAPI) ShareTo(v dy.Video, to dy.Sharee, dry bool) error {
	f.shareToCalls = append(f.shareToCalls, struct {
		v   dy.Video
		to  dy.Sharee
		dry bool
	}{v: v, to: to, dry: dry})
	return f.shareToErr
}

func (f *fakeDYAPI) SendDirectMessage(ch dy.Chat, text string) (dy.Message, error) {
	f.sendDMCalls = append(f.sendDMCalls, struct {
		chat dy.Chat
		text string
	}{chat: ch, text: text})
	if f.sendDMErr != nil {
		return dy.Message{}, f.sendDMErr
	}
	return dy.Message{Mine: true, Text: text}, nil
}

func (f *fakeDYAPI) PublishComment(req dy.PublishCommentReq) (dy.Comment, error) {
	f.published = append(f.published, req)
	return dy.Comment{ID: "c-new", Author: "我", Text: req.Text}, nil
}

func signInTestDY(t *testing.T, dir string) {
	t.Helper()
	raw, _ := json.Marshal([]dy.Cookie{{Name: "sessionid", Value: "test-session"}})
	if err := writeFileAtomic(filepath.Join(dir, "cookies.json"), raw); err != nil {
		t.Fatal(err)
	}
}

func newTestDYMode(t *testing.T, api dyAPI, signedIn bool) *dyMode {
	t.Helper()
	dir := t.TempDir()
	if signedIn {
		signInTestDY(t, dir)
	}
	settings := openSettings(filepath.Join(dir, "settings.json"))
	return &dyMode{
		e:        &env{profileDir: dir, apiBase: "http://127.0.0.1:43210", token: "tok", settings: settings},
		mixPages: newCursorPages[dy.CollectedMix](),
		mixes:    newAdaptCache[Detail](8),
		testAPI:  api,
		pages:    newCursorPages[dy.Video](),
		notes:    newCursorPages[dy.Comment](),
		videos:   newVideoCache(),
		users:    newUserCache(),
	}
}

func makeDYVideos(prefix string, start, count int) []dy.Video {
	out := make([]dy.Video, count)
	for i := range count {
		id := fmt.Sprintf("%s%d", prefix, start+i)
		out[i] = dy.Video{
			ID: id, Desc: "视频 " + id, Author: "作者A", AuthorID: "sec-a", AuthorUID: "1001",
			Avatar: "https://example.com/avatar.jpg", Cover: "https://example.com/c.jpg",
			PlayURL: "https://example.com/" + id + ".mp4", W: 720, H: 1280,
		}
	}
	return out
}

func TestDouyinSearchMultiSurfacesUsersLiveAndPaginatesVideos(t *testing.T) {
	page1 := append(makeDYVideos("v", 1, 8), dy.Video{ID: "album1", Album: &dy.PhotoAlbum{Photos: []dy.Photo{{URL: "https://example.com/p.jpg"}}}})
	page2 := makeDYVideos("v", 9, 8)
	page3 := makeDYVideos("v", 17, 5)
	live1 := []dy.Video{{
		ID: "live:r1", Desc: "吸猫直播间", Author: "猫主", AuthorID: "sec-live",
		Cover: "https://example.com/l1.jpg",
		Live:  &dy.Live{RoomID: "r1", WebRID: "w1", Viewers: "1.2万", HLS: "https://example.com/l1.m3u8"},
	}}
	live2 := []dy.Video{{
		ID: "live:r2", Desc: "猫咪日常", Author: "猫主2", AuthorID: "sec-live2",
		Cover: "https://example.com/l2.jpg",
		Live:  &dy.Live{RoomID: "r2", WebRID: "w2", Viewers: "520", HLS: "https://example.com/l2.m3u8"},
	}}
	api := &fakeDYAPI{
		videoPages: [][]dy.Video{page1, page2, page3},
		livePages:  [][]dy.Video{live1, live2},
		users: []dy.User{
			{ID: "sec-u1", UID: "2001", Name: "姜姜是也", Followers: 125000, Works: 45, Avatar: "https://example.com/u1.jpg"},
		},
	}
	m := newTestDYMode(t, api, true)

	secs, err := m.SearchMulti(t.Context(), "猫", "")
	if err != nil {
		t.Fatalf("SearchMulti initial: %v", err)
	}
	if len(secs) != 3 {
		t.Fatalf("got %d sections, want 3 (users, live, videos): %+v", len(secs), secs)
	}
	if secs[0].Kind != "user" || len(secs[0].Items) != 1 || secs[0].Items[0].ID != "user:sec-u1" || secs[0].Items[0].AuthorID != "sec-u1" {
		t.Fatalf("unexpected users section: %+v", secs[0])
	}
	if secs[1].Kind != "live" || len(secs[1].Items) != 1 || !secs[1].Items[0].IsLive || secs[1].NextCursor == "" {
		t.Fatalf("unexpected live section: %+v", secs[1])
	}
	// Page 1 had 8 playable videos (<12), so initial search fetched page 2 automatically (16 total) and kept cursor for page 3.
	if secs[2].Kind != "video" || len(secs[2].Items) != 16 || secs[2].NextCursor == "" {
		t.Fatalf("unexpected video section: len=%d next=%q", len(secs[2].Items), secs[2].NextCursor)
	}

	// Paginate videos -> returns only video section with page 3.
	moreVideos, err := m.SearchMulti(t.Context(), "猫", secs[2].NextCursor)
	if err != nil {
		t.Fatalf("SearchMulti video next page: %v", err)
	}
	if len(moreVideos) != 1 || moreVideos[0].Kind != "video" || len(moreVideos[0].Items) != 5 || moreVideos[0].Items[0].ID != "v17" {
		t.Fatalf("unexpected next video page: %+v", moreVideos)
	}

	// Paginate live -> returns only live section with page 2.
	moreLive, err := m.SearchMulti(t.Context(), "猫", secs[1].NextCursor)
	if err != nil {
		t.Fatalf("SearchMulti live next page: %v", err)
	}
	if len(moreLive) != 1 || moreLive[0].Kind != "live" || len(moreLive[0].Items) != 1 || moreLive[0].Items[0].ID != "live:w2" {
		t.Fatalf("unexpected next live page: %+v", moreLive)
	}
}

func TestDouyinSearchMultiKeepsVideosWhenAuxSearchesFail(t *testing.T) {
	api := &fakeDYAPI{
		videoPages: [][]dy.Video{makeDYVideos("v", 1, 12)},
		liveErr:    errors.New("live blocked"),
		usersErr:   errors.New("users blocked"),
	}
	m := newTestDYMode(t, api, true)

	secs, err := m.SearchMulti(t.Context(), "猫", "")
	if err != nil {
		t.Fatalf("SearchMulti should survive aux failures: %v", err)
	}
	if len(secs) != 1 || secs[0].Kind != "video" || len(secs[0].Items) != 12 {
		t.Fatalf("got %+v, want single 12-item video section", secs)
	}

	// When all searches fail with ErrNeedLogin, SearchMulti returns ErrNeedLogin.
	failAPI := &fakeDYAPI{videoErr: dy.ErrNeedLogin, liveErr: dy.ErrNeedLogin, usersErr: dy.ErrNeedLogin}
	fm := newTestDYMode(t, failAPI, false)
	if _, err := fm.SearchMulti(t.Context(), "猫", ""); err == nil {
		t.Fatal("expected error when all searches fail")
	} else if ce := asError(err); ce.Action != ActionLogin {
		t.Fatalf("error action = %q, want %q", ce.Action, ActionLogin)
	}
}

func TestDouyinAuthorFeedAndFollowInteract(t *testing.T) {
	liveRoom := dy.Video{
		ID: "live:room9", Desc: "开播中", Author: "姜姜是也", AuthorID: "sec-u1",
		Live: &dy.Live{RoomID: "room9", WebRID: "web9", Viewers: "888", HLS: "https://example.com/live.m3u8"},
	}
	api := &fakeDYAPI{
		profiles: map[string]dy.User{
			"sec-u1": {
				ID: "sec-u1", UID: "2001", Name: "姜姜是也", Handle: "jiangjiang", Place: "上海",
				Signature: "天天拍猫", Followers: 56000, Liked: 340000, Works: 20, FollowStatus: 0,
				Avatar: "https://example.com/u1.jpg", Live: &liveRoom,
			},
		},
		postPages: map[string][][]dy.Video{
			"sec-u1": {makeDYVideos("p", 1, 6), makeDYVideos("p", 7, 4)},
		},
	}
	m := newTestDYMode(t, api, true)

	page1, err := m.Feed(t.Context(), FeedQuery{Channel: "author:sec-u1"})
	if err != nil {
		t.Fatalf("author feed page 1: %v", err)
	}
	if page1.Hero == nil || page1.Hero.ID != "user:sec-u1" || page1.Hero.Title != "姜姜是也" {
		t.Fatalf("unexpected hero: %+v", page1.Hero)
	}
	if len(page1.Shelves) != 1 || page1.Shelves[0].ID != "live" || len(page1.Shelves[0].Items) != 1 || !page1.Shelves[0].Items[0].IsLive {
		t.Fatalf("expected live shelf for broadcasting creator: %+v", page1.Shelves)
	}
	if len(page1.Items) != 6 || !page1.HasMore || page1.NextCursor == "" {
		t.Fatalf("unexpected page 1 items: len=%d hasMore=%v next=%q", len(page1.Items), page1.HasMore, page1.NextCursor)
	}
	if api.profileCalls != 1 {
		t.Fatalf("profileCalls = %d, want 1", api.profileCalls)
	}

	page2, err := m.Feed(t.Context(), FeedQuery{Channel: "author:sec-u1", Cursor: page1.NextCursor})
	if err != nil {
		t.Fatalf("author feed page 2: %v", err)
	}
	if len(page2.Items) != 4 || page2.Items[0].ID != "p7" {
		t.Fatalf("unexpected page 2 items: %+v", page2.Items)
	}
	if api.profileCalls != 1 {
		t.Fatalf("paginating author feed must not re-fetch profile; profileCalls=%d", api.profileCalls)
	}

	// Follow creator directly from creator profile card ID ("user:sec-u1").
	act, err := m.Interact(t.Context(), Interaction{Source: ModeDouyin, ID: "user:sec-u1", AuthorID: "sec-u1", Action: "follow", On: true})
	if err != nil {
		t.Fatalf("follow from creator profile: %v", err)
	}
	if !act.Followed || len(api.followCalls) != 1 || api.followCalls[0].uid != "2001" {
		t.Fatalf("follow result = %+v calls = %+v", act, api.followCalls)
	}

	// PlaySession carries AuthorID and AuthorAvatar so the player can open the creator page.
	cdn := fakeCDN(t)
	m.videos.put("vplay", dy.Video{
		ID: "vplay", Desc: "小猫", Author: "姜姜是也", AuthorID: "sec-u1", Avatar: "https://example.com/u1.jpg",
		PlayURL: cdn.URL + "/ok/vplay.mp4",
	})
	scope := newScope(m.e)
	t.Cleanup(scope.release)
	sess, err := m.Play(t.Context(), scope, PlayRequest{Source: ModeDouyin, ID: "vplay"})
	if err != nil {
		t.Fatalf("play video: %v", err)
	}
	if sess.AuthorID != "sec-u1" || sess.AuthorAvatar == "" {
		t.Fatalf("session missing creator info: authorId=%q authorAvatar=%q", sess.AuthorID, sess.AuthorAvatar)
	}
}

func TestDouyinDislikeHTTP(t *testing.T) {
	for _, signedIn := range []bool{false, true} {
		t.Run(fmt.Sprintf("signedIn=%t", signedIn), func(t *testing.T) {
			c := startCore(t, Config{})
			videos := makeDYVideos("v", 1, 2)
			api := &fakeDYAPI{
				recommend:      videos,
				picksPages:     map[int][][]dy.Video{0: {videos}},
				selfUser:       dy.User{ID: "me"},
				likedPages:     map[string][][]dy.Video{"me": {videos}},
				collectedPages: [][]dy.Video{videos},
				historyPages:   [][]dy.Video{videos},
			}
			if signedIn {
				signInTestDY(t, c.env.profileDir)
			}
			open := func() {
				a, err := c.modeLocked(ModeDouyin)
				if err != nil {
					t.Fatal(err)
				}
				a.(*dyMode).testAPI = api
			}
			open()
			check := func(channel string, want ...string) {
				t.Helper()
				var page FeedPage
				code := call(t, c, "GET", "/api/v1/modes/douyin/feed?channel="+channel, nil, &page)
				var ids []string
				for _, card := range page.Items {
					ids = append(ids, card.ID)
				}
				if code != http.StatusOK || !slices.Equal(ids, want) {
					t.Fatalf("%s: HTTP %d, ids=%v want %v", channel, code, ids, want)
				}
			}
			check("recommend", "v1", "v2")
			in := Interaction{Source: ModeDouyin, ID: "v1", Action: "dislike", On: true}
			var actions PlayActions
			if code := call(t, c, "POST", "/api/v1/play/interact", in, &actions); code != http.StatusOK || actions.CanLike != signedIn {
				t.Fatalf("dislike HTTP %d, actions=%+v", code, actions)
			}
			check("recommend", "v2")
			c.modes[ModeDouyin].reset()
			open()
			check("recommend", "v2")
			check("picks", "v2")
			if signedIn {
				check("mine&filter=tab%3Dlikes", "v1", "v2")
				check("mine&filter=tab%3Dcollect", "v1", "v2")
				check("history", "v1", "v2")
			}
		})
	}
}

func TestDouyinDislikesKeepLatest500DistinctVideos(t *testing.T) {
	c := startCore(t, Config{})
	path := filepath.Join(c.env.dataDir, "douyin-disliked.json")
	ids := make([]string, 500)
	for i := range ids {
		ids[i] = fmt.Sprintf("v%d", i)
	}
	raw, _ := json.Marshal(ids)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"v499", "new"} {
		in := Interaction{Source: ModeDouyin, ID: id, Action: "dislike", On: true}
		if code := call(t, c, "POST", "/api/v1/play/interact", in, nil); code != http.StatusOK {
			t.Fatalf("dislike HTTP %d", code)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved []string
	if err := json.Unmarshal(raw, &saved); err != nil || !slices.Equal(saved, append([]string{"new", "v499"}, ids[:498]...)) {
		t.Fatalf("expected the 500 most recent distinct IDs, got %d entries, err=%v", len(saved), err)
	}
}

func TestDouyinSearchAndAuthorFeedHTTP(t *testing.T) {
	api := &fakeDYAPI{
		videoPages: [][]dy.Video{makeDYVideos("v", 1, 8), makeDYVideos("v", 9, 6), makeDYVideos("v", 15, 3)},
		livePages: [][]dy.Video{{
			{ID: "live:r1", Desc: "撸猫", Author: "主播", AuthorID: "sec-l", Live: &dy.Live{RoomID: "r1", WebRID: "w1", Viewers: "99", HLS: "https://example.com/l.m3u8"}},
		}},
		users:    []dy.User{{ID: "sec-u1", UID: "2001", Name: "猫奴", Followers: 5000, Works: 12}},
		profiles: map[string]dy.User{"sec-u1": {ID: "sec-u1", UID: "2001", Name: "猫奴", Signature: "吸猫日常", Followers: 5000, Works: 12}},
		postPages: map[string][][]dy.Video{
			"sec-u1": {makeDYVideos("u", 1, 4)},
		},
	}
	c := startCore(t, Config{})
	c.modes[ModeDouyin].a = &dyMode{
		e:       c.env,
		testAPI: api,
		pages:   newCursorPages[dy.Video](),
		notes:   newCursorPages[dy.Comment](),
		videos:  newVideoCache(),
		users:   newUserCache(),
	}

	var resp struct {
		Sections []SearchSection `json:"sections"`
	}
	if code := call(t, c, "GET", "/api/v1/search?mode=douyin&q="+url.QueryEscape("猫"), nil, &resp); code != http.StatusOK {
		t.Fatalf("search HTTP %d", code)
	}
	if len(resp.Sections) != 3 || resp.Sections[0].Kind != "user" || resp.Sections[1].Kind != "live" || resp.Sections[2].Kind != "video" {
		t.Fatalf("unexpected sections: %+v", resp.Sections)
	}
	if len(resp.Sections[2].Items) != 14 || resp.Sections[2].NextCursor == "" {
		t.Fatalf("video section len=%d next=%q", len(resp.Sections[2].Items), resp.Sections[2].NextCursor)
	}

	// Paginating search must not fail and returns page 3.
	var pageResp struct {
		Sections []SearchSection `json:"sections"`
	}
	q := "mode=douyin&q=" + url.QueryEscape("猫") + "&cursor=" + url.QueryEscape(resp.Sections[2].NextCursor)
	if code := call(t, c, "GET", "/api/v1/search?"+q, nil, &pageResp); code != http.StatusOK {
		t.Fatalf("search next page HTTP %d", code)
	}
	if len(pageResp.Sections) != 1 || len(pageResp.Sections[0].Items) != 3 {
		t.Fatalf("unexpected next page: %+v", pageResp.Sections)
	}

	// Creator feed endpoint returns hero profile and works.
	var feed FeedPage
	if code := call(t, c, "GET", "/api/v1/modes/douyin/feed?channel="+url.QueryEscape("author:sec-u1"), nil, &feed); code != http.StatusOK {
		t.Fatalf("author feed HTTP %d", code)
	}
	if feed.Hero == nil || feed.Hero.Title != "猫奴" || len(feed.Items) != 4 {
		t.Fatalf("unexpected author feed: hero=%+v items=%d", feed.Hero, len(feed.Items))
	}
}

type tracingDYAPI struct {
	mu           sync.Mutex
	inFlight     atomic.Int32
	maxInFlight  atomic.Int32
	order        []string
	videoPages   func(q string) dy.Pager[dy.Video]
	usersFn      func(q string) ([]dy.User, error)
	livePages    func(q string) dy.Pager[dy.Video]
	usersCalls   int
	liveCalls    int
	videoQueries []string
}

func (f *tracingDYAPI) enter(name string) func() {
	cur := f.inFlight.Add(1)
	for {
		prev := f.maxInFlight.Load()
		if cur <= prev || f.maxInFlight.CompareAndSwap(prev, cur) {
			break
		}
	}
	f.mu.Lock()
	f.order = append(f.order, name)
	f.mu.Unlock()
	time.Sleep(5 * time.Millisecond)
	return func() { f.inFlight.Add(-1) }
}

func (f *tracingDYAPI) SearchGeneralElseVideos(q string) dy.Pager[dy.Video] {
	f.mu.Lock()
	f.videoQueries = append(f.videoQueries, q)
	f.mu.Unlock()
	base := f.videoPages(q)
	return func() ([]dy.Video, error) {
		defer f.enter("videos:" + q)()
		return base()
	}
}

func (f *tracingDYAPI) SearchUsers(q string) ([]dy.User, error) {
	defer f.enter("users:" + q)()
	f.mu.Lock()
	f.usersCalls++
	f.mu.Unlock()
	return f.usersFn(q)
}

func (f *tracingDYAPI) SearchLive(q string) dy.Pager[dy.Video] {
	f.mu.Lock()
	f.liveCalls++
	f.mu.Unlock()
	base := f.livePages(q)
	return func() ([]dy.Video, error) {
		defer f.enter("live:" + q)()
		return base()
	}
}

func (f *tracingDYAPI) Feed() ([]dy.Video, error)                 { return nil, nil }
func (f *tracingDYAPI) Picks(int) dy.Pager[dy.Video]              { return slicePager(nil, nil) }
func (f *tracingDYAPI) FollowFeed() dy.Pager[dy.Video]            { return slicePager(nil, nil) }
func (f *tracingDYAPI) FollowLive() ([]dy.Video, error)           { return nil, nil }
func (f *tracingDYAPI) History() dy.Pager[dy.Video]               { return slicePager(nil, nil) }
func (f *tracingDYAPI) Self() (dy.User, error)                    { return dy.User{}, errors.New("unused") }
func (f *tracingDYAPI) Following(string) dy.Pager[dy.User]        { return sliceUserPager(nil, nil) }
func (f *tracingDYAPI) Liked(string) dy.Pager[dy.Video]           { return slicePager(nil, nil) }
func (f *tracingDYAPI) CollectedMixes() dy.Pager[dy.CollectedMix] { return nil }
func (f *tracingDYAPI) MixVideos(string) dy.Pager[dy.Video]       { return slicePager(nil, nil) }
func (f *tracingDYAPI) Collected() dy.Pager[dy.Video]             { return slicePager(nil, nil) }
func (f *tracingDYAPI) WatchLater() dy.Pager[dy.Video]            { return slicePager(nil, nil) }
func (f *tracingDYAPI) MyPosts(string) dy.Pager[dy.Video]         { return slicePager(nil, nil) }
func (f *tracingDYAPI) LiveRoom(context.Context, string) (dy.Video, error) {
	return dy.Video{}, errors.New("unused")
}
func (f *tracingDYAPI) Profile(string) (dy.User, error) { return dy.User{}, errors.New("unused") }
func (f *tracingDYAPI) Posts(string) dy.Pager[dy.Video] { return slicePager(nil, nil) }
func (f *tracingDYAPI) SetFollowed(string, string, bool) (int, error) {
	return 0, errors.New("unused")
}
func (f *tracingDYAPI) PublishComment(dy.PublishCommentReq) (dy.Comment, error) {
	return dy.Comment{}, errors.New("unused")
}
func (f *tracingDYAPI) Chats() ([]dy.Chat, error) { return nil, errors.New("unused") }
func (f *tracingDYAPI) ShareFriends() ([]dy.Sharee, error) {
	return nil, errors.New("unused")
}
func (f *tracingDYAPI) ShareTo(dy.Video, dy.Sharee, bool) error {
	return errors.New("unused")
}
func (f *tracingDYAPI) SendDirectMessage(dy.Chat, string) (dy.Message, error) {
	return dy.Message{}, errors.New("unused")
}

// #459: SearchMulti serializes video -> users -> live instead of fanning out
// simultaneous signed requests, puts throttled aux endpoints on cooldown when
// ErrVerify fires, skips live in the same search after a users verify block,
// and still surfaces videos + user-embedded live rooms on consecutive searches.
func TestDouyinSearchMultiSerializesAndCoolsDownAuxVerify(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	usersErr := error(nil)
	liveErr := error(nil)
	userLive := dy.Video{
		ID: "live:r-user", Desc: "博主直播", Author: "主播甲", AuthorID: "sec-u1",
		Live: &dy.Live{RoomID: "r-user", WebRID: "w-user", Viewers: "321", HLS: "https://example.com/u.m3u8"},
	}
	api := &tracingDYAPI{
		videoPages: func(q string) dy.Pager[dy.Video] {
			return slicePager([][]dy.Video{makeDYVideos(q+"-", 1, 12)}, nil)
		},
		usersFn: func(q string) ([]dy.User, error) {
			if usersErr != nil {
				return nil, usersErr
			}
			return []dy.User{{ID: "sec-u1", UID: "1", Name: "主播甲", Live: &userLive}}, nil
		},
		livePages: func(q string) dy.Pager[dy.Video] {
			if liveErr != nil {
				return slicePager(nil, liveErr)
			}
			return slicePager([][]dy.Video{{userLive}}, nil)
		},
	}
	m := newTestDYMode(t, api, true)
	m.nowFunc = func() time.Time { return now }

	// Search 1: runs videos, then users, then live sequentially (never >1 in flight)
	// and deduplicates userLive returned by both users and live search.
	secs, err := m.SearchMulti(t.Context(), "猫", "")
	if err != nil {
		t.Fatalf("search 1: %v", err)
	}
	if api.maxInFlight.Load() != 1 {
		t.Fatalf("maxInFlight = %d, want 1 (no simultaneous fan-out)", api.maxInFlight.Load())
	}
	wantOrder := []string{"videos:猫", "users:猫", "live:猫"}
	if !slices.Equal(api.order, wantOrder) {
		t.Fatalf("call order = %v, want %v", api.order, wantOrder)
	}
	if len(secs) != 3 || secs[1].Kind != "live" || len(secs[1].Items) != 1 {
		t.Fatalf("unexpected sections / live dedupe: %+v", secs)
	}

	// Search 2: SearchUsers hits ErrVerify -> skips SearchLive in this search and puts users on cooldown.
	usersErr = dy.ErrVerify
	api.order = nil
	secs, err = m.SearchMulti(t.Context(), "狗", "")
	if err != nil {
		t.Fatalf("search 2 should keep videos when users hits verify: %v", err)
	}
	if len(secs) != 1 || secs[0].Kind != "video" || len(secs[0].Items) != 12 {
		t.Fatalf("search 2 sections = %+v", secs)
	}
	if !slices.Equal(api.order, []string{"videos:狗", "users:狗"}) {
		t.Fatalf("search 2 order = %v, want live skipped after users ErrVerify", api.order)
	}

	// Search 3 (during cooldown): skips SearchUsers completely, runs videos then live.
	api.order = nil
	liveErr = dy.ErrVerify
	secs, err = m.SearchMulti(t.Context(), "鱼", "")
	if err != nil || len(secs) != 1 || secs[0].Kind != "video" {
		t.Fatalf("search 3 = %+v, %v", secs, err)
	}
	if !slices.Equal(api.order, []string{"videos:鱼", "live:鱼"}) {
		t.Fatalf("search 3 order = %v, want users skipped on cooldown", api.order)
	}

	// Search 4 (both aux endpoints on cooldown): only video search runs.
	api.order = nil
	secs, err = m.SearchMulti(t.Context(), "鸟", "")
	if err != nil || len(secs) != 1 || secs[0].Kind != "video" {
		t.Fatalf("search 4 = %+v, %v", secs, err)
	}
	if !slices.Equal(api.order, []string{"videos:鸟"}) {
		t.Fatalf("search 4 order = %v, want both aux skipped on cooldown", api.order)
	}

	// After cooldown expires, aux endpoints run again.
	now = now.Add(dySearchAuxCooldown + time.Second)
	usersErr, liveErr = nil, nil
	api.order = nil
	secs, err = m.SearchMulti(t.Context(), "花", "")
	if err != nil || len(secs) != 3 {
		t.Fatalf("search 5 after cooldown = %d sections, %v", len(secs), err)
	}
	if !slices.Equal(api.order, []string{"videos:花", "users:花", "live:花"}) {
		t.Fatalf("search 5 order = %v", api.order)
	}
}

// #459: SearchMulti returns ErrVerify directly without poking aux endpoints
// when primary video search itself fails with ErrVerify, and preserves the
// pagination cursor when a top-up fetch hits a transient error.
func TestDouyinSearchMultiPrimaryVerifyAndCursorPreservation(t *testing.T) {
	t.Run("primary ErrVerify short-circuits aux calls", func(t *testing.T) {
		api := &tracingDYAPI{
			videoPages: func(string) dy.Pager[dy.Video] { return slicePager(nil, dy.ErrVerify) },
			usersFn:    func(string) ([]dy.User, error) { return nil, nil },
			livePages:  func(string) dy.Pager[dy.Video] { return slicePager(nil, nil) },
		}
		m := newTestDYMode(t, api, true)
		if _, err := m.SearchMulti(t.Context(), "猫", ""); err == nil {
			t.Fatal("expected verify error")
		}
		if api.usersCalls != 0 || api.liveCalls != 0 {
			t.Fatalf("aux endpoints should not be called after primary ErrVerify: users=%d live=%d", api.usersCalls, api.liveCalls)
		}
	})

	t.Run("verification during top-up keeps page and blocks auxiliary requests", func(t *testing.T) {
		calls := 0
		api := &tracingDYAPI{videoPages: func(string) dy.Pager[dy.Video] {
			return func() ([]dy.Video, error) {
				calls++
				switch calls {
				case 1:
					return makeDYVideos("v", 1, 5), nil
				case 2:
					return nil, dy.ErrVerify
				default:
					return makeDYVideos("v", 6, 1), nil
				}
			}
		}}
		m := newTestDYMode(t, api, true)
		secs, err := m.SearchMulti(t.Context(), "分页", "")
		if err != nil || len(secs) != 1 || len(secs[0].Items) != 5 || secs[0].ErrorCode != "need_companion" || secs[0].NextCursor == "" || api.usersCalls+api.liveCalls != 0 {
			t.Fatalf("partial result=%+v err=%v calls=%v", secs, err, api.order)
		}
		next, err := m.SearchMulti(t.Context(), "分页", secs[0].NextCursor)
		if err != nil || len(next) != 1 || len(next[0].Items) != 1 || next[0].Items[0].ID != "v6" {
			t.Fatalf("retry=%+v err=%v", next, err)
		}
	})

	t.Run("low-yield initial fetch keeps valid cursor if page 2 fails transiently", func(t *testing.T) {
		calls := 0
		api := &tracingDYAPI{
			videoPages: func(string) dy.Pager[dy.Video] {
				return func() ([]dy.Video, error) {
					calls++
					switch calls {
					case 1:
						return makeDYVideos("v", 1, 5), nil
					case 2:
						return nil, errors.New("temporary timeout")
					case 3:
						return makeDYVideos("v", 6, 7), nil
					default:
						return nil, nil
					}
				}
			},
			usersFn:   func(string) ([]dy.User, error) { return nil, nil },
			livePages: func(string) dy.Pager[dy.Video] { return slicePager(nil, nil) },
		}
		m := newTestDYMode(t, api, true)

		secs, err := m.SearchMulti(t.Context(), "稀缺", "")
		if err != nil {
			t.Fatalf("initial search failed: %v", err)
		}
		if len(secs) != 1 || len(secs[0].Items) != 5 || secs[0].NextCursor == "" {
			t.Fatalf("expected 5 items with preserved cursor, got %+v", secs)
		}

		// Retrying with the returned cursor succeeds and yields page 2 items cleanly.
		more, err := m.SearchMulti(t.Context(), "稀缺", secs[0].NextCursor)
		if err != nil {
			t.Fatalf("next page retry failed: %v", err)
		}
		if len(more) != 1 || len(more[0].Items) != 7 || more[0].Items[0].ID != "v6" {
			t.Fatalf("unexpected retry page: %+v", more)
		}
	})

	// #575: When SearchGeneral trips ErrVerify during video search, skip aux
	// users/live calls for that search instead of poking Douyin's rate limiter.
	t.Run("general verify trip skips aux calls for that search", func(t *testing.T) {
		generalBlocked := false
		api := &tracingDYAPI{
			videoPages: func(q string) dy.Pager[dy.Video] {
				return func() ([]dy.Video, error) {
					generalBlocked = true
					return makeDYVideos(q+"-", 1, 12), nil
				}
			},
			usersFn:   func(string) ([]dy.User, error) { return []dy.User{{ID: "sec-1", Name: "用户"}}, nil },
			livePages: func(string) dy.Pager[dy.Video] { return slicePager([][]dy.Video{makeDYVideos("l", 1, 1)}, nil) },
		}
		m := newTestDYMode(t, api, true)
		m.generalBlockedFn = func() bool { return generalBlocked }

		secs, err := m.SearchMulti(t.Context(), "科技", "")
		if err != nil {
			t.Fatalf("SearchMulti after general verify fallback: %v", err)
		}
		if len(secs) != 1 || secs[0].Kind != "video" || len(secs[0].Items) != 12 {
			t.Fatalf("got sections %+v, want 12 videos only", secs)
		}
		if api.usersCalls != 0 || api.liveCalls != 0 {
			t.Fatalf("expected aux endpoints skipped when general verify tripped: users=%d live=%d", api.usersCalls, api.liveCalls)
		}
	})
}

// #575: Douyin TV personal center ("我的") requires login and exposes paginated
// following creators (with followed=true ready for CreatorScreen), likes,
// favorites, watch later, and own posts.
func TestDouyinMinePersonalCenterTabsAndPagination(t *testing.T) {
	api := &fakeDYAPI{
		selfUser: dy.User{ID: "sec-self", UID: "9001", Name: "测试号"},
		followingPages: map[string][][]dy.User{
			"sec-self": {
				{
					{ID: "sec-c1", UID: "101", Name: "创作者甲", Followers: 12000, Works: 33, Avatar: "https://example.com/a1.jpg"},
					{ID: "sec-c2", UID: "102", Name: "创作者乙", Followers: 8500, Works: 19, Avatar: "https://example.com/a2.jpg"},
				},
				{
					{ID: "sec-c3", UID: "103", Name: "创作者丙", Followers: 4200, Works: 8, Avatar: "https://example.com/a3.jpg"},
				},
			},
		},
		likedPages:      map[string][][]dy.Video{"sec-self": {makeDYVideos("like-", 1, 3)}},
		collectedPages:  [][]dy.Video{makeDYVideos("col-", 1, 2)},
		watchLaterPages: [][]dy.Video{makeDYVideos("wl-", 1, 2)},
		myPostPages:     map[string][][]dy.Video{"sec-self": {makeDYVideos("post-", 1, 4)}},
	}

	// Logged out -> ErrNeedLogin.
	loggedOut := newTestDYMode(t, api, false)
	if _, err := loggedOut.Feed(t.Context(), FeedQuery{Channel: "mine"}); err == nil {
		t.Fatal("expected ErrNeedLogin when signed out")
	} else if ce := asError(err); ce.Action != ActionLogin {
		t.Fatalf("logged-out action = %q, want %q", ce.Action, ActionLogin)
	}

	m := newTestDYMode(t, api, true)

	// Default tab ("") -> 关注的人 page 1.
	p1, err := m.Feed(t.Context(), FeedQuery{Channel: "mine"})
	if err != nil {
		t.Fatalf("mine default: %v", err)
	}
	if len(p1.Filters) != 1 || p1.Filters[0].Key != "tab" || len(p1.Filters[0].Options) != 7 {
		t.Fatalf("unexpected mine filters: %+v", p1.Filters)
	}
	if len(p1.Items) != 2 || p1.Items[0].ID != "user:sec-c1" || p1.Items[0].AuthorID != "sec-c1" || !p1.HasMore {
		t.Fatalf("unexpected following page 1: %+v", p1)
	}
	if followed, _ := p1.Items[0].Extra["followed"].(bool); !followed {
		t.Fatalf("following creator card should mark followed=true: %+v", p1.Items[0].Extra)
	}
	if api.selfCalls != 1 {
		t.Fatalf("selfCalls = %d, want 1", api.selfCalls)
	}

	// Page 2 of 关注的人 reuses cached selfSecUID without re-calling Self().
	p2, err := m.Feed(t.Context(), FeedQuery{Channel: "mine", Cursor: p1.NextCursor})
	if err != nil {
		t.Fatalf("mine following page 2: %v", err)
	}
	if len(p2.Items) != 1 || p2.Items[0].ID != "user:sec-c3" {
		t.Fatalf("unexpected following page 2: %+v", p2.Items)
	}
	if api.selfCalls != 1 {
		t.Fatalf("selfCalls after page 2 = %d, want 1", api.selfCalls)
	}

	public := makeDYVideos("visible-", 1, 2)
	public[1].Public = true
	api.myPostPages["sec-self"] = append(api.myPostPages["sec-self"], public)

	// Verify likes, collect, watch_later, and posts tabs.
	for _, tc := range []struct {
		tab     string
		wantID  string
		wantLen int
	}{
		{"likes", "like-1", 3},
		{"collect", "col-1", 2},
		{"watch_later", "wl-1", 2},
		{"posts", "post-1", 4},
		{"public_posts", "visible-2", 1},
	} {
		fp, err := m.Feed(t.Context(), FeedQuery{Channel: "mine", Filter: url.Values{"tab": {tc.tab}}})
		if err != nil {
			t.Fatalf("mine tab %q: %v", tc.tab, err)
		}
		if len(fp.Items) != tc.wantLen || fp.Items[0].ID != tc.wantID {
			t.Fatalf("mine tab %q = %+v, want len=%d first=%q", tc.tab, fp.Items, tc.wantLen, tc.wantID)
		}
	}
	if api.selfCalls != 1 {
		t.Fatalf("cached selfSecUID should be reused across mine tabs; selfCalls=%d", api.selfCalls)
	}
}

// #477: Android 9 WebViews can fail to boot creator.douyin.com's React bundle,
// leaving LoginStateJS returning empty Src. QRPoll falls back from creator ->
// sso.douyin.com direct QR -> www.douyin.com/user/self, and fails cleanly after
// the empty-QR timeout instead of hanging forever.
func TestDouyinQRFallbackToSSOAndConfirm(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	client, err := dy.NewAt(dir, &http.Transport{})
	if err != nil {
		t.Fatal(err)
	}
	ssoStep := 0
	var seenPages []string
	m := &dyMode{
		e:       &env{profileDir: dir, settings: openSettings(filepath.Join(dir, "settings.json"))},
		c:       client,
		pages:   newCursorPages[dy.Video](),
		notes:   newCursorPages[dy.Comment](),
		videos:  newVideoCache(),
		users:   newUserCache(),
		nowFunc: func() time.Time { return now },
		qrEval: func(_ context.Context, pageURL, js string) (WebResult, error) {
			seenPages = append(seenPages, pageURL)
			switch {
			case strings.HasPrefix(pageURL, "https://creator.douyin.com/"):
				return WebResult{Value: []byte(`{"src":"","scanned":false,"expired":false,"verify":false}`)}, nil
			case strings.HasPrefix(pageURL, "https://sso.douyin.com/"):
				if strings.Contains(js, "/get_qrcode/") {
					return WebResult{Value: []byte(`{"ok":true,"token":"tok-1","qrcode":"QUJD"}`)}, nil
				}
				ssoStep++
				if ssoStep == 1 {
					return WebResult{Value: []byte(`{"ok":true,"status":"2","redirectUrl":""}`)}, nil
				}
				return WebResult{Value: []byte(`{"ok":true,"status":"3","redirectUrl":"https://www.douyin.com/passport/sso/login?ticket=1"}`)}, nil
			case strings.HasPrefix(pageURL, "https://www.douyin.com/passport/sso/login"):
				return WebResult{Value: []byte(`true`)}, nil
			case pageURL == dy.LoginURL:
				return WebResult{
					Value:   []byte(`"valid"`),
					Cookies: []webCookie{{Name: "sessionid", Value: "sid-sso", Domain: ".douyin.com", Path: "/"}},
				}, nil
			default:
				return WebResult{}, fmt.Errorf("unexpected page %s", pageURL)
			}
		},
	}

	start, err := m.QRStart(t.Context())
	if err != nil {
		t.Fatalf("QRStart: %v", err)
	}
	// Poll 1: creator returns empty -> stays waiting on creator.
	p1, err := m.QRPoll(t.Context(), start.SessionID)
	if err != nil || p1.Status != QRWaiting || p1.QRURL != "" {
		t.Fatalf("poll 1 = %+v, %v", p1, err)
	}
	// Poll 2: creator empty again (2 empty polls) -> advances to SSO in the same poll and yields data URI QR.
	now = now.Add(2 * time.Second)
	p2, err := m.QRPoll(t.Context(), start.SessionID)
	if err != nil || p2.Status != QRWaiting || p2.QRURL != "data:image/png;base64,QUJD" {
		t.Fatalf("poll 2 = %+v, %v; want SSO data URI QR", p2, err)
	}
	// Poll 3: SSO reports scanned.
	now = now.Add(2 * time.Second)
	p3, err := m.QRPoll(t.Context(), start.SessionID)
	if err != nil || p3.Status != QRScanned {
		t.Fatalf("poll 3 = %+v, %v; want scanned", p3, err)
	}
	// Poll 4: SSO reports confirmed with redirect -> confirms LoginCheckJS and saves cookies.
	now = now.Add(2 * time.Second)
	p4, err := m.QRPoll(t.Context(), start.SessionID)
	if err != nil || p4.Status != QRConfirmed {
		t.Fatalf("poll 4 = %+v, %v; want confirmed", p4, err)
	}
	if !m.signedIn() {
		t.Fatal("cookies were not saved after SSO confirmation")
	}
}

func TestDouyinQRFallsBackToWebAndBoundsTimeout(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	var stages []string
	webReturnQR := false
	m := &dyMode{
		e:       &env{profileDir: dir, settings: openSettings(filepath.Join(dir, "settings.json"))},
		pages:   newCursorPages[dy.Video](),
		notes:   newCursorPages[dy.Comment](),
		videos:  newVideoCache(),
		users:   newUserCache(),
		nowFunc: func() time.Time { return now },
		qrEval: func(_ context.Context, pageURL, _ string) (WebResult, error) {
			stages = append(stages, pageURL)
			if pageURL == dy.LoginURL && webReturnQR {
				return WebResult{Value: []byte(`{"src":"data:image/png;base64,V0VC","scanned":false,"expired":false,"verify":false}`)}, nil
			}
			if strings.HasPrefix(pageURL, "https://sso.douyin.com/") {
				return WebResult{Value: []byte(`{"ok":false,"errorCode":-1}`)}, nil
			}
			return WebResult{Value: []byte(`{"src":"","scanned":false,"expired":false,"verify":false}`)}, nil
		},
	}

	// Case 1: creator fails empty -> SSO fails empty -> www.douyin.com/user/self succeeds.
	webReturnQR = true
	start, err := m.QRStart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = m.QRPoll(t.Context(), start.SessionID) // creator #1
	now = now.Add(2 * time.Second)
	_, _ = m.QRPoll(t.Context(), start.SessionID) // creator #2 -> SSO #1
	now = now.Add(2 * time.Second)
	p, err := m.QRPoll(t.Context(), start.SessionID) // SSO #2 -> web LoginURL succeeds
	if err != nil || p.Status != QRWaiting || p.QRURL != "data:image/png;base64,V0VC" {
		t.Fatalf("web fallback poll = %+v, %v; stages=%v", p, err, stages)
	}

	// Case 2: all stages yield empty QR past 20s -> returns QRFailed with actionable guidance.
	webReturnQR = false
	start2, err := m.QRStart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(dyQREmptyTimeout + time.Second)
	failed, err := m.QRPoll(t.Context(), start2.SessionID)
	if err != nil || failed.Status != QRFailed || !strings.Contains(failed.Message, "手机遥控") {
		t.Fatalf("timeout poll = %+v, %v; want actionable QRFailed", failed, err)
	}
}

// #574: When an earlier QR stage (creator.douyin.com) hits its eval timeout,
// fallback stages (sso.douyin.com / www.douyin.com) must still receive a fresh
// non-expired stage context instead of failing immediately with DeadlineExceeded.
func TestDouyinQRStageTimeoutStillRunsFallbackStages(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	var ssoCtxErr error
	var calls []string
	m := &dyMode{
		e:       &env{profileDir: dir, settings: openSettings(filepath.Join(dir, "settings.json"))},
		pages:   newCursorPages[dy.Video](),
		notes:   newCursorPages[dy.Comment](),
		videos:  newVideoCache(),
		users:   newUserCache(),
		nowFunc: func() time.Time { return now },
		qrEval: func(ctx context.Context, pageURL, _ string) (WebResult, error) {
			calls = append(calls, pageURL)
			if strings.HasPrefix(pageURL, "https://creator.douyin.com/") {
				return WebResult{}, context.DeadlineExceeded
			}
			if strings.HasPrefix(pageURL, "https://sso.douyin.com/") {
				ssoCtxErr = ctx.Err()
				return WebResult{Value: []byte(`{"ok":true,"token":"tok-fresh","qrcode":"QUJD"}`)}, nil
			}
			return WebResult{}, fmt.Errorf("unexpected page %s", pageURL)
		},
	}

	start, err := m.QRStart(t.Context())
	if err != nil {
		t.Fatalf("QRStart: %v", err)
	}
	p, err := m.QRPoll(t.Context(), start.SessionID)
	if err != nil || p.Status != QRWaiting || p.QRURL != "data:image/png;base64,QUJD" {
		t.Fatalf("poll after stage 0 timeout = %+v, %v; calls=%v", p, err, calls)
	}
	if ssoCtxErr != nil {
		t.Fatalf("SSO fallback stage received cancelled/expired context: %v", ssoCtxErr)
	}
	if len(calls) != 2 || !strings.HasPrefix(calls[0], "https://creator.douyin.com/") || !strings.HasPrefix(calls[1], "https://sso.douyin.com/") {
		t.Fatalf("unexpected stage call sequence: %v", calls)
	}
}

// #459 / #467: 关注 channel prepends live followed creators (and survives FollowLive
// errors), 关注直播 channel lists live followed creators, Play refreshes preview live
// rooms and records them to hub history, and 历史 merges watched live rooms with badge.
func TestDouyinFollowLivePlayAndHistoryMerge(t *testing.T) {
	hls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXTINF:2,\nseg.ts\n")
	}))
	t.Cleanup(hls.Close)

	livePreview := dy.Video{
		ID: "live:r1", Desc: "深夜聊天", Author: "主播甲", AuthorID: "sec-live1",
		Avatar: "https://example.com/a.jpg", Cover: "https://example.com/live.jpg",
		Live: &dy.Live{RoomID: "r1", WebRID: "w1", Viewers: "2.3万"},
	}
	liveFull := livePreview
	liveFull.Live = &dy.Live{
		RoomID: "r1", WebRID: "w1", Viewers: "2.3万",
		HLS: hls.URL + "/live.m3u8", Streams: []dy.LiveStream{{Name: "蓝光", URL: hls.URL + "/live.m3u8", H264: true}},
	}
	api := &fakeDYAPI{
		followLive:   []dy.Video{livePreview},
		followPages:  [][]dy.Video{makeDYVideos("f", 1, 3)},
		historyPages: [][]dy.Video{makeDYVideos("h", 1, 2)},
		liveRooms:    map[string]dy.Video{"w1": liveFull},
	}
	m := newTestDYMode(t, api, true)
	hlog, err := hub.OpenLog(filepath.Join(m.e.profileDir, "hub.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = hlog.Flush() })
	m.e.hub = hlog

	// 1. 关注 page 1 prepends live followed creator with 直播中 badge ahead of videos.
	fp, err := m.Feed(t.Context(), FeedQuery{Channel: "follow"})
	if err != nil {
		t.Fatalf("follow feed: %v", err)
	}
	if len(fp.Items) != 4 || !fp.Items[0].IsLive || fp.Items[0].ID != "live:w1" || fp.Items[0].Badge != "直播中" {
		t.Fatalf("follow feed items = %+v", fp.Items)
	}

	// 2. 关注直播 channel returns only live followed creators.
	flp, err := m.Feed(t.Context(), FeedQuery{Channel: "follow_live"})
	if err != nil || len(flp.Items) != 1 || flp.Items[0].ID != "live:w1" {
		t.Fatalf("follow_live feed = %+v, %v", flp, err)
	}

	// 3. Playing the preview live card fetches fresh stream URLs via LiveRoom and records to hub.
	scope := newScope(m.e)
	t.Cleanup(scope.release)
	sess, err := m.Play(t.Context(), scope, PlayRequest{Source: ModeDouyin, ID: "live:w1"})
	if err != nil || !sess.IsLive || api.liveRoomCalls != 1 {
		t.Fatalf("play live preview = %+v, err=%v, liveRoomCalls=%d", sess, err, api.liveRoomCalls)
	}

	// 4. 历史 channel merges the watched Douyin live room at the top with 直播 badge.
	hp, err := m.Feed(t.Context(), FeedQuery{Channel: "history"})
	if err != nil {
		t.Fatalf("history feed: %v", err)
	}
	if len(hp.Items) != 3 || !hp.Items[0].IsLive || hp.Items[0].ID != "live:w1" || hp.Items[0].Badge != "直播" {
		t.Fatalf("history feed items = %+v", hp.Items)
	}

	// 5. If FollowLive fails with ErrVerify, 关注 feed still returns videos cleanly.
	api.followLiveEr = dy.ErrVerify
	fp2, err := m.Feed(t.Context(), FeedQuery{Channel: "follow"})
	if err != nil || len(fp2.Items) != 3 || fp2.Items[0].IsLive {
		t.Fatalf("follow feed should survive FollowLive verify error: %+v, %v", fp2.Items, err)
	}
}

// #482: On HEVC-capable devices (Android TV), Douyin game live rooms whose high
// tiers are HEVC and only 流畅 is H.264 must default to 原画 (not 流畅), match
// remembered live quality to the nearest tier at or below when absent, and mark
// the opened tier active whether HLS or FLV answered.
func TestPlayLiveGameRoomDefaultsToOriginOnHEVCAndNearestQualityFallback(t *testing.T) {
	oldPrefer := livePreferH264
	livePreferH264 = func() bool { return false }
	t.Cleanup(func() { livePreferH264 = oldPrefer })

	flvBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "flv", "avc_aac.flv"))
	if err != nil {
		t.Fatal(err)
	}
	var hitPaths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitPaths = append(hitPaths, r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, ".flv"):
			w.Header().Set("Content-Type", "video/x-flv")
			_, _ = w.Write(flvBytes)
		case strings.HasSuffix(r.URL.Path, ".m3u8"):
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXTINF:2,\nseg.ts\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	m := newTestDYMode(t, &fakeDYAPI{}, true)
	gameRoom := dy.Video{
		ID: "live:game1", Desc: "LOL 排位", Author: "游戏主播",
		Live: &dy.Live{
			RoomID:    "game1",
			WebRID:    "game1",
			HLS:       srv.URL + "/hd.m3u8",
			H264HLS:   srv.URL + "/md_h264.m3u8",
			FetchedAt: time.Now(),
			Streams: []dy.LiveStream{
				{Name: "原画", SDKKey: "origin", URL: srv.URL + "/origin.m3u8", FLV: srv.URL + "/origin.flv", H264: false, Level: 6},
				{Name: "超清", SDKKey: "hd", URL: srv.URL + "/hd.m3u8", BackupURL: srv.URL + "/hd_bak.m3u8", H264: false, Level: 4},
				{Name: "流畅", SDKKey: "md", URL: srv.URL + "/md_h264.m3u8", H264: true, Level: 1},
			},
		},
	}
	m.videos.put(cardID(gameRoom), gameRoom)

	activeOf := func(qs []Quality) string {
		for _, q := range qs {
			if q.Active {
				return q.ID
			}
		}
		return ""
	}

	// 1. Default quality ("") on HEVC picks 原画 (via FLV -> proxy HLS), NOT 流畅.
	scope1 := newScope(m.e)
	t.Cleanup(scope1.release)
	s1, err := m.Play(t.Context(), scope1, PlayRequest{Source: ModeDouyin, ID: "live:game1"})
	if err != nil {
		t.Fatalf("play default live: %v", err)
	}
	if active := activeOf(s1.Qualities); active != "原画" {
		t.Fatalf("default HEVC live active = %q, want 原画 (qualities=%+v)", active, s1.Qualities)
	}
	if len(hitPaths) == 0 || hitPaths[0] != "/origin.flv" {
		t.Fatalf("first live hit = %v, want /origin.flv", hitPaths)
	}

	// 2. Requesting remembered "蓝光" (missing in room) falls back to nearest tier at or below ("超清").
	hitPaths = nil
	scope2 := newScope(m.e)
	t.Cleanup(scope2.release)
	s2, err := m.Play(t.Context(), scope2, PlayRequest{Source: ModeDouyin, ID: "live:game1", Quality: "蓝光"})
	if err != nil {
		t.Fatalf("play remembered 蓝光: %v", err)
	}
	if active := activeOf(s2.Qualities); active != "超清" {
		t.Fatalf("remembered 蓝光 active = %q, want 超清 (qualities=%+v)", active, s2.Qualities)
	}

	// 3. On H.264-only platforms, default picks 流畅 (H264HLS).
	livePreferH264 = func() bool { return true }
	scope3 := newScope(m.e)
	t.Cleanup(scope3.release)
	s3, err := m.Play(t.Context(), scope3, PlayRequest{Source: ModeDouyin, ID: "live:game1"})
	if err != nil {
		t.Fatalf("play h264-only live: %v", err)
	}
	if active := activeOf(s3.Qualities); active != "流畅" {
		t.Fatalf("h264-only live active = %q, want 流畅 (qualities=%+v)", active, s3.Qualities)
	}
}

// #482: Cached live rooms older than 2 minutes proactively refresh LiveRoom, and
// a fresh-looking cached room whose signed URLs expired refreshes once on error.
func TestDouyinLiveRefreshesStaleAndExpiredCachedRooms(t *testing.T) {
	oldPrefer := livePreferH264
	livePreferH264 = func() bool { return false }
	t.Cleanup(func() { livePreferH264 = oldPrefer })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/fresh") {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXTINF:2,\nseg.ts\n")
			return
		}
		http.Error(w, "expired", http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)

	baseNow := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	freshRoom := dy.Video{
		ID: "live:r10", Desc: "开播中", Author: "主播",
		Live: &dy.Live{
			RoomID: "r10", WebRID: "w10",
			HLS:       srv.URL + "/fresh.m3u8",
			FetchedAt: baseNow,
			Streams:   []dy.LiveStream{{Name: "原画", URL: srv.URL + "/fresh.m3u8"}},
		},
	}

	// Case 1: Cached stream older than 2 minutes proactively refreshes LiveRoom.
	api1 := &fakeDYAPI{liveRooms: map[string]dy.Video{"w10": freshRoom}}
	m1 := newTestDYMode(t, api1, true)
	m1.nowFunc = func() time.Time { return baseNow }
	stale := dy.Video{
		ID: "live:r10", Desc: "开播中", Author: "主播",
		Live: &dy.Live{
			RoomID: "r10", WebRID: "w10",
			HLS:       srv.URL + "/stale.m3u8",
			FetchedAt: baseNow.Add(-3 * time.Minute),
			Streams:   []dy.LiveStream{{Name: "原画", URL: srv.URL + "/stale.m3u8"}},
		},
	}
	m1.videos.put("live:w10", stale)
	scope1 := newScope(m1.e)
	t.Cleanup(scope1.release)
	if _, err := m1.Play(t.Context(), scope1, PlayRequest{Source: ModeDouyin, ID: "live:w10"}); err != nil {
		t.Fatalf("stale live refresh failed: %v", err)
	}
	if api1.liveRoomCalls != 1 {
		t.Fatalf("stale liveRoomCalls = %d, want 1", api1.liveRoomCalls)
	}

	// Case 2: Cached stream <2m old fails (403 expired) -> retries LiveRoom once and succeeds.
	api2 := &fakeDYAPI{liveRooms: map[string]dy.Video{"w10": freshRoom}}
	m2 := newTestDYMode(t, api2, true)
	m2.nowFunc = func() time.Time { return baseNow }
	expired := dy.Video{
		ID: "live:r10", Desc: "开播中", Author: "主播",
		Live: &dy.Live{
			RoomID: "r10", WebRID: "w10",
			HLS:       srv.URL + "/expired.m3u8",
			FetchedAt: baseNow.Add(-30 * time.Second),
			Streams:   []dy.LiveStream{{Name: "原画", URL: srv.URL + "/expired.m3u8"}},
		},
	}
	m2.videos.put("live:w10", expired)
	scope2 := newScope(m2.e)
	t.Cleanup(scope2.release)
	if _, err := m2.Play(t.Context(), scope2, PlayRequest{Source: ModeDouyin, ID: "live:w10"}); err != nil {
		t.Fatalf("expired live retry failed: %v", err)
	}
	if api2.liveRoomCalls != 1 {
		t.Fatalf("expired liveRoomCalls = %d, want 1", api2.liveRoomCalls)
	}
}

func TestPlayVODFallsBackToBackupCDNURLs(t *testing.T) {
	cdn := fakeCDN(t)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "edge error", http.StatusBadGateway)
	}))
	t.Cleanup(bad.Close)

	m := newTestDYMode(t, &fakeDYAPI{}, true)
	m.videos.put("v-fb", dy.Video{
		ID:             "v-fb",
		PlayURL:        bad.URL + "/aweme/v1/play/?video_id=dead",
		PlayBackupURLs: []string{cdn.URL + "/ok/smart-backup.mp4"},
		Qualities: []dy.Quality{
			{
				Name:       "1080P",
				URL:        bad.URL + "/aweme/v1/play/?video_id=1080-dead",
				BackupURLs: []string{cdn.URL + "/ok/1080-backup.mp4"},
			},
		},
	})

	scope := newScope(m.e)
	t.Cleanup(scope.release)
	s, err := m.Play(t.Context(), scope, PlayRequest{Source: ModeDouyin, ID: "v-fb", Quality: "1080P"})
	if err != nil {
		t.Fatalf("playVOD with backup CDN failed: %v", err)
	}
	if got := httpGet(t, s.StreamURL); got != "FAKE-VIDEO:/ok/1080-backup.mp4" {
		t.Fatalf("backup CDN body = %q, want FAKE-VIDEO:/ok/1080-backup.mp4", got)
	}
}

// 抖音's top tabs show all by default and leave out those hidden, never all
// of them; 隐藏抖音热搜 empties 热搜 (#753). A file from before keeps 精选
// hidden through hideDouyinPicks.
func TestDouyinHiddenChannelsAndHotSearch(t *testing.T) {
	m := newTestDYMode(t, &fakeDYAPI{}, false)
	ids := func() []string {
		t.Helper()
		chs, err := m.Channels(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, len(chs))
		for i, ch := range chs {
			out[i] = ch.ID
		}
		return out
	}
	all := []string{"recommend", "picks", "follow", "follow_live", "live", "history", "mine"}
	if got := ids(); !slices.Equal(got, all) {
		t.Fatalf("default channels = %v, want %v", got, all)
	}

	if _, _, err := m.e.settings.Patch([]byte(`{"hiddenDouyinChannels":["live","picks","live"],"hideDouyinHot":true}`)); err != nil {
		t.Fatal(err)
	}
	reopened := openSettings(m.e.settings.path).Get()
	if !slices.Equal(reopened.HiddenDouyinChannels, []string{"picks", "live"}) || !reopened.HideDouyinHot {
		t.Fatalf("reopened hidden=%v hot=%v", reopened.HiddenDouyinChannels, reopened.HideDouyinHot)
	}
	if got, want := ids(), []string{"recommend", "follow", "follow_live", "history", "mine"}; !slices.Equal(got, want) {
		t.Fatalf("channels with picks and live hidden = %v, want %v", got, want)
	}
	if hot, err := m.Hot(t.Context()); err != nil || hot != nil {
		t.Fatalf("Hot with 热搜 hidden = %v, %v; want none", hot, err)
	}

	for _, patch := range []string{
		`{"hiddenDouyinChannels":["bogus"]}`,
		`{"hiddenDouyinChannels":["recommend","picks","follow","follow_live","live","history","mine"]}`,
	} {
		if _, _, err := m.e.settings.Patch([]byte(patch)); err == nil {
			t.Fatalf("Patch %s saved", patch)
		}
	}
	if got := m.e.settings.Get().HiddenDouyinChannels; !slices.Equal(got, []string{"picks", "live"}) {
		t.Fatalf("a refused patch changed hidden to %v", got)
	}

	legacy := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(legacy, []byte(`{"hideDouyinPicks":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := openSettings(legacy).Get().HiddenDouyinChannels; !slices.Equal(got, []string{"picks"}) {
		t.Fatalf("hideDouyinPicks file opened with hidden %v, want [picks]", got)
	}
}

func TestDouyinPickTabSettings(t *testing.T) {
	c := startCore(t, Config{})
	const path = "/api/v1/settings"
	var saved struct {
		Hidden []int          `json:"hiddenDouyinPickTabs"`
		Tabs   []FilterOption `json:"douyinPickTabs"`
	}
	patch := map[string]any{"hiddenDouyinPickTabs": []int{300205, 0, 300205}, "douyinPickTabs": []FilterOption{}}
	if st := call(t, c, "PUT", path, patch, &saved); st != 200 || !slices.Equal(saved.Hidden, []int{0, 300205}) || len(saved.Tabs) != len(dy.Tabs) {
		t.Fatalf("PUT status %d, saved %+v", st, saved)
	}
	if got := openSettings(c.env.settings.path).Get().HiddenDouyinPickTabs; !slices.Equal(got, saved.Hidden) {
		t.Fatalf("reopened hidden tabs = %v", got)
	}
	var all []int
	for _, tab := range dy.Tabs {
		all = append(all, tab.ID)
	}
	file := filepath.Join(t.TempDir(), "settings.json")
	data, err := json.Marshal(Settings{HiddenDouyinPickTabs: all})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := openSettings(file).Get().HiddenDouyinPickTabs; !slices.Equal(got, all[1:]) {
		t.Fatalf("recovery from all hidden = %v", got)
	}
	for _, hidden := range [][]int{all, {-1}} {
		if st := call(t, c, "PUT", path, map[string]any{"hiddenDouyinPickTabs": hidden}, nil); st != 400 {
			t.Fatalf("hiding %v returned %d", hidden, st)
		}
	}
	saved.Hidden, saved.Tabs = nil, nil
	call(t, c, "GET", path, nil, &saved)
	if !slices.Equal(saved.Hidden, []int{0, 300205}) || len(saved.Tabs) != len(dy.Tabs) || saved.Tabs[0] != (FilterOption{Value: "", Label: "全部"}) {
		t.Fatalf("GET after rejected updates = %+v", saved)
	}
	var reset Settings
	if st := call(t, c, "PUT", path, map[string]any{"hiddenDouyinPickTabs": []int{}}, &reset); st != 200 || len(reset.HiddenDouyinPickTabs) != 0 {
		t.Fatalf("reset returned %d, hidden %v", st, reset.HiddenDouyinPickTabs)
	}
}

func TestDouyinPicksHiddenCategoryFallback(t *testing.T) {
	api := &fakeDYAPI{picksPages: map[int][][]dy.Video{
		0:      {{{ID: "all"}}},
		100000: {{{ID: "course"}}},
		300205: {{{ID: "game"}}, {{ID: "more-games"}}},
	}}
	m := newTestDYMode(t, api, false)
	q := FeedQuery{Channel: "picks", Filter: url.Values{"tab": {"300205"}}}
	page, err := m.Feed(t.Context(), q)
	if err != nil || page.NextCursor == "" {
		t.Fatalf("games page = %+v, %v", page, err)
	}
	q.Cursor = page.NextCursor
	for _, tc := range []struct {
		hidden, video, first string
		count                int
	}{
		{"[300205]", "all", "全部", len(dy.Tabs) - 1},
		{"[0,300205]", "course", "公开课", len(dy.Tabs) - 2},
		{"[]", "game", "全部", len(dy.Tabs)},
	} {
		if _, _, err := m.e.settings.Patch([]byte(`{"hiddenDouyinPickTabs":` + tc.hidden + `}`)); err != nil {
			t.Fatal(err)
		}
		page, err := m.Feed(t.Context(), q)
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != tc.video || len(page.Filters) != 1 {
			t.Fatalf("hidden %s: page = %+v, %v", tc.hidden, page, err)
		}
		opts := page.Filters[0].Options
		if len(opts) != tc.count || opts[0].Label != tc.first || (tc.hidden != "[]" && slices.ContainsFunc(opts, func(o FilterOption) bool { return o.Value == "300205" })) {
			t.Fatalf("hidden %s: options = %v", tc.hidden, opts)
		}
		q.Cursor = ""
	}
}

func TestDouyinPicksFeedCategoriesPaginationAndLandscapeCards(t *testing.T) {
	allPage1 := []dy.Video{
		{
			ID: "jx-1", Desc: "三十分钟讲透计算机网络", Author: "硬核科普", AuthorID: "sec-1",
			Cover: "https://example.com/c1.jpg", WideCover: "https://example.com/w1-16x9.jpg",
			PlayURL: "https://example.com/jx-1.mp4", W: 1920, H: 1080, Duration: 30 * time.Minute,
		},
		{
			ID: "jx-2", Desc: "精选竖屏纪录短片", Author: "纪录者", AuthorID: "sec-2",
			Cover:   "https://example.com/c2.jpg",
			PlayURL: "https://example.com/jx-2.mp4", W: 1080, H: 1920, Duration: 4 * time.Minute,
		},
	}
	allPage2 := []dy.Video{
		{
			ID: "jx-3", Desc: "第二页长视频", Author: "深度解读", AuthorID: "sec-3",
			Cover: "https://example.com/c3.jpg", WideCover: "https://example.com/w3-16x9.jpg",
			PlayURL: "https://example.com/jx-3.mp4", W: 1920, H: 1080, Duration: 18 * time.Minute,
		},
	}
	knowledgePage1 := []dy.Video{
		{
			ID: "kn-1", Desc: "量子力学公开课", Author: "物理老师", AuthorID: "sec-k1",
			Cover: "https://example.com/kn1.jpg", WideCover: "https://example.com/kn1-wide.jpg",
			PlayURL: "https://example.com/kn-1.mp4", W: 1920, H: 1080, Duration: 25 * time.Minute,
		},
	}
	api := &fakeDYAPI{
		picksPages: map[int][][]dy.Video{
			0:      {allPage1, allPage2},
			300213: {knowledgePage1},
		},
	}
	m := newTestDYMode(t, api, false)

	p1, err := m.Feed(t.Context(), FeedQuery{Channel: "picks"})
	if err != nil {
		t.Fatalf("Feed picks page 1: %v", err)
	}
	if len(p1.Filters) != 1 || p1.Filters[0].Key != "tab" || p1.Filters[0].Label != "分类" {
		t.Fatalf("filters = %+v", p1.Filters)
	}
	opts := p1.Filters[0].Options
	if len(opts) != 17 || len(opts) != len(dy.Tabs) {
		t.Fatalf("filter options len = %d, want 17 (%+v)", len(opts), opts)
	}
	if opts[0] != (FilterOption{Value: "", Label: "全部"}) {
		t.Fatalf("first option = %+v, want 全部", opts[0])
	}
	if opts[7] != (FilterOption{Value: "300213", Label: "知识"}) {
		t.Fatalf("knowledge option = %+v, want 300213/知识", opts[7])
	}
	if opts[16] != (FilterOption{Value: "300222", Label: "美妆穿搭"}) {
		t.Fatalf("last option = %+v, want 300222/美妆穿搭", opts[16])
	}
	if len(p1.Items) != 2 || !p1.HasMore || p1.NextCursor == "" {
		t.Fatalf("page 1 = %+v", p1)
	}
	if p1.Items[0].Aspect != Aspect16x9 || p1.Items[0].IsVertical {
		t.Fatalf("horizontal picks card = %+v, want Aspect=16:9 IsVertical=false", p1.Items[0])
	}
	if !strings.Contains(p1.Items[0].Cover, url.QueryEscape("https://example.com/w1-16x9.jpg")) {
		t.Fatalf("picks card with WideCover used %q, want w1-16x9.jpg", p1.Items[0].Cover)
	}
	if p1.Items[1].Aspect != Aspect16x9 || !p1.Items[1].IsVertical {
		t.Fatalf("vertical picks card = %+v, want Aspect=16:9 for grid alignment and IsVertical=true for player stage", p1.Items[1])
	}
	if !strings.Contains(p1.Items[1].Cover, url.QueryEscape("https://example.com/c2.jpg")) {
		t.Fatalf("picks card without WideCover used %q, want c2.jpg", p1.Items[1].Cover)
	}

	p2, err := m.Feed(t.Context(), FeedQuery{Channel: "picks", Cursor: p1.NextCursor})
	if err != nil {
		t.Fatalf("Feed picks page 2: %v", err)
	}
	if len(p2.Items) != 1 || p2.Items[0].ID != "jx-3" || p2.Items[0].Aspect != Aspect16x9 || !p2.HasMore || p2.NextCursor == "" {
		t.Fatalf("page 2 = %+v", p2)
	}
	p3, err := m.Feed(t.Context(), FeedQuery{Channel: "picks", Cursor: p2.NextCursor})
	if err != nil {
		t.Fatalf("Feed picks page 3: %v", err)
	}
	if len(p3.Items) != 0 || p3.HasMore || p3.NextCursor != "" {
		t.Fatalf("page 3 = %+v", p3)
	}

	kn, err := m.Feed(t.Context(), FeedQuery{Channel: "picks", Filter: url.Values{"tab": {"300213"}}})
	if err != nil {
		t.Fatalf("Feed picks tab=300213: %v", err)
	}
	if len(kn.Items) != 1 || kn.Items[0].ID != "kn-1" || kn.Items[0].Aspect != Aspect16x9 {
		t.Fatalf("knowledge page = %+v", kn)
	}

	fallback, err := m.Feed(t.Context(), FeedQuery{Channel: "picks", Filter: url.Values{"tab": {"not-a-tab"}}})
	if err != nil {
		t.Fatalf("Feed picks invalid tab: %v", err)
	}
	if len(fallback.Items) != 2 || fallback.Items[0].ID != "jx-1" {
		t.Fatalf("fallback page = %+v", fallback)
	}
	if wantCalls := []int{0, 300213, 0}; !slices.Equal(api.picksCalls, wantCalls) {
		t.Fatalf("picksCalls = %v, want %v", api.picksCalls, wantCalls)
	}
}

func TestDouyinShortMetadataFields(t *testing.T) {
	e := &env{}
	created := time.Date(2026, 12, 13, 10, 52, 0, 0, time.UTC)
	v := dy.Video{
		ID:            "v1",
		Desc:          "测试标题",
		Author:        "行者",
		AuthorID:      "sec-1",
		Likes:         69000,
		Comments:      2072,
		Collects:      41000,
		Shares:        19000,
		Pinned:        true,
		Created:       created,
		CommentSearch: dy.SearchPrompt{Hint: "大家都在搜", Word: "行者书单"},
	}
	card := shortCard(e, ModeDouyin, v)
	if card.Extra["collects"] != 41000 || card.Extra["shares"] != 19000 || card.Extra["pinned"] != true || card.Extra["pubTime"] != "2026-12-13" || card.Extra["commentSearch"] != "行者书单" {
		t.Fatalf("shortCard extra = %+v", card.Extra)
	}
	act := shortActions(v, true)
	if act.FavoriteCount != 41000 || act.ShareCount != 19000 || act.LikeCount != 69000 || act.CommentCount != 2072 {
		t.Fatalf("shortActions = %+v", act)
	}
	cm := shortComment(e, ModeDouyin, dy.Comment{
		ID: "c1", Author: "朝天椒", Text: "哈哈", Place: "陕西", ReplyTo: "没有老实气儿", Likes: 47, Replies: 3, Time: created,
	})
	if cm.TimeText != "2026-12-13 10:52" || cm.Location != "陕西" || cm.ReplyTo != "没有老实气儿" {
		t.Fatalf("shortComment = %+v", cm)
	}
	liveSess := shortSession(e, ModeDouyin, dy.Video{ID: "l1", Author: "刚子", Live: &dy.Live{WebRID: "123", Viewers: "1019"}}, true)
	if !liveSess.IsLive || liveSess.Subtitle != "1019 在看" {
		t.Fatalf("live shortSession = %+v", liveSess)
	}
}

// #864: on a slow phone every page outlives its 12s eval. Creator and SSO fall
// through, and the last page, still loading in the WebView, must get the next
// poll instead of failing the login with "context deadline exceeded".
func TestDouyinQRSlowLastPageKeepsWaiting(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	webCalls := 0
	m := &dyMode{
		e:       &env{profileDir: dir, settings: openSettings(filepath.Join(dir, "settings.json"))},
		pages:   newCursorPages[dy.Video](),
		notes:   newCursorPages[dy.Comment](),
		videos:  newVideoCache(),
		users:   newUserCache(),
		nowFunc: func() time.Time { return now },
		qrEval: func(_ context.Context, pageURL, _ string) (WebResult, error) {
			now = now.Add(dyQRStageEvalTimeout)
			if pageURL == dy.LoginURL {
				webCalls++
				if webCalls > 1 {
					return WebResult{Value: []byte(`{"src":"data:image/png;base64,U0xPVw==","scanned":false,"expired":false,"verify":false}`)}, nil
				}
			}
			return WebResult{}, context.DeadlineExceeded
		},
	}
	start, err := m.QRStart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	first, err := m.QRPoll(t.Context(), start.SessionID)
	if err != nil || first.Status != QRWaiting {
		t.Fatalf("first poll = %+v, %v; want waiting while the last page loads", first, err)
	}
	second, err := m.QRPoll(t.Context(), start.SessionID)
	if err != nil || second.Status != QRWaiting || second.QRURL != "data:image/png;base64,U0xPVw==" {
		t.Fatalf("second poll = %+v, %v; want the QR code", second, err)
	}
}
