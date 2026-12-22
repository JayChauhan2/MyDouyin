package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mygonetproxy "github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/ui"

	"douyin/internal/comic"
	"douyin/internal/hub"
	"douyin/internal/netproxy"
	"douyin/internal/plugin"
)

const (
	pluginRequestTimeout   = 25 * time.Second
	pluginAISearchTimeout  = 90 * time.Second
	pluginSuggestDelay     = 280 * time.Millisecond
	pluginCatalogPageLimit = 24
	pluginShortPageLimit   = 18
	pluginImageMaxBytes    = 12 << 20
	pluginWebUserAgent     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36"
)

type cachedPluginLogo struct {
	hash [32]byte
	bmp  *ui.Bitmap
}

var (
	pluginModesMu        sync.RWMutex
	pluginModeByID       = map[string]appMode{"dongpian": modePlugin}
	pluginIDByMode       = map[appMode]string{modePlugin: "dongpian"}
	pluginNextMode       = modePlugin + 1
	pluginKnownManifests = map[string]plugin.Manifest{}
	pluginBitmapsByHash  = map[[32]byte]*ui.Bitmap{}
	pluginDefaultLogos   = map[string]cachedPluginLogo{}
	defaultPluginReg     *plugin.Registry
)

func init() {
	reg, err := plugin.NewRegistry(plugin.RegistryOptions{})
	if err == nil {
		defaultPluginReg = reg
		for _, m := range reg.Manifests() {
			internPluginManifest(m)
		}
	}
}

// pluginMode returns the stable appMode assigned to plugin id.
// The built-in "dongpian" plugin always maps to modePlugin.
func pluginMode(id string) appMode {
	id = strings.TrimSpace(id)
	if id == "" {
		return modePlugin
	}
	pluginModesMu.RLock()
	m, ok := pluginModeByID[id]
	pluginModesMu.RUnlock()
	if ok {
		return m
	}
	pluginModesMu.Lock()
	defer pluginModesMu.Unlock()
	if m, ok = pluginModeByID[id]; ok {
		return m
	}
	m = pluginNextMode
	if pluginNextMode+1 < modeNone {
		pluginNextMode++
	}
	pluginModeByID[id] = m
	pluginIDByMode[m] = id
	return m
}

func (m appMode) isPlugin() bool {
	return m >= modePlugin && m != modeNone
}

func (m appMode) pluginID() string {
	if !m.isPlugin() {
		return ""
	}
	pluginModesMu.RLock()
	id := pluginIDByMode[m]
	pluginModesMu.RUnlock()
	return id
}

func internPluginManifest(m plugin.Manifest) {
	id := strings.TrimSpace(m.ID)
	if id == "" {
		return
	}
	_ = pluginMode(id)
	pluginModesMu.Lock()
	pluginKnownManifests[id] = m
	pluginModesMu.Unlock()
}

func knownPluginManifest(id string) (plugin.Manifest, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return plugin.Manifest{}, false
	}
	pluginModesMu.RLock()
	m, ok := pluginKnownManifests[id]
	pluginModesMu.RUnlock()
	return m, ok
}

