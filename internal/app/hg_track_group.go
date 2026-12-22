package app

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

var (
	iconTrackList      = strokeIcon(`<path d="M8 6h13"/><path d="M8 12h13"/><path d="M8 18h13"/><path d="M3 6h.01"/><path d="M3 12h.01"/><path d="M3 18h.01"/>`)
	iconTrackWaterfall = strokeIcon(`<rect x="3" y="3" width="7.5" height="10" rx="1.5"/><rect x="13.5" y="3" width="7.5" height="6" rx="1.5"/><rect x="13.5" y="12" width="7.5" height="9" rx="1.5"/><rect x="3" y="16" width="7.5" height="5" rx="1.5"/>`)

	hgBracketSeasonRe   = regexp.MustCompile(`[\(（\[【]\s*(?:第\s*([0-9一二三四五六七八九十百零两]+)\s*([季部期辑])|(?i:season)\s*([0-9]{1,3})|(?i:s)([0-9]{1,2}))\s*[\)）\]】]`)
	hgTailCNSeasonRe    = regexp.MustCompile(`[\s·:：\-—_/]*第\s*([0-9一二三四五六七八九十百零两]+)\s*([季部期辑])\s*$`)
	hgTailENSeasonRe    = regexp.MustCompile(`(?i)[\s·:：\-—_/]+season\s*([0-9]{1,3})\s*$`)
	hgTailSSeasonRe     = regexp.MustCompile(`(?i)(?:[\s·:：\-—_/]+|([^\x00-\x7F]))s([0-9]{1,2})\s*$`)
	hgBareTrailingNumRe = regexp.MustCompile(`[\s·:：\-—_/]*([0-9]+)\s*$`)
	hgLabelCNSeasonRe   = regexp.MustCompile(`^\s*第\s*([0-9一二三四五六七八九十百零两]+)\s*([季部期辑])\s*$`)
	hgLabelENSeasonRe   = regexp.MustCompile(`(?i)^\s*(?:season\s*|s)([0-9]{1,3})\s*$`)
)

// hgSeasonMember is one entry inside a single- or multi-season series group.
type hgSeasonMember[T any] struct {
	Item        T
	SeasonNum   int
	SeasonLabel string
	IsPrimary   bool
}

// hgSeasonGroup folds multiple seasons of one drama into a single track card
// while keeping single-season dramas unchanged. All is every season of the
// drama, Members the ones a pill lists and Primary the one its card speaks
// for: under 未看完 only the seasons left to watch (#1107, #1142).
type hgSeasonGroup[T any] struct {
	Key       string
	BaseTitle string
	Primary   hgSeasonMember[T]
	Members   []hgSeasonMember[T]
	All       []hgSeasonMember[T]
}

func (g hgSeasonGroup[T]) MultiSeason() bool {
	return len(g.All) > 1
}

func hgSingleGroup[T any](m hgSeasonMember[T]) hgSeasonGroup[T] {
	ms := []hgSeasonMember[T]{m}
	return hgSeasonGroup[T]{Primary: m, Members: ms, All: ms}
}

type hgSeasonUnit uint8

const (
	hgUnitSeason hgSeasonUnit = iota
	hgUnitPart
	hgUnitIssue
	hgUnitVolume
)

func hgParseSeasonUnit(raw string) hgSeasonUnit {
	for _, r := range raw {
		switch r {
		case '部':
			return hgUnitPart
		case '期':
			return hgUnitIssue
		case '辑':
			return hgUnitVolume
		}
	}
	return hgUnitSeason
}

type hgParsedSeason struct {
	albumID      string
	displayBase  string
	normBase     string
	seasonNum    int
	seasonUnit   hgSeasonUnit
	seasonLabel  string
	explicit     bool
	bareBase     string
	bareNormBase string
	bareNum      int
}

// hgParseChineseOrArabicInt parses positive Arabic or Chinese season numerals
// such as "2", "02", "二", "两", "十", "十一", "二十三", "一百零二".
func hgParseChineseOrArabicInt(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if n, err := strconv.Atoi(raw); err == nil {
		if n > 0 {
			return n
		}
		return 0
	}
	digits := map[rune]int{
		'零': 0, '〇': 0,
		'一': 1, '二': 2, '两': 2, '三': 3, '四': 4,
		'五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
	}
	total, cur := 0, 0
	for _, r := range raw {
		switch r {
		case '十':
			if cur == 0 {
				cur = 1
			}
			total += cur * 10
			cur = 0
		case '百':
			if cur == 0 {
				cur = 1
			}
			total += cur * 100
			cur = 0
		default:
			d, ok := digits[r]
			if !ok {
				return 0
			}
			cur = d
		}
	}
	total += cur
	if total <= 0 {
		return 0
	}
	return total
}

func hgCleanDisplayBase(raw string) string {
	s := strings.TrimSpace(raw)
	for {
		prev := s
		s = strings.TrimSpace(s)
		s = strings.Trim(s, "《》\"'“”‘’")
		s = strings.TrimRight(s, "·:：-—_/ ")
		s = strings.TrimLeft(s, "·:：-—_/ ")
		if s == prev {
			break
		}
	}
	return s
}

