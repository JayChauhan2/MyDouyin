// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestDirectoryCreationStatusShelfTotalAndStaleFallback1319(t *testing.T) {
	const bookID = "7319000000000000009"
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	var (
		mu      sync.Mutex
		ids     = []string{"101", "102"}
		status  = "1"
		offline = false
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		curIDs := append([]string(nil), ids...)
		curStatus := status
		isOffline := offline
		mu.Unlock()
		if isOffline {
			http.Error(w, "offline", http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/service/2/device_register/":
			_, _ = w.Write([]byte(`{"device_id_str":"7100000000000001","install_id_str":"7100000000000002"}`))
		case "/reading/bookapi/directory/all_items/v":
			items := make([]map[string]any, 0, len(curIDs))
			for i, id := range curIDs {
				items = append(items, map[string]any{
					"item_id":     id,
					"title":       "第" + id + "章",
					"volume_name": "正文",
					"order":       i + 1,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"item_data_list": items,
					"book_info": map[string]any{
						"book_id":         bookID,
						"book_name":       "连载测试",
						"creation_status": curStatus,
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	cfg := DefaultConfig(t.TempDir())
	cfg.DisableOHG = true
	cfg.DirectoryTTL = 5 * time.Minute
	cfg.AppAPIOrigin = srv.URL
	cfg.AppRegisterOrigin = srv.URL
	cfg.WebBaseURL = srv.URL
	cfg.HTTPClient = srv.Client()
	cfg.QPS, cfg.Burst = 1000, 1000
	cfg.Now = func() time.Time { return now }

	svc, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if _, err := svc.AddToShelf(ShelfItem{BookID: bookID, Title: "连载测试", ChapterTotal: 2}); err != nil {
		t.Fatal(err)
	}

	dir1, err := svc.Directory(context.Background(), BuiltinSourceID, bookID, false)
	if err != nil {
		t.Fatal(err)
	}
	if dir1.CreationStatus != "1" || len(dir1.Chapters) != 2 {
		t.Fatalf("dir1 = status:%q len:%d, want status:1 len:2", dir1.CreationStatus, len(dir1.Chapters))
	}

	// Upstream adds chapter 103 and marks completed; refresh=true picks it up and updates shelf ChapterTotal.
	mu.Lock()
	ids = []string{"101", "102", "103"}
	status = "0"
	mu.Unlock()

	dir2, err := svc.Directory(context.Background(), BuiltinSourceID, bookID, true)
	if err != nil {
		t.Fatal(err)
	}
	if dir2.CreationStatus != "0" || len(dir2.Chapters) != 3 {
		t.Fatalf("dir2 = status:%q len:%d, want status:0 len:3", dir2.CreationStatus, len(dir2.Chapters))
	}
	shelfItem, ok := svc.GetShelfItem(BuiltinSourceID, bookID)
	if !ok || shelfItem.ChapterTotal != 3 {
		t.Fatalf("shelf ChapterTotal = %d (ok=%v), want 3", shelfItem.ChapterTotal, ok)
	}

	// Past DirectoryTTL while offline: StaleDirectory still returns the last cached TOC.
	now = now.Add(10 * time.Minute)
	mu.Lock()
	offline = true
	mu.Unlock()
	stale, ok := svc.StaleDirectory(BuiltinSourceID, bookID)
	if !ok || len(stale.Chapters) != 3 {
		t.Fatalf("StaleDirectory = ok:%v len:%d, want ok:true len:3", ok, len(stale.Chapters))
	}
}
