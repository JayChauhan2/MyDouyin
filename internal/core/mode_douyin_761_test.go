package core

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"douyin/internal/dy"
)

// Replies Douyin holds back for its verification, on a device reading
// through its own page, come with the verification to pass right there:
// passed, the retry gets them from the page. Before, the app only said to
// go to a paired computer, so a phone on its own could never pass it (#761).
func TestDouyinRepliesHeldBackOfferLocalVerification(t *testing.T) {
	c := startCore(t, Config{ConfigDir: t.TempDir()})
	conn := dialWS(t, c, "/api/v1/native/bridge")
	var passed, probes atomic.Bool
	var direct atomic.Int32
	go func() {
		for {
			var req struct {
				ID     string
				Method string
				Params struct{ URL, JS string }
			}
			if wsjson.Read(context.Background(), conn, &req) != nil {
				return
			}
			value := "null"
			if strings.Contains(req.Params.JS, "/comment/list/reply/") {
				probes.Store(true)
				value = `{"http":200,"text":"","verify":true}`
				if passed.Load() {
					reply, _ := json.Marshal(`{"status_code":0,"comments":[{"cid":"r1","text":"楼中楼"}],"cursor":1,"has_more":0}`)
					value = `{"http":200,"text":` + string(reply) + `}`
				}
			}
			if wsjson.Write(context.Background(), conn, map[string]any{"id": req.ID, "result": map[string]any{"value": value, "cookies": []string{}}}) != nil {
				return
			}
		}
	}()

	for deadline := time.Now().Add(3 * time.Second); !c.env.bridge.Connected() && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	a, err := c.mode(ModeDouyin)
	if err != nil {
		t.Fatal(err)
	}
	m := a.(*dyMode)
	tr := &http.Transport{}
	tr.RegisterProtocol("https", roundTripFunc(func(r *http.Request) (*http.Response, error) {
		h := make(http.Header)
		switch r.URL.Path {
		case "/ttwid/union/register/":
			h.Set("Set-Cookie", "ttwid=guest; Path=/")
		default:
			direct.Add(1)
			h.Set("X-Vc-Bdturing-Parameters", "eyJ0eXBlIjoidmVyaWZ5In0=")
		}
		return &http.Response{StatusCode: 200, Status: "200 OK", Header: h, Body: io.NopCloser(strings.NewReader(""))}, nil
	}))
	client, err := dy.NewAt(t.TempDir(), tr)
	if err != nil {
		t.Fatal(err)
	}
	client.SetWeb(c.env.Web("douyin"))
	m.c = client

	var held struct{ Error Error }
	if st := call(t, c, "GET", "/api/v1/modes/douyin/comments?id=v1&replyId=c1", nil, &held); st == http.StatusOK {
		t.Fatal("held-back replies answered OK")
	}
	v := held.Error.Verify
	if held.Error.Code != "need_verify" || v == nil || v.PageURL != dy.LoginURL ||
		!strings.Contains(v.ProbeURL, "/aweme/v1/web/comment/list/reply/") || !strings.Contains(v.ProbeURL, "item_id=v1&comment_id=c1") || !probes.Load() {
		t.Fatalf("held back: %+v, want need_verify probing the reply read", held.Error)
	}

	passed.Store(true)
	if st := call(t, c, "POST", "/api/v1/auth/douyin/verified", nil, nil); st != http.StatusOK {
		t.Fatalf("verified: HTTP %d", st)
	}
	before := direct.Load()
	var page CommentPage
	if st := call(t, c, "GET", "/api/v1/modes/douyin/comments?id=v1&replyId=c1", nil, &page); st != http.StatusOK || len(page.Items) != 1 || page.Items[0].Text != "楼中楼" {
		t.Fatalf("after verification: HTTP %d %+v", st, page)
	}
	if direct.Load() != before {
		t.Fatalf("the client asked Douyin itself %d times right after verification", direct.Load()-before)
	}

	// A login kept on a paired desktop reads through the desktop's page:
	// a verification passed here would not help, so none is offered.
	c.env.paired = func() bool { return true }
	client.ResetReplyPage()
	passed.Store(false)
	var desktop struct{ Error Error }
	call(t, c, "GET", "/api/v1/modes/douyin/comments?id=v1&replyId=c2", nil, &desktop)
	if desktop.Error.Code == "need_verify" || desktop.Error.Verify != nil {
		t.Fatalf("desktop-kept login: %+v, want no local verification", desktop.Error)
	}
}
