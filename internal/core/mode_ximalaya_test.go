package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/xm"
)

func TestModeXimalayaVerticalSliceAndEndpoints(t *testing.T) {
	cdn := fakeCDN(t)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/lite-mobile/index/v1/subPages/"):
			_, _ = io.WriteString(w, `{"ret":0,"data":{"subPages":[{"pageId":11,"title":"有声书","categoryId":3}]}}`)
		case strings.HasPrefix(r.URL.Path, "/lite-mobile/index/v1/modules/"):
			_, _ = io.WriteString(w, `{"ret":0,"data":{"modules":{"list":[
				{"moduleType":"pageTab","tabs":[{"tabId":1,"title":"男频"},{"tabId":2,"title":"女频"}]},
				{"moduleType":"contentPool","moduleId":"pool-1","title":"重磅推荐","albums":[{"albumId":12580785,"albumTitle":"三体（全集）","albumUserNickName":"729声工场","albumCoverPath":"//imagev2.xmcdn.com/group1/santi.jpg","albumTrackCount":3,"albumPlayCount":980000,"isFinished":2}]},
				{"moduleType":"feedStream","list":[{"itemType":"ALBUM","albumId":12580786,"title":"流浪地球","nickname":"边江工作室","coverPath":"group2/earth.jpg","tracks":12}]}
			]}}}`)
		case r.URL.Path == "/revision/category/v2/allCategory":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"categories":[{"id":3,"name":"youshengshu","title":"有声书","parentId":0,"isDisplay":true}]}}`)
		case r.URL.Path == "/revision/category/v2/albums":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"total":40,"albums":[{"albumId":12580785,"albumTitle":"三体（全集）","albumUserNickName":"729声工场","albumCoverPath":"//imagev2.xmcdn.com/group1/santi.jpg","albumTrackCount":3}]}}`)
		case r.URL.Path == "/revision/rank/v3/cluster":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"clusters":[{"typeId":1,"title":"热播榜","clusters":[{"clusterId":100,"title":"总榜"}]}]}}`)
		case r.URL.Path == "/revision/rank/v3/element":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"rankList":[{"albumId":12580785,"albumTitle":"三体（全集）","albumUserNickName":"729声工场"}]}}`)
		case r.URL.Path == "/hotWordBillboard/list/2.0":
			_, _ = io.WriteString(w, `{"hotWordList":[{"word":"三体"},{"word":"剑来"}]}`)
		case r.URL.Path == "/revision/search":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"result":{"response":{"numFound":1,"totalPage":1,"docs":[{"albumId":12580785,"title":"<em>三体</em>（全集）","nickname":"729声工场","cover_path":"group1/santi.jpg","tracks":3,"is_finished":true}]}}}}`)
		case r.URL.Path == "/mobile/v1/album/info":
			_, _ = io.WriteString(w, `{"ret":0,"data":{"albumId":12580785,"title":"三体（全集）","nickname":"729声工场","coverLarge":"group1/santi.jpg","intro":"刘慈欣科幻巨著","categoryName":"有声书","tracks":3,"playTimes":980000,"isFinished":2,"isRecordDesc":false}}`)
		case strings.HasPrefix(r.URL.Path, "/fmobile-album/album/rec/detail/"):
			_, _ = io.WriteString(w, `{"ret":0,"data":{"albumInfo":{"albumId":12580785,"title":"三体（全集）","intro":"刘慈欣硬核科幻广播剧全集","score":9.8}}}`)
		case r.URL.Path == "/mobile/v1/album/track/v2":
			_, _ = io.WriteString(w, `{"ret":0,"data":{"pageId":1,"pageSize":200,"totalCount":3,"maxPageId":1,"list":[
				{"trackId":9001,"albumId":12580785,"title":"第一集 科学边界","orderNo":1,"duration":1200},
				{"trackId":9002,"albumId":12580785,"title":"第二集 台球","orderNo":2,"duration":1350},
				{"trackId":9003,"albumId":12580785,"title":"第三集 射手与农场主","orderNo":3,"duration":1410}
			]}}`)
		case r.URL.Path == "/mobile/track/9002":
			_, _ = io.WriteString(w, `{"ret":0,"trackId":9002,"albumId":12580785,"albumTitle":"三体（全集）","title":"第二集 台球","duration":1350,"playPathHq":"`+cdn.URL+`/ok/xm-9002.m4a"}`)
		case strings.HasPrefix(r.URL.Path, "/comment-mobile/v1/track/comment/"):
			if r.URL.Query().Get("trackId") != "9002" {
				t.Errorf("comment trackId = %q, want active playing track 9002", r.URL.Query().Get("trackId"))
			}
			_, _ = io.WriteString(w, `{"ret":0,"data":{"comments":{"pageId":1,"maxPageId":2,"list":[{"id":701,"nickname":"叶文洁","content":"不要回答！","likes":99,"createdAt":1700000000}]}}}`)
		case r.URL.Path == "/web/qrCode/gen":
			_, _ = io.WriteString(w, `{"ret":0,"qrId":"qr-tv-1","img":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}`)
		case strings.HasPrefix(r.URL.Path, "/web/qrCode/check/qr-tv-1/"):
			w.Header().Add("Set-Cookie", "1&_token=334455%26tv_tok; Path=/")
			_, _ = io.WriteString(w, `{"ret":0,"msg":"ok"}`)
		case r.URL.Path == "/revision/user/basic":
			_, _ = io.WriteString(w, `{"ret":200,"data":{"uid":334455,"nickName":"客厅听友","isVip":true}}`)
		case strings.HasPrefix(r.URL.Path, "/fsubscribe-web/subscribe/comprehensive/rank/"):
			_, _ = io.WriteString(w, `{"ret":0,"data":{"albumsInfo":[]}}`)
		case r.URL.Path == "/subscribe/album-subscribe/and/ask-anchor-info", r.URL.Path == "/subscribe/album/subscribe/delete":
			_, _ = io.WriteString(w, `{"ret":0}`)
		case r.URL.Path == "/nyx/v1/history/merge/android":
			_, _ = io.WriteString(w, `{"ret":0,"data":{"syncPoint":1700000500000}}`)
		case strings.HasPrefix(r.URL.Path, "/fmobile-playhistory/playhistory/queryByUid/"):
			_, _ = io.WriteString(w, `{"ret":0,"data":{"list":[]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	bases := map[string]string{
		xm.HostMobile:    upstream.URL,
		xm.HostMobwsa:    upstream.URL,
		xm.HostMpaywsa:   upstream.URL,
		xm.HostPassport:  upstream.URL,
		xm.HostWWW:       upstream.URL,
		xm.HostPC:        upstream.URL,
		xm.HostSearch:    upstream.URL,
		xm.HostM:         upstream.URL,
		xm.HostCollector: upstream.URL,
	}
	swap(t, &newXMService, func(cfg xm.Config) xm.Service {
		cfg.Client = upstream.Client()
		cfg.BaseURLs = bases
		return xm.New(cfg)
	})

	c := startCore(t, Config{})

	var chResp struct {
		Channels []ChannelTab `json:"channels"`
	}
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/channels", nil, &chResp); st != http.StatusOK {
		t.Fatalf("channels status = %d", st)
	}
	if len(chResp.Channels) != 5 || chResp.Channels[0].ID != "home" || chResp.Channels[1].ID != "hc:11" || chResp.Channels[4].ID != "mine" {
		t.Fatalf("channels = %+v", chResp.Channels)
	}

	var homeFeed FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/feed?channel=home", nil, &homeFeed); st != http.StatusOK || len(homeFeed.Shelves) < 2 {
		t.Fatalf("home feed: st=%d shelves=%+v", st, homeFeed.Shelves)
	}
	if homeFeed.Shelves[0].Aspect != Aspect3x4 || homeFeed.Shelves[0].Items[0].ID != "12580785" {
		t.Fatalf("home shelf[0] = %+v", homeFeed.Shelves[0])
	}

	var filterFeed FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/feed?channel=filter&filter=category%3D3%26sort%3D2", nil, &filterFeed); st != http.StatusOK || len(filterFeed.Items) != 1 || !filterFeed.HasMore {
		t.Fatalf("filter feed: st=%d page=%+v", st, filterFeed)
	}

	var rankFeed FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/feed?channel=rank", nil, &rankFeed); st != http.StatusOK || len(rankFeed.Items) != 1 || rankFeed.Items[0].Badge != "1" {
		t.Fatalf("rank feed: st=%d page=%+v", st, rankFeed)
	}

	var det Detail
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/detail?id=12580785", nil, &det); st != http.StatusOK {
		t.Fatalf("detail status = %d", st)
	}
	if len(det.Routes) != 1 || len(det.Routes[0].Episodes) != 3 || !det.CanCollect || det.Collected {
		t.Fatalf("detail = %+v", det)
	}

	var acts PlayActions
	if st := call(t, c, "POST", "/api/v1/play/interact", Interaction{Source: ModeXimalaya, ID: "12580785", Action: "collect", On: true}, &acts); st != http.StatusOK || !acts.Collected {
		t.Fatalf("interact collect: st=%d acts=%+v", st, acts)
	}

	var mineFeed FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/feed?channel=mine", nil, &mineFeed); st != http.StatusOK || len(mineFeed.Shelves) == 0 || len(mineFeed.Shelves[0].Items) != 1 {
		t.Fatalf("signed-out mine feed: st=%d shelves=%+v", st, mineFeed.Shelves)
	}

	sess, body := playAndFetch(t, c, PlayRequest{
		Source:       ModeXimalaya,
		ID:           "12580785",
		EpisodeIndex: 1,
	})
	if body != "FAKE-VIDEO:/ok/xm-9002.m4a" {
		t.Fatalf("stream proxy body = %q", body)
	}
	if sess.StreamType != "progressive" || sess.CurrentEpisodeIndex != 1 || sess.DurationSec != 1350 || !sess.Actions.Collected {
		t.Fatalf("play session = %+v", sess)
	}

	var cmts CommentPage
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/comments?id=12580785", nil, &cmts); st != http.StatusOK || len(cmts.Items) != 1 || cmts.Items[0].Text != "不要回答！" || !cmts.HasMore {
		t.Fatalf("comments: st=%d page=%+v", st, cmts)
	}

	var sug map[string][]string
	if st := call(t, c, "GET", "/api/v1/search/suggest?mode=ximalaya", nil, &sug); st != http.StatusOK || len(sug["hot"]) != 2 {
		t.Fatalf("suggest hot: st=%d sug=%+v", st, sug)
	}
	var sp searchPage
	if st := call(t, c, "GET", "/api/v1/search?mode=ximalaya&q=三体", nil, &sp); st != http.StatusOK || len(sp.Sections) != 1 || len(sp.Sections[0].Items) != 1 || sp.Sections[0].Items[0].Title != "三体（全集）" {
		t.Fatalf("search: st=%d sp=%+v", st, sp)
	}

	if st := call(t, c, "POST", "/api/v1/play/progress", ProgressReport{
		Source:       ModeXimalaya,
		ID:           "12580785",
		EpisodeIndex: 1,
		Ref:          9002,
		PositionSec:  420,
		DurationSec:  1350,
		Card:         det.Card,
	}, nil); st != http.StatusOK {
		t.Fatalf("progress status = %d", st)
	}
	var hist struct {
		Items []MediaCard `json:"items"`
	}
	if st := call(t, c, "GET", "/api/v1/hub/history?limit=5", nil, &hist); st != http.StatusOK || len(hist.Items) != 1 || hist.Items[0].Subtitle != "听到第 2 集" || hist.Items[0].Aspect != Aspect3x4 {
		t.Fatalf("hub history = %+v", hist.Items)
	}

	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/detail?id=12580785", nil, &det); st != http.StatusOK || det.ResumeEpisodeIndex != 1 || det.ResumePositionSec != 420 {
		t.Fatalf("detail resume = ep:%d pos:%d", det.ResumeEpisodeIndex, det.ResumePositionSec)
	}

	var qrs QRStart
	if st := call(t, c, "POST", "/api/v1/auth/ximalaya/qr/start", nil, &qrs); st != http.StatusOK || qrs.SessionID != "qr-tv-1" || !strings.HasPrefix(qrs.QRURL, "data:image/png;base64,") {
		t.Fatalf("qr start: st=%d qrs=%+v", st, qrs)
	}
	var qrp QRPoll
	if st := call(t, c, "GET", "/api/v1/auth/ximalaya/qr/poll?sessionId=qr-tv-1", nil, &qrp); st != http.StatusOK || qrp.Status != QRConfirmed || qrp.Account != "客厅听友" {
		t.Fatalf("qr poll: st=%d qrp=%+v", st, qrp)
	}
	if st := call(t, c, "POST", "/api/v1/auth/ximalaya/logout", nil, nil); st != http.StatusOK {
		t.Fatalf("logout status = %d", st)
	}
	var imported AuthState
	if st := call(t, c, "POST", "/api/v1/auth/ximalaya/import", []map[string]string{{"name": "1&_token", "value": "334455%26imp_tok"}}, &imported); st != http.StatusOK || !imported.SignedIn || imported.Account != "客厅听友" {
		t.Fatalf("import auth: st=%d state=%+v", st, imported)
	}

	var soundDet Detail
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/detail?id=sound:9002", nil, &soundDet); st != http.StatusOK || soundDet.Card.ID != "12580785" || soundDet.ResumeEpisodeIndex != 1 {
		t.Fatalf("sound:9002 detail: st=%d det=%+v", st, soundDet)
	}
}