func knownPluginIDs() []string {
	pluginModesMu.RLock()
	defer pluginModesMu.RUnlock()
	out := make([]string, 0, len(pluginModeByID))
	for id := range pluginModeByID {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func decodePluginLogoBitmap(raw []byte) *ui.Bitmap {
	if len(raw) > 0 {
		sum := sha256.Sum256(raw)
		pluginModesMu.RLock()
		existing := pluginBitmapsByHash[sum]
		pluginModesMu.RUnlock()
		if existing != nil {
			return existing
		}
		if bmp, err := ui.DecodeBitmap(raw); err == nil && bmp != nil {
			pluginModesMu.Lock()
			if cur := pluginBitmapsByHash[sum]; cur != nil {
				pluginModesMu.Unlock()
				return cur
			}
			pluginBitmapsByHash[sum] = bmp
			pluginModesMu.Unlock()
			return bmp
		}
	}
	if tvboxLogo != nil {
		return tvboxLogo
	}
	return logo
}

func defaultPluginLogo(id string) *ui.Bitmap {
	id = strings.TrimSpace(id)
	m, ok := knownPluginManifest(id)
	sum := sha256.Sum256(m.PNGBytes)
	pluginModesMu.RLock()
	cached, hasCached := pluginDefaultLogos[id]
	pluginModesMu.RUnlock()
	if hasCached && cached.bmp != nil && cached.hash == sum {
		return cached.bmp
	}
	bmp := decodePluginLogoBitmap(m.PNGBytes)
	if ok {
		pluginModesMu.Lock()
		pluginDefaultLogos[id] = cachedPluginLogo{hash: sum, bmp: bmp}
		pluginModesMu.Unlock()
	}
	return bmp
}

func pluginDisplayTitle(m plugin.Manifest) string {
	return pluginFirstNonEmpty(m.Name, m.Label, m.ID)
}

func pluginDisplayLabel(m plugin.Manifest) string {
	lbl := pluginFirstNonEmpty(m.Label, m.Name, m.ID)
	if uiEnglish.Load() && hasHan(lbl) {
		if _, ok := enText[lbl]; !ok {
			if name := strings.TrimSpace(m.Name); name != "" && !hasHan(name) {
				return name
			}
			if id := strings.TrimSpace(m.ID); id != "" && !hasHan(id) {
				return id
			}
		}
	}
	return lbl
}

func pluginSubtitle(m plugin.Manifest) string {
	if strings.TrimSpace(m.ID) == "dongpian" {
		return "懂片帝 · AI 找片 · 影视 · 短剧"
	}
	catalogLbl := "影视库"
	if m.HasCapability(plugin.CapComic) {
		catalogLbl = "漫画库"
	} else if m.HasCapability(plugin.CapReader) {
		catalogLbl = "分类"
	} else if m.EffectiveGroup() == plugin.GroupReadListen || strings.TrimSpace(m.ID) == "radio" {
		catalogLbl = "电台库"
	}
	parts := []string{pluginDisplayLabel(m)}
	for _, entry := range []struct {
		capName string
		label   string
	}{
		{plugin.CapAISearch, "AI 找片"},
		{plugin.CapHome, "推荐"},
		{plugin.CapCatalog, catalogLbl},
		{plugin.CapShortDrama, "短剧"},
		{plugin.CapCalendar, "追剧周表"},
	} {
		if len(parts) >= 4 {
			break
		}
		if m.HasCapability(entry.capName) {
			parts = append(parts, entry.label)
		}
	}
	if len(parts) == 1 {
		parts = append(parts, catalogLbl)
	}
	return strings.Join(parts, " · ")
}

func (a *app) pluginProfileDir() string {
	if a == nil || a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func pluginsDirForProfileDir(profileDir string) string {
	if strings.TrimSpace(profileDir) == "" {
		return ""
	}
	if filepath.Base(profileDir) == "Douyin" {
		return plugin.DefaultPluginsDir(filepath.Dir(profileDir))
	}
	if cand := plugin.DefaultPluginsDir(profileDir); cand != "" {
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			return cand
		}
	}
	return filepath.Join(profileDir, "plugins")
}

func (a *app) pluginsDir() string {
	if a == nil || a.settingsFile == "" {
		return ""
	}
	return pluginsDirForProfileDir(filepath.Dir(a.settingsFile))
}

func (a *app) initPluginRegistryForSettingsFile(file, proxyURL string) *plugin.Registry {
	if a == nil {
		return defaultPluginReg
	}
	if a.pluginReg == nil && strings.TrimSpace(file) != "" {
		profileDir := filepath.Dir(file)
		reg, err := plugin.NewRegistry(plugin.RegistryOptions{
			PluginsDir: pluginsDirForProfileDir(profileDir),
			ProfileDir: profileDir,
			ProxyURL:   strings.TrimSpace(proxyURL),
			DevDirs:    a.effectivePluginDevDirs(),
		})
		if err == nil {
			a.pluginReg = reg
		}
	}
	return a.ensurePluginRegistry()
}

func (a *app) ensurePluginRegistry() *plugin.Registry {
	if a == nil {
		return defaultPluginReg
	}
	if a.pluginReg == nil {
		reg, err := plugin.NewRegistry(plugin.RegistryOptions{
			PluginsDir: a.pluginsDir(),
			ProfileDir: a.pluginProfileDir(),
			ProxyURL:   strings.TrimSpace(a.proxyURL),
			DevDirs:    a.effectivePluginDevDirs(),
		})
		if err != nil {
			reg, _ = plugin.NewRegistry(plugin.RegistryOptions{
				DevDirs: a.effectivePluginDevDirs(),
			})
		}
		a.pluginReg = reg
	}
	a.modes.reg = a.pluginReg
	if a.pluginReg != nil {
		for _, m := range a.pluginReg.Manifests() {
			internPluginManifest(m)
		}
	}
	return a.pluginReg
}

func (a *app) pluginManifests() []plugin.Manifest {
	reg := a.ensurePluginRegistry()
	if reg == nil {
		return nil
	}
	ms := reg.Manifests()
	for _, m := range ms {
		internPluginManifest(m)
	}
	return ms
}

func (a *app) pluginIDs() []string {
	ms := a.pluginManifests()
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		if id := strings.TrimSpace(m.ID); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func (a *app) lookupPluginManifest(id string) (plugin.Manifest, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return plugin.Manifest{}, false
	}
	if a != nil {
		if reg := a.ensurePluginRegistry(); reg != nil {
			if m, ok := reg.Manifest(id); ok {
				internPluginManifest(m)
				return m, true
			}
		}
	}
	return knownPluginManifest(id)
}

func (a *app) pluginLogo(id string) *ui.Bitmap {
	id = strings.TrimSpace(id)
	if id == "" {
		return defaultPluginLogo("dongpian")
	}
	m, ok := a.lookupPluginManifest(id)
	if !ok {
		return defaultPluginLogo(id)
	}
	sum := sha256.Sum256(m.PNGBytes)
	if a != nil && a.pluginLogos != nil {
		if cached, exists := a.pluginLogos[id]; exists && cached.bmp != nil && cached.hash == sum {
			return cached.bmp
		}
	}
	bmp := decodePluginLogoBitmap(m.PNGBytes)
	if a != nil {
		if a.pluginLogos == nil {
			a.pluginLogos = map[string]cachedPluginLogo{}
		}
		a.pluginLogos[id] = cachedPluginLogo{hash: sum, bmp: bmp}
	}
	return bmp
}

func (a *app) resolvePluginID(m appMode) string {
	if !m.isPlugin() {
		return ""
	}
	if id := m.pluginID(); id != "" {
		return id
	}
	if a != nil && strings.TrimSpace(a.activePluginID) != "" {
		return strings.TrimSpace(a.activePluginID)
	}
	return "dongpian"
}

type pluginRootKind uint8

const (
	pluginRootHome pluginRootKind = iota
	pluginRootCatalog
	pluginRootShortDrama
	pluginRootCalendar
	pluginRootAISearch
	pluginRootWaterfall // a waterfall plugin's channels (plugin_waterfall.go)
	pluginRootFeed      // a feed plugin's two-column Q&A timeline (plugin_feed.go)
	pluginRootTimeline  // a timeline plugin's channels (plugin_timeline.go)
)

func (r pluginRootKind) title() string {
	switch r {
	case pluginRootCatalog:
		return "影视库"
	case pluginRootShortDrama:
		return "短剧"
	case pluginRootCalendar:
		return "追剧周表"
	case pluginRootAISearch:
		return "AI 找片"
	default:
		return "推荐"
	}
}

type pluginPageKind uint8

const (
	pluginPageSearch pluginPageKind = iota
	pluginPagePlayer
	pluginPageGallery
	pluginPageReader
	pluginPageFeedQuestion
	pluginPageComicDetail
	pluginPageComicReader
)

var defaultPluginKindOptions = []plugin.FilterOption{
	{Value: "", Label: "全部"},
	{Value: "movie", Label: "电影"},
	{Value: "series", Label: "剧集"},
	{Value: "anime", Label: "动漫"},
	{Value: "variety", Label: "综艺"},
	{Value: "short_drama", Label: "短剧"},
}

var defaultPluginAreaOptions = []plugin.FilterOption{
	{Value: "", Label: "全部地区"},
	{Value: "中国大陆", Label: "中国大陆"},
	{Value: "中国香港", Label: "中国香港"},
	{Value: "中国台湾", Label: "中国台湾"},
	{Value: "美国", Label: "美国"},
	{Value: "韩国", Label: "韩国"},
	{Value: "日本", Label: "日本"},
	{Value: "英国", Label: "英国"},
	{Value: "泰国", Label: "泰国"},
}

var defaultPluginSortOptions = []plugin.FilterOption{
	{Value: "trending", Label: "热播"},
	{Value: "heat_desc", Label: "最热"},
	{Value: "updated_desc", Label: "最新更新"},
	{Value: "year_desc", Label: "年份"},
}

var defaultPluginCatalogFilters = []plugin.FilterGroup{
	{Key: "kind", Label: "分类", Options: defaultPluginKindOptions},
	{Key: "area", Label: "地区", Options: defaultPluginAreaOptions},
	{Key: "sort", Label: "排序", Options: defaultPluginSortOptions},
}

var defaultPluginShortSortOptions = []plugin.FilterOption{
	{Value: "latest", Label: "最新短剧"},
	{Value: "trending", Label: "热播短剧"},
}

var defaultPluginCalendarKindOptions = []plugin.FilterOption{
	{Value: "", Label: "全部"},
	{Value: "series", Label: "剧集"},
	{Value: "anime", Label: "动漫"},
	{Value: "variety", Label: "综艺"},
	{Value: "movie", Label: "电影"},
}

var pluginWeekdayOptions = []string{"全部", "周一", "周二", "周三", "周四", "周五", "周六", "周日"}

var defaultPluginAIExamplePrompts = []string{
	"找一部高智商悬疑反转电影",
	"主角穿越或重生逆袭的爽感短剧",
	"适合周末放松的治愈系高分动漫",
	"节奏紧凑的韩国犯罪刑侦剧",
}

type pluginCardList struct {
	items      []plugin.CatalogCard
	seen       map[string]bool
	cardAspect string
	page       int
	hasMore    bool
	loaded     bool
	loading    bool
	err        string
	scroll     ui.ScrollState
	sticky     pluginStickyBar
	auto       autoPager
	gen        int
	// pageH is how tall a page of items stands, as a waterfall last laid
	// them out: how far ahead of the window its next page loads.
	pageH float32
}

func newPluginCardList() *pluginCardList {
	return &pluginCardList{seen: map[string]bool{}, page: 1}
}

func (l *pluginCardList) reset() {
	l.gen++
	l.items = nil
	l.seen = map[string]bool{}
	l.cardAspect = ""
	l.page = 1
	l.hasMore = false
	l.loaded = false
	l.loading = false
	l.err = ""
	pluginResetScrollAndSticky(&l.scroll, &l.sticky)
}

func (l *pluginCardList) appendUnique(cards []plugin.CatalogCard) int {
	if l.seen == nil {
		l.seen = map[string]bool{}
	}
	added := 0
	for _, card := range cards {
		id := strings.TrimSpace(card.ID)
		if id != "" {
			if l.seen[id] {
				continue
			}
			l.seen[id] = true
		}
		l.items = append(l.items, card)
		added++
	}
	return added
}

type pluginAISearchState struct {
	promptDraft  string
	inputBox     ui.Handle
	activePrompt string
	answer       string
	cards        []plugin.CatalogCard
	loading      bool
	loaded       bool
	err          string
	gen          int
	cancel       context.CancelFunc
	scroll       ui.ScrollState
}

type pluginPage struct {
	kind        pluginPageKind
	title       string
	query       string
	sort        string              // search sort mode (e.g. Top / Latest / Media for timeline search)
	list        string              // a full list (查看全部, a category) instead of a search
	browse      *plugin.BrowseQuery // optional explicit query for tag/category navigation
	search      *pluginCardList
	player      *pluginPlayer
	gallery     *pluginGallery
	user        *pluginUserPage         // someone's page (plugin_people.go), its notes the search list
	feedQ       *pluginFeedQuestion     // an in-feed question detail page (plugin_feed.go)
	comicDetail *pluginComicDetailState // a comic's detail and chapters (plugin_comic.go)
	comicReader *pluginComicReaderState // a comic chapter reader (plugin_comic.go)

	// A reader page hosts MyFanqie's reader (plugin_reader.go).
	readerOpening bool               // waiting for the book's resume position
	readerErr     string             // why opening failed
	readerBook    string             // the book to reopen, set while the mode is away
	readerCard    plugin.CatalogCard // the book opened, tried again after signing in
}

type pluginHomePreload struct {
	lastY   float32
	seen    map[string]bool
	stalled bool
}

// Keep the plugin's initial shelves intact. Further pages may continue a
// shelf, or repeat its works under new section IDs and signed URLs.
func (h *pluginHomePreload) cards(cards []plugin.CatalogCard, more bool) []plugin.CatalogCard {
	return slices.DeleteFunc(cards, func(card plugin.CatalogCard) bool {
		id := pluginFirstNonEmpty(card.WorkID, card.ID)
		if id == "" {
			return false
		}
		seen := h.seen[id]
		h.seen[id] = true
		return more && seen
	})
}

type pluginApp struct {
	id       string
	manifest plugin.Manifest
	inst     plugin.Instance
	hist     *plugin.HistoryStore
	proxyURL string
	img      *images

	bookSource *pluginBookSource // a reader plugin's books in MyFanqie's reader
	comic      pluginComicState  // comic reader prefs & source manager state (plugin_comic*.go)
	settings   pluginSettingsState

	root  pluginRootKind
	stack []*pluginPage

	wf            pluginWaterfall
	feed          pluginFeed
	tl            pluginTimeline
	ui            pluginUIScale
	noteSegsCache noteSegCache
	hoverPreview  *pluginHoverPreview

	homeSections  []plugin.FeedSection
	homeSecIndex  map[string]int
	homeBatch     map[string]int  // a "batch" section's first card shown (换一批)
	homeExpand    map[string]bool // a "tiles" section shows all its cards
	readingFilled bool            // pluginFillReading ran this session
	readSync      pluginReadSync  // a reader plugin's reading on other devices
	homeCursor    string
	homeHasMore   bool
	homeLoaded    bool
	homeLoading   bool
	homeErr       string
	homeGen       int
	homeScroll    ui.ScrollState
	homeSticky    pluginStickyBar
	homeAuto      autoPager
	homePreload   pluginHomePreload

	catFilters         map[string]string
	catalog            *pluginCardList
	dynChannels        []plugin.ChannelSpec
	dynChannelsLoaded  bool
	dynChannelsLoading bool
	dynChannelsGen     int
	activeCatalogCh    string

	shortSort    string
	shortItems   []plugin.ShortDramaItem
	shortSeen    map[string]bool
	shortCursor  string
	shortHasMore bool
	shortLoaded  bool
	shortLoading bool
	shortErr     string
	shortGen     int
	shortScroll  ui.ScrollState
	shortAuto    autoPager

	calKind    string
	calDay     string
	calDays    []plugin.CalendarDay
	calLoaded  bool
	calLoading bool
	calErr     string
	calGen     int
	calScroll  ui.ScrollState

	ai pluginAISearchState

	searchQuery   string
	searchBox     ui.Handle
	searchFieldEl ui.Element
	suggests      []plugin.Suggestion
	sugFor        string
	sugTimer      *time.Timer
	sugSeq        int
	suggestDelay  time.Duration

	authChecked bool
	authLoading bool
	authInfo    plugin.AuthInfo
	webSession  *mygo.Session
	webLogin    *pluginWebLogin
	authOpen    bool
	cookieDraft string
	cookieBox   ui.Handle
	importing   bool
	logoutBusy  bool
	authErr     string
	qr          pluginQRLogin
	cookieWeb   pluginCookieWebLogin
	webSign     pluginWebSign
	// authByCookie / authByWeb: the sign-in dialog of a plugin that takes
	// cookies shows 导入 Cookie or 网页扫码 in place of its native QR code.
	authByCookie bool
	authByWeb    bool

	heroQuery string // the reader home's centered search field
	heroBox   ui.Handle

	preloadingNote      bool
	noteRetryAfter      time.Time
	preferredProviderID string
	player              *pluginPlayer
}

func newPluginApp(id string, manifest plugin.Manifest, inst plugin.Instance, hist *plugin.HistoryStore, proxyURL string) *pluginApp {
	p := &pluginApp{
		id:           id,
		manifest:     manifest,
		inst:         inst,
		hist:         hist,
		proxyURL:     strings.TrimSpace(proxyURL),
		homeSecIndex: map[string]int{},
		catFilters:   map[string]string{},
		catalog:      newPluginCardList(),
		shortSeen:    map[string]bool{},
		calDay:       "全部",
		suggestDelay: pluginSuggestDelay,
	}
	for _, fg := range p.catalogFilterGroups() {
		if len(fg.Options) > 0 {
			p.catFilters[fg.Key] = fg.Options[0].Value
		}
	}
	if sOpts := p.shortSortOptions(); len(sOpts) > 0 {
		p.shortSort = sOpts[0].Value
	} else {
		p.shortSort = "latest"
	}
	if cOpts := p.calendarKindOptions(); len(cOpts) > 0 {
		p.calKind = cOpts[0].Value
	}
	if len(manifest.Routes) > 0 {
		p.preferredProviderID = strings.TrimSpace(manifest.Routes[0].ProviderID)
	}
	p.root = p.defaultRoot()
	return p
}

func (p *pluginApp) mode() appMode {
	if p == nil {
		return modePlugin
	}
	return pluginMode(p.id)
}

func (p *pluginApp) hubSource() hub.Source {
	if p == nil {
		return hub.Dongpian
	}
	return hub.Source(p.id)
}

func (p *pluginApp) displayTitle() string {
	if p == nil {
		return "MyDongpian"
	}
	return pluginDisplayTitle(p.manifest)
}

func (p *pluginApp) displayLabel() string {
	if p == nil {
		return "懂片帝"
	}
	return pluginDisplayLabel(p.manifest)
}

func (p *pluginApp) hasCap(capName string) bool {
	if p == nil {
		return false
	}
	if len(p.manifest.Capabilities) == 0 {
		switch capName {
		case plugin.CapHome, plugin.CapCatalog, plugin.CapDetail, plugin.CapSearch:
			return true
		default:
			return false
		}
	}
	return p.manifest.HasCapability(capName)
}

func (p *pluginApp) availableRoots() []pluginRootKind {
	if p == nil {
		return []pluginRootKind{pluginRootHome}
	}
	if pluginIsWaterfall(p) {
		return []pluginRootKind{pluginRootWaterfall}
	}
	if pluginIsFeed(p) {
		return []pluginRootKind{pluginRootFeed}
	}
	if pluginIsTimeline(p) {
		return []pluginRootKind{pluginRootTimeline}
	}
	var out []pluginRootKind
	for _, entry := range []struct {
		capName string
		root    pluginRootKind
	}{
		{plugin.CapHome, pluginRootHome},
		{plugin.CapCatalog, pluginRootCatalog},
		{plugin.CapShortDrama, pluginRootShortDrama},
		{plugin.CapCalendar, pluginRootCalendar},
		{plugin.CapAISearch, pluginRootAISearch},
	} {
		if p.hasCap(entry.capName) {
			out = append(out, entry.root)
		}
	}
	if len(out) == 0 {
		out = append(out, pluginRootHome)
	}
	return out
}

func (p *pluginApp) defaultRoot() pluginRootKind {
	roots := p.availableRoots()
	return roots[0]
}

func pluginChannelsMatchStatic(dyn, static []plugin.ChannelSpec) bool {
	if len(dyn) != len(static) {
		return false
	}
	for i := range dyn {
		if dyn[i].ID != static[i].ID || dyn[i].Title != static[i].Title || dyn[i].Kind != static[i].Kind || len(dyn[i].Filters) != len(static[i].Filters) {
			return false
		}
	}
	return true
}

func (p *pluginApp) dynamicCatalogChannels() []plugin.ChannelSpec {
	if p == nil || pluginIsSocialFeed(p) || pluginIsFeed(p) || p.manifest.EffectiveGroup() != plugin.GroupVODDrama {
		return nil
	}
	if len(p.dynChannels) == 0 {
		return nil
	}
	if len(p.manifest.CatalogFilters) > 0 && pluginChannelsMatchStatic(p.dynChannels, p.manifest.Channels) {
		return nil
	}
	var out []plugin.ChannelSpec
	for _, ch := range p.dynChannels {
		if strings.EqualFold(strings.TrimSpace(ch.Kind), "grid") {
			out = append(out, ch)
		}
	}
	return out
}

func (p *pluginApp) activeCatalogChannel() (plugin.ChannelSpec, bool) {
	chs := p.dynamicCatalogChannels()
	if len(chs) == 0 {
		return plugin.ChannelSpec{}, false
	}
	for _, ch := range chs {
		if ch.ID == p.activeCatalogCh {
			return ch, true
		}
	}
	return chs[0], true
}

func (p *pluginApp) resetCatalogFiltersForChannel(ch plugin.ChannelSpec) {
	p.catFilters = map[string]string{}
	for _, fg := range ch.Filters {
		if len(fg.Options) > 0 {
			p.catFilters[fg.Key] = fg.Options[0].Value
		}
	}
}

func (p *pluginApp) catalogFilterGroups() []plugin.FilterGroup {
	if p != nil {
		if ch, ok := p.activeCatalogChannel(); ok {
			if len(ch.Filters) > 0 {
				return ch.Filters
			}
			if len(p.manifest.CatalogFilters) > 0 {
				return p.manifest.CatalogFilters
			}
			return nil
		}
		if len(p.manifest.CatalogFilters) > 0 {
			return p.manifest.CatalogFilters
		}
	}
	return defaultPluginCatalogFilters
}

func (p *pluginApp) channelAspectFor(ids ...string) string {
	if p == nil {
		return ""
	}
	for _, want := range ids {
		for _, ch := range p.manifest.Channels {
			if !strings.EqualFold(ch.ID, want) && !strings.EqualFold(ch.Kind, want) {
				continue
			}
			if a := pluginFirstNonEmpty(ch.CardAspect, func() string {
				if ch.ViewOptions != nil {
					return ch.ViewOptions.CardAspect
				}
				return ""
			}()); a != "" {
				return a
			}
		}
	}
	return ""
}

func (p *pluginApp) catalogScopeAspects() []string {
	if p == nil {
		return nil
	}
	var out []string
	if p.catalog != nil && strings.TrimSpace(p.catalog.cardAspect) != "" {
		out = append(out, p.catalog.cardAspect)
	}
	for _, fg := range p.catalogFilterGroups() {
		curVal := p.catFilters[fg.Key]
		for _, opt := range fg.Options {
			if opt.Value == curVal && strings.TrimSpace(opt.CardAspect) != "" {
				out = append(out, opt.CardAspect)
				break
			}
		}
	}
	if ch, ok := p.activeCatalogChannel(); ok {
		if chAspect := pluginFirstNonEmpty(ch.CardAspect, func() string {
			if ch.ViewOptions != nil {
				return ch.ViewOptions.CardAspect
			}
			return ""
		}()); chAspect != "" {
			out = append(out, chAspect)
		}
	}
	if chAspect := p.channelAspectFor("catalog", "grid"); chAspect != "" {
		out = append(out, chAspect)
	}
	return out
}

func (p *pluginApp) homeScopeAspects(sec plugin.FeedSection) []string {
	var out []string
	if a := pluginFirstNonEmpty(sec.CardAspect, sec.Aspect); a != "" {
		out = append(out, a)
	}
	if p != nil {
		if chAspect := p.channelAspectFor("home", "shelves"); chAspect != "" {
			out = append(out, chAspect)
		}
	}
	return out
}

func (p *pluginApp) shortSortOptions() []plugin.FilterOption {
	if p != nil && len(p.manifest.ShortSortOptions) > 0 {
		return p.manifest.ShortSortOptions
	}
	return defaultPluginShortSortOptions
}

func (p *pluginApp) calendarKindOptions() []plugin.FilterOption {
	if p != nil && len(p.manifest.CalendarKinds) > 0 {
		return p.manifest.CalendarKinds
	}
	return defaultPluginCalendarKindOptions
}

func (p *pluginApp) aiExamplePrompts() []string {
	if p != nil && len(p.manifest.AIExamplePrompts) > 0 {
		return p.manifest.AIExamplePrompts
	}
	return defaultPluginAIExamplePrompts
}

func (p *pluginApp) searchPlaceholder() string {
	if p != nil {
		if hint := strings.TrimSpace(p.manifest.SearchHint); hint != "" {
			return hint
		}
		if p.hasCap(plugin.CapAISearch) {
			return "输入片名快速搜索，或描述剧情点 AI 智能找片…"
		}
	}
	return "输入片名或关键词搜索…"
}

func (p *pluginApp) initImages(a *app) {
	if p == nil {
		return
	}
	direct := p.manifest.DefaultDirect(p.proxyURL)
	var tr http.RoundTripper
	if !direct {
		var res netproxy.Resolver
		if res.Set(p.proxyURL) == nil {
			tr = netproxy.NewTransport(res.Proxy)
		}
	}
	if tr == nil {
		tr = mygonetproxy.Transport().Clone()
	}
	hc := &http.Client{
		Transport: tr,
		Timeout:   15 * time.Second,
	}
	referer := strings.TrimSpace(p.manifest.Network.ImageReferer)
	pid := p.id
	im := newImages(func(rawURL string) ([]byte, error) {
		if fetcher, ok := p.inst.(plugin.ImageFetcher); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			data, _, handled, err := fetcher.FetchImage(ctx, rawURL)
			cancel()
			if handled {
				return data, err
			}
		}
		u, err := url.Parse(strings.TrimSpace(rawURL))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, fmt.Errorf("plugin %s: invalid poster url", pid)
		}
		if testing.Testing() {
			host := u.Hostname()
			if host != "127.0.0.1" && host != "localhost" && host != "::1" {
				return nil, fmt.Errorf("plugin %s: external image disabled in unit test", pid)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", pluginWebUserAgent)
		if referer != "" {
			req.Header.Set("Referer", referer)
		} else {
			req.Header.Del("Referer")
		}
		resp, err := hc.Do(req)
		if (err != nil || (resp != nil && resp.StatusCode != http.StatusOK)) && !direct && !isLoopbackURLHost(u.Hostname()) {
			if resp != nil {
				_ = resp.Body.Close()
			}
			dctx, dcancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer dcancel()
			if dreq, derr := http.NewRequestWithContext(dctx, http.MethodGet, u.String(), nil); derr == nil {
				dreq.Header.Set("User-Agent", pluginWebUserAgent)
				if referer != "" {
					dreq.Header.Set("Referer", referer)
				}
				if dresp, derr := pluginDirectMediaClient().Do(dreq); derr == nil {
					resp, err = dresp, nil
				}
			}
		}
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("plugin %s image http %d", pid, resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, pluginImageMaxBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > pluginImageMaxBytes {
			return nil, fmt.Errorf("plugin %s: image too large", pid)
		}
		return data, nil
	}, a.post)
	if a.cacheDir != "" {
		im.cacheDir = filepath.Join(a.cacheDir, "plugin-covers", p.id)
	}
	im.releasePixels = a.win != nil
	if pluginIsSocialFeed(p) || pluginIsFeed(p) {
		im.keep, im.budget = pluginWaterfallPictureKeep, pluginWaterfallPictureBudget
		im.slots = make(chan struct{}, 24)
		im.decoding = make(chan struct{}, 6)
	} else if p.hasCap(plugin.CapComic) {
		im.keep, im.budget = 48, 64<<20
		im.slots = make(chan struct{}, 16)
		im.soft = make(chan struct{}, 4)
	}
	p.img = im
}

func (a *app) ensurePlugin(id string) *pluginApp {
	id = strings.TrimSpace(id)
	if id == "" || a == nil {
		return nil
	}
	reg := a.ensurePluginRegistry()
	if reg == nil {
		return nil
	}
	m, ok := reg.Manifest(id)
	if !ok {
		return nil
	}
	internPluginManifest(m)
	inst, err := reg.Open(id)
	if err != nil {
		inst = nil
	}
	var hist *plugin.HistoryStore
	if inst != nil {
		hist = inst.History()
	}
	if hist == nil {
		hist, _ = plugin.NewHistoryStore(a.pluginHistoryPath(id))
	}
	if a.plugins == nil {
		a.plugins = map[string]*pluginApp{}
	}
	if existing := a.plugins[id]; existing != nil {
		existing.manifest = m
		if inst != nil && existing.inst != inst {
			if existing.webSession != nil {
				existing.closeWebLogin()
				existing.webSession = nil
				existing.authInfo = plugin.AuthInfo{}
				existing.authChecked, existing.authLoading, existing.logoutBusy = false, false, false
			}
			existing.inst = inst
			existing.hist = hist
		}
		return existing
	}
	p := newPluginApp(id, m, inst, hist, a.proxyURL)
	p.initImages(a)
	a.plugins[id] = p
	return p
}

func (a *app) activePlugin() *pluginApp {
	if a == nil || !a.mode.isPlugin() || a.plugins == nil {
		return nil
	}
	return a.plugins[a.resolvePluginID(a.mode)]
}

func (a *app) ensureActivePlugin() *pluginApp {
	if a == nil || !a.mode.isPlugin() {
		return nil
	}
	id := a.resolvePluginID(a.mode)
	a.activePluginID = id
	return a.ensurePlugin(id)
}

func (a *app) pluginOfMode(m appMode) *pluginApp {
	if a == nil || !m.isPlugin() || a.plugins == nil {
		return nil
	}
	return a.plugins[a.resolvePluginID(m)]
}

func (a *app) pluginSuspend(id string) {
	id = strings.TrimSpace(id)
	if id == "" || a == nil {
		return
	}
	if p := a.plugins[id]; p != nil {
		p.closeWebLogin()
		p.stopQR()
		p.closeCookieWebLogin()
		a.pluginStopWebSign(p)
		p.authOpen = false
		p.settings.open = false
		p.comic.sourcesOpen = false
		a.pluginComicCloseWebModal(p)
		if top := p.top(); top != nil && top.kind == pluginPageComicReader && top.comicReader != nil {
			a.pluginComicSaveProgress(p, top.comicReader)
		}
		if p.ai.cancel != nil {
			p.ai.cancel()
			p.ai.cancel = nil
			p.ai.loading = false
		}
		a.pluginCheckpointFor(p, true)
		if top := p.top(); top != nil && top.kind == pluginPageReader && a.pluginHostsReader(p) {
			// MyFanqie's reader is shared: hand it back, and reopen the book on return.
			top.readerBook = a.fq.reader.bookID
			a.pluginCloseReader(p)
		}
		a.pluginStopHoverPreview(p)
		if pl := p.player; pl != nil {
			if pl.pl.vp != nil && !pl.finished {
				pl.resume = pl.currentPos()
			}
			pl.releasePlayer()
		}
		if p.img != nil {
			p.img.clear()
		}
	}
	a.dropPicture(pluginMode(id))
}

func (a *app) pluginsClose() {
	if a == nil {
		return
	}
	a.stopPluginDevWatch()
	for id, p := range a.plugins {
		a.pluginSuspend(id)
		if p != nil && p.hist != nil {
			_ = p.hist.Flush()
		}
	}
	a.plugins = nil
	if a.pluginReg != nil {
		_ = a.pluginReg.Close()
	}
}

func (p *pluginApp) top() *pluginPage {
	if p == nil || len(p.stack) == 0 {
		return nil
	}
	return p.stack[len(p.stack)-1]
}

func (p *pluginApp) push(pg *pluginPage) {
	if p == nil || pg == nil {
		return
	}
	p.stack = append(p.stack, pg)
}

func (p *pluginApp) inputFocused(c *ui.Context) bool {
	if p == nil {
		return false
	}
	if c.Focused(p.searchBox) || c.Focused(p.ai.inputBox) || c.Focused(p.cookieBox) ||
		c.Focused(p.tl.composerBox) || p.feed.commentInputFocused(c) || p.comic.inputFocused(c) || p.settings.inputFocused(c) {
		return true
	}
	if top := p.top(); top != nil {
		if top.gallery != nil && top.gallery.comments != nil && c.Focused(top.gallery.comments.inputBox) {
			return true
		}
		if top.player != nil && top.player.comments != nil && c.Focused(top.player.comments.inputBox) {
			return true
		}
	}
	return false
}

func (a *app) pluginModalOpen() bool {
	p := a.activePlugin()
	return p != nil && (p.webLogin != nil || p.settings.open || p.comic.sourcesOpen || p.comic.sources.webModal != nil || a.pluginComicHasPendingPrompt(p) || p.authOpen && p.hasCap(plugin.CapCookieAuth))
}

func (a *app) pluginPopFor(p *pluginApp) bool {
	if p == nil || len(p.stack) == 0 {
		return false
	}
	top := p.stack[len(p.stack)-1]
	p.stack[len(p.stack)-1] = nil
	p.stack = p.stack[:len(p.stack)-1]
	if top.gallery != nil && top.gallery.cancel != nil {
		top.gallery.cancel()
	}
	if top.kind == pluginPagePlayer {
		a.pluginStopPlayerFor(p)
	}
	if top.kind == pluginPageReader {
		a.pluginCloseReader(p)
		a.pluginSyncReading(p, false)
	}
	if top.kind == pluginPageComicReader {
		a.pluginComicCloseReader(p, top.comicReader)
	}
	if top.kind == pluginPageComicDetail {
		a.pluginComicCloseDetail(top.comicDetail)
	}
	return true
}

func (a *app) pluginPop() bool {
	return a.pluginPopFor(a.activePlugin())
}

func (a *app) pluginEscape() bool {
	p := a.activePlugin()
	if p != nil && p.webLogin != nil {
		a.pluginDismissLogin(p)
		return true
	}
	if p != nil && p.comic.sources.webModal != nil {
		a.pluginComicCloseWebModal(p)
		return true
	}
	if p != nil && a.pluginComicCancelActivePrompt(p) {
		return true
	}
	if p != nil && p.comic.sourcesOpen {
		p.comic.sourcesOpen = false
		return true
	}
	if p != nil && p.settings.open {
		p.settings.open = false
		return true
	}
	if p != nil && p.authOpen {
		p.authOpen = false
		p.settings.open = false
		p.comic.sourcesOpen = false
		a.pluginComicCloseWebModal(p)
		if top := p.top(); top != nil && top.kind == pluginPageComicReader && top.comicReader != nil {
			a.pluginComicSaveProgress(p, top.comicReader)
		}
		p.stopQR()
		p.closeCookieWebLogin()
		p.cookieWeb.relogin = false
		p.cookieWeb.initialized = false
		a.pluginStopWebSign(p)
		return true
	}
	if a.theater || a.fullScreen() {
		a.setFullScreen(false)
		return true
	}
	if a.fqHosted() {
		return a.fqEscape() // its drawers and popovers first, then out of the book
	}
	if p != nil {
		if top := p.top(); top != nil && top.kind == pluginPageComicReader && top.comicReader != nil {
			if top.comicReader.widthMenuOpen {
				top.comicReader.widthMenuOpen = false
				return true
			}
			if top.comicReader.tocOpen {
				top.comicReader.tocOpen = false
				return true
			}
		}
	}
	if a.pluginFeedEscape(p) {
		return true
	}
	if p != nil && len(p.stack) > 0 {
		a.pluginPopFor(p)
		return true
	}
	return false
}

func (a *app) pluginSelectRootFor(p *pluginApp, root pluginRootKind) {
	if p == nil {
		return
	}
	if !slices.Contains(p.availableRoots(), root) {
		root = p.defaultRoot()
	}
	sameRoot := len(p.stack) == 0 && p.root == root
	for len(p.stack) > 0 {
		a.pluginPopFor(p)
	}
	p.root = root
	if sameRoot {
		a.pluginRefreshRootFor(p)
		return
	}
	a.pluginEnsureLoadedFor(p)
}

func (a *app) pluginRefreshRootFor(p *pluginApp) bool {
	if p == nil || p.inst == nil {
		return false
	}
	switch p.root {
	case pluginRootWaterfall, pluginRootTimeline:
		if ch, ok := p.waterfallChannel(); ok {
			a.pluginWaterfallRefresh(p, ch)
			return true
		}
	case pluginRootFeed:
		if ch, ok := p.feedChannel(); ok {
			p.feed.scrollOwner = ""
			a.pluginFeedLoad(p, ch.ID, false)
			return true
		}
	case pluginRootHome:
		did := false
		if p.hasCap(plugin.CapHome) {
			a.pluginLoadHomeFor(p, false)
			did = true
		}
		if p.hasCap(plugin.CapReader) {
			a.pluginSyncReading(p, true)
			did = true
		}
		return did
	case pluginRootCatalog:
		if p.hasCap(plugin.CapComicSources) {
			a.pluginComicRefreshCatalog(p)
			return true
		}
		if p.hasCap(plugin.CapCatalog) {
			a.pluginLoadCatalogFor(p, false)
			return true
		}
	case pluginRootShortDrama:
		if p.hasCap(plugin.CapShortDrama) {
			a.pluginLoadShortDramaFor(p, false)
			return true
		}
	case pluginRootCalendar:
		if p.hasCap(plugin.CapCalendar) {
			a.pluginLoadCalendarFor(p, true)
			return true
		}
	}
	return false
}

func (a *app) pluginSelectRoot(root pluginRootKind) {
	a.pluginSelectRootFor(a.ensureActivePlugin(), root)
}

func (a *app) pluginEnsureActiveLoaded() {
	if !a.mode.isPlugin() {
		return
	}
	p := a.ensureActivePlugin()
	a.pluginEnsureLoadedFor(p)
	a.pluginCameBack(p)
}

func (a *app) pluginEnsureLoadedFor(p *pluginApp) {
	if p == nil || p.inst == nil {
		return
	}
	if !slices.Contains(p.availableRoots(), p.root) {
		p.root = p.defaultRoot()
	}
	if p.hasCap(plugin.CapWebLogin) {
		if !p.authChecked && !p.authLoading {
			p.authChecked = true
			if session := a.pluginLoginSession(p); session != nil && a.pluginLogoutBlocked(p, session) {
				p.webSession = session
				p.authInfo = plugin.AuthInfo{IsGuest: true}
			} else if session != nil && plugin.UseWebSession(p.inst, pluginWebsite{session}) {
				p.webSession = session
				a.pluginCheckWebLogin(p, nil, 0)
			}
		}
		if p.authLoading || p.logoutBusy {
			return
		}
	} else if p.hasCap(plugin.CapCookieAuth) && !p.authChecked && !p.authLoading {
		a.pluginRefreshAuthFor(p)
	}
	if !pluginIsSocialFeed(p) && !pluginIsFeed(p) && p.manifest.EffectiveGroup() == plugin.GroupVODDrama {
		a.pluginLoadChannelsFor(p, false)
	}
	if top := p.top(); top != nil {
		if top.kind == pluginPagePlayer {
			a.pluginEnsurePlayerResumedFor(p)
		} else if top.kind == pluginPageSearch && top.search != nil && !top.search.loaded && !top.search.loading && top.search.err == "" {
			a.pluginLoadSearchPage(p, top, false)
		}
		return
	}
	switch p.root {
	case pluginRootWaterfall, pluginRootTimeline:
		a.pluginWaterfallEnsure(p)
	case pluginRootFeed:
		a.pluginFeedEnsure(p)
	case pluginRootHome:
		if p.hasCap(plugin.CapHome) && !p.homeLoaded && !p.homeLoading && p.homeErr == "" {
			a.pluginLoadHomeFor(p, false)
		}
	case pluginRootCatalog:
		if p.hasCap(plugin.CapCatalog) && !p.catalog.loaded && !p.catalog.loading && p.catalog.err == "" {
			if !(p.dynChannelsLoading && len(p.manifest.CatalogFilters) == 0) {
				a.pluginLoadCatalogFor(p, false)
			}
		}
	case pluginRootShortDrama:
		if p.hasCap(plugin.CapShortDrama) && !p.shortLoaded && !p.shortLoading && p.shortErr == "" {
			a.pluginLoadShortDramaFor(p, false)
		}
	case pluginRootCalendar:
		if p.hasCap(plugin.CapCalendar) && !p.calLoaded && !p.calLoading && p.calErr == "" {
			a.pluginLoadCalendarFor(p, false)
		}
	}
}

func (a *app) pluginAlive(p *pluginApp) bool {
	return a != nil && p != nil && a.plugins != nil && a.plugins[p.id] == p
}

func (a *app) pluginLoadHomeFor(p *pluginApp, more bool) {
	if p == nil || p.inst == nil || p.homeLoading {
		return
	}
	cursor := ""
	if more {
		if !p.homeHasMore || strings.TrimSpace(p.homeCursor) == "" {
			return
		}
		cursor = p.homeCursor
	} else {
		p.homeGen++
		p.homeSections = nil
		p.homeSecIndex = map[string]int{}
		p.homeCursor = ""
		p.homeHasMore = false
		p.homeLoaded = false
		pluginResetScrollAndSticky(&p.homeScroll, &p.homeSticky)
		p.homeAuto = autoPager{}
		p.homePreload = pluginHomePreload{}
		p.readSync = pluginReadSync{} // another account's, perhaps, after signing in or out
	}
	p.homeLoading = true
	p.homeErr = ""
	gen := p.homeGen
	inst := p.inst
	var comicMgr *comic.Manager
	var comicExploreSrc string
	var comicExploreTab int
	if p.hasCap(plugin.CapComicSources) {
		comicMgr = pluginComicManager(p)
		comicExploreSrc = p.comic.explore.sourceKey
		comicExploreTab = p.comic.explore.tabIdx
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		var (
			feed           plugin.HomeFeed
			err            error
			chosenComicSrc string
			chosenComicTab int
		)
		if comicMgr != nil {
			feed, chosenComicSrc, chosenComicTab, err = pluginComicFetchHomeFeed(ctx, comicMgr, comicExploreSrc, comicExploreTab, cursor, more)
		} else {
			feed, err = inst.HomeFeed(ctx, cursor)
		}
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) || p.homeGen != gen {
				return
			}
			p.homeLoading = false
			if err != nil {
				p.homeErr = err.Error()
				return
			}
			p.homeLoaded = true
			p.homeErr = ""
			if comicMgr != nil && chosenComicSrc != "" {
				p.comic.explore.sourceKey = chosenComicSrc
				p.comic.explore.tabIdx = chosenComicTab
			}
			if p.homeSecIndex == nil {
				p.homeSecIndex = map[string]int{}
			}
			if p.manifest.HomePreload && p.homePreload.seen == nil {
				p.homePreload.seen = make(map[string]bool)
				// A plugin update can opt in while earlier pages are still visible.
				for _, sec := range p.homeSections {
					p.homePreload.cards(sec.Cards, false)
				}
			}
			before := len(p.homePreload.seen)
			addedComicCards := 0
			for _, sec := range feed.Sections {
				key := strings.TrimSpace(sec.ID)
				idx, exists := p.homeSecIndex[key]
				if exists && (!more || (!p.manifest.HomePreload && comicMgr == nil)) {
					continue
				}
				if p.manifest.HomePreload {
					sec.Cards = p.homePreload.cards(sec.Cards, more)
				}
				if len(sec.Cards) == 0 {
					continue
				}
				if exists {
					dst := &p.homeSections[idx]
					if comicMgr != nil {
						var added int
						dst.Cards, added = appendUniqueComicCards(dst.Cards, sec.Cards)
						addedComicCards += added
					} else {
						dst.Cards = append(dst.Cards, sec.Cards...)
					}
					continue
				}
				if key != "" {
					p.homeSecIndex[key] = len(p.homeSections)
				}
				addedComicCards += len(sec.Cards)
				p.homeSections = append(p.homeSections, sec)
			}
			p.homeCursor = strings.TrimSpace(feed.NextCursor)
			p.homeHasMore = feed.HasMore && p.homeCursor != ""
			if comicMgr != nil && more && addedComicCards == 0 {
				p.homeHasMore = false
			}
			p.homePreload.stalled = p.manifest.HomePreload && more &&
				(p.homeCursor == cursor || len(p.homePreload.seen) == before)
			a.pluginFillReading(p)
			if !more {
				a.pluginSyncReading(p, true)
			}
		})
	}()
}

