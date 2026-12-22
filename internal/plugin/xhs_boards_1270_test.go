package plugin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestXHSCollectionBoardsListAndCollectToBoard(t *testing.T) {
	b, ok := BuiltinBundle("xhs")
	if !ok {
		t.Fatal("missing builtin xhs bundle")
	}
	var m Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatalf("unmarshal xhs manifest: %v", err)
	}
	if CompareVersions(m.Version, "0.2.10") < 0 {
		t.Fatalf("xhs manifest version = %q, want >= 0.2.10", m.Version)
	}

	var (
		mu          sync.Mutex
		boardQuery  string
		postCalls   []string
		boardErrNow bool
	)
	inst := openXHSAt(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/sns/web/v2/user/me":
			_, _ = w.Write([]byte(`{"code":0,"success":true,"data":{"user_id":"u42","nickname":"me"}}`))
		case "/api/sns/web/v1/board/user":
			mu.Lock()
			boardQuery = r.URL.RawQuery
			fail := boardErrNow
			mu.Unlock()
			if fail {
				_, _ = w.Write([]byte(`{"code":-1,"success":false,"msg":"board unavailable"}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"success":true,"data":{"boards":[
				{"id":"b-travel","name":"旅行攻略","total":18,"privacy":0},
				{"board_id":"b-outfit","title":"穿搭灵感","note_count":7,"is_private":true},
				{"id":"b-travel","name":"旅行攻略重复","total":99}
			]}}`))
		case "/api/sns/web/v1/note/collect", "/api/sns/web/v1/board/add_notes":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			postCalls = append(postCalls, r.URL.Path+" "+string(body))
			mu.Unlock()
			_, _ = w.Write([]byte(`{"code":0,"success":true,"data":{}}`))
		default:
			_, _ = w.Write([]byte(`{"code":0,"success":true,"data":{}}`))
		}
	}))

	var iface Instance = inst
	cb, ok := iface.(CollectionBoarder)
	if !ok {
		t.Fatal("xhs scriptInstance does not implement CollectionBoarder")
	}
	probe, ok := iface.(interface{ HasCollectionBoards() bool })
	if !ok || !probe.HasCollectionBoards() {
		t.Fatal("xhs scriptInstance should report HasCollectionBoards() == true")
	}

	ctx := context.Background()
	noteID := "66f000000000000000000099"

	// Guest requests must fail with sign-in error.
	if _, err := cb.CollectionBoards(ctx); err == nil {
		t.Fatal("expected guest CollectionBoards to fail")
	}
	if err := cb.CollectToBoard(ctx, noteID, "b-travel"); err == nil {
		t.Fatal("expected guest CollectToBoard to fail")
	}

	// Sign in and fetch custom collection boards.
	if err := inst.ImportCookie("a1=abc; web_session=s1"); err != nil {
		t.Fatalf("ImportCookie: %v", err)
	}
	boards, err := cb.CollectionBoards(ctx)
	if err != nil {
		t.Fatalf("CollectionBoards: %v", err)
	}
	if len(boards) != 2 {
		t.Fatalf("len(boards) = %d, want 2: %+v", len(boards), boards)
	}
	if boards[0].ID != "b-travel" || boards[0].Name != "旅行攻略" || boards[0].Count != 18 || boards[0].Private {
		t.Fatalf("boards[0] = %+v", boards[0])
	}
	if boards[1].ID != "b-outfit" || boards[1].Name != "穿搭灵感" || boards[1].Count != 7 || !boards[1].Private {
		t.Fatalf("boards[1] = %+v", boards[1])
	}
	mu.Lock()
	gotQuery := boardQuery
	mu.Unlock()
	if !strings.Contains(gotQuery, "user_id=u42") {
		t.Fatalf("board list query = %q, want user_id=u42", gotQuery)
	}

	// Collect into a specific custom board: ensures note/collect then board/add_notes.
	if err := cb.CollectToBoard(ctx, noteID, "b-travel"); err != nil {
		t.Fatalf("CollectToBoard(custom): %v", err)
	}
	// Collect into default collection (empty boardID): calls only note/collect.
	if err := cb.CollectToBoard(ctx, noteID, ""); err != nil {
		t.Fatalf("CollectToBoard(default): %v", err)
	}

	wantPosts := []string{
		`/api/sns/web/v1/note/collect {"note_id":"` + noteID + `"}`,
		`/api/sns/web/v1/board/add_notes {"board_id":"b-travel","note_ids":["` + noteID + `"]}`,
		`/api/sns/web/v1/note/collect {"note_id":"` + noteID + `"}`,
	}
	mu.Lock()
	gotPosts := strings.Join(postCalls, "\n")
	mu.Unlock()
	if gotPosts != strings.Join(wantPosts, "\n") {
		t.Fatalf("POST calls:\n%s\nwant:\n%s", gotPosts, strings.Join(wantPosts, "\n"))
	}

	// Board list failure propagates cleanly so UI can fall back to default collect.
	mu.Lock()
	boardErrNow = true
	mu.Unlock()
	if _, err := cb.CollectionBoards(ctx); err == nil {
		t.Fatal("expected CollectionBoards error when board endpoint fails")
	}
}