func hgNormSeasonBase(displayBase string) string {
	var b strings.Builder
	for _, r := range displayBase {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func hgFormatSeasonLabel(num int, unit hgSeasonUnit) string {
	if num <= 0 {
		return ""
	}
	switch unit {
	case hgUnitPart:
		return fmt.Sprintf("第%d部", num)
	case hgUnitIssue:
		return fmt.Sprintf("第%d期", num)
	case hgUnitVolume:
		return fmt.Sprintf("第%d辑", num)
	default:
		return fmt.Sprintf("第%d季", num)
	}
}

func hgParseSeasonLabel(label string) (num int, unit hgSeasonUnit) {
	label = strings.TrimSpace(label)
	if label == "" {
		return 0, hgUnitSeason
	}
	if m := hgLabelCNSeasonRe.FindStringSubmatch(label); len(m) == 3 {
		return hgParseChineseOrArabicInt(m[1]), hgParseSeasonUnit(m[2])
	}
	if m := hgLabelENSeasonRe.FindStringSubmatch(label); len(m) == 2 {
		return hgParseChineseOrArabicInt(m[1]), hgUnitSeason
	}
	return 0, hgUnitSeason
}

func hgExtractExplicitTitleSeason(rawTitle string) (base string, num int, unit hgSeasonUnit, ok bool) {
	s := strings.TrimSpace(rawTitle)
	if s == "" {
		return "", 0, hgUnitSeason, false
	}
	// Strip outer quotes when they wrap the whole title so trailing markers are
	// visible, e.g. "《鬼域新序第二季》" -> "鬼域新序第二季".
	unquoted := strings.Trim(s, "《》\"'“”‘’")
	// 1. Bracketed / parenthetical season marker, e.g. "鬼域新序（第二季）" or "鬼域新序[S2]".
	if all := hgBracketSeasonRe.FindAllStringSubmatchIndex(unquoted, -1); len(all) > 0 {
		loc := all[len(all)-1]
		var n int
		u := hgUnitSeason
		switch {
		case loc[2] >= 0:
			n = hgParseChineseOrArabicInt(unquoted[loc[2]:loc[3]])
			if loc[4] >= 0 {
				u = hgParseSeasonUnit(unquoted[loc[4]:loc[5]])
			}
		case loc[6] >= 0:
			n = hgParseChineseOrArabicInt(unquoted[loc[6]:loc[7]])
		case loc[8] >= 0:
			n = hgParseChineseOrArabicInt(unquoted[loc[8]:loc[9]])
		}
		if n > 0 {
			stripped := strings.TrimSpace(unquoted[:loc[0]] + " " + unquoted[loc[1]:])
			if clean := hgCleanDisplayBase(stripped); clean != "" {
				return clean, n, u, true
			}
		}
	}
	// 2. Trailing Chinese season marker, e.g. "鬼域新序第二季" or "《鬼域新序》第10季".
	if loc := hgTailCNSeasonRe.FindStringSubmatchIndex(unquoted); loc != nil && loc[0] > 0 {
		n := hgParseChineseOrArabicInt(unquoted[loc[2]:loc[3]])
		u := hgParseSeasonUnit(unquoted[loc[4]:loc[5]])
		if n > 0 {
			if clean := hgCleanDisplayBase(unquoted[:loc[0]]); clean != "" {
				return clean, n, u, true
			}
		}
	}
	// 3. Trailing "Season N".
	if loc := hgTailENSeasonRe.FindStringSubmatchIndex(unquoted); loc != nil && loc[0] > 0 {
		n := hgParseChineseOrArabicInt(unquoted[loc[2]:loc[3]])
		if n > 0 {
			if clean := hgCleanDisplayBase(unquoted[:loc[0]]); clean != "" {
				return clean, n, hgUnitSeason, true
			}
		}
	}
	// 4. Trailing "S2" / "S02" after separator or non-ASCII character.
	if loc := hgTailSSeasonRe.FindStringSubmatchIndex(unquoted); loc != nil {
		cut := loc[0]
		if loc[2] >= 0 && loc[3] > loc[2] {
			cut = loc[3]
		}
		if cut > 0 {
			n := hgParseChineseOrArabicInt(unquoted[loc[4]:loc[5]])
			if n > 0 {
				if clean := hgCleanDisplayBase(unquoted[:cut]); clean != "" {
					return clean, n, hgUnitSeason, true
				}
			}
		}
	}
	return hgCleanDisplayBase(s), 0, hgUnitSeason, false
}

// hgAlbumKey is the album a season belongs to, "" for none: Hongguo gives
// "0" for none, as internal/hg reads it (#978), which folded every drama of
// it into one card, and kept a season of it from its drama's.
func hgAlbumKey(id string) string {
	if id = strings.TrimSpace(id); id == "0" {
		return ""
	}
	return id
}

func hgParseSeasonInfo(title, seasonLabel, albumID string) hgParsedSeason {
	p := hgParsedSeason{
		albumID: hgAlbumKey(albumID),
	}
	base, num, unit, explicitTitle := hgExtractExplicitTitleSeason(title)
	p.displayBase = base
	p.normBase = hgNormSeasonBase(base)
	if explicitTitle {
		p.explicit = true
		p.seasonNum = num
		p.seasonUnit = unit
		p.seasonLabel = hgFormatSeasonLabel(num, unit)
	}

	label := strings.TrimSpace(seasonLabel)
	if label != "" {
		p.explicit = true
		lNum, lUnit := hgParseSeasonLabel(label)
		if p.seasonNum == 0 && lNum > 0 {
			p.seasonNum = lNum
			p.seasonUnit = lUnit
		}
		if lNum > 0 {
			p.seasonLabel = hgFormatSeasonLabel(lNum, lUnit)
		} else {
			p.seasonLabel = label
		}
	}

	// A reservation can have both a numbered title and a separate season label.
	if explicitTitle {
		return p
	}
	loc := hgBareTrailingNumRe.FindStringSubmatchIndex(p.displayBase)
	if loc == nil || loc[0] == 0 || loc[3]-loc[2] > 2 {
		return p
	}
	n := hgParseChineseOrArabicInt(p.displayBase[loc[2]:loc[3]])
	bare := hgCleanDisplayBase(p.displayBase[:loc[0]])
	if bn := hgNormSeasonBase(bare); bn != "" && n > 0 {
		if p.explicit && p.seasonNum == n {
			p.displayBase, p.normBase = bare, bn
		} else if !p.explicit {
			p.bareBase, p.bareNormBase, p.bareNum = bare, bn, n
		}
	}
	return p
}

// hgGroupBySeason folds multi-season entries into one group positioned at the
// group's first (highest-priority) entry in items.
//
// Numbered titles alone can be ordinary serial numbers. Without a season
// marker, require the unnumbered original and a consecutive pair (#682).
func hgGroupBySeason[T any](items []T, meta func(T) (id, title, seasonLabel, albumID string)) []hgSeasonGroup[T] {
	n := len(items)
	if n == 0 {
		return nil
	}
	ids := make([]string, n)
	parsed := make([]hgParsedSeason, n)
	explicitBases := map[string]bool{}
	type suffix struct {
		base string
		num  int
	}
	titles := map[suffix]bool{}
	titleOwner := map[string]int{}
	for i, it := range items {
		id, title, seasonLabel, albumID := meta(it)
		ids[i] = id
		p := hgParseSeasonInfo(title, seasonLabel, albumID)
		parsed[i] = p
		switch {
		case p.explicit:
			explicitBases[p.normBase] = true
		case p.bareNum > 1:
			titles[suffix{p.bareNormBase, p.bareNum}] = true
		case strings.TrimRight(p.normBase, "0123456789") == p.normBase:
			titleOwner[p.normBase] = i
		}
	}

	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra == rb || (parsed[ra].albumID != "" && parsed[rb].albumID != "" && parsed[ra].albumID != parsed[rb].albumID) {
			return
		}
		if ra > rb {
			ra, rb = rb, ra
		}
		parent[rb] = ra
		if parsed[ra].albumID == "" {
			parsed[ra].albumID = parsed[rb].albumID
		}
	}

	albumOwner := map[string]int{}
	for i := range n {
		p := &parsed[i]
		if p.albumID != "" {
			if prev, ok := albumOwner[p.albumID]; ok {
				union(prev, i)
			} else {
				albumOwner[p.albumID] = i
			}
		}
		titleKey := p.normBase
		if !explicitBases[titleKey] {
			base, num := p.bareNormBase, p.bareNum
			original, found := titleOwner[base]
			sameAlbum := found && p.albumID != "" && parsed[original].albumID == p.albumID
			sequence := num > 1 && found && (num == 2 || titles[suffix{base, num - 1}] || titles[suffix{base, num + 1}])
			if base == "" || !(explicitBases[base] || sameAlbum || sequence) {
				continue
			}
			titleKey = base
			p.displayBase, p.normBase, p.seasonNum = p.bareBase, base, num
		}
		if titleKey != "" {
			if prev, ok := titleOwner[titleKey]; ok {
				union(prev, i)
			} else {
				titleOwner[titleKey] = i
			}
		}
	}

	compIdx := map[int]int{}
	var components [][]int
	for i := range n {
		root := find(i)
		ci, ok := compIdx[root]
		if !ok {
			ci = len(components)
			compIdx[root] = ci
			components = append(components, nil)
		}
		components[ci] = append(components[ci], i)
	}

	out := make([]hgSeasonGroup[T], 0, len(components))
	for _, idxs := range components {
		primaryOrig := idxs[0]
		if len(idxs) == 1 {
			p := parsed[primaryOrig]
			m := hgSeasonMember[T]{
				Item:        items[primaryOrig],
				SeasonNum:   p.seasonNum,
				SeasonLabel: p.seasonLabel,
				IsPrimary:   true,
			}
			key := ids[primaryOrig]
			if key == "" {
				key = fmt.Sprintf("item:%d", primaryOrig)
			}
			g := hgSingleGroup(m)
			g.Key, g.BaseTitle = key, hgFirstNonEmpty(p.displayBase, "未命名剧集")
			out = append(out, g)
			continue
		}

		groupUnit := hgUnitSeason
		hasSeason1 := false
		albumKey := ""
		normKey := ""
		baseTitle := ""
		for _, i := range idxs {
			p := parsed[i]
			if p.seasonUnit != hgUnitSeason && groupUnit == hgUnitSeason {
				groupUnit = p.seasonUnit
			}
			if p.seasonNum == 1 {
				hasSeason1 = true
			}
			if albumKey == "" && p.albumID != "" {
				albumKey = p.albumID
			}
			if normKey == "" && p.normBase != "" {
				normKey = p.normBase
			}
			if p.displayBase != "" && (baseTitle == "" || (p.explicit && len(p.displayBase) < len(baseTitle))) {
				baseTitle = p.displayBase
			}
		}

		members := make([]hgSeasonMember[T], 0, len(idxs))
		implicitAssigned := false
		for _, i := range idxs {
			p := parsed[i]
			num := p.seasonNum
			label := p.seasonLabel
			if num == 0 && !hasSeason1 && !implicitAssigned {
				num = 1
				implicitAssigned = true
			}
			if label == "" && num > 0 {
				label = hgFormatSeasonLabel(num, groupUnit)
			}
			members = append(members, hgSeasonMember[T]{
				Item:        items[i],
				SeasonNum:   num,
				SeasonLabel: label,
				IsPrimary:   i == primaryOrig,
			})
		}

		slices.SortStableFunc(members, func(a, b hgSeasonMember[T]) int {
			an, bn := a.SeasonNum, b.SeasonNum
			switch {
			case an > 0 && bn > 0:
				return cmp.Compare(an, bn)
			case an > 0:
				return -1
			case bn > 0:
				return 1
			default:
				return 0
			}
		})

		primary := members[0]
		for _, m := range members {
			if m.IsPrimary {
				primary = m
				break
			}
		}

		var key string
		switch {
		case albumKey != "":
			key = "album:" + albumKey
		case normKey != "":
			key = "title:" + normKey
		default:
			key = "id:" + ids[primaryOrig]
		}

		out = append(out, hgSeasonGroup[T]{
			Key:       key,
			BaseTitle: hgFirstNonEmpty(baseTitle, "未命名剧集"),
			Primary:   primary,
			Members:   members,
			All:       members,
		})
	}
	return out
}

func hgGroupTrackEntries(entries []hgTrackEntry) []hgSeasonGroup[hgTrackEntry] {
	return hgGroupBySeason(entries, func(e hgTrackEntry) (id, title, seasonLabel, albumID string) {
		return e.SeriesID, e.Title, "", e.AlbumID
	})
}

func hgGroupReservations(items []hgReservation) []hgSeasonGroup[hgReservation] {
	return hgGroupBySeason(items, func(r hgReservation) (id, title, seasonLabel, albumID string) {
		return r.Series.ID, r.Series.Title, r.SeasonLabel, r.Series.AlbumID
	})
}

// hgTrackWaterfallValue returns the persisted track layout choice (false = list,
// true = waterfall).
func (a *app) hgTrackWaterfallValue() bool {
	return a.settingsSave.hgTrackWaterfall
}

// setHGTrackWaterfall updates and persists the track layout choice and syncs
// h.trackWaterfall so showsGrid() reflects it immediately.
func (a *app) setHGTrackWaterfall(on bool) {
	if a.settingsSave.hgTrackWaterfall == on {
		if a.hg != nil {
			a.hg.trackWaterfall = on
		}
		return
	}
	a.settingsSave.hgTrackWaterfall = on
	if a.hg != nil {
		a.hg.trackWaterfall = on
	}
	a.saveSettings()
}

func (h *hgApp) isTrackGroupExpanded(tab int, groupKey string) bool {
	if h == nil || h.trackExpanded == nil {
		return false
	}
	return h.trackExpanded[fmt.Sprintf("%d:%s", tab, groupKey)]
}

func (h *hgApp) toggleTrackGroupExpanded(tab int, groupKey string) {
	if h == nil {
		return
	}
	if h.trackExpanded == nil {
		h.trackExpanded = map[string]bool{}
	}
	k := fmt.Sprintf("%d:%s", tab, groupKey)
	if h.trackExpanded[k] {
		delete(h.trackExpanded, k)
	} else {
		h.trackExpanded[k] = true
	}
}

// hgTrackLayoutToggle renders the 列表 / 瀑布流 segmented toggle shared by
// 我的追剧, 最近观看, and 我的预约.
func (a *app) hgTrackLayoutToggle(c *ui.Context, h *hgApp) {
	waterfall := a.hgTrackWaterfallValue()
	ui.Row(c.Key("hg-track-layout-toggle")).Height(28).Padding(2).Gap(2).Radius(14).
		AlignItems(ui.Center).Background(pal.well).Border(1, pal.hairline).Children(func() {
		opt := func(key, text, a11y string, icon *ui.SVG, active bool) bool {
			b := ui.ButtonBase(c.Key(key)).Row().Height(24).PaddingX(9).Gap(5).Radius(12).
				AlignItems(ui.Center).Justify(ui.Center).FocusRing(false).Label(tl(a11y))
			bg, tc := ui.Transparent, pal.muted
			switch {
			case active:
				bg, tc = pal.accent.Alpha(0.16), pal.accent
			case b.Hovered():
				bg, tc = pal.tabHoverBg, pal.text
			}
			b.Background(bg).Children(func() {
				ui.Icon(c, icon).Size(13, 13).TextColor(tc)
				ui.Text(c, tl(text)).FontSize(12).FontWeight(onOff(active, 600, 500)).TextColor(tc).SingleLine()
			})
			return b.Clicked()
		}
		if opt("hg-track-layout-list", "列表", "列表视图", iconTrackList, !waterfall) {
			a.setHGTrackWaterfall(false)
			h.trackList = ui.ListState{}
			h.resList = ui.ListState{}
		}
		if opt("hg-track-layout-waterfall", "瀑布流", "瀑布流视图", iconTrackWaterfall, waterfall) {
			a.setHGTrackWaterfall(true)
			h.trackWaterfallList = ui.ListState{}
			h.resWaterfallList = ui.ListState{}
		}
	})
}

// hgTrackStatus is where a drama, all its released seasons, stands in 我的追剧
// and 最近观看, its card and its list row alike (#978).
type hgTrackStatus uint8

const (
	hgTrackNew      hgTrackStatus = iota // 查看剧集: nothing watched yet
	hgTrackWatching                      // 继续观看: started, not through
	hgTrackDone                          // 已看完: every released season watched, no new one reserved
	hgTrackFollowed                      // 已追剧: every released season watched, a new one reserved to come
)

func (s hgTrackStatus) label() string {
	return [...]string{"查看剧集", "继续观看", "已看完", "已追剧"}[s]
}

// hgTrackGroupStatus is g's status, upcoming the reservations still to
// come. Watched is hgGroupDone, as 已看完 files it and the seasons' tags say:
// a season at its last episode is watched though it stopped part way into
// it or plays it again (#346, #1216, #1237). A later season under way not
// followed is still 继续观看 (#937).
func hgTrackGroupStatus(g hgSeasonGroup[hgTrackEntry], upcoming []hgParsedSeason) hgTrackStatus {
	started, partWay := false, false
	for _, m := range g.All {
		started = started || m.Item.EpisodeIndex > 0
		partWay = partWay || hgPartWay(m.Item.next)
	}
	switch {
	case !partWay && hgGroupDone(g) && hgNewSeasonReserved(g, upcoming):
		return hgTrackFollowed
	case !partWay && hgGroupDone(g):
		return hgTrackDone
	case started:
		return hgTrackWatching
	}
	return hgTrackNew
}

// hgGroupDone tells that every season of g's drama is watched to its last
// episode, as 已看完 files a series (#343, #346). A season counts by its own
// record: a later one watched but not followed is where 继续观看 goes, not a
// season of 我的追剧 left to watch (#1146).
func hgGroupDone(g hgSeasonGroup[hgTrackEntry]) bool {
	for _, m := range g.All {
		if !hgSeriesDone(m.Item.WatchEntry) {
			return false
		}
	}
	return true
}

// hgUnfinishedView is g as 未看完 lists it: only the seasons left to watch,
// its card speaking for the one it showed if that is left, else the one
// last watched of them (#1107, #1142).
func hgUnfinishedView(g hgSeasonGroup[hgTrackEntry]) hgSeasonGroup[hgTrackEntry] {
	var left []hgSeasonMember[hgTrackEntry]
	for _, m := range g.All {
		if !hgSeriesDone(m.Item.WatchEntry) {
			left = append(left, m)
		}
	}
	if len(left) == len(g.All) {
		return g
	}
	pick := 0
	for i, m := range left {
		if m.IsPrimary {
			pick = i
			break
		}
		if m.Item.UpdatedAt.After(left[pick].Item.UpdatedAt) {
			pick = i
		}
	}
	for i := range left {
		left[i].IsPrimary = i == pick
	}
	g.Primary, g.Members = left[pick], left
	return g
}

// hgFinishedView is g as 已看完 lists it: only the seasons watched through to
// their last episode, its card speaking for the one it showed if that is done,
// else the one last watched of them (#1315). Returns ok=false when no season
// in g is finished yet.
func hgFinishedView(g hgSeasonGroup[hgTrackEntry]) (hgSeasonGroup[hgTrackEntry], bool) {
	var done []hgSeasonMember[hgTrackEntry]
	for _, m := range g.All {
		if hgSeriesDone(m.Item.WatchEntry) {
			done = append(done, m)
		}
	}
	if len(done) == 0 {
		return hgSeasonGroup[hgTrackEntry]{}, false
	}
	if len(done) == len(g.All) {
		return g, true
	}
	pick := 0
	for i, m := range done {
		if m.IsPrimary {
			pick = i
			break
		}
		if m.Item.UpdatedAt.After(done[pick].Item.UpdatedAt) {
			pick = i
		}
	}
	for i := range done {
		done[i].IsPrimary = i == pick
	}
	g.Primary, g.Members = done[pick], done
	return g, true
}

// hgPartWay tells that e stopped where there is more to watch: before its
// last episode, or part way into that one.
func hgPartWay(e hg.WatchEntry) bool {
	if e.EpisodeIndex <= 0 {
		return false
	}
	return !hgSeriesDone(e) || e.Position > 0 && !e.Finished && !hg.PlayedThrough(e.Position, e.Duration)
}

// hgSeasonStatus is one season's status in an expanded group.
func hgSeasonStatus(e hgTrackEntry) hgTrackStatus {
	e.next = hg.WatchEntry{}
	return hgTrackGroupStatus(hgSingleGroup(hgSeasonMember[hgTrackEntry]{Item: e, IsPrimary: true}), nil)
}

// hgNewSeasonReserved tells whether a reservation still to come is a season
// of g's drama, by its album or its title.
func hgNewSeasonReserved(g hgSeasonGroup[hgTrackEntry], upcoming []hgParsedSeason) bool {
	base := hgNormSeasonBase(g.BaseTitle)
	for _, r := range upcoming {
		if base != "" && (r.normBase == base || r.bareNum > 1 && r.bareNormBase == base) {
			return true
		}
		for _, m := range g.All {
			if r.albumID != "" && r.albumID == hgAlbumKey(m.Item.AlbumID) {
				return true
			}
		}
	}
	return false
}

// hgUpcomingSeasons parses the reservations not yet out for
// hgNewSeasonReserved.
func hgUpcomingSeasons(items []hgReservation) []hgParsedSeason {
	var out []hgParsedSeason
	for _, r := range items {
		if !r.Online {
			out = append(out, hgParseSeasonInfo(r.Series.Title, r.SeasonLabel, r.Series.AlbumID))
		}
	}
	return out
}

// hgTrackGroupCompletedForOrder reports whether g belongs in the completed
// trailing section of 我的追剧 → 全部 (#1251): every followed season is watched
// through (hgGroupDone), no season has an unread update badge, and no later
// unfollowed season is partway through playback.
func hgTrackGroupCompletedForOrder(g hgSeasonGroup[hgTrackEntry]) bool {
	if !hgGroupDone(g) {
		return false
	}
	for _, m := range g.All {
		if m.Item.update != "" || hgPartWay(m.Item.next) {
			return false
		}
	}
	return true
}

// hgOrderTrackUnwatchedFirst orders 我的追剧 → 全部 so unwatched, in-progress,
// and newly-updated dramas always appear ahead of completed ones while
// preserving each bucket's relative order (#1251).
func hgOrderTrackUnwatchedFirst(groups []hgSeasonGroup[hgTrackEntry]) []hgSeasonGroup[hgTrackEntry] {
	if len(groups) < 2 {
		return groups
	}
	out := make([]hgSeasonGroup[hgTrackEntry], 0, len(groups))
	var done []hgSeasonGroup[hgTrackEntry]
	for _, g := range groups {
		if hgTrackGroupCompletedForOrder(g) {
			done = append(done, g)
		} else {
			out = append(out, g)
		}
	}
	return append(out, done...)
}

// hgSplitTrack folds entries into dramas, then files each drama's unfinished
// seasons under 未看完 (hgUnfinishedView) and its finished seasons under 已看完
// (hgFinishedView), and updated ones under 有更新 (#978, #1107, #1315). Keeping
// finished seasons in 已看完 even when another season of the same drama (such
// as an unfollowed later season in 最近观看 or an unstarted followed season in
// 我的追剧) is unfinished preserves len(未看完)+len(已看完) == len(全部) and keeps
// watched counts consistent between 我的追剧 and 最近观看.
func hgSplitTrack(entries []hgTrackEntry) (split [4][]hgTrackEntry, groups [4][]hgSeasonGroup[hgTrackEntry]) {
	all := hgGroupTrackEntries(entries)
	split[0], groups[0] = entries, all
	for _, g := range all {
		if hgGroupDone(g) {
			groups[2] = append(groups[2], g)
			for _, m := range g.Members {
				split[2] = append(split[2], m.Item)
			}
		} else {
			unfin := hgUnfinishedView(g)
			groups[1] = append(groups[1], unfin)
			for _, m := range unfin.Members {
				split[1] = append(split[1], m.Item)
			}
			if done, ok := hgFinishedView(g); ok {
				groups[2] = append(groups[2], done)
				for _, m := range done.Members {
					split[2] = append(split[2], m.Item)
				}
			}
		}
		updated := false
		for _, m := range g.Members {
			if m.Item.update != "" {
				split[hgTrackUpdated] = append(split[hgTrackUpdated], m.Item)
				updated = true
			}
		}
		if updated {
			groups[hgTrackUpdated] = append(groups[hgTrackUpdated], g)
		}
	}
	return split, groups
}

// hgTrackResume is the season 继续观看 plays: a later season under way not
// followed (#937), the one under way, the first left to watch otherwise.
// Checks Members first, then falls back to All so a partially-watched drama
// card shown under 已看完 still resumes the unfinished season (#1315).
func hgTrackResume(g hgSeasonGroup[hgTrackEntry]) hgTrackEntry {
	for _, m := range g.Members {
		if hgPartWay(m.Item.next) {
			return m.Item.resumeEntry()
		}
	}
	for _, m := range g.All {
		if hgPartWay(m.Item.next) {
			return m.Item.resumeEntry()
		}
	}
	if hgPartWay(g.Primary.Item.WatchEntry) {
		return g.Primary.Item
	}
	for _, m := range g.Members {
		if hgPartWay(m.Item.WatchEntry) {
			return m.Item
		}
	}
	for _, m := range g.All {
		if hgPartWay(m.Item.WatchEntry) {
			return m.Item
		}
	}
	for _, m := range g.Members {
		if !hgSeriesDone(m.Item.WatchEntry) {
			return m.Item
		}
	}
	for _, m := range g.All {
		if !hgSeriesDone(m.Item.WatchEntry) {
			return m.Item
		}
	}
	return g.Primary.Item
}

// hgTrackOpen does what a status button offers: 继续观看 plays the season
// under way, the others open the drama's page.
func (a *app) hgTrackOpen(st hgTrackStatus, g hgSeasonGroup[hgTrackEntry]) {
	if st == hgTrackWatching {
		a.hgOpenPlayer(hgTrackResume(g).series(), nil, 0)
		return
	}
	a.hgOpenDetail(g.Primary.Item.series())
}

// trackStatus is g's status as the track page shows it.
func (h *hgApp) trackStatus(g hgSeasonGroup[hgTrackEntry]) hgTrackStatus {
	return hgTrackGroupStatus(g, h.trackCache.upcoming)
}

func hgTrackProgressText(tab int, e hgTrackEntry) string {
	if hgSeriesDone(e.WatchEntry) {
		return "已看完"
	}
	if e.EpisodeIndex > 0 {
		pill := fmt.Sprintf("看到第 %d 集", e.EpisodeIndex)
		if e.Position > 0 {
			pill += " · " + clock(e.Position)
		}
		return pill
	}
	if tab == 0 && e.FanqieOnly() {
		return "番茄收藏"
	}
	return onOff(tab == 0, "未开始观看", "看过") // 已追剧 is a status of its own (#978)
}

func hgGroupSourceBadge(g hgSeasonGroup[hgTrackEntry], showHongguo bool) (string, ui.Color) {
	var agg hgTrackEntry
	for _, m := range g.Members {
		if m.Item.InHongguo() {
			agg.InLocal = true
		}
		if m.Item.InFanqie {
			agg.InFanqie = true
		}
	}
	return hgFavSourceBadge(agg, showHongguo)
}

// hgDramaTotals is the size of g's drama: its seasons here, or Hongguo's
// season list as the update check last read it once that has more, or as
// many with more episodes, as when a new season is out (#1167).
func hgDramaTotals(g hgSeasonGroup[hgTrackEntry]) hgDramaSize {
	d := hgDramaSize{Seasons: len(g.All)}
	known := true
	for _, m := range g.All {
		d.Episodes += m.Item.EpisodeCount
		known = known && m.Item.EpisodeCount > 0
	}
	if !known {
		d.Episodes = 0
	}
	for _, m := range g.All {
		if s := m.Item.drama; s.Seasons > d.Seasons || s.Seasons == d.Seasons && s.Episodes > d.Episodes {
			d = s
		}
	}
	return d
}

// hgDramaText is the size of g's drama as its card says it: 共 N 季, and the
// episodes of all of them once each season's count is known (#1167).
func hgDramaText(g hgSeasonGroup[hgTrackEntry], short bool) string {
	d := hgDramaTotals(g)
	if short || d.Episodes == 0 {
		return fmt.Sprintf("共 %d 季", d.Seasons)
	}
	return fmt.Sprintf("共 %d 季 · 合计 %d 集", d.Seasons, d.Episodes)
}

func hgResGroupSummary(g hgSeasonGroup[hgReservation]) (online, upcoming int, unread bool) {
	for _, m := range g.Members {
		if m.Item.Online {
			online++
		} else {
			upcoming++
		}
		if m.Item.Unread {
			unread = true
		}
	}
	return online, upcoming, unread
}

// hgCompactActionBtn renders a compact button that fits cleanly inside
// waterfall cards and expanded season sub-rows.
func hgCompactActionBtn(c *ui.Context, key, label string, primary bool) bool {
	return hgCompactActionBtnLabeled(c, key, label, "", primary)
}

func hgCompactActionBtnLabeled(c *ui.Context, key, label, seasonBadge string, primary bool) bool {
	b := ui.ButtonBase(c.Key(key)).Row().Height(26).PaddingX(9).Radius(7).
		AlignItems(ui.Center).Justify(ui.Center).FocusRing(false)
	if seasonBadge != "" {
		b.Label(fmt.Sprintf("%s %s", tl(seasonBadge), tl(label)))
	} else {
		b.Label(tl(label))
	}
	bg, bd, tc := pal.well, pal.hairline, pal.text
	switch {
	case primary:
		bg, bd, tc = pal.accent.Alpha(0.14), pal.accent.Alpha(0.42), pal.accent
		if b.Hovered() {
			bg = pal.accent.Alpha(0.22)
		}
	case b.Hovered():
		bg, tc = pal.tabHoverBg, pal.strong
	}
	b.Background(bg).Border(1, bd).Children(func() {
		ui.Text(c, tl(label)).FontSize(11.5).FontWeight(onOff(primary, 600, 500)).TextColor(tc).SingleLine()
	})
	return b.Clicked()
}

func hgExpandSeasonBtn(c *ui.Context, key string, count int, expanded bool) bool {
	label := fmt.Sprintf("展开 %d 季", count)
	icon := iconChevronDown
	if expanded {
		label = "收起"
		icon = iconChevronUp
	}
	b := ui.ButtonBase(c.Key(key)).Row().Height(28).PaddingX(10).Gap(4).Radius(8).
		AlignItems(ui.Center).Justify(ui.Center).FocusRing(false).Label(tl(label))
	bg, bd, tc := pal.well, pal.hairline, pal.muted
	switch {
	case expanded:
		bg, bd, tc = pal.accent.Alpha(0.12), pal.accent.Alpha(0.36), pal.accent
	case b.Hovered():
		bg, tc = pal.tabHoverBg, pal.text
	}
	b.Background(bg).Border(1, bd).Children(func() {
		ui.Text(c, tl(label)).FontSize(12).FontWeight(600).TextColor(tc).SingleLine()
		ui.Icon(c, icon).Size(12, 12).TextColor(tc)
	})
	return b.Clicked()
}

// hgTrackGroupListCard renders a multi-season group card in 列表视图 for
// 我的追剧 or 最近观看, with an inline expandable season list.
func (a *app) hgTrackGroupListCard(c *ui.Context, h *hgApp, tab int, g hgSeasonGroup[hgTrackEntry], showSource bool) {
	au := &h.auth
	primary := g.Primary.Item
	ps := primary.series()
	expanded := h.isTrackGroupExpanded(tab, g.Key)
	onlyHere := au.signedIn && primary.InLocal && !primary.InCloud

	ui.Box(c).Padding(5, 24+barGutter, 5, 24).Children(func() {
		ui.Column(c.Key(fmt.Sprintf("track-grp:%d:%s", tab, g.Key))).FillWidth().Radius(12).
			Background(pal.raised).Border(1, pal.hairline).Children(func() {
			ui.Row(c).FillWidth().Padding(12, 14).Gap(14).AlignItems(ui.Center).Children(func() {
				openBtn := ui.ButtonBase(c.Key("track-grp-open:" + g.Key)).Row().Grow(1).Shrink(1).MinWidth(0).Gap(14).
					AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(g.BaseTitle))
				a.coverMenu(openBtn, h.img, ps.CoverURL, platformHongguo, ps.Title, ps.ID)
				openBtn.Children(func() {
					ui.Box(c).Size(56, 76).Radius(8).Clip().Background(pal.well).Children(func() {
						if bmp := h.img.getSized(ps.CoverURL, thumbEdge); bmp != nil {
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
						}
					})
					ui.Column(c).Gap(6).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, tl(g.BaseTitle)).FontSize(14.5).FontWeight(600).
								TextColor(onOff(openBtn.Hovered(), pal.strong, pal.text)).SingleLine().Shrink(1).MinWidth(0)
							hgTag(c, hgDramaText(g, false), pal.accent)
							hgUpdateBadge(c, primary)
						})
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							if tab == 0 {
								if badge, tone := hgGroupSourceBadge(g, showSource); badge != "" {
									hgTag(c, badge, tone)
								}
							}
							pill := hgTrackProgressText(tab, primary)
							if g.Primary.SeasonLabel != "" {
								pill = g.Primary.SeasonLabel + " · " + pill
							}
							hgTag(c, pill, pal.accent)
							if primary.EpisodeCount > 0 {
								ui.Text(c, tl(fmt.Sprintf("共%d集", primary.EpisodeCount))).FontSize(12).TextColor(pal.muted).SingleLine()
							}
							if onlyHere {
								hgTag(c, "仅本机", pal.muted)
							}
						})
						if when := ago(primary.UpdatedAt, time.Now()); when != "" {
							ui.Text(c, tl(when)).FontSize(11.5).TextColor(pal.faint).SingleLine()
						}
					})
				})
				if openBtn.Clicked() {
					a.hgOpenTrackCard(tab, primary)
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if st := h.trackStatus(g); ui.Button(c.Key("track-grp-watch:"+ps.ID), tl(st.label())).Clicked() {
						a.hgTrackOpen(st, g)
					}
					if hgExpandSeasonBtn(c, fmt.Sprintf("track-grp-exp:%d:%s", tab, g.Key), len(g.Members), expanded) {
						h.toggleTrackGroupExpanded(tab, g.Key)
					}
				})
			})
			if expanded {
				ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
				ui.Column(c.Key(fmt.Sprintf("track-grp-body:%d:%s", tab, g.Key))).FillWidth().Padding(8, 14, 12, 14).Gap(6).Children(func() {
					for _, m := range g.Members {
						a.hgTrackSeasonSubRow(c, h, tab, m, showSource)
					}
				})
			}
		})
	})
}