func (a *app) pluginLoadChannelsFor(p *pluginApp, force bool) {
	if p == nil || p.inst == nil {
		return
	}
	if !force && (p.dynChannelsLoaded || p.dynChannelsLoading) {
		return
	}
	p.dynChannelsGen++
	gen := p.dynChannelsGen
	p.dynChannelsLoading = true
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		specs, err := inst.Channels(ctx)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) || p.dynChannelsGen != gen {
				return
			}
			p.dynChannelsLoading = false
			p.dynChannelsLoaded = true
			prevCh := p.activeCatalogCh
			if err == nil {
				p.dynChannels = specs
			}
			chs := p.dynamicCatalogChannels()
			channelChanged := false
			if len(chs) > 0 {
				found := false
				for _, ch := range chs {
					if ch.ID == p.activeCatalogCh {
						found = true
						break
					}
				}
				if !found {
					p.activeCatalogCh = chs[0].ID
					p.resetCatalogFiltersForChannel(chs[0])
					channelChanged = true
				}
			} else if prevCh != "" {
				p.activeCatalogCh = ""
				channelChanged = true
			}
			if p.root == pluginRootCatalog && p.hasCap(plugin.CapCatalog) && (!p.catalog.loaded || channelChanged || force) {
				if p.catalog != nil && p.catalog.loading {
					p.catalog.reset()
				}
				a.pluginLoadCatalogFor(p, false)
			}
		})
	}()
}