func TestParseOpenXimalayaLinks(t *testing.T) {
	cases := map[string]openTarget{
		"https://www.ximalaya.com/album/12580785":                {Source: ModeXimalaya, ID: "12580785", URL: "https://www.ximalaya.com/album/12580785"},
		"听书分享 https://m.ximalaya.com/album/12580785?from=pc 快来听": {Source: ModeXimalaya, ID: "12580785", URL: "https://m.ximalaya.com/album/12580785?from=pc"},
		"https://www.ximalaya.com/sound/98765432":                {Source: ModeXimalaya, ID: "sound:98765432", URL: "https://www.ximalaya.com/sound/98765432"},
		"https://m.xmly.com/sound/98765432":                      {Source: ModeXimalaya, ID: "sound:98765432", URL: "https://m.xmly.com/sound/98765432"},
		"https://www.ximalaya.com/album/12580785/sound/98765432": {Source: ModeXimalaya, ID: "12580785:98765432", URL: "https://www.ximalaya.com/album/12580785/sound/98765432"},
		"https://www.ximalaya.com/youshengshu/12580785/98765432": {Source: ModeXimalaya, ID: "12580785:98765432", URL: "https://www.ximalaya.com/youshengshu/12580785/98765432"},
		"https://www.ximalaya.com/youshengshu/12580785/":         {Source: ModeXimalaya, ID: "12580785", URL: "https://www.ximalaya.com/youshengshu/12580785/"},
	}
	for in, want := range cases {
		got, ok := parseOpen(in)
		if !ok || got != want {
			t.Errorf("parseOpen(%q) = %+v %v, want %+v", in, got, ok, want)
		}
	}
}

