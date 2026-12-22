package app

import (
	"testing"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// sheetTabsEnv is the comments panel w wide, open on 评论 4729, beside a
// video with TA的作品, 相关推荐 and, given mix, 合集.
func sheetTabsEnv(t *testing.T, w float32, mix bool) *threeColEnv {
	t.Helper()
	e := newThreeColEnv(t, false, 1600, 900, portrait916)
	s := e.a.cur().list[0]
	if mix {
		s.v.Mix = dy.Mix{ID: "m", Name: "某合集"}
		s.comments.mix = &sheetFeed{done: true}
	}
	s.comments.v, s.comments.total = s.v, 4729
	e.a.commentsW = w
	e.a.comments(s)
	e.settle()
	return e
}

func (e *threeColEnv) mustFind(t *testing.T, zh string) ui.Rect {
	t.Helper()
	r, ok := e.tt.Find(tl(zh))
	if !ok {
		t.Fatalf("no %q: %q", tl(zh), e.tt.Texts())
	}
	return r
}

// #1033: the tabs atop the comments stand sheetTabGap apart where the panel
// has the room. In the narrowest panel, Chinese or English, they close up on
// one line short of 评论区查找 and 关闭评论, which keep their size inside the
// window; 评论 drops its count before any label is cut, and the labels end
// in … only where even that leaves too little room.
func TestSheetTabs1033Spacing(t *testing.T) {
	t.Cleanup(func() { setUILang("") })
	for _, c := range []struct {
		lang       string
		mix        bool
		countAtMin bool // 评论 4729 keeps its count at commentsMinW
		wholeAtMin bool // 合集 and 相关推荐 keep their whole labels there
	}{
		{"", false, true, true},
		{"", true, false, true},
		{langEnglish, false, false, true},
		{langEnglish, true, false, false}, // 285 px of labels in 203: each ends in …
	} {
		setUILang(c.lang)
		var whole ui.Rect                                // 相关推荐 with room
		for _, w := range []float32{480, commentsMinW} { // 480: room for every label in the widest UI font
			e := sheetTabsEnv(t, w, c.mix)
			last := e.mustFind(t, "相关推荐")
			find, shut := e.mustFind(t, "评论区查找"), e.mustFind(t, "关闭评论")
			at := func(f string, args ...any) {
				t.Helper()
				t.Errorf("lang %q mix %v w %v: "+f+"; 相关推荐 %+v, find %+v, close %+v; texts %q",
					append(append([]any{c.lang, c.mix, w}, args...), last, find, shut, e.tt.Texts())...)
			}
			if w > commentsMinW {
				whole = last
			}
			if counted := e.tt.HasText(tl("评论 " + count(4729))); counted != (w > commentsMinW || c.countAtMin) {
				at("评论 with its count %v", counted)
			}
			if find.W < 31 || shut.W < 32 || shut.X+shut.W > 1600 || last.X+last.W > find.X {
				at("the tabs overflow or squeeze the buttons")
			}
			if last.H != whole.H || last.Y != whole.Y {
				at("相关推荐 off its line")
			}
			if cut := last.W < whole.W-0.5; cut == (w > commentsMinW || c.wholeAtMin) {
				at("相关推荐 %v wide of %v", last.W, whole.W)
			}
			if !c.mix {
				continue
			}
			mix := e.mustFind(t, "合集")
			gap := last.X - (mix.X + mix.W)
			if want := onOff[float32](w > commentsMinW && c.lang == "", sheetTabGap, sheetTabMinGap); gap < want-0.5 {
				at("合集 and 相关推荐 %v apart, want at least %v", gap, want)
			}
		}
	}
}
