package dy

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"douyin/internal/sign"
)

func TestRepliesGatewayForbiddenFallsBackToPageGet1325(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	testGuard(t)

	var direct int
	c := &Client{
		http: &http.Client{Transport: funcRT(func(*http.Request) (*http.Response, error) {
			direct++
			return &http.Response{
				StatusCode: http.StatusForbidden,
				Status:     "403 Forbidden",
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("Uifid Not Found")),
			}, nil
		})},
		signer: sign.New(ua),
	}
	c.login.Store(&login{cookie: "sessionid=s"})
	w := &fakeWeb{
		replies: []string{
			reply(`{"status_code":0,"comments":[{"cid":"r1","text":"通过页面拿到的回复"}],"cursor":1,"has_more":0}`),
		},
	}
	c.SetWeb(w)

	rs, err := c.Replies("v1", "c1")()
	if err != nil {
		t.Fatalf("Replies after 403 gateway forbidden failed: %v", err)
	}
	if len(rs) != 1 || rs[0].ID != "r1" || rs[0].Text != "通过页面拿到的回复" {
		t.Fatalf("unexpected replies: %+v", rs)
	}
	if direct != 1 || len(w.scripts) != 1 {
		t.Fatalf("direct=%d pageScripts=%d, want 1 and 1", direct, len(w.scripts))
	}
	if !c.onPage() {
		t.Fatal("expected KeepReplyPage after successful pageGet fallback")
	}
}

func TestRepliesFailedPageGetDoesNotPolluteOnPageAndDetectsVerifyHeader1325(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	testGuard(t)

	c := &Client{
		http: &http.Client{Transport: funcRT(func(*http.Request) (*http.Response, error) {
			h := http.Header{"X-Vc-Bdturing-Parameters": {"eyJ0eXBlIjoidmVyaWZ5In0="}}
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Header:     h,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		})},
		signer: sign.New(ua),
	}
	c.login.Store(&login{cookie: "sessionid=s"})

	// HTTP 200 with non-empty JSON body + x-vc-bdturing-parameters header from pageGet must be ErrVerify.
	hdrReply, _ := json.Marshal(map[string]any{
		"http":         200,
		"text":         `{"status_code":0,"comments":null,"cursor":0,"has_more":0}`,
		"verifyHeader": `{"type":"verify"}`,
	})
	w := &fakeWeb{replies: []string{string(hdrReply)}}
	c.SetWeb(w)

	_, err := c.Replies("v1", "c2")()
	if !errors.Is(err, ErrVerify) {
		t.Fatalf("expected ErrVerify when pageGet carries verifyHeader, got %v", err)
	}
	ve, ok := errors.AsType[*VerifyError](err)
	if !ok || !strings.Contains(ve.URL, "item_id=v1&comment_id=c2") {
		t.Fatalf("expected VerifyError with reply probe URL, got %+v", err)
	}
	if c.onPage() {
		t.Fatal("failed pageGet must not leave onPage() true")
	}
}

func TestRepliesVerifyDataAnd2154ReturnVerifyError1325(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	testGuard(t)

	cases := []struct {
		name string
		body string
	}{
		{"verify_data object", `{"status_code":0,"comments":[],"verify_data":{"type":"verify"}}`},
		{"verify_data string", `{"status_code":0,"comments":[],"verify_data":"{\"fp\":\"abc\"}"}`},
		{"status 2154", `{"status_code":2154,"status_msg":"verify"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{
				http: &http.Client{Transport: funcRT(func(*http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: http.StatusOK,
						Status:     "200 OK",
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader(tc.body)),
					}, nil
				})},
				signer: sign.New(ua),
			}
			c.login.Store(&login{cookie: "sessionid=s"})

			_, err := c.Replies("v9", "c9")()
			if !errors.Is(err, ErrVerify) {
				t.Fatalf("expected ErrVerify for %s, got %v", tc.name, err)
			}
			ve, ok := errors.AsType[*VerifyError](err)
			if !ok || !strings.Contains(ve.URL, "item_id=v9&comment_id=c9") {
				t.Fatalf("expected VerifyError with reply probe URL, got %+v", err)
			}
		})
	}
}