func (a *app) hgTrackSeasonSubRow(c *ui.Context, h *hgApp, tab int, m hgSeasonMember[hgTrackEntry], showSource bool) {
	au := &h.auth
	e := m.Item
	s := e.series()
	onlyHere := au.signedIn && e.InLocal && !e.InCloud
	seasonBadge := hgFirstNonEmpty(m.SeasonLabel, "该季")
	rowBg := pal.well
	if m.IsPrimary {
		rowBg = pal.accent.Alpha(0.06)
	}
	ui.Row(c.Key(fmt.Sprintf("track-sub:%d:%s", tab, s.ID))).FillWidth().Padding(7, 10).Gap(10).Radius(8).
		AlignItems(ui.Center).Background(rowBg).Border(1, onOff(m.IsPrimary, pal.accent.Alpha(0.25), pal.hairline)).Children(func() {
		openBtn := ui.ButtonBase(c.Key("track-sub-open:" + s.ID)).Row().Grow(1).Shrink(1).MinWidth(0).Gap(10).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(hgFirstNonEmpty(s.Title, seasonBadge)))
		a.coverMenu(openBtn, h.img, s.CoverURL, platformHongguo, s.Title, s.ID)
		openBtn.Children(func() {
			ui.Box(c).Size(30, 40).Radius(5).Clip().Background(pal.bg).Children(func() {
				if bmp := h.img.getSized(s.CoverURL, thumbEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
				}
			})
			hgTag(c, seasonBadge, onOff(m.IsPrimary, pal.accent, pal.muted))
			ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(hgFirstNonEmpty(s.Title, seasonBadge))).FontSize(13).FontWeight(600).
					TextColor(onOff(openBtn.Hovered(), pal.strong, pal.text)).SingleLine()
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if tab == 0 {
						if badge, tone := hgFavSourceBadge(e, showSource); badge != "" {
							hgTag(c, badge, tone)
						}
					}
					hgUpdateBadge(c, e)
					hgTag(c, hgTrackProgressText(tab, e), pal.accent)
					if e.EpisodeCount > 0 {
						ui.Text(c, tl(fmt.Sprintf("共%d集", e.EpisodeCount))).FontSize(11.5).TextColor(pal.muted).SingleLine()
					}
					if onlyHere {
						hgTag(c, "仅本机", pal.muted)
					}
				})
			})
		})
		if openBtn.Clicked() {
			a.hgOpenDetail(s)
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if st := hgSeasonStatus(e); hgCompactActionBtnLabeled(c, "track-watch:"+s.ID, st.label(), seasonBadge, true) {
				a.hgTrackOpen(st, hgSingleGroup(m))
			}
			switch tab {
			case 0:
				if e.FanqieOnly() {
					if hgCompactActionBtnLabeled(c, "track-add-hg:"+s.ID, "加入红果追剧", seasonBadge, false) {
						a.hgSetFavorite(s, true)
					}
				} else {
					if onlyHere && hgCompactActionBtnLabeled(c, "track-sync:"+s.ID, "同步到账号", seasonBadge, false) {
						a.hgSyncFavorite(s, true)
					}
					if hgCompactActionBtnLabeled(c, "track-unfav:"+s.ID, "取消追剧", seasonBadge, false) {
						a.hgSetFavorite(s, false)
					}
				}
			default:
				if onlyHere && e.EpisodeIndex > 0 && hgCompactActionBtnLabeled(c, "track-sync-hist:"+s.ID, "同步到账号", seasonBadge, false) {
					a.hgSyncLocalHistory(e)
				}
				if hgCompactActionBtnLabeled(c, "track-del:"+s.ID, "删除记录", seasonBadge, false) {
					a.hgRemoveHistory(s.ID, e.InCloud)
				}
			}
		})
	})
}