func (a *app) pluginLoadCatalogFor(p *pluginApp, more bool) {
	if p == nil || p.inst == nil || p.catalog == nil || p.catalog.loading {
		return
	}
	if p.hasCap(plugin.CapComicSources) {
		if mgr := pluginComicManager(p); mgr != nil {
			a.pluginComicLoadCatalog(p, mgr, more)
			return
		}
	}
	l := p.catalog
	reqPage := 1
	if more {
		if !l.hasMore {
			return
		}
		reqPage = max(1, l.page)
	} else {
		l.reset()
	}
	l.loading = true
	l.err = ""
	gen := l.gen
	var customFilters map[string]string
	for k, v := range p.catFilters {
		switch k {
		case "kind", "genre", "area", "year", "sort":
		default:
			if strings.TrimSpace(v) != "" {
				if customFilters == nil {
					customFilters = map[string]string{}
				}
				customFilters[k] = v
			}
		}
	}
	kindVal := p.catFilters["kind"]
	if ch, ok := p.activeCatalogChannel(); ok {
		kindVal = ch.ID
	}
	q := plugin.BrowseQuery{
		Kind:    kindVal,
		Genre:   p.catFilters["genre"],
		Area:    p.catFilters["area"],
		Year:    p.catFilters["year"],
		Sort:    p.catFilters["sort"],
		Page:    reqPage,
		Limit:   pluginCatalogPageLimit,
		Filters: customFilters,
	}
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		res, err := inst.BrowseCatalog(ctx, q)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) || l.gen != gen {
				return
			}
			l.loading = false
			if err != nil {
				l.err = err.Error()
				return
			}
			l.loaded = true
			l.err = ""
			if aspect := pluginFirstNonEmpty(res.CardAspect, res.Aspect); aspect != "" {
				l.cardAspect = aspect
			}
			added := l.appendUnique(res.Cards)
			l.page = reqPage + 1
			l.hasMore = res.HasMore && added > 0
		})
	}()
}