// fakeCoreXMService is a minimal xm.Service double for listen-quota metering
// tests: playback resolves to fake CDN URLs, quota flags are configurable,
// and ReportListen debits are recorded.
type fakeCoreXMService struct {
	mu            sync.Mutex
	quotaTracks   map[string]bool
	listenReports []int
	cdnBase       string
	cloudHist     map[string]xm.HistoryEntry
	rankBoards    []xm.RankBoard
	rankBoardsErr error
	rankBoardHits int
	rankAlbumReq  [][2]int
}

func (f *fakeCoreXMService) HomeChannels(context.Context) ([]xm.HomeChannel, error) {
	return nil, nil
}
func (f *fakeCoreXMService) HomeFeed(context.Context, int, int) (xm.HomeFeed, error) {
	return xm.HomeFeed{}, nil
}
func (f *fakeCoreXMService) Categories(context.Context) ([]xm.Category, error) { return nil, nil }
func (f *fakeCoreXMService) CategoryAlbums(context.Context, int, int, int, int) (xm.AlbumPage, error) {
	return xm.AlbumPage{}, nil
}
func (f *fakeCoreXMService) RankBoards(context.Context) ([]xm.RankBoard, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rankBoardHits++
	if f.rankBoardsErr != nil {
		return nil, f.rankBoardsErr
	}
	if f.rankBoards == nil {
		return nil, nil
	}
	return slices.Clone(f.rankBoards), nil
}
func (f *fakeCoreXMService) RankAlbums(_ context.Context, typeID, clusterID int) ([]xm.Album, error) {
	f.mu.Lock()
	f.rankAlbumReq = append(f.rankAlbumReq, [2]int{typeID, clusterID})
	f.mu.Unlock()
	return []xm.Album{{ID: fmt.Sprintf("%d-%d", typeID, clusterID), Title: "榜单专辑"}}, nil
}
func (f *fakeCoreXMService) HotWords(context.Context) ([]string, error) { return nil, nil }
func (f *fakeCoreXMService) SearchAlbums(context.Context, string, int, int) (xm.AlbumPage, error) {
	return xm.AlbumPage{}, nil
}
func (f *fakeCoreXMService) SearchTracks(context.Context, string, int, int) (xm.TrackPage, error) {
	return xm.TrackPage{}, nil
}
func (f *fakeCoreXMService) AlbumDetail(_ context.Context, albumID string) (xm.Album, error) {
	return xm.Album{ID: albumID, Title: "三体（全集）", TrackCount: 2}, nil
}
func (f *fakeCoreXMService) AlbumTracks(_ context.Context, albumID string, page, pageSize int, ascending bool) (xm.TrackPage, error) {
	return xm.TrackPage{
		Items: []xm.Track{
			{ID: "9001", AlbumID: albumID, Title: "第一集 科学边界", OrderNo: 1, DurationSec: 1200},
			{ID: "9002", AlbumID: albumID, Title: "第二集 台球", OrderNo: 2, DurationSec: 1350},
		},
		Page: page, TotalCount: 2, MaxPage: 1, Ascending: ascending,
	}, nil
}
func (f *fakeCoreXMService) TrackInfo(_ context.Context, trackID string) (xm.Track, error) {
	return xm.Track{ID: trackID, AlbumID: "12580785", Title: "单集 " + trackID, DurationSec: 1200}, nil
}
func (f *fakeCoreXMService) ResolvePlay(_ context.Context, trackID string) (xm.PlaySource, error) {
	f.mu.Lock()
	quota := f.quotaTracks[trackID]
	f.mu.Unlock()
	return xm.PlaySource{
		TrackID:       trackID,
		URL:           f.cdnBase + "/ok/xm-" + trackID + ".m4a",
		Quality:       "m4a_64",
		Format:        "m4a",
		DurationSec:   1200,
		RequiresQuota: quota,
	}, nil
}
func (f *fakeCoreXMService) TrackComments(context.Context, string, int) (xm.CommentPage, error) {
	return xm.CommentPage{}, nil
}
func (f *fakeCoreXMService) TrackManuscript(context.Context, string) (string, error) { return "", nil }
func (f *fakeCoreXMService) Quota(context.Context) (xm.Quota, error)                 { return xm.Quota{}, nil }
func (f *fakeCoreXMService) ReportListen(_ context.Context, seconds int) error {
	f.mu.Lock()
	f.listenReports = append(f.listenReports, seconds)
	f.mu.Unlock()
	return nil
}
func (f *fakeCoreXMService) Maintain(context.Context) (xm.MaintainReport, error) {
	return xm.MaintainReport{Skipped: true}, nil
}
func (f *fakeCoreXMService) MaintainDue() bool { return false }
func (f *fakeCoreXMService) HistoryEntryFor(_ context.Context, albumID string) (xm.HistoryEntry, bool, error) {
	entry, found := f.cloudHist[albumID]
	return entry, found, nil
}
func (f *fakeCoreXMService) listenCalls() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.listenReports)
}
func (f *fakeCoreXMService) QRStart(context.Context) (xm.QRCode, error) { return xm.QRCode{}, nil }
func (f *fakeCoreXMService) QRPoll(context.Context, string) (xm.QRPollResult, error) {
	return xm.QRPollResult{Status: xm.QRWaiting}, nil
}
func (f *fakeCoreXMService) ImportCookie(context.Context, string) (xm.Session, error) {
	return xm.Session{}, nil
}
func (f *fakeCoreXMService) Logout(context.Context) error { return nil }
func (f *fakeCoreXMService) LoggedIn() bool               { return true }
func (f *fakeCoreXMService) CurrentSession() xm.Session   { return xm.Session{UID: "u1"} }
func (f *fakeCoreXMService) Subscriptions(context.Context) ([]xm.Album, error) {
	return nil, nil
}
func (f *fakeCoreXMService) IsSubscribed(string) bool { return false }
func (f *fakeCoreXMService) SetSubscribed(context.Context, xm.Album, bool) error {
	return nil
}
func (f *fakeCoreXMService) History(context.Context, int, int) ([]xm.HistoryEntry, error) {
	return nil, nil
}
func (f *fakeCoreXMService) ReportHistory(context.Context, xm.HistoryEntry) error { return nil }
func (f *fakeCoreXMService) MediaClient() *http.Client                            { return http.DefaultClient }
func (f *fakeCoreXMService) Trim()                                                {}
func (f *fakeCoreXMService) Close() error                                         { return nil }