// hgResGroupListCard renders a multi-season group card in 列表视图 for 我的预约.
func (a *app) hgResGroupListCard(c *ui.Context, h *hgApp, g hgSeasonGroup[hgReservation]) {
	primary := g.Primary.Item
	ps := primary.Series
	expanded := h.isTrackGroupExpanded(2, g.Key)
	onlineCnt, upcomingCnt, unread := hgResGroupSummary(g)

	ui.Box(c).Padding(5, 24+barGutter, 5, 24).Children(func() {
		ui.Column(c.Key("res-grp:"+g.Key)).FillWidth().Radius(12).
			Background(pal.raised).Border(1, pal.hairline).Children(func() {
			ui.Row(c).FillWidth().Padding(12, 14).Gap(14).AlignItems(ui.Center).Children(func() {
				openBtn := ui.ButtonBase(c.Key("res-grp-open:" + g.Key)).Row().Grow(1).Shrink(1).MinWidth(0).Gap(14).
					AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(g.BaseTitle)).Disabled(!primary.Playable)
				a.coverMenu(openBtn, h.img, ps.CoverURL, platformHongguo, ps.Title, ps.ID)
				openBtn.Children(func() {
					ui.Box(c).Size(56, 76).Radius(8).Clip().Background(pal.well).Children(func() {
						if bmp := h.img.getSized(ps.CoverURL, thumbEdge); bmp != nil {
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
						}
					})
					ui.Column(c).Gap(6).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, tl(g.BaseTitle)).FontSize(14.5).FontWeight(600).
								TextColor(onOff(primary.Playable && openBtn.Hovered(), pal.strong, pal.text)).SingleLine().Shrink(1).MinWidth(0)
							hgTag(c, fmt.Sprintf("共 %d 季", len(g.Members)), pal.accent)
						})
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							if onlineCnt > 0 {
								hgTag(c, fmt.Sprintf("已上线 %d 季", onlineCnt), pal.accent)
							}
							if upcomingCnt > 0 {
								hgTag(c, fmt.Sprintf("待上线 %d 季", upcomingCnt), ui.Hex("#e08b36"))
							}
							if unread {
								ui.Box(c).Size(8, 8).Radius(4).Background(pal.accent).Label(tl("新上线"))
							}
							if !primary.Online && primary.When != "" {
								ui.Text(c, tl(primary.When)).FontSize(12).TextColor(pal.muted).SingleLine()
							}
						})
					})
				})
				if primary.Playable && openBtn.Clicked() {
					a.hgOpenDetail(ps)
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					switch {
					case primary.Playable && primary.Online:
						if ui.Button(c.Key("res-grp-watch:"+ps.ID), tl("立即观看")).Clicked() {
							a.hgSeenRelease(ps.ID)
							a.hgOpenPlayer(ps, nil, 0)
						}
					case primary.Playable && !primary.InLocal:
						if ui.Button(c.Key("res-grp-local:"+ps.ID), tl("开启本机提醒")).Clicked() {
							s := ps
							s.PublishAt, s.StatusText, s.ReleaseStatus = primary.publish, primary.When, hg.ReleaseUpcoming
							a.hgToggleReservation(s, primary.SeasonLabel)
						}
					}
					if hgExpandSeasonBtn(c, "res-grp-exp:"+g.Key, len(g.Members), expanded) {
						h.toggleTrackGroupExpanded(2, g.Key)
					}
				})
			})
			if expanded {
				ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
				ui.Column(c.Key("res-grp-body:"+g.Key)).FillWidth().Padding(8, 14, 12, 14).Gap(6).Children(func() {
					for _, m := range g.Members {
						a.hgResSeasonSubRow(c, h, m)
					}
				})
			}
		})
	})
}