func (a *app) pluginLoadShortDramaFor(p *pluginApp, more bool) {
	if p == nil || p.inst == nil || p.shortLoading {
		return
	}
	cursor := ""
	if more {
		if !p.shortHasMore || strings.TrimSpace(p.shortCursor) == "" {
			return
		}
		cursor = p.shortCursor
	} else {
		p.shortGen++
		p.shortItems = nil
		p.shortSeen = map[string]bool{}
		p.shortCursor = ""
		p.shortHasMore = false
		p.shortLoaded = false
		p.shortScroll = ui.ScrollState{}
	}
	p.shortLoading = true
	p.shortErr = ""
	gen := p.shortGen
	sortBy := p.shortSort
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		feed, err := inst.ShortDramaFeed(ctx, sortBy, cursor, pluginShortPageLimit)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) || p.shortGen != gen {
				return
			}
			p.shortLoading = false
			if err != nil {
				p.shortErr = err.Error()
				return
			}
			p.shortLoaded = true
			p.shortErr = ""
			if p.shortSeen == nil {
				p.shortSeen = map[string]bool{}
			}
			added := 0
			for _, it := range feed.Items {
				id := strings.TrimSpace(it.Card.ID)
				if id != "" {
					if p.shortSeen[id] {
						continue
					}
					p.shortSeen[id] = true
				}
				p.shortItems = append(p.shortItems, it)
				added++
			}
			p.shortCursor = strings.TrimSpace(feed.NextCursor)
			p.shortHasMore = feed.HasMore && p.shortCursor != "" && added > 0
		})
	}()
}

