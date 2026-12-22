package core

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"douyin/internal/fq"
)

func TestFanqieSubscribedBookPicksUpNewChapters1319(t *testing.T) {
	const (
		bookID = "7319000000000000001"
		ch1    = "7319000000000000101"
		ch2    = "7319000000000000102"
		ch3    = "7319000000000000103"
		ch4    = "7319000000000000104"
	)

	var (
		mu             sync.Mutex
		order          = []string{ch1, ch2}
		creationStatus = "1" // 连载中
		failUpstream   = false
		dirCalls       = 0
	)

	chapters := map[string][]string{
		ch1: {"第一章正文。"},
		ch2: {"第二章正文。"},
		ch3: {"第三章最新更新。"},
		ch4: {"第四章大结局。"},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		curOrder := append([]string(nil), order...)
		curStatus := creationStatus
		shouldFail := failUpstream
		mu.Unlock()

		if shouldFail {
			http.Error(w, "offline", http.StatusBadGateway)
			return
		}

		switch r.URL.Path {
		case "/api/reader/directory/detail":
			mu.Lock()
			dirCalls++
			mu.Unlock()
			list := make([]map[string]any, 0, len(curOrder))
			for i, id := range curOrder {
				list = append(list, map[string]any{"itemId": id, "title": fmt.Sprintf("第%d章", i+1), "needPay": 0})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"chapterListWithVolume": [][]map[string]any{list}},
			})
		case "/page/" + bookID:
			list := make([]map[string]any, 0, len(curOrder))
			for i, id := range curOrder {
				list = append(list, map[string]any{"itemId": id, "title": fmt.Sprintf("第%d章", i+1), "needPay": 0})
			}
			raw, _ := json.Marshal(map[string]any{
				"page": map[string]any{
					"bookId":                bookID,
					"bookName":              "追更测试小说",
					"author":                "测试作者",
					"abstract":              "一本会持续更新的小说。",
					"category":              "玄幻",
					"creationStatus":        curStatus,
					"chapterTotal":          len(curOrder),
					"lastChapterItemId":     curOrder[len(curOrder)-1],
					"lastChapterTitle":      fmt.Sprintf("第%d章", len(curOrder)),
					"volumeNameList":        []string{"第一卷"},
					"chapterListWithVolume": [][]map[string]any{list},
				},
			})
			fmt.Fprintf(w, `<html><script>window.__INITIAL_STATE__=%s;</script></html>`, raw)
		default:
			if strings.HasPrefix(r.URL.Path, "/reader/") {
				id := strings.TrimPrefix(r.URL.Path, "/reader/")
				paras, ok := chapters[id]
				if !ok {
					http.NotFound(w, r)
					return
				}
				raw, _ := json.Marshal(map[string]any{"reader": map[string]any{"chapterData": map[string]any{
					"bookId": bookID, "itemId": id, "bookName": "追更测试小说", "title": id,
					"content": "<p>" + strings.Join(paras, "</p><p>") + "</p>",
				}}})
				fmt.Fprintf(w, `<html><script>window.__INITIAL_STATE__=%s;</script></html>`, raw)
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	old := newFQService
	newFQService = func(cfg fq.Config) (*fq.Service, error) {
		cfg.DisableOHG = true
		cfg.DisableAppChannel = true
		cfg.QPS, cfg.Burst = 1000, 1000
		cfg.WebBaseURL, cfg.SearchBaseURL = srv.URL, srv.URL
		cfg.HTTPClient = srv.Client()
		return fq.NewService(cfg)
	}
	t.Cleanup(func() { newFQService = old })

	c := startCore(t, Config{})

	// 1. User opens book detail, subscribes ("加入书架"), and reads to the old last chapter (ch2).
	var det1 Detail
	if st := call(t, c, "GET", "/api/v1/modes/fanqie/detail?id="+bookID, nil, &det1); st != http.StatusOK {
		t.Fatalf("initial detail: HTTP %d", st)
	}
	if len(det1.Routes) != 1 || len(det1.Routes[0].Episodes) != 2 {
		t.Fatalf("initial episodes = %+v, want 2", det1.Routes)
	}
	if st := call(t, c, "POST", "/api/v1/play/interact", Interaction{Source: ModeFanqie, ID: bookID, Action: "collect", On: true}, nil); st != http.StatusOK {
		t.Fatalf("collect: HTTP %d", st)
	}
	if st := call(t, c, "POST", "/api/v1/modes/fanqie/progress", ReadProgress{BookID: bookID, ItemID: ch2, Paragraph: 0}, nil); st != http.StatusOK {
		t.Fatalf("save progress: HTTP %d", st)
	}

	var atOldEnd ReadChapter
	if st := call(t, c, "GET", "/api/v1/modes/fanqie/chapter?book="+bookID, nil, &atOldEnd); st != http.StatusOK {
		t.Fatalf("read old last chapter: HTTP %d", st)
	}
	if atOldEnd.ItemID != ch2 || atOldEnd.NextID != "" || atOldEnd.Total != 2 || atOldEnd.BookStatus != "连载中" {
		t.Fatalf("at old last chapter = %+v, want item=%s next=\"\" total=2 status=连载中", atOldEnd, ch2)
	}

	// 2. Upstream publishes ch3 while directory is still inside both adaptCache and disk cache.
	mu.Lock()
	order = []string{ch1, ch2, ch3}
	mu.Unlock()

	// 2a. Reopening the subscribed book (even without refresh=1, landing on old last chapter of ongoing book)
	// automatically refreshes from upstream and exposes ch3.
	var resumed ReadChapter
	if st := call(t, c, "GET", "/api/v1/modes/fanqie/chapter?book="+bookID, nil, &resumed); st != http.StatusOK {
		t.Fatalf("resume after update: HTTP %d", st)
	}
	if resumed.ItemID != ch2 || resumed.NextID != ch3 || resumed.Total != 3 || resumed.BookStatus != "连载中" {
		t.Fatalf("resumed after ch3 published = %+v, want next=%s total=3 status=连载中", resumed, ch3)
	}

	// Shelf card reflects updated ChapterTotal immediately.
	var shelf FeedPage
	if st := call(t, c, "GET", "/api/v1/modes/fanqie/feed?channel=shelf", nil, &shelf); st != http.StatusOK {
		t.Fatalf("shelf feed: HTTP %d", st)
	}
	if len(shelf.Items) != 1 || shelf.Items[0].TotalEpisodes != 3 {
		t.Fatalf("shelf items = %+v, want TotalEpisodes=3", shelf.Items)
	}

	// 3. Upstream publishes ch4 and marks the novel completed ("0" -> "已完结").
	mu.Lock()
	order = []string{ch1, ch2, ch3, ch4}
	creationStatus = "0"
	mu.Unlock()

	// Explicit refresh=1 on detail picks up ch4 immediately despite adaptCache.
	var det2 Detail
	if st := call(t, c, "GET", "/api/v1/modes/fanqie/detail?id="+bookID+"&refresh=1", nil, &det2); st != http.StatusOK {
		t.Fatalf("refreshed detail: HTTP %d", st)
	}
	if len(det2.Routes) != 1 || len(det2.Routes[0].Episodes) != 4 {
		t.Fatalf("refreshed detail episodes = %d, want 4", len(det2.Routes[0].Episodes))
	}

	// Opening ch4 with refresh=1 reports BookStatus="已完结" and NextID="".
	var finale ReadChapter
	if st := call(t, c, "GET", "/api/v1/modes/fanqie/chapter?book="+bookID+"&item="+ch4+"&refresh=1", nil, &finale); st != http.StatusOK {
		t.Fatalf("read finale: HTTP %d", st)
	}
	if finale.ItemID != ch4 || finale.NextID != "" || finale.Total != 4 || finale.BookStatus != "已完结" {
		t.Fatalf("finale = %+v, want item=%s next=\"\" total=4 status=已完结", finale, ch4)
	}

	// 4. Offline fallback: if upstream fails during refresh=1, cached directory + cached chapter still open.
	mu.Lock()
	failUpstream = true
	mu.Unlock()
	var offline ReadChapter
	if st := call(t, c, "GET", "/api/v1/modes/fanqie/chapter?book="+bookID+"&item="+ch4+"&refresh=1", nil, &offline); st != http.StatusOK {
		t.Fatalf("offline fallback chapter: HTTP %d", st)
	}
	if offline.ItemID != ch4 || offline.Total != 4 {
		t.Fatalf("offline fallback = %+v, want item=%s total=4", offline, ch4)
	}

	mu.Lock()
	calls := dirCalls
	mu.Unlock()
	if calls < 3 {
		t.Fatalf("expected >=3 upstream directory fetches across updates, got %d", calls)
	}
}