func (a *app) hgResSeasonSubRow(c *ui.Context, h *hgApp, m hgSeasonMember[hgReservation]) {
	it := m.Item
	s := it.Series
	seasonBadge := hgFirstNonEmpty(m.SeasonLabel, it.SeasonLabel, "该季")
	rowBg := pal.well
	if m.IsPrimary {
		rowBg = pal.accent.Alpha(0.06)
	}
	ui.Row(c.Key("res-sub:"+s.ID)).FillWidth().Padding(7, 10).Gap(10).Radius(8).
		AlignItems(ui.Center).Background(rowBg).Border(1, onOff(m.IsPrimary, pal.accent.Alpha(0.25), pal.hairline)).Children(func() {
		openBtn := ui.ButtonBase(c.Key("res-sub-open:" + s.ID)).Row().Grow(1).Shrink(1).MinWidth(0).Gap(10).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(hgFirstNonEmpty(s.Title, seasonBadge))).Disabled(!it.Playable)
		a.coverMenu(openBtn, h.img, s.CoverURL, platformHongguo, s.Title, s.ID)
		openBtn.Children(func() {
			ui.Box(c).Size(30, 40).Radius(5).Clip().Background(pal.bg).Children(func() {
				if bmp := h.img.getSized(s.CoverURL, thumbEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
				}
			})
			hgTag(c, seasonBadge, onOff(it.Online, pal.accent, ui.Hex("#e08b36")))
			ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(hgFirstNonEmpty(s.Title, seasonBadge))).FontSize(13).FontWeight(600).
					TextColor(onOff(it.Playable && openBtn.Hovered(), pal.strong, pal.text)).SingleLine()
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if it.Online {
						hgTag(c, onOff(s.EpisodeCount > 0, fmt.Sprintf("已上线 · 共%d集", s.EpisodeCount), "已上线"), pal.accent)
						if hgReservationWatched(h, it) {
							hgTag(c, "已看完", tvOKColor)
						}
					} else {
						hgTag(c, "待上线", ui.Hex("#e08b36"))
					}
					if it.Unread {
						ui.Box(c).Size(8, 8).Radius(4).Background(pal.accent).Label(tl("新上线"))
					}
					if !it.Online && it.When != "" {
						ui.Text(c, tl(it.When)).FontSize(11.5).TextColor(pal.muted).SingleLine()
					}
				})
			})
		})
		if it.Playable && openBtn.Clicked() {
			a.hgOpenDetail(s)
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			switch {
			case !it.Playable:
			case it.Online:
				if hgCompactActionBtnLabeled(c, "res-watch:"+s.ID, "立即观看", seasonBadge, true) {
					a.hgSeenRelease(s.ID)
					a.hgOpenPlayer(s, nil, 0)
				}
			case !it.InLocal:
				if hgCompactActionBtnLabeled(c, "res-local:"+s.ID, "开启本机提醒", seasonBadge, true) {
					resS := s
					resS.PublishAt, resS.StatusText, resS.ReleaseStatus = it.publish, it.When, hg.ReleaseUpcoming
					a.hgToggleReservation(resS, it.SeasonLabel)
				}
			}
			if it.InLocal || (it.InCloud && h.auth.signedIn) {
				dropLabel := onOff(it.Online, "移除", "取消预约")
				if !h.auth.resvDeleting[hgReservationCloudID(it)] && hgCompactActionBtnLabeled(c, "res-drop:"+s.ID, dropLabel, seasonBadge, false) {
					a.hgDeleteReservation(it)
				}
			}
		})
	})
}