func (a *app) pluginLoadCalendarFor(p *pluginApp, force bool) {
	if p == nil || p.inst == nil || p.calLoading {
		return
	}
	if force {
		p.calGen++
		p.calDays = nil
		p.calLoaded = false
		p.calScroll = ui.ScrollState{}
	}
	p.calLoading = true
	p.calErr = ""
	gen := p.calGen
	kind := p.calKind
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		days, err := inst.WatchCalendar(ctx, kind)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) || p.calGen != gen {
				return
			}
			p.calLoading = false
			if err != nil {
				p.calErr = err.Error()
				return
			}
			p.calLoaded = true
			p.calErr = ""
			p.calDays = days
		})
	}()
}

func (a *app) pluginSearch(id, raw string) {
	p := a.ensurePlugin(id)
	a.pluginSearchFor(p, raw)
}

func (a *app) pluginSearchFor(p *pluginApp, raw string) {
	q := strings.TrimSpace(raw)
	if p == nil || q == "" {
		return
	}
	p.searchQuery = q
	if itemID, rawURL, sq, ok := p.manifest.MatchOpen(q); ok {
		if itemID != "" && (rawURL != "" || itemID == q) {
			a.pluginOpenCardFor(p, plugin.CatalogCard{ID: itemID, Title: itemID})
			return
		}
		if sq != "" {
			q = sq
			p.searchQuery = sq
		}
	}
	if a.hub != nil {
		a.hub.RecordSearch(q, p.hubSource())
	}
	if top := p.top(); top != nil && (top.kind == pluginPagePlayer || top.kind == pluginPageGallery || top.kind == pluginPageReader) {
		a.pluginPopFor(p)
	}
	// A full list (category, ranking, shelf) is a search page too, but its
	// list wins over a query: a search typed there gets a page of its own.
	if top := p.top(); top != nil && top.kind == pluginPageSearch && top.list == "" {
		top.query = q
		top.title = q
		if top.search == nil {
			top.search = newPluginCardList()
		}
		a.pluginLoadSearchPage(p, top, false)
		return
	}
	pg := &pluginPage{
		kind:   pluginPageSearch,
		title:  q,
		query:  q,
		sort:   onOff(pluginIsTimeline(p), "Top", ""),
		search: newPluginCardList(),
	}
	p.push(pg)
	a.pluginLoadSearchPage(p, pg, false)
}

func (a *app) pluginLoadSearchPage(p *pluginApp, pg *pluginPage, more bool) {
	if p == nil || p.inst == nil || pg == nil || pg.search == nil || pg.search.loading {
		return
	}
	l := pg.search
	reqPage := 1
	if more {
		if !l.hasMore {
			return
		}
		reqPage = max(1, l.page)
	} else {
		l.reset()
	}
	l.loading = true
	l.err = ""
	gen := l.gen
	query, sort, list := pg.query, pg.sort, pg.list
	var explicitBrowse *plugin.BrowseQuery
	if pg.browse != nil {
		cp := *pg.browse
		if len(pg.browse.Filters) > 0 {
			cp.Filters = make(map[string]string, len(pg.browse.Filters))
			for k, v := range pg.browse.Filters {
				cp.Filters[k] = v
			}
		}
		explicitBrowse = &cp
	}
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		bq := plugin.BrowseQuery{Query: query, Sort: sort, Page: reqPage, Limit: pluginCatalogPageLimit}
		if explicitBrowse != nil {
			bq = *explicitBrowse
			bq.Page = reqPage
			if bq.Limit <= 0 {
				bq.Limit = pluginCatalogPageLimit
			}
		} else if list != "" {
			bq = plugin.BrowseQuery{Page: reqPage, Limit: pluginCatalogPageLimit, Filters: map[string]string{"list": list}}
		}
		res, err := inst.BrowseCatalog(ctx, bq)
		cancel()
		if err != nil || reqPage == 1 && len(res.Cards) == 0 {
			log.Printf("%s: search %q%s page %d: %d cards, err %v", p.id, query, list, reqPage, len(res.Cards), err)
		}
		a.post(func() {
			if !a.pluginAlive(p) || l.gen != gen {
				return
			}
			l.loading = false
			if err != nil {
				l.err = err.Error()
				return
			}
			l.loaded = true
			l.err = ""
			if aspect := pluginFirstNonEmpty(res.CardAspect, res.Aspect); aspect != "" {
				l.cardAspect = aspect
			}
			added := l.appendUnique(res.Cards)
			l.page = reqPage + 1
			l.hasMore = res.HasMore && added > 0
		})
	}()
}

