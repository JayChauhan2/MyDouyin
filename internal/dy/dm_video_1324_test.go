package dy

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/sign"
)

// Signed-in Android WebView logins can lack UIFID, causing Douyin's gateway to
// answer /aweme/v1/web/aweme/detail/ with HTTP 403 when opening a DM-shared
// video (#1324). Like #862 for user lists, fall back to the page when available.
func TestVideoSignedInGatewayForbiddenFallsBackToPage1324(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	forbidden := funcRT(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusForbidden,
			Status:     "403 Forbidden",
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})
	c := &Client{http: &http.Client{Transport: forbidden}, signer: sign.New(ua), configDir: t.TempDir()}
	c.login.Store(&login{cookie: "sessionid=test", signedIn: true})

	if _, err := c.Video("42"); err == nil {
		t.Fatal("403 without a page: want an error")
	} else if denied, ok := errors.AsType[*VideoForbiddenError](err); !ok || !denied.SignedIn {
		t.Fatalf("403 without a page: got %v, want signed-in VideoForbiddenError", err)
	}

	w := &fakeWeb{replies: []string{reply(videoDetailReply)}}
	c.SetWeb(w)
	v, err := c.Video("42")
	if err != nil || v.ID != "42" || v.PlayURL != "https://cdn/aweme/v1/play/42" || len(w.scripts) != 1 {
		t.Fatalf("403 with page: v=%+v err=%v calls=%d", v, err, len(w.scripts))
	}
	if !strings.Contains(w.scripts[0], "/aweme/v1/web/aweme/detail/") || !strings.Contains(w.scripts[0], "aweme_id=42") {
		t.Fatalf("page asked wrong URL: %q", w.scripts[0])
	}
}

func TestVideoSignedInNullDetailFallsBackToPageAndWrapsVerify1324(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	nullDetail := funcRT(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader(`{"status_code":0,"aweme_detail":null}`)),
		}, nil
	})
	c := &Client{http: &http.Client{Transport: nullDetail}, signer: sign.New(ua), configDir: t.TempDir()}
	c.login.Store(&login{cookie: "sessionid=test", signedIn: true})
	w := &fakeWeb{replies: []string{
		reply(videoDetailReply),
		`{"http":200,"text":"","verify":true}`,
	}}
	c.SetWeb(w)

	v, err := c.Video("42")
	if err != nil || v.ID != "42" || len(w.scripts) != 1 {
		t.Fatalf("null detail fallback: v=%+v err=%v calls=%d", v, err, len(w.scripts))
	}

	_, err = c.Video("99")
	ve, ok := errors.AsType[*VerifyError](err)
	if !ok || !errors.Is(err, ErrVerify) || !strings.Contains(ve.URL, "/aweme/v1/web/aweme/detail/") || !strings.Contains(ve.URL, "aweme_id=99") {
		t.Fatalf("verify fallback: got %v (%T), want VerifyError with aweme_id=99", err, err)
	}
}

func TestChatDMVideoDecodeAndDecrypt1324(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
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

	singlePlain := []byte("0000ftypmp42single-video")
	chunk1 := bytes.Repeat([]byte("A"), dmVideoChunkSize)
	chunk2 := []byte("tail-bytes-mp4")
	chunkedCipher := append(seal(1, chunk1), seal(2, chunk2)...)

	conv := pb(nil).
		bytes(2, pb(nil).uint(6, 30).str(8, `{"video":{"play_url":"https://v.douyinvod.com/plain.mp4"},"poster":{"url_list":["https://p.douyinpic.com/poster.jpg"]},"width":720,"height":1280}`)).
		bytes(2, pb(nil).uint(6, 30).str(8, fmt.Sprintf(`{"video":{"skey":"%x","url_list":["https://v.douyinvod.com/single.bin"]},"width":1080,"height":1920}`, key))).
		bytes(2, pb(nil).uint(6, 30).str(8, fmt.Sprintf(`{"video":{"skey":"%x","origin_url_list":["https://v.douyinvod.com/chunked.bin"]},"width":1280,"height":720}`, key))).
		bytes(2, pb(nil).uint(6, 8).str(8, `{"itemId":7097473243912621399,"content_title":"数字ID"}`)).
		bytes(2, pb(nil).uint(6, 8).str(8, `{"aweme_id":"7097473243912621400","content_title":"下划线ID"}`))

	ch, err := chat(conv, "me")
	if err != nil || len(ch.Msgs) != 5 {
		t.Fatalf("chat = %+v, err = %v", ch, err)
	}

	fetch := func(u string) ([]byte, error) {
		switch u {
		case "https://v.douyinvod.com/plain.mp4":
			return []byte("plain-mp4"), nil
		case "https://v.douyinvod.com/single.bin":
			return seal(9, singlePlain), nil
		case "https://v.douyinvod.com/chunked.bin":
			return chunkedCipher, nil
		default:
			return nil, fmt.Errorf("unexpected url %s", u)
		}
	}

	if v := ch.Msgs[0].Video; v == nil || v.Encrypted() || v.Width != 720 || v.Height != 1280 {
		t.Fatalf("plain dm video = %+v", v)
	} else if got, err := v.Load(fetch); err != nil || string(got) != "plain-mp4" {
		t.Fatalf("plain load = %q, %v", got, err)
	}

	if v := ch.Msgs[1].Video; v == nil || !v.Encrypted() {
		t.Fatalf("single encrypted dm video = %+v", v)
	} else if got, err := v.Load(fetch); err != nil || !bytes.Equal(got, singlePlain) {
		t.Fatalf("single decrypt = %q, %v", got, err)
	}

	if v := ch.Msgs[2].Video; v == nil || !v.Encrypted() || v.Width != 1280 || v.Height != 720 {
		t.Fatalf("chunked encrypted dm video = %+v", v)
	} else if got, err := v.Load(fetch); err != nil || !bytes.Equal(got, append(chunk1, chunk2...)) {
		t.Fatalf("chunked decrypt len=%d err=%v", len(got), err)
	}

	if ch.Msgs[3].Share.ID != "7097473243912621399" || ch.Msgs[4].Share.ID != "7097473243912621400" {
		t.Fatalf("share IDs = %q, %q", ch.Msgs[3].Share.ID, ch.Msgs[4].Share.ID)
	}
}
