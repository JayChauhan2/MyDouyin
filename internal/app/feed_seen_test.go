package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"douyin/internal/dy"
)

// feedOf is a 推荐 page serving batches in turn, then nothing new.
func feedOf(batches ...[]string) (*page, *atomic.Int32) {
	var calls atomic.Int32
	return &page{title: "推荐", next: func() ([]dy.Video, error) {
		i := int(calls.Add(1)) - 1
		if i >= len(batches) {
			return nil, nil
		}
		var vs []dy.Video
		for _, id := range batches[i] {
			vs = append(vs, testNormalVideo(id, "视频 "+id))
		}
		return vs, nil
	}}, &calls
}

func ids(p *page) []string {
	var out []string
	for _, s := range p.list {
		out = append(out, s.v.ID)
	}
	return out
}

// 推荐 leaves out what it showed the account before (#192): later in the
// same list, after a refresh, after a restart; another account and other
// lists are not touched.
func TestRecommendLeavesOutWhatItShowed(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	run := func(session string, batches ...[]string) (*app, *page) {
		feed, _ := feedOf(batches...)
		a := withRoots(&app{pages: []*page{feed}, settingsFile: file, posted: make(chan func(), 64)})
		a.accounts.Current = session
		t.Cleanup(a.flushDiskWriters)
		return a, feed
	}

	settled := func(a *app, p *page) { waitPosted(t, a, func() bool { return p.done && !p.fetching }) }

	a, feed := run("acc-a", []string{"v1", "v2"}, []string{"v2", "v3"})
	a.more(feed) // the list pulls the next batch itself as it nears its end
	settled(a, feed)
	if got := ids(feed); !slices.Equal(got, []string{"v1", "v2", "v3"}) {
		t.Fatalf("pulled down: %v", got)
	}

	a.empty(feed) // what 刷新推荐 and a second click on 推荐 do to the list
	fresh, _ := feedOf([]string{"v1", "v4"})
	feed.next = fresh.next
	a.more(feed)
	settled(a, feed)
	if got := ids(feed); !slices.Equal(got, []string{"v4"}) {
		t.Fatalf("after refresh: %v", got)
	}

	a.flushDiskWriters()                          // as quitting does
	b, feed := run("acc-a", []string{"v3", "v5"}) // the next run
	b.more(feed)
	settled(b, feed)
	if got := ids(feed); !slices.Equal(got, []string{"v5"}) {
		t.Fatalf("after restart: %v", got)
	}
	author, _ := feedOf([]string{"v1"})
	author.title, author.authorID = "作者", "u1"
	b.more(author)
	waitPosted(t, b, func() bool { return len(author.list) > 0 })
	if got := ids(author); !slices.Equal(got, []string{"v1"}) {
		t.Fatalf("an author's videos: %v", got)
	}

	c, feed := run("acc-b", []string{"v1", "v6"}) // another account
	c.more(feed)
	settled(c, feed)
	if got := ids(feed); !slices.Equal(got, []string{"v1", "v6"}) {
		t.Fatalf("another account: %v", got)
	}
}

// Batches of nothing but what was shown stop after maxEmptySkipBatches and
// say why, rather than fetching for ever.
func TestRecommendAllShownBatchesStop(t *testing.T) {
	t.Parallel()
	var fetches atomic.Int32
	feed := &page{title: "推荐", next: func() ([]dy.Video, error) {
		fetches.Add(1)
		return []dy.Video{testNormalVideo("v1", "")}, nil
	}}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 64)})
	a.more(feed)
	waitPosted(t, a, func() bool { return feed.msg != "" && !feed.fetching })
	if got := fetches.Load(); got != 1+maxEmptySkipBatches || feed.msg != "接连几批都是看过的视频，已先停下。再点一次左侧栏可刷新" {
		t.Fatalf("fetched %d batches, msg %q", got, feed.msg)
	}
}

// The record keeps the last feedSeenKeep shown: older ones may come again.
func TestRecommendForgetsTheOldestShown(t *testing.T) {
	t.Parallel()
	first := make([]string, feedSeenKeep+1)
	for i := range first {
		first[i] = fmt.Sprintf("v%d", i)
	}
	file := filepath.Join(t.TempDir(), "settings.json")
	feed, _ := feedOf(first)
	a := withRoots(&app{pages: []*page{feed}, settingsFile: file, posted: make(chan func(), 64)})
	a.more(feed)
	waitPosted(t, a, func() bool { return len(feed.list) == len(first) })
	a.flushDiskWriters() // as quitting does

	feed, _ = feedOf([]string{"v0", "v1"})
	b := withRoots(&app{pages: []*page{feed}, settingsFile: file, posted: make(chan func(), 64)})
	t.Cleanup(b.flushDiskWriters) // its write would meet the temp dir's removal
	b.more(feed)
	waitPosted(t, b, func() bool { return feed.done && !feed.fetching })
	if got := ids(feed); !slices.Equal(got, []string{"v0"}) {
		t.Fatalf("after %d more: %v", feedSeenKeep, got)
	}
}