func (a *app) pluginSuggestFor(p *pluginApp) {
	if p == nil || p.inst == nil || !p.hasCap(plugin.CapSuggest) {
		return
	}
	p.sugSeq++
	if p.sugTimer != nil {
		p.sugTimer.Stop()
		p.sugTimer = nil
	}
	q := strings.TrimSpace(p.searchQuery)
	if q == "" || q == p.sugFor {
		return
	}
	seq := p.sugSeq
	inst := p.inst
	delay := p.suggestDelay
	if delay <= 0 {
		delay = pluginSuggestDelay
	}
	p.sugTimer = time.AfterFunc(delay, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		items, err := inst.Suggest(ctx, q)
		cancel()
		if err != nil {
			return
		}
		a.post(func() {
			if !a.pluginAlive(p) || p.sugSeq != seq {
				return
			}
			p.suggests = items
			p.sugFor = q
		})
	})
}

func (a *app) pluginRunAISearchFor(p *pluginApp, raw string) {
	if p == nil || !p.hasCap(plugin.CapAISearch) {
		return
	}
	prompt := strings.TrimSpace(raw)
	for len(p.stack) > 0 {
		a.pluginPopFor(p)
	}
	p.root = pluginRootAISearch
	if prompt == "" {
		return
	}
	p.ai.promptDraft = prompt
	if a.hub != nil {
		a.hub.RecordSearch(prompt, p.hubSource())
	}
	if p.inst == nil {
		return
	}
	if p.ai.cancel != nil {
		p.ai.cancel()
		p.ai.cancel = nil
	}
	p.ai.gen++
	gen := p.ai.gen
	ctx, cancel := context.WithTimeout(context.Background(), pluginAISearchTimeout)
	p.ai.cancel = cancel
	p.ai.activePrompt = prompt
	p.ai.answer = ""
	p.ai.cards = nil
	p.ai.loading = true
	p.ai.loaded = false
	p.ai.err = ""
	p.ai.scroll = ui.ScrollState{}
	inst := p.inst
	go func() {
		res, err := inst.AISearch(ctx, prompt, func(delta string) {
			if delta == "" {
				return
			}
			a.post(func() {
				if !a.pluginAlive(p) || p.ai.gen != gen {
					return
				}
				p.ai.answer += delta
			})
		})
		a.post(func() {
			if !a.pluginAlive(p) || p.ai.gen != gen {
				cancel()
				return
			}
			cancel()
			p.ai.cancel = nil
			p.ai.loading = false
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				p.ai.err = err.Error()
				return
			}
			p.ai.loaded = true
			p.ai.err = ""
			if ans := strings.TrimSpace(res.Answer); ans != "" {
				p.ai.answer = ans
			}
			p.ai.cards = res.Cards
			if p.hasCap(plugin.CapCookieAuth) {
				a.pluginRefreshAuthFor(p)
			}
		})
	}()
}

func (a *app) pluginCancelAISearchFor(p *pluginApp) {
	if p == nil {
		return
	}
	if p.ai.cancel != nil {
		p.ai.cancel()
		p.ai.cancel = nil
	}
	p.ai.gen++
	p.ai.loading = false
}

func (a *app) pluginRefreshAuthFor(p *pluginApp) {
	if p == nil || p.inst == nil || p.authLoading || !p.hasCap(plugin.CapCookieAuth) {
		return
	}
	p.authLoading = true
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		info, err := inst.AuthStatus(ctx)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) {
				return
			}
			p.authLoading = false
			p.authChecked = true
			if err == nil {
				p.authInfo = info
			}
		})
	}()
}

var (
	fetchCookieKeyRe = regexp.MustCompile(`(?i)(?:["']cookie["']|\bcookie)\s*:\s*`)
)

type pluginCookieJSONItem struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func joinOrderedCookiePairs(items []pluginCookieJSONItem) string {
	order := make([]string, 0, len(items))
	vals := make(map[string]string, len(items))
	for _, it := range items {
		name := strings.TrimSpace(it.Name)
		val := strings.TrimSpace(it.Value)
		if name == "" {
			continue
		}
		if _, exists := vals[name]; !exists {
			order = append(order, name)
		}
		vals[name] = val
	}
	if len(order) == 0 {
		return ""
	}
	parts := make([]string, 0, len(order))
	for _, name := range order {
		parts = append(parts, name+"="+vals[name])
	}
	return strings.Join(parts, "; ")
}

