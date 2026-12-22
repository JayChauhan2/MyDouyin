package core

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"douyin/internal/dy"
)

func TestDouyinDMSharedAwemeAndDirectVideoPlayback1324(t *testing.T) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://www.douyin.com/" {
			http.Error(w, "missing referer", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "clip.mp4", time.Time{}, bytes.NewReader([]byte("0000ftypmp42plain-dm-stream")))
	}))
	defer cdn.Close()

	key := bytes.Repeat([]byte{13}, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	seal := func(nonceByte byte, plain []byte) []byte {
		nonce := bytes.Repeat([]byte{nonceByte}, gcm.NonceSize())
		return gcm.Seal(nonce, nonce, plain, nil)
	}

	plainDirectMP4 := []byte("0000ftypmp42encrypted-dm-video-payload")
	posterJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F'}
	encContent := fmt.Sprintf(
		`{"video":{"skey":"%x","url_list":["https://v.douyinvod.com/enc.bin"]},"poster":{"skey":"%x","url_list":["https://p.douyinpic.com/poster.bin"]},"width":720,"height":1280}`,
		key, key,
	)
	plainContent := fmt.Sprintf(`{"video":{"play_url":"%s/plain.mp4"},"width":1280,"height":720}`, cdn.URL)

	// Build dy.Chat using the real protobuf parser via JSON-like messages.
	var encMsg, plainMsg dy.Message
	{
		// Construct via dy.Client.Video-independent helper by parsing a synthetic chat via test API.
		dir := t.TempDir()
		c := startCore(t, Config{ConfigDir: dir})
		// Persist a signed-in Douyin cookie without UIFID to match Android WebView login.
		if err := os.MkdirAll(c.env.profileDir, 0o700); err != nil {
			t.Fatal(err)
		}
		rawCookies, _ := json.Marshal([]dy.Cookie{{Name: "sessionid", Value: "test-session", Domain: ".douyin.com", Path: "/", LocalWeb: true}})
		if err := os.WriteFile(filepath.Join(c.env.profileDir, "cookies.json"), rawCookies, 0o600); err != nil {
			t.Fatal(err)
		}

		// Connect a fake Android native bridge WebView that answers /aweme/v1/web/aweme/detail/.
		conn := dialWS(t, c, "/api/v1/native/bridge")
		var verifyMode atomic.Bool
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
				if strings.Contains(req.Params.JS, "/aweme/v1/web/aweme/detail/") {
					if verifyMode.Load() {
						value = `{"http":200,"text":"","verify":true}`
					} else {
						payload, _ := json.Marshal(fmt.Sprintf(
							`{"status_code":0,"aweme_detail":{"aweme_id":"7097473243912621351","desc":"私信分享视频","video":{"play_addr":{"url_list":["%s/aweme/v1/play/7097473243912621351"]}}}}`,
							cdn.URL,
						))
						value = `{"http":200,"text":` + string(payload) + `}`
					}
				}
				if wsjson.Write(context.Background(), conn, map[string]any{"id": req.ID, "result": map[string]any{"value": value, "cookies": []string{}}}) != nil {
					return
				}
			}
		}()

		a, err := c.mode(ModeDouyin)
		if err != nil {
			t.Fatal(err)
		}
		m := a.(*dyMode)
		tr := &http.Transport{}
		tr.RegisterProtocol("https", roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/aweme/v1/web/aweme/detail/":
				// Direct HTTP gets gateway 403 (missing UIFID on Android WebView login).
				return &http.Response{
					StatusCode: http.StatusForbidden,
					Status:     "403 Forbidden",
					Header:     http.Header{},
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusOK,
					Status:     "200 OK",
					Header:     http.Header{"Set-Cookie": {"ttwid=guest; Path=/"}},
					Body:       io.NopCloser(strings.NewReader("")),
				}, nil
			}
		}))
		client, err := dy.NewAt(c.env.profileDir, tr)
		if err != nil {
			t.Fatal(err)
		}
		client.SetWeb(c.env.Web("douyin"))
		m.c = client

		// Parse two real kind-30 messages through dy's DM video/picture constructors.
		encVid, encPic := testDMVideoMsg(t, encContent)
		plainVid, _ := testDMVideoMsg(t, plainContent)
		encMsg = dy.Message{Text: "[视频]", Video: encVid, Picture: encPic, Time: time.UnixMilli(1765764001000)}
		plainMsg = dy.Message{Text: "[视频]", Video: plainVid, Time: time.UnixMilli(1765764002000)}

		m.testAPI = &fakeDYAPI{
			chats: []dy.Chat{{
				ID:   "c-dm",
				Peer: dy.User{ID: "peer1", Name: "好友"},
				Msgs: []dy.Message{
					{Text: "[视频] 分享的视频", Share: dy.Share{ID: "7097473243912621351", Title: "分享的视频"}, Time: time.UnixMilli(1765764000000)},
					encMsg,
					plainMsg,
				},
			}},
		}
		m.dm.fetchBinary = func(_ context.Context, rawURL string) ([]byte, error) {
			switch rawURL {
			case "https://v.douyinvod.com/enc.bin":
				return seal(5, plainDirectMP4), nil
			case "https://p.douyinpic.com/poster.bin":
				return seal(6, posterJPEG), nil
			default:
				return nil, fmt.Errorf("unexpected fetch %s", rawURL)
			}
		}

		// 1. Read DM thread: all three videos expose playable share cards.
		var thread DMThread
		if st := call(t, c, "GET", "/api/v1/douyin/dms/c-dm", nil, &thread); st != http.StatusOK {
			t.Fatalf("GET dm thread = HTTP %d", st)
		}
		if len(thread.Messages) != 3 {
			t.Fatalf("messages = %+v", thread.Messages)
		}
		shareCard := thread.Messages[0].Share
		encCard := thread.Messages[1].Share
		plainCard := thread.Messages[2].Share
		if shareCard == nil || shareCard.ID != "7097473243912621351" {
			t.Fatalf("shareCard = %+v", shareCard)
		}
		if encCard == nil || !strings.HasPrefix(encCard.ID, dmVideoPrefix) || !strings.Contains(encCard.Cover, "/api/v1/douyin/dms/picture/") {
			t.Fatalf("encCard = %+v", encCard)
		}
		if plainCard == nil || !strings.HasPrefix(plainCard.ID, dmVideoPrefix) || plainCard.IsVertical {
			t.Fatalf("plainCard = %+v", plainCard)
		}

		// 2. Fetch decrypted poster cover for the encrypted DM video.
		coverResp, err := http.Get(encCard.Cover)
		if err != nil {
			t.Fatal(err)
		}
		coverBytes, _ := io.ReadAll(coverResp.Body)
		coverResp.Body.Close()
		if coverResp.StatusCode != http.StatusOK || !bytes.Equal(coverBytes, posterJPEG) {
			t.Fatalf("poster = HTTP %d %x", coverResp.StatusCode, coverBytes)
		}

		// 3. Play shared aweme work: direct 403 falls back to bridge pageGet and succeeds!
		var sharedSession PlaySession
		if st := call(t, c, "POST", "/api/v1/play", PlayRequest{Source: ModeDouyin, ID: shareCard.ID}, &sharedSession); st != http.StatusOK || sharedSession.StreamURL == "" {
			t.Fatalf("play shared aweme = HTTP %d %+v", st, sharedSession)
		}
		if resp, err := http.Get(sharedSession.StreamURL); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("fetch shared stream = %v %v", resp, err)
		} else {
			resp.Body.Close()
		}

		// 4. Play shared aweme when verification is required on standalone device -> need_verify with probe URL.
		verifyMode.Store(true)
		var verifyErr struct{ Error Error }
		if st := call(t, c, "POST", "/api/v1/play", PlayRequest{Source: ModeDouyin, ID: "7097473243912629999"}, &verifyErr); st != http.StatusServiceUnavailable {
			t.Fatalf("play verify = HTTP %d %+v", st, verifyErr)
		}
		if verifyErr.Error.Code != "need_verify" || verifyErr.Error.Verify == nil || !strings.Contains(verifyErr.Error.Verify.ProbeURL, "aweme_id=7097473243912629999") {
			t.Fatalf("verify error = %+v", verifyErr.Error)
		}

		// 5. Play direct encrypted kind-30 DM video with HTTP Range support, then verify cleanup on close.
		var encSession PlaySession
		if st := call(t, c, "POST", "/api/v1/play", PlayRequest{Source: ModeDouyin, ID: encCard.ID}, &encSession); st != http.StatusOK || encSession.StreamType != "progressive" {
			t.Fatalf("play encrypted dm video = HTTP %d %+v", st, encSession)
		}
		rangeReq, _ := http.NewRequest(http.MethodGet, encSession.StreamURL, nil)
		rangeReq.Header.Set("Range", "bytes=0-11")
		rangeResp, err := http.DefaultClient.Do(rangeReq)
		if err != nil {
			t.Fatal(err)
		}
		rangeBody, _ := io.ReadAll(rangeResp.Body)
		rangeResp.Body.Close()
		if rangeResp.StatusCode != http.StatusPartialContent || string(rangeBody) != "0000ftypmp42" {
			t.Fatalf("encrypted dm range = HTTP %d %q", rangeResp.StatusCode, rangeBody)
		}
		if st := call(t, c, "DELETE", "/api/v1/play/"+encSession.SessionID, nil, nil); st != http.StatusOK {
			t.Fatalf("close encrypted dm session = HTTP %d", st)
		}
		afterClose, err := http.Get(encSession.StreamURL)
		if err != nil {
			t.Fatal(err)
		}
		afterClose.Body.Close()
		if afterClose.StatusCode != http.StatusNotFound {
			t.Fatalf("after close status = %d, want 404", afterClose.StatusCode)
		}

		// 6. Play direct unencrypted kind-30 DM video via loopback proxy with Referer.
		var plainSession PlaySession
		if st := call(t, c, "POST", "/api/v1/play", PlayRequest{Source: ModeDouyin, ID: plainCard.ID}, &plainSession); st != http.StatusOK || plainSession.StreamURL == "" {
			t.Fatalf("play plain dm video = HTTP %d %+v", st, plainSession)
		}
		plainResp, err := http.Get(plainSession.StreamURL)
		if err != nil {
			t.Fatal(err)
		}
		plainBody, _ := io.ReadAll(plainResp.Body)
		plainResp.Body.Close()
		if plainResp.StatusCode != http.StatusOK || string(plainBody) != "0000ftypmp42plain-dm-stream" {
			t.Fatalf("plain dm stream = HTTP %d %q", plainResp.StatusCode, plainBody)
		}
	}
}

func testDMVideoMsg(t *testing.T, content string) (*dy.DMVideo, *dy.DMPicture) {
	t.Helper()
	ch, err := dy.DecodeDMChatForTest(30, content)
	if err != nil || len(ch.Msgs) != 1 {
		t.Fatalf("DecodeDMChatForTest = %+v, %v", ch, err)
	}
	return ch.Msgs[0].Video, ch.Msgs[0].Picture
}
