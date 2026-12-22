package companion

import "testing"

func TestPluginAuthPathClassification(t *testing.T) {
	for _, wantPlugin := range []string{
		"Douyin/twitter-session.json",
		"Douyin/xhs-session.json",
		"Douyin/zhihu-session.json",
		"Douyin/ins-session.json",
		"Douyin/weread-session.json",
		"Douyin/dongpian-session.json",
		"Douyin/novavod-session.json",
		"Douyin/emby-secrets.json",
		"Douyin/emby-origins.json",
		"Douyin/emby-kv.json",
		"Douyin/twitter-history.json",
	} {
		if !IsPluginAuthOrStatePath(wantPlugin) {
			t.Errorf("IsPluginAuthOrStatePath(%q) = false, want true", wantPlugin)
		}
	}
	for _, notPlugin := range []string{
		"Douyin/bilibili-session.json",
		"Douyin/youtube-session.json",
		"Douyin/renren-session.json",
		"Douyin/hongguo-session.json",
		"Douyin/ximalaya-session.json",
		"Douyin/fanqie/fanqie-session.json",
		"Douyin/cookies.json",
		"TikTok/cookies.json",
		"Douyin/settings.json",
		"Douyin/tvbox/tvbox-state.json",
	} {
		if IsPluginAuthOrStatePath(notPlugin) {
			t.Errorf("IsPluginAuthOrStatePath(%q) = true, want false", notPlugin)
		}
	}
	if id, ok := PluginSessionIDFromPath("Douyin/twitter-session.json"); !ok || id != "twitter" {
		t.Fatalf("PluginSessionIDFromPath(twitter) = (%q, %v)", id, ok)
	}
	if _, ok := PluginSessionIDFromPath("Douyin/bilibili-session.json"); ok {
		t.Fatal("bilibili-session.json must not be classified as a plugin session")
	}
	if id, ok := PluginSecretsIDFromPath("Douyin/emby-secrets.json"); !ok || id != "emby" {
		t.Fatalf("PluginSecretsIDFromPath(emby) = (%q, %v)", id, ok)
	}
}

func TestInspectPluginSession(t *testing.T) {
	cases := []struct {
		name     string
		pluginID string
		raw      string
		wantIn   bool
		wantUser string
	}{
		{
			name:     "twitter valid persistedSessionFile",
			pluginID: "twitter",
			raw:      `{"is_authenticated":true,"cookies":[{"name":"auth_token","value":"tok1","domain":"x.com"},{"name":"ct0","value":"csrf1","domain":"x.com"},{"name":"twid","value":"u%3D4242","domain":"x.com"}]}`,
			wantIn:   true,
			wantUser: "4242",
		},
		{
			name:     "twitter guest cookies only",
			pluginID: "twitter",
			raw:      `{"is_authenticated":false,"cookies":[{"name":"guest_id","value":"v1%3A123","domain":"x.com"}]}`,
			wantIn:   false,
		},
		{
			name:     "twitter missing ct0",
			pluginID: "twitter",
			raw:      `{"is_authenticated":true,"cookies":[{"name":"auth_token","value":"tok1","domain":"x.com"}]}`,
			wantIn:   false,
		},
		{
			name:     "twitter expired auth_token",
			pluginID: "twitter",
			raw:      `{"is_authenticated":true,"cookies":[{"name":"auth_token","value":"tok1","expires":"2020-01-01T00:00:00Z"},{"name":"ct0","value":"csrf1"}]}`,
			wantIn:   false,
		},
		{
			name:     "ins valid sessionid",
			pluginID: "ins",
			raw:      `{"is_authenticated":true,"cookies":[{"name":"sessionid","value":"ig_sess","domain":"instagram.com"},{"name":"ds_user_id","value":"9001"}]}`,
			wantIn:   true,
			wantUser: "9001",
		},
		{
			name:     "ins guest only",
			pluginID: "ins",
			raw:      `{"cookies":[{"name":"csrftoken","value":"abc"}]}`,
			wantIn:   false,
		},
		{
			name:     "xhs authenticated",
			pluginID: "xhs",
			raw:      `{"is_authenticated":true,"cookies":[{"name":"web_session","value":"xhs_sess","domain":"xiaohongshu.com"}]}`,
			wantIn:   true,
		},
		{
			name:     "xhs guest web_session rejected",
			pluginID: "xhs",
			raw:      `{"is_authenticated":false,"cookies":[{"name":"web_session","value":"guest_sess","domain":"xiaohongshu.com"}]}`,
			wantIn:   false,
		},
		{
			name:     "zhihu valid z_c0",
			pluginID: "zhihu",
			raw:      `{"is_authenticated":true,"cookies":[{"name":"z_c0","value":"zh_tok","domain":"zhihu.com"}]}`,
			wantIn:   true,
		},
		{
			name:     "weread requires wr_skey and wr_vid",
			pluginID: "weread",
			raw:      `{"is_authenticated":true,"cookies":[{"name":"wr_skey","value":"sk"},{"name":"wr_vid","value":"12345"}]}`,
			wantIn:   true,
			wantUser: "12345",
		},
		{
			name:     "weread missing wr_vid",
			pluginID: "weread",
			raw:      `{"is_authenticated":true,"cookies":[{"name":"wr_skey","value":"sk"}]}`,
			wantIn:   false,
		},
		{
			name:     "dongpian legacy cookie",
			pluginID: "dongpian",
			raw:      `{"cookie":"dp_tok_123"}`,
			wantIn:   true,
		},
		{
			name:     "external plugin custom token json",
			pluginID: "myplug",
			raw:      `{"token":"plug-secret"}`,
			wantIn:   true,
		},
		{
			name:     "empty object",
			pluginID: "twitter",
			raw:      `{}`,
			wantIn:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := InspectPluginSession(tc.pluginID, []byte(tc.raw))
			if got.LoggedIn != tc.wantIn {
				t.Fatalf("LoggedIn = %v, want %v (info=%+v)", got.LoggedIn, tc.wantIn, got)
			}
			if tc.wantUser != "" && got.Username != tc.wantUser {
				t.Fatalf("Username = %q, want %q", got.Username, tc.wantUser)
			}
		})
	}
}
