package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"douyin/internal/dy"
)

func TestDouyinShareFriendsAndSend(t *testing.T) {
	api := &fakeDYAPI{
		shareFriends: []dy.Sharee{
			{ID: "sec-alice", UID: "1001", Name: "阿明", Nickname: "小明同学", Avatar: "https://p3.douyinpic.com/aweme-avatar/a1.jpg"},
			{ID: "558899", Name: "家人群", Avatar: "https://p3.douyinpic.com/group/g1.jpg", Group: true},
		},
		chats: []dy.Chat{
			{ID: "0:1:100:200", ShortID: 12345, Peer: dy.User{ID: "sec-alice", Name: "阿明"}},
			{ID: "group-chat", ShortID: 558899, Group: true, Peer: dy.User{Name: "家人群"}},
		},
	}
	m := newTestDYMode(t, api, true)
	m.videos.put("7345678901234567890", dy.Video{ID: "7345678901234567890", Desc: "猫猫视频"})

	// Signed-out rejects both friends listing and sharing with ActionLogin.
	signedOut := newTestDYMode(t, api, false)
	if _, err := signedOut.DouyinShareFriends(); asError(err).Action != ActionLogin {
		t.Fatalf("signed out friends err = %v, want ActionLogin", err)
	}
	if _, err := signedOut.DouyinShareToFriend(context.Background(), DouyinShareRequest{
		VideoID: "7345678901234567890", TargetID: "sec-alice", Name: "阿明",
	}); asError(err).Action != ActionLogin {
		t.Fatalf("signed out share err = %v, want ActionLogin", err)
	}

	// Listing friends proxies avatars and preserves order and group flags.
	resp, err := m.DouyinShareFriends()
	if err != nil {
		t.Fatalf("DouyinShareFriends: %v", err)
	}
	if len(resp.Friends) != 2 {
		t.Fatalf("friends = %+v, want 2", resp.Friends)
	}
	if resp.Friends[0].ID != "sec-alice" || resp.Friends[0].Nickname != "小明同学" || !strings.Contains(resp.Friends[0].Avatar, "/api/v1/image?") {
		t.Fatalf("friend[0] = %+v", resp.Friends[0])
	}
	if !resp.Friends[1].Group || resp.Friends[1].ID != "558899" {
		t.Fatalf("friend[1] = %+v", resp.Friends[1])
	}

	// Sending with a proxied avatar unwraps to the raw CDN avatar and delivers optional note.
	res, err := m.DouyinShareToFriend(context.Background(), DouyinShareRequest{
		VideoID:  "7345678901234567890",
		TargetID: "sec-alice",
		Name:     "阿明",
		Avatar:   resp.Friends[0].Avatar,
		Note:     "快看这个",
	})
	if err != nil {
		t.Fatalf("DouyinShareToFriend: %v", err)
	}
	if !res.OK || res.Unconfirmed || res.NoteError != "" {
		t.Fatalf("result = %+v", res)
	}
	if len(api.shareToCalls) != 1 {
		t.Fatalf("shareToCalls = %d, want 1", len(api.shareToCalls))
	}
	call := api.shareToCalls[0]
	if call.v.ID != "7345678901234567890" || call.to.ID != "sec-alice" || call.to.Avatar != "https://p3.douyinpic.com/aweme-avatar/a1.jpg" || call.dry {
		t.Fatalf("shareToCall = %+v", call)
	}
	if len(api.sendDMCalls) != 1 || api.sendDMCalls[0].chat.ID != "0:1:100:200" || api.sendDMCalls[0].text != "快看这个" {
		t.Fatalf("sendDMCalls = %+v", api.sendDMCalls)
	}

	// Group share + note failure keeps OK=true and surfaces NoteError.
	api.sendDMErr = errors.New("私信受限")
	res, err = m.DouyinShareToFriend(context.Background(), DouyinShareRequest{
		VideoID:  "7345678901234567890",
		TargetID: "558899",
		Name:     "家人群",
		Group:    true,
		Note:     "大家好",
	})
	if err != nil {
		t.Fatalf("group share: %v", err)
	}
	if !res.OK || !strings.Contains(res.NoteError, "私信受限") {
		t.Fatalf("group share result = %+v", res)
	}

	// Unconfirmed share returns OK=true, Unconfirmed=true.
	api.sendDMErr = nil
	api.shareToErr = dy.ErrShareUnconfirmed
	res, err = m.DouyinShareToFriend(context.Background(), DouyinShareRequest{
		VideoID:  "7345678901234567890",
		TargetID: "sec-alice",
		Name:     "阿明",
	})
	if err != nil {
		t.Fatalf("unconfirmed share: %v", err)
	}
	if !res.OK || !res.Unconfirmed || res.Message == "" {
		t.Fatalf("unconfirmed result = %+v", res)
	}

	// Hard share failure returns an error.
	api.shareToErr = errors.New("分享面板未打开")
	if _, err := m.DouyinShareToFriend(context.Background(), DouyinShareRequest{
		VideoID:  "7345678901234567890",
		TargetID: "sec-alice",
		Name:     "阿明",
	}); err == nil {
		t.Fatal("expected error when ShareTo fails")
	}
}