func (a *app) hgWaterfallGrid(c *ui.Context, h *hgApp, key string, list *ui.ListState, count int, card func(int)) {
	w, _ := a.roomSize(c)
	inner := max(320, w-a.pageLeft()-24-barGutter-24)
	targetW := float32(196)
	gap := float32(14)
	if a.hgDenseGrid {
		targetW = 140
		gap = 10
	}
	cols := max(2, int((inner+gap)/(targetW+gap)))
	if h.trackWaterfallCols != cols || h.trackWaterfallDense != a.hgDenseGrid {
		h.trackWaterfallList = ui.ListState{}
		h.resWaterfallList = ui.ListState{}
		h.trackWaterfallCols, h.trackWaterfallDense = cols, a.hgDenseGrid
	}
	list.KeepOffset = true
	list.Key = func(row int) any { return row }
	a.registerBackToTopList(list)
	ui.List(c.Key(key), list, (count+cols-1)/cols, func(row int) {
		ui.Row(c).FillWidth().Padding(0, 24+barGutter, gap, 24).Gap(gap).AlignItems(ui.Stretch).Children(func() {
			for col := range cols {
				if idx := row*cols + col; idx < count {
					card(idx)
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			}
		})
	}).Grow(1).Padding(6, 0, 20, 0)
}

func (a *app) hgTrackWaterfallView(c *ui.Context, h *hgApp, tab int, groups []hgSeasonGroup[hgTrackEntry], showSource bool) {
	now := time.Now()
	key := fmt.Sprintf("hg-track-wf:%d:%d:%d:%t", tab, h.trackSourceFilter, h.trackFilter, a.hgDenseGrid)
	a.hgWaterfallGrid(c, h, key, &h.trackWaterfallList, len(groups), func(idx int) {
		a.hgTrackWaterfallCard(c, h, tab, groups[idx], a.hgDenseGrid, showSource, now)
	})
}

func hgWaterfallTitle(c *ui.Context, key, title string, dense, playable bool) bool {
	const lineHeight = 1.4
	size := onOff(dense, float32(12.5), 13.5)
	btn := ui.ButtonBase(c.Key(key)).Row().FillWidth().Height(2 * size * lineHeight).AlignItems(ui.Start).Justify(ui.Start).FocusRing(false).Label(tl(title)).Disabled(!playable)
	btn.Children(func() {
		ui.Text(c, tl(title)).FontSize(size).FontWeight(600).LineHeight(lineHeight).MaxLines(2).Shrink(1).MinWidth(0).
			TextColor(onOff(playable && btn.Hovered(), pal.strong, pal.text))
	})
	return playable && btn.Clicked()
}

func (a *app) hgTrackWaterfallCard(c *ui.Context, h *hgApp, tab int, g hgSeasonGroup[hgTrackEntry], dense, showSource bool, now time.Time) {
	au := &h.auth
	primary := g.Primary.Item
	ps := primary.series()
	multi := g.MultiSeason()
	expanded := multi && h.isTrackGroupExpanded(tab, g.Key)
	onlyHere := au.signedIn && primary.InLocal && !primary.InCloud
	title := hgFirstNonEmpty(onOff(multi, g.BaseTitle, ps.Title), "未命名剧集")

	card := ui.Column(c.Key(fmt.Sprintf("wf-track:%d:%s", tab, g.Key))).Grow(1).Basis(0).MinWidth(0).Radius(12).Clip().
		Background(pal.raised).Border(1, pal.hairline)
	card.Children(func() {
		toggledSeason := false
		coverBtn := ui.ButtonBase(c.Key("wf-open:" + g.Key)).Column().FillWidth().FocusRing(false).Label(tl(title))
		a.coverMenu(coverBtn, h.img, ps.CoverURL, platformHongguo, title, ps.ID)
		coverBtn.Children(func() {
			ui.Box(c).FillWidth().AspectRatio(3.0 / 4.0).Clip().Background(pal.well).Children(func() {
				if bmp := h.img.getSized(ps.CoverURL, coverEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
				}
				if coverBtn.Hovered() {
					ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGBA(255, 255, 255, 0.06))
				}
				if primary.update != "" {
					ui.Row(c).Absolute().Bottom(32).Left(8).Children(func() { hgUpdateBadge(c, primary) })
				}
				if tab == 0 {
					if badge, tone := hgGroupSourceBadge(g, showSource); badge != "" {
						ui.Row(c).Absolute().Top(8).Left(8).Height(22).PaddingX(8).Radius(11).
							AlignItems(ui.Center).Background(tone.Alpha(0.92)).Label(tl(badge)).Children(func() {
							ui.Text(c, tl(badge)).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
						})
					}
				}
				if multi {
					badgeText := hgDramaText(g, dense)
					badge := ui.ButtonBase(c.Key("wf-badge:" + g.Key)).Absolute().Top(8).Right(8).Row().Height(22).PaddingX(8).Radius(11).
						AlignItems(ui.Center).FocusRing(false).Label(tl(badgeText))
					badge.Background(onOff(badge.Hovered() || expanded, pal.accent, ui.RGBA(0, 0, 0, 0.72))).Children(func() {
						ui.Text(c, tl(badgeText)).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
					})
					if badge.Clicked() {
						toggledSeason = true
						h.toggleTrackGroupExpanded(tab, g.Key)
					}
				}
				pill := hgTrackProgressText(tab, primary)
				if multi && g.Primary.SeasonLabel != "" {
					pill = g.Primary.SeasonLabel + " · " + pill
				}
				ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Padding(22, 8, 7, 8).AlignItems(ui.Center).
					Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.78), 180).Children(func() {
					ui.Text(c, tl(pill)).FontSize(onOff(dense, float32(10), 11)).FontWeight(600).TextColor(white).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				})
			})
		})
		if coverBtn.Clicked() && !toggledSeason {
			a.hgOpenTrackCard(tab, primary)
		}

		pad := onOff(dense, float32(8), 10)
		ui.Column(c).FillWidth().Padding(pad).Gap(onOff(dense, float32(5), 7)).Children(func() {
			if hgWaterfallTitle(c, "wf-title:"+g.Key, title, dense, true) {
				a.hgOpenTrackCard(tab, primary)
			}

			when := ago(primary.UpdatedAt, now)
			ui.Row(c).FillWidth().Height(22).Gap(6).AlignItems(ui.Center).Children(func() {
				if primary.EpisodeCount > 0 {
					ui.Text(c, tl(fmt.Sprintf("共%d集", primary.EpisodeCount))).FontSize(11).TextColor(pal.muted).SingleLine()
				}
				if onlyHere {
					hgTag(c, "仅本机", pal.muted)
				}
				if !dense && when != "" {
					ui.Spacer(c)
					ui.Text(c, tl(when)).FontSize(10.5).TextColor(pal.faint).SingleLine()
				}
			})

			ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
				watchKey := "wf-watch:" + ps.ID
				if !multi {
					watchKey = "track-watch:" + ps.ID
				}
				if st := h.trackStatus(g); hgCompactActionBtn(c, watchKey, st.label(), true) {
					a.hgTrackOpen(st, g)
				}
				if multi {
					if hgExpandSeasonBtn(c, fmt.Sprintf("wf-exp:%d:%s", tab, g.Key), len(g.Members), expanded) {
						h.toggleTrackGroupExpanded(tab, g.Key)
					}
				} else {
					switch tab {
					case 0:
						if primary.FanqieOnly() {
							if hgCompactActionBtn(c, "track-add-hg:"+ps.ID, "加入红果追剧", false) {
								a.hgSetFavorite(ps, true)
							}
						} else {
							if onlyHere && hgCompactActionBtn(c, "track-sync:"+ps.ID, "同步到账号", false) {
								a.hgSyncFavorite(ps, true)
							}
							if hgCompactActionBtn(c, "track-unfav:"+ps.ID, "取消追剧", false) {
								a.hgSetFavorite(ps, false)
							}
						}
					default:
						if onlyHere && primary.EpisodeIndex > 0 && hgCompactActionBtn(c, "track-sync-hist:"+ps.ID, "同步到账号", false) {
							a.hgSyncLocalHistory(primary)
						}
						if hgCompactActionBtn(c, "track-del:"+ps.ID, "删除记录", false) {
							a.hgRemoveHistory(ps.ID, primary.InCloud)
						}
					}
				}
			})
		})

		if expanded {
			ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
			ui.Column(c.Key(fmt.Sprintf("wf-seasons:%d:%s", tab, g.Key))).FillWidth().Padding(8).Gap(6).Children(func() {
				for _, m := range g.Members {
					a.hgTrackWaterfallSeasonItem(c, h, tab, m, showSource)
				}
			})
		}
	})
}