func extractFetchCookie(s string) string {
	loc := fetchCookieKeyRe.FindStringIndex(s)
	if loc == nil || loc[1] >= len(s) {
		return ""
	}
	rest := s[loc[1]:]
	quote := rest[0]
	if quote != '"' && quote != '\'' {
		return ""
	}
	var b strings.Builder
	escaped := false
	for i := 1; i < len(rest); i++ {
		ch := rest[i]
		if escaped {
			switch ch {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(ch)
			}
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == quote {
			return strings.TrimSpace(b.String())
		}
		b.WriteByte(ch)
	}
	return ""
}

func parseNetscapeCookies(s string, nowUnix int64) (string, bool) {
	low := strings.ToLower(s)
	recognized := strings.Contains(low, "netscape http cookie") ||
		strings.Contains(low, "http cookie file") ||
		strings.Contains(low, "#httponly_")
	var items []pluginCookieJSONItem
	for _, rawLine := range strings.Split(s, "\n") {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if line == "" {
			continue
		}
		if len(line) >= len("#httponly_") && strings.EqualFold(line[:len("#httponly_")], "#httponly_") {
			line = line[len("#httponly_"):]
			recognized = true
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 7 {
			continue
		}
		// Netscape cookies.txt columns 1 and 3 are always TRUE/FALSE; avoid
		// misreading Chrome DevTools Application->Cookies TSV rows as Netscape.
		flag1 := strings.TrimSpace(fields[1])
		flag3 := strings.TrimSpace(fields[3])
		if (!strings.EqualFold(flag1, "true") && !strings.EqualFold(flag1, "false")) ||
			(!strings.EqualFold(flag3, "true") && !strings.EqualFold(flag3, "false")) {
			continue
		}
		recognized = true
		if expStr := strings.TrimSpace(fields[4]); expStr != "" {
			if expFloat, err := strconv.ParseFloat(expStr, 64); err == nil {
				exp := int64(expFloat)
				if exp > 0 && exp <= nowUnix {
					continue
				}
			}
		}
		name := strings.TrimSpace(fields[5])
		val := strings.TrimSpace(strings.Join(fields[6:], "\t"))
		if name == "" {
			continue
		}
		items = append(items, pluginCookieJSONItem{Name: name, Value: val})
	}
	if !recognized {
		return "", false
	}
	return joinOrderedCookiePairs(items), true
}

// pluginCookieFromInput accepts 5 formats:
// 1) Raw "Cookie: k=v; …" or "k=v; …"
// 2) DevTools Copy as cURL (bash or Windows cmd)
// 3) DevTools Copy as fetch / Node.js fetch
// 4) Cookie-Editor / EditThisCookie JSON (array or {"cookies":[...]})
// 5) Netscape cookies.txt (keeping #HttpOnly_ rows and dropping expired rows)
func pluginCookieFromInput(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)

	// 1. Copy as cURL (bash or Windows cmd)
	if strings.HasPrefix(low, "curl ") || strings.HasPrefix(low, "curl.exe ") {
		return extractCurlCookie(s)
	}

	// 1b. Copy as PowerShell (Windows Chrome/Edge DevTools)
	if strings.Contains(low, "invoke-webrequest") || strings.Contains(low, "invoke-restmethod") ||
		strings.Contains(low, "system.net.cookie") || strings.Contains(low, "webrequestsession") {
		return extractPowerShellCookie(s)
	}

	// 2. Copy as fetch / Node.js fetch
	if strings.HasPrefix(low, "fetch(") || strings.HasPrefix(low, "await fetch(") {
		return extractFetchCookie(s)
	}

	// 3. Cookie-Editor / EditThisCookie JSON
	if strings.HasPrefix(s, "[") {
		var items []pluginCookieJSONItem
		if err := json.Unmarshal([]byte(s), &items); err == nil {
			return joinOrderedCookiePairs(items)
		}
	} else if strings.HasPrefix(s, "{") {
		var wrap struct {
			Cookies []pluginCookieJSONItem `json:"cookies"`
			Cookie  string                 `json:"cookie"`
		}
		if err := json.Unmarshal([]byte(s), &wrap); err == nil {
			if wrap.Cookies != nil {
				return joinOrderedCookiePairs(wrap.Cookies)
			}
			if c := strings.TrimSpace(wrap.Cookie); c != "" {
				return c
			}
		}
	}

	// 4. Netscape cookies.txt or DevTools Application->Cookies TSV
	if parsed, ok := parseNetscapeCookies(s, time.Now().Unix()); ok {
		return parsed
	}
	if parsed, ok := parseDevToolsCookiesTSV(s); ok {
		return parsed
	}

	// 5. Multi-line HTTP Request Headers block (e.g. DevTools Headers copy)
	if strings.Contains(s, "\n") {
		if h := extractMultilineHeaderCookie(s); h != "" {
			return h
		}
	}

	// 6. Raw Cookie header or k=v; ...
	if len(s) >= len("cookie:") && strings.EqualFold(s[:len("cookie:")], "cookie:") {
		s = strings.TrimSpace(s[len("cookie:"):])
	}
	if (strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`)) ||
		(strings.HasPrefix(s, `'`) && strings.HasSuffix(s, `'`)) {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// pluginReloadAfterAuth resets cached home and waterfall state and immediately
// reloads the visible view so signing in or out refreshes timelines right away.
func (a *app) pluginReloadAfterAuth(p *pluginApp) {
	if p == nil {
		return
	}
	p.homeLoaded = false
	p.homeErr = ""
	p.homeSections = nil
	p.homeSecIndex = map[string]int{}
	p.homeCursor = ""
	p.homeHasMore = false
	p.homeScroll = ui.ScrollState{}
	p.homeAuto = autoPager{}
	p.homePreload = pluginHomePreload{}
	p.readSync = pluginReadSync{}

	if pluginIsFeed(p) {
		a.pluginFeedOnAuthChanged(p)
		a.pluginReopenFailedBook(p)
		return
	}

	if pluginIsSocialFeed(p) {
		for _, l := range p.wf.lists {
			if l != nil {
				l.reset()
			}
		}
		pluginResetWaterfallForAuth(p)
		p.wf.scroll = ui.ScrollState{}
		p.tl.transOverride = nil
		p.tl.transFetched = nil
		p.tl.transBusy = nil
		p.tl.transErr = nil
	} else if p.catalog != nil {
		p.catalog.reset()
	}

	if top := p.top(); top != nil {
		if top.kind == pluginPageSearch && top.search != nil {
			top.search.reset()
			a.pluginLoadSearchPage(p, top, false)
			if top.user != nil {
				a.pluginLoadUserProfile(p, top.user)
			}
		}
	} else if pluginIsSocialFeed(p) {
		a.pluginWaterfallEnsure(p)
	} else {
		switch p.root {
		case pluginRootCatalog:
			if p.hasCap(plugin.CapCatalog) {
				a.pluginLoadCatalogFor(p, false)
			}
		case pluginRootShortDrama:
			if p.hasCap(plugin.CapShortDrama) {
				a.pluginLoadShortDramaFor(p, false)
			}
		case pluginRootCalendar:
			if p.hasCap(plugin.CapCalendar) {
				a.pluginLoadCalendarFor(p, true)
			}
		default:
			if p.hasCap(plugin.CapHome) {
				a.pluginLoadHomeFor(p, false)
			}
		}
	}

	if !pluginIsSocialFeed(p) && p.hasCap(plugin.CapHome) && p.top() != nil {
		a.pluginLoadHomeFor(p, false)
	}
	a.pluginReopenFailedBook(p)
}

func (a *app) pluginImportCookieFor(p *pluginApp, raw string) {
	if p == nil || p.inst == nil || p.importing || !p.hasCap(plugin.CapCookieAuth) {
		return
	}
	if strings.TrimSpace(raw) == "" {
		p.authErr = "请先粘贴 Cookie 或 cURL 命令"
		return
	}
	trimmed := pluginCookieFromInput(raw)
	if trimmed == "" {
		low := strings.ToLower(strings.TrimSpace(raw))
		if strings.HasPrefix(low, "curl ") || strings.HasPrefix(low, "curl.exe ") {
			p.authErr = "这段 cURL 里没有 Cookie，请复制一个已登录状态下的请求"
		} else {
			p.authErr = "未解析到有效 Cookie，请检查粘贴内容或导出文件"
		}
		return
	}
	p.importing = true
	p.authErr = ""
	inst := p.inst
	label := p.displayLabel()
	go func() {
		err := inst.ImportCookie(trimmed)
		var info plugin.AuthInfo
		var statusErr error
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			info, statusErr = inst.AuthStatus(ctx)
			cancel()
		}
		a.post(func() {
			if !a.pluginAlive(p) {
				return
			}
			p.importing = false
			if err != nil {
				p.authErr = strings.TrimPrefix(err.Error(), "Error: ") // a script's thrown Error
				return
			}
			if statusErr == nil && !info.SignedIn && pluginSupportsCookieWebLogin(p.manifest) {
				p.authErr = "登录凭证无效或已过期，请重新登录"
				return
			}
			p.cookieDraft = ""
			p.authChecked = true
			if statusErr == nil {
				p.authInfo = info
			} else {
				p.authInfo.SignedIn = true
			}
			if pluginQRCapable(p) || pluginWebSignCapable(p) {
				a.pluginSignedIn(p, pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID))
				return
			}
			p.authOpen = false
			p.comic.sourcesOpen = false
			if top := p.top(); top != nil && top.kind == pluginPageComicReader && top.comicReader != nil {
				a.pluginComicSaveProgress(p, top.comicReader)
			}
			p.closeCookieWebLogin()
			p.cookieWeb.relogin = false
			p.cookieWeb.initialized = false
			if pluginSupportsCookieWebLogin(p.manifest) {
				acct := pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID)
				if acct != "" {
					a.toast = "已登录" + label + "：" + acct
				} else {
					a.toast = "已登录" + label
				}
			} else {
				a.toast = fmt.Sprintf("已导入 %s 会话 Cookie", label)
			}
			a.pluginReloadAfterAuth(p)
		})
	}()
}

func pluginResetWaterfallForAuth(p *pluginApp) {
	if p == nil {
		return
	}
	p.wf.chans = nil
	p.wf.chansAuth = 0
	p.wf.chansBusy = false
	p.wf.lists = nil
	p.wf.notes = nil
	p.wf.insMeProf = nil
	p.wf.insUserMediaTab = nil
	p.wf.scrollOwner = ""
	if !p.authInfo.SignedIn && p.wf.chanID == "me" {
		p.wf.chanID = ""
	}
}

func (a *app) pluginLogoutFor(p *pluginApp) {
	if p == nil || p.inst == nil || p.logoutBusy || !p.hasCap(plugin.CapCookieAuth) {
		return
	}
	a.pluginStopWebSign(p)
	p.logoutBusy = true
	p.authErr = ""
	p.closeCookieWebLogin()
	inst := p.inst
	label := p.displayLabel()
	var webDomain string
	if pluginWebSignCapable(p) {
		_, webDomain, _ = pluginWebSignSpec(p.manifest)
	}
	proxySess := a.overseas.session
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := inst.Logout(ctx)
		cancel()
		if err == nil {
			a.pluginClearWebQRAuthCookies(p)
			if webDomain != "" {
				clearOverseasCookies(proxySess, webDomain)
			}
		}
		a.post(func() {
			if !a.pluginAlive(p) {
				return
			}
			p.logoutBusy = false
			if err != nil {
				p.authErr = err.Error()
				return
			}
			p.authInfo = plugin.AuthInfo{}
			p.authChecked = true
			p.authOpen = false
			p.comic.sourcesOpen = false
			if top := p.top(); top != nil && top.kind == pluginPageComicReader && top.comicReader != nil {
				a.pluginComicSaveProgress(p, top.comicReader)
			}
			p.cookieWeb.relogin = false
			p.cookieWeb.initialized = false
			a.pluginClearCookieWebSessions(p)
			if p.hasCap(plugin.CapAISearch) || pluginWebSignCapable(p) {
				a.toast = fmt.Sprintf("已退出 %s 会话", label)
			} else {
				a.toast = "已退出登录，恢复访客模式"
			}
			a.pluginReloadAfterAuth(p)
			a.pluginRefreshAuthFor(p)
		})
	}()
}

func (a *app) pluginAccountRow(c *ui.Context, m plugin.Manifest, row func(string, string, func())) {
	if !m.HasCapability(plugin.CapCookieAuth) {
		return
	}
	id := strings.TrimSpace(m.ID)
	label := pluginDisplayLabel(m)
	qr := m.HasCapability(plugin.CapQRLogin) // signs in in its QR dialog (a paste there too with cookie_auth)
	_, _, hasWebSign := pluginWebSignSpec(m)
	webCookie := pluginSupportsCookieWebLogin(m)
	accountLike := qr || webCookie || hasWebSign
	// Passive read only: never call ensurePlugin() while rendering settings.
	who := onOff(accountLike, "未登录", onOff(m.HasCapability(plugin.CapAISearch), "匿名直连（免登录可看全库影视与短剧）", "访客模式（可导入 Cookie 解锁完整内容）"))
	signedIn := false
	var loaded *pluginApp
	if a.plugins != nil {
		loaded = a.plugins[id]
	}
	if loaded != nil && loaded.authInfo.SignedIn {
		signedIn = true
		who = pluginFirstNonEmpty(loaded.authInfo.Nickname, onOff(accountLike, "已登录", "已导入会话 Cookie"))
		if loaded.authInfo.QuotaMax > 0 {
			who += fmt.Sprintf(" · 额度 %d / %d", loaded.authInfo.QuotaUsed, loaded.authInfo.QuotaMax)
		}
	}
	row(onOff(accountLike, label+"账号", label+"会话"), who, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if accountLike && !signedIn {
				if ui.Button(c.Key("plugin-settings-qr:"+id), tl("登录"+label)).Clicked() {
					a.settingsOpen = false
					a.switchMode(pluginMode(id))
					a.pluginOpenAuth(a.ensurePlugin(id))
				}
			} else if !accountLike && ui.Button(c.Key("plugin-settings-cookie:"+id), tl("导入 Cookie")).Clicked() {
				a.settingsOpen = false
				a.switchMode(pluginMode(id))
				if p := a.ensurePlugin(id); p != nil {
					p.authOpen = true
					p.authErr = ""
				}
			}
			if signedIn && loaded != nil {
				if ui.Button(c.Key("plugin-settings-logout:"+id), tl(onOff(accountLike, "退出登录", "退出会话"))).Clicked() {
					a.settingsOpen = false
					a.pluginLogoutFor(loaded)
				}
			}
		})
	})
}

func pluginFirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func pluginKindLabel(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "movie":
		return "电影"
	case "series":
		return "剧集"
	case "anime":
		return "动漫"
	case "variety":
		return "综艺"
	case "short_drama":
		return "短剧"
	case "radio":
		return "电台"
	case "comic":
		return "漫画"
	case plugin.ContentKindGallery:
		return "图文"
	default:
		return ""
	}
}

func pluginClipboardText() string {
	return pluginAuthClipboardReadFn()
}
