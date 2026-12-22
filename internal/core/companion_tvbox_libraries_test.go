package core

import (
	"os"
	"path/filepath"
	"testing"

	"douyin/internal/companion"
	"douyin/internal/tvbox"
)

// A companion sync replaces the TV's TVBox sources but never the OpenList /
// WebDAV libraries the user added on the TV alone (#872).
func TestCompanionSyncKeepsLocalNetworkDrives(t *testing.T) {
	c := newTVBoxImportCore(t)
	store := func() *tvbox.Store {
		t.Helper()
		a, err := c.mode(ModeTVBox)
		if err != nil {
			t.Fatal(err)
		}
		return a.(*tvboxMode).store
	}
	pikpak, _, err := store().AddLibrary(tvbox.RemoteLibrary{Name: "PikPak", Kind: tvbox.RemoteWebDAV,
		BaseURL: "https://dav.mypikpak.com", Username: "me", Password: "tv-secret"})
	if err != nil {
		t.Fatal(err)
	}
	kept := func(l tvbox.RemoteLibrary) bool { // read back from disk, the time is the same instant, not the same struct
		at := l.AddedAt
		l.AddedAt = pikpak.AddedAt
		return l == pikpak && at.Equal(pikpak.AddedAt)
	}
	shared, _, err := store().AddLibrary(tvbox.RemoteLibrary{Name: "旧名字", Kind: tvbox.RemoteOpenList,
		BaseURL: "http://192.168.1.10:5244", Password: "old"})
	if err != nil {
		t.Fatal(err)
	}

	nas := []companion.File{{Path: "Douyin/tvbox/tvbox-state.json", Data: []byte(`{
		"activeSubId":"nas","subscriptions":[{"id":"nas","url":"https://nas.example/config"}],
		"libraries":[
			{"id":"nas-ol","name":"NAS OpenList","kind":"openlist","baseUrl":"http://192.168.1.10:5244","password":"new"},
			{"id":"nas-dav","name":"NAS WebDAV","kind":"webdav","baseUrl":"http://192.168.1.10:5005","username":"nas","password":"p"}
		]}`)}}
	if _, err := c.applyCompanionFilesLocked("nas-peer", nas, companionDesktopSettings{}); err != nil {
		t.Fatal(err)
	}
	st := store().LoadState()
	if st.ActiveSubID != "nas" || len(st.Subscriptions) != 1 {
		t.Fatalf("synced subscriptions = %+v", st.Subscriptions)
	}
	libs := st.Libraries
	if len(libs) != 3 {
		t.Fatalf("libraries after sync = %+v, want the NAS's two and the TV's PikPak", libs)
	}
	if libs[0].ID != shared.ID || libs[0].Name != "NAS OpenList" || libs[0].Password != "new" {
		t.Errorf("library at the same address = %+v, want the NAS copy under the TV's ID %q", libs[0], shared.ID)
	}
	if libs[1].ID != "nas-dav" || libs[1].Password != "p" {
		t.Errorf("NAS library = %+v", libs[1])
	}
	if !kept(libs[2]) {
		t.Errorf("TV-only library = %+v, want %+v", libs[2], pikpak)
	}

	// The same sync again changes nothing.
	if _, err := c.applyCompanionFilesLocked("nas-peer", nas, companionDesktopSettings{}); err != nil {
		t.Fatal(err)
	}
	if again := store().LoadState().Libraries; len(again) != 3 || again[0].ID != shared.ID || !kept(again[2]) {
		t.Fatalf("libraries after a second sync = %+v", again)
	}

	// Switching to a companion that sends no TVBox state keeps the file.
	other := []companion.File{{Path: "Douyin/bilibili-session.json", Data: []byte(`{"SESSDATA":"x"}`)}}
	if _, err := c.applyCompanionFilesLocked("desk-peer", other, companionDesktopSettings{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.env.profileDir, "tvbox", "tvbox-state.json")); err != nil {
		t.Fatalf("tvbox-state.json after switching companions: %v", err)
	}
	if after := store().LoadState().Libraries; len(after) != 3 || !kept(after[2]) {
		t.Fatalf("libraries after switching companions = %+v", after)
	}
}