func TestModeXimalayaListenQuotaMetering(t *testing.T) {
	cdn := fakeCDN(t)
	fake := &fakeCoreXMService{quotaTracks: map[string]bool{"9001": true}, cdnBase: cdn.URL}
	swap(t, &newXMService, func(xm.Config) xm.Service { return fake })

	c := startCore(t, Config{})
	report := func(id string, episodeIndex int, positionSec int, finished bool) {
		t.Helper()
		if st := call(t, c, "POST", "/api/v1/play/progress", ProgressReport{
			Source:       ModeXimalaya,
			ID:           id,
			EpisodeIndex: episodeIndex,
			PositionSec:  positionSec,
			DurationSec:  1200,
			Finished:     finished,
		}, nil); st != http.StatusOK {
			t.Fatalf("progress status = %d", st)
		}
		c.reportMu.Lock()
		tail := c.reportTail[ModeXimalaya]
		c.reportMu.Unlock()
		<-tail // the mode hears of it after the answer
	}
	waitReports := func(n int) []int {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if got := fake.listenCalls(); len(got) >= n {
				return got
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %d listen reports, got %v", n, fake.listenCalls())
		return nil
	}

	// EpisodeIndex 0 is quota track 9001; the first report only sets the
	// metering baseline, and positive steps under 60s accrue as listening.
	meteringState := func() (string, int, int) {
		t.Helper()
		lm := c.modes[ModeXimalaya].loaded()
		xmMode, ok := lm.(*ximalayaMode)
		if !ok || xmMode == nil {
			t.Fatalf("loaded adapter = %T, want *ximalayaMode", lm)
		}
		xmMode.mu.Lock()
		defer xmMode.mu.Unlock()
		return xmMode.listenTrack, xmMode.listenLastPos, xmMode.listenAcc
	}

	playAndFetch(t, c, PlayRequest{Source: ModeXimalaya, ID: "12580785", EpisodeIndex: 0})
	report("12580785", 0, 10, false)
	report("12580785", 0, 40, false)
	if track, lastPos, acc := meteringState(); track != "9001" || lastPos != 40 || acc != 30 {
		t.Fatalf("metering after +30s step = (%q, pos %d, acc %d), want (9001, 40, 30)", track, lastPos, acc)
	}
	if got := fake.listenCalls(); len(got) != 0 {
		t.Fatalf("30 accrued seconds must wait for the flush threshold, got %v", got)
	}

	// The second +30s step reaches 60s and flushes exactly once.
	report("12580785", 0, 70, false)
	if got := waitReports(1); len(got) != 1 || got[0] != 60 {
		t.Fatalf("listen reports = %v, want one debit of 60s", got)
	}
	if _, _, acc := meteringState(); acc != 0 {
		t.Fatalf("listenAcc = %d after flush, want 0", acc)
	}

	// A jump of 60s or more is a seek, not listening time: +100s counts
	// nothing, the earlier +30s step does.
	report("12580785", 0, 100, false)
	report("12580785", 0, 200, false)
	if _, lastPos, acc := meteringState(); lastPos != 200 || acc != 30 {
		t.Fatalf("metering after seek jump = (pos %d, acc %d), want (200, 30)", lastPos, acc)
	}
	report("12580785", 0, 230, false)
	if got := waitReports(2); len(got) != 2 || got[1] != 60 {
		t.Fatalf("second flush = %v, want [60 60] (30 leftover + 30 new)", got)
	}

	// A rewind resets the position baseline without erasing the accrual;
	// Finished then flushes the partial remainder.
	report("12580785", 0, 100, false)
	if _, lastPos, acc := meteringState(); lastPos != 100 || acc != 0 {
		t.Fatalf("metering after rewind = (pos %d, acc %d), want (100, 0)", lastPos, acc)
	}
	report("12580785", 0, 140, false)
	report("12580785", 0, 1200, true) // finished: the final jump is a seek, only the +40 counted
	if got := waitReports(3); len(got) != 3 || got[2] != 40 {
		t.Fatalf("finished flush = %v, want remainder debit of 40s", got)
	}

	// EpisodeIndex 1 is free content: playback of it never debits a second.
	report("12580785", 1, 10, false)
	report("12580785", 1, 200, false)
	if got := fake.listenCalls(); len(got) != 3 {
		t.Fatalf("non-quota playback reported, calls = %v", got)
	}

	// Back on the quota track the ledger restarts from the new baseline, so a
	// first big jump counts nothing either.
	report("12580785", 0, 10, false)
	report("12580785", 0, 70, false)
	if got := fake.listenCalls(); len(got) != 3 {
		t.Fatalf("60s jump after re-baseline must not count, calls = %v", got)
	}

	lm := c.modes[ModeXimalaya].loaded()
	xmMode, ok := lm.(*ximalayaMode)
	if !ok || xmMode == nil {
		t.Fatalf("loaded adapter = %T, want *ximalayaMode", lm)
	}
	xmMode.mu.Lock()
	track, lastPos, acc := xmMode.listenTrack, xmMode.listenLastPos, xmMode.listenAcc
	quota9001, quota9002 := xmMode.quotaTracks["9001"], xmMode.quotaTracks["9002"]
	xmMode.mu.Unlock()
	if track != "9001" || lastPos != 70 {
		t.Fatalf("metering baseline = (%q, %d), want (9001, 70)", track, lastPos)
	}
	if acc != 0 {
		t.Fatalf("listenAcc = %d, want 0 (60s jump counted nothing)", acc)
	}
	if !quota9001 || quota9002 {
		t.Fatalf("quotaTracks: 9001=%v 9002=%v, want true/false", quota9001, quota9002)
	}
}

func TestModeXimalayaCrossDeviceResumePosition(t *testing.T) {
	cdn := fakeCDN(t)
	fake := &fakeCoreXMService{
		quotaTracks: map[string]bool{},
		cdnBase:     cdn.URL,
		cloudHist:   map[string]xm.HistoryEntry{},
	}
	swap(t, &newXMService, func(xm.Config) xm.Service { return fake })

	c := startCore(t, Config{})
	play := func() PlaySession {
		t.Helper()
		var sess PlaySession
		if st := call(t, c, "POST", "/api/v1/play", PlayRequest{Source: ModeXimalaya, ID: "12580785", EpisodeIndex: 0}, &sess); st != http.StatusOK {
			t.Fatalf("play status = %d", st)
		}
		return sess
	}

	// No cloud entry: resume starts at zero.
	if sess := play(); sess.ResumePositionSec != 0 {
		t.Fatalf("baseline resume = %d, want 0 without any history", sess.ResumePositionSec)
	}

	// The phone played the same episode a minute ago: the cloud entry wins
	// even though the local hub knows nothing.
	fake.cloudHist["12580785"] = xm.HistoryEntry{
		AlbumID:     "12580785",
		TrackID:     "9001",
		PositionSec: 333,
		UpdatedAt:   time.Now(),
	}
	if sess := play(); sess.ResumePositionSec != 333 {
		t.Fatalf("cloud resume = %d, want the phone-side 333s", sess.ResumePositionSec)
	}

	// The box itself then played further and reported progress NOW: its
	// local clock is newer than the cloud entry, so the local position must
	// not be dragged backwards.
	if st := call(t, c, "POST", "/api/v1/play/progress", ProgressReport{
		Source:       ModeXimalaya,
		ID:           "12580785",
		EpisodeIndex: 0,
		Ref:          9001,
		PositionSec:  480,
		DurationSec:  1200,
	}, nil); st != http.StatusOK {
		t.Fatalf("progress status = %d", st)
	}
	fake.mu.Lock()
	fake.cloudHist["12580785"] = xm.HistoryEntry{
		AlbumID:     "12580785",
		TrackID:     "9001",
		PositionSec: 333,
		UpdatedAt:   time.Now().Add(-time.Hour), // cloud now clearly stale
	}
	fake.mu.Unlock()
	if sess := play(); sess.ResumePositionSec != 480 {
		t.Fatalf("stale-cloud resume = %d, want the fresher local 480s", sess.ResumePositionSec)
	}
}

func TestModeXimalayaRankBoardsRecoveryAndCaching(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fake := &fakeCoreXMService{
		quotaTracks:   map[string]bool{},
		rankBoardsErr: errors.New("upstream unavailable"),
	}
	swap(t, &newXMService, func(xm.Config) xm.Service { return fake })
	c := startCore(t, Config{})

	// A transient error must surface once without double-calling RankBoards.
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/feed?channel=rank", nil, nil); st == http.StatusOK {
		t.Fatalf("transient RankBoards error returned HTTP 200")
	}
	fake.mu.Lock()
	hitsAfterErr := fake.rankBoardHits
	fake.rankBoardsErr = nil
	fake.rankBoards = []xm.RankBoard{} // non-nil empty slice
	fake.mu.Unlock()
	if hitsAfterErr != 1 {
		t.Fatalf("RankBoards calls on error = %d, want 1", hitsAfterErr)
	}

	// A non-nil empty slice must not be cached permanently.
	var emptyPage FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/feed?channel=rank", nil, &emptyPage); st != http.StatusOK || len(emptyPage.Items) != 0 {
		t.Fatalf("empty rank feed = status %d, page %+v", st, emptyPage)
	}
	fake.mu.Lock()
	hitsAfterEmpty := fake.rankBoardHits
	boards := make([]xm.RankBoard, 0, 100)
	for i := 1; i <= 100; i++ {
		boards = append(boards, xm.RankBoard{
			ID:        fmt.Sprintf("14:%d", i),
			TypeID:    14,
			ClusterID: i,
			Title:     fmt.Sprintf("新品榜 · 分类%d", i),
		})
	}
	fake.rankBoards = boards
	fake.mu.Unlock()
	if hitsAfterEmpty != 2 {
		t.Fatalf("RankBoards calls after empty response = %d, want 2", hitsAfterEmpty)
	}

	// Once populated, RankBoards succeeds, exposes all 100 boards, and caches them across board switches.
	var page1 FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/feed?channel=rank", nil, &page1); st != http.StatusOK {
		t.Fatalf("recovered rank feed status = %d", st)
	}
	if len(page1.Filters) != 1 || len(page1.Filters[0].Options) != 100 || len(page1.Items) != 1 || page1.Items[0].ID != "14-1" {
		t.Fatalf("recovered rank feed = filters:%d opts:%d items:%+v", len(page1.Filters), len(page1.Filters[0].Options), page1.Items)
	}

	var page2 FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/ximalaya/feed?channel=rank&filter=board%3D14%3A55", nil, &page2); st != http.StatusOK {
		t.Fatalf("filtered rank feed status = %d", st)
	}
	if len(page2.Items) != 1 || page2.Items[0].ID != "14-55" {
		t.Fatalf("filtered rank items = %+v, want ID 14-55", page2.Items)
	}
	fake.mu.Lock()
	finalHits := fake.rankBoardHits
	fake.mu.Unlock()
	if finalHits != 3 {
		t.Fatalf("RankBoards calls after cached switch = %d, want 3", finalHits)
	}
}