func (a *app) hgTrackWaterfallSeasonItem(c *ui.Context, h *hgApp, tab int, m hgSeasonMember[hgTrackEntry], showSource bool) {
	au := &h.auth
	e := m.Item
	s := e.series()
	onlyHere := au.signedIn && e.InLocal && !e.InCloud
	seasonBadge := hgFirstNonEmpty(m.SeasonLabel, "该季")

	ui.Column(c.Key(fmt.Sprintf("wf-sub:%d:%s", tab, s.ID))).FillWidth().Padding(6, 8).Gap(5).Radius(8).
		Background(onOff(m.IsPrimary, pal.accent.Alpha(0.08), pal.well)).
		Border(1, onOff(m.IsPrimary, pal.accent.Alpha(0.28), pal.hairline)).Children(func() {
		head := ui.ButtonBase(c.Key("wf-sub-open:" + s.ID)).Row().FillWidth().Gap(6).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(hgFirstNonEmpty(s.Title, seasonBadge)))
		head.Children(func() {
			hgTag(c, seasonBadge, onOff(m.IsPrimary, pal.accent, pal.muted))
			ui.Text(c, tl(hgFirstNonEmpty(s.Title, seasonBadge))).FontSize(11.5).FontWeight(600).
				TextColor(onOff(head.Hovered(), pal.strong, pal.text)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		})
		if head.Clicked() {
			a.hgOpenDetail(s)
		}
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			if tab == 0 {
				if badge, tone := hgFavSourceBadge(e, showSource); badge != "" {
					hgTag(c, badge, tone)
				}
			}
			hgUpdateBadge(c, e)
			ui.Text(c, tl(hgTrackProgressText(tab, e))).FontSize(11).TextColor(pal.accent).SingleLine().Shrink(1).MinWidth(0)
			if e.EpisodeCount > 0 {
				ui.Text(c, tl(fmt.Sprintf("共%d集", e.EpisodeCount))).FontSize(10.5).TextColor(pal.muted).SingleLine()
			}
			if onlyHere {
				ui.Text(c, tl("仅本机")).FontSize(10.5).TextColor(pal.faint).SingleLine()
			}
		})
		ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
			if st := hgSeasonStatus(e); hgCompactActionBtnLabeled(c, "track-watch:"+s.ID, st.label(), seasonBadge, true) {
				a.hgTrackOpen(st, hgSingleGroup(m))
			}
			switch tab {
			case 0:
				if e.FanqieOnly() {
					if hgCompactActionBtnLabeled(c, "track-add-hg:"+s.ID, "加入红果追剧", seasonBadge, false) {
						a.hgSetFavorite(s, true)
					}
				} else {
					if onlyHere && hgCompactActionBtnLabeled(c, "track-sync:"+s.ID, "同步到账号", seasonBadge, false) {
						a.hgSyncFavorite(s, true)
					}
					if hgCompactActionBtnLabeled(c, "track-unfav:"+s.ID, "取消追剧", seasonBadge, false) {
						a.hgSetFavorite(s, false)
					}
				}
			default:
				if onlyHere && e.EpisodeIndex > 0 && hgCompactActionBtnLabeled(c, "track-sync-hist:"+s.ID, "同步到账号", seasonBadge, false) {
					a.hgSyncLocalHistory(e)
				}
				if hgCompactActionBtnLabeled(c, "track-del:"+s.ID, "删除记录", seasonBadge, false) {
					a.hgRemoveHistory(s.ID, e.InCloud)
				}
			}
		})
	})
}

func (a *app) hgResWaterfallView(c *ui.Context, h *hgApp, groups []hgSeasonGroup[hgReservation]) {
	key := fmt.Sprintf("hg-res-wf:%d:%t", h.resFilter, a.hgDenseGrid)
	a.hgWaterfallGrid(c, h, key, &h.resWaterfallList, len(groups), func(idx int) {
		a.hgResWaterfallCard(c, h, groups[idx], a.hgDenseGrid)
	})
}

func (a *app) hgResWaterfallCard(c *ui.Context, h *hgApp, g hgSeasonGroup[hgReservation], dense bool) {
	primary := g.Primary.Item
	ps := primary.Series
	multi := g.MultiSeason()
	expanded := multi && h.isTrackGroupExpanded(2, g.Key)
	onlineCnt, upcomingCnt, unread := hgResGroupSummary(g)

	title := hgFirstNonEmpty(ps.Title, "未命名剧集")
	if multi {
		title = g.BaseTitle
	} else if primary.SeasonLabel != "" {
		title = title + " · " + primary.SeasonLabel
	}

	card := ui.Column(c.Key("wf-res:"+g.Key)).Grow(1).Basis(0).MinWidth(0).Radius(12).Clip().
		Background(pal.raised).Border(1, pal.hairline)
	card.Children(func() {
		toggledSeason := false
		coverBtn := ui.ButtonBase(c.Key("wf-res-open:" + g.Key)).Column().FillWidth().FocusRing(false).Label(tl(title)).Disabled(!primary.Playable)
		a.coverMenu(coverBtn, h.img, ps.CoverURL, platformHongguo, title, ps.ID)
		coverBtn.Children(func() {
			ui.Box(c).FillWidth().AspectRatio(3.0 / 4.0).Clip().Background(pal.well).Children(func() {
				if bmp := h.img.getSized(ps.CoverURL, coverEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
				}
				if primary.Playable && coverBtn.Hovered() {
					ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGBA(255, 255, 255, 0.06))
				}
				if unread {
					ui.Box(c).Absolute().Top(8).Left(8).Size(10, 10).Radius(5).Background(pal.accent).Label(tl("新上线"))
				}
				if multi {
					badgeText := fmt.Sprintf("共 %d 季", len(g.Members))
					badge := ui.ButtonBase(c.Key("wf-res-badge:" + g.Key)).Absolute().Top(8).Right(8).Row().Height(22).PaddingX(8).Radius(11).
						AlignItems(ui.Center).FocusRing(false).Label(tl(badgeText))
					badge.Background(onOff(badge.Hovered() || expanded, pal.accent, ui.RGBA(0, 0, 0, 0.72))).Children(func() {
						ui.Text(c, tl(badgeText)).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
					})
					if badge.Clicked() {
						toggledSeason = true
						h.toggleTrackGroupExpanded(2, g.Key)
					}
				}
				var statusText string
				switch {
				case multi && onlineCnt > 0 && upcomingCnt > 0:
					statusText = fmt.Sprintf("已上线 %d 季 / 待上线 %d 季", onlineCnt, upcomingCnt)
				case multi && onlineCnt > 0:
					statusText = fmt.Sprintf("已上线 %d 季", onlineCnt)
				case multi:
					statusText = fmt.Sprintf("待上线 %d 季", upcomingCnt)
				case primary.Online:
					if hgReservationWatched(h, primary) {
						statusText = "已上线 · 已看完"
					} else {
						statusText = onOff(ps.EpisodeCount > 0, fmt.Sprintf("已上线 · 共%d集", ps.EpisodeCount), "已上线")
					}
				default:
					statusText = "待上线"
				}
				ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Padding(22, 8, 7, 8).AlignItems(ui.Center).
					Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.78), 180).Children(func() {
					ui.Text(c, tl(statusText)).FontSize(onOff(dense, float32(10), 11)).FontWeight(600).TextColor(white).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				})
			})
		})
		if primary.Playable && coverBtn.Clicked() && !toggledSeason {
			a.hgOpenDetail(ps)
		}

		pad := onOff(dense, float32(8), 10)
		ui.Column(c).FillWidth().Padding(pad).Gap(onOff(dense, float32(5), 7)).Children(func() {
			if hgWaterfallTitle(c, "wf-res-title:"+g.Key, title, dense, primary.Playable) {
				a.hgOpenDetail(ps)
			}

			ui.Row(c).FillWidth().Height(22).AlignItems(ui.Center).Children(func() {
				if !primary.Online && primary.When != "" {
					ui.Text(c, tl(primary.When)).FontSize(11).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
				}
			})

			ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
				switch {
				case !primary.Playable:
				case primary.Online:
					watchKey := onOff(multi, "wf-res-watch:"+ps.ID, "res-watch:"+ps.ID)
					if hgCompactActionBtn(c, watchKey, "立即观看", true) {
						a.hgSeenRelease(ps.ID)
						a.hgOpenPlayer(ps, nil, 0)
					}
				case !primary.InLocal:
					localKey := onOff(multi, "wf-res-local:"+ps.ID, "res-local:"+ps.ID)
					if hgCompactActionBtn(c, localKey, "开启本机提醒", true) {
						resS := ps
						resS.PublishAt, resS.StatusText, resS.ReleaseStatus = primary.publish, primary.When, hg.ReleaseUpcoming
						a.hgToggleReservation(resS, primary.SeasonLabel)
					}
				}
				if multi {
					if hgExpandSeasonBtn(c, "wf-res-exp:"+g.Key, len(g.Members), expanded) {
						h.toggleTrackGroupExpanded(2, g.Key)
					}
				} else if primary.InLocal || (primary.InCloud && h.auth.signedIn) {
					dropLabel := onOff(primary.Online, "移除", "取消预约")
					if !h.auth.resvDeleting[hgReservationCloudID(primary)] && hgCompactActionBtn(c, "res-drop:"+ps.ID, dropLabel, false) {
						a.hgDeleteReservation(primary)
					}
				}
			})
		})

		if expanded {
			ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
			ui.Column(c.Key("wf-res-seasons:" + g.Key)).FillWidth().Padding(8).Gap(6).Children(func() {
				for _, m := range g.Members {
					a.hgResWaterfallSeasonItem(c, h, m)
				}
			})
		}
	})
}

func (a *app) hgResWaterfallSeasonItem(c *ui.Context, h *hgApp, m hgSeasonMember[hgReservation]) {
	it := m.Item
	s := it.Series
	seasonBadge := hgFirstNonEmpty(m.SeasonLabel, it.SeasonLabel, "该季")

	ui.Column(c.Key("wf-res-sub:"+s.ID)).FillWidth().Padding(6, 8).Gap(5).Radius(8).
		Background(onOff(m.IsPrimary, pal.accent.Alpha(0.08), pal.well)).
		Border(1, onOff(m.IsPrimary, pal.accent.Alpha(0.28), pal.hairline)).Children(func() {
		head := ui.ButtonBase(c.Key("wf-res-sub-open:" + s.ID)).Row().FillWidth().Gap(6).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(hgFirstNonEmpty(s.Title, seasonBadge))).Disabled(!it.Playable)
		head.Children(func() {
			hgTag(c, seasonBadge, onOff(it.Online, pal.accent, ui.Hex("#e08b36")))
			ui.Text(c, tl(hgFirstNonEmpty(s.Title, seasonBadge))).FontSize(11.5).FontWeight(600).
				TextColor(onOff(it.Playable && head.Hovered(), pal.strong, pal.text)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		})
		if it.Playable && head.Clicked() {
			a.hgOpenDetail(s)
		}
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			if it.Online {
				ui.Text(c, tl(onOff(s.EpisodeCount > 0, fmt.Sprintf("已上线 · 共%d集", s.EpisodeCount), "已上线"))).FontSize(11).TextColor(pal.accent).SingleLine()
				if hgReservationWatched(h, it) {
					hgTag(c, "已看完", tvOKColor)
				}
			} else {
				ui.Text(c, tl(hgFirstNonEmpty(it.When, "待上线"))).FontSize(11).TextColor(pal.muted).SingleLine()
			}
			if it.Unread {
				ui.Box(c).Size(7, 7).Radius(4).Background(pal.accent).Label(tl("新上线"))
			}
		})
		ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
			switch {
			case !it.Playable:
			case it.Online:
				if hgCompactActionBtnLabeled(c, "res-watch:"+s.ID, "立即观看", seasonBadge, true) {
					a.hgSeenRelease(s.ID)
					a.hgOpenPlayer(s, nil, 0)
				}
			case !it.InLocal:
				if hgCompactActionBtnLabeled(c, "res-local:"+s.ID, "开启本机提醒", seasonBadge, true) {
					resS := s
					resS.PublishAt, resS.StatusText, resS.ReleaseStatus = it.publish, it.When, hg.ReleaseUpcoming
					a.hgToggleReservation(resS, it.SeasonLabel)
				}
			}
			if it.InLocal || (it.InCloud && h.auth.signedIn) {
				dropLabel := onOff(it.Online, "移除", "取消预约")
				if !h.auth.resvDeleting[hgReservationCloudID(it)] && hgCompactActionBtnLabeled(c, "res-drop:"+s.ID, dropLabel, seasonBadge, false) {
					a.hgDeleteReservation(it)
				}
			}
		})
	})
}
