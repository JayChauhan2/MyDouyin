package plugin

import (
	"bytes"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"

	"douyin/internal/media"
)

const maxPreviewSheetSide = 8192

// PreviewVideo describes an optional short hover-preview video clip for a card (#1279).
type PreviewVideo struct {
	URL         string            `json:"url,omitempty"`
	URLKind     string            `json:"url_kind,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	DurationSec float64           `json:"duration_sec,omitempty"`
}

// UnmarshalJSON accepts either a plain preview video URL string or an object
// with snake_case / camelCase keys.
func (v *PreviewVideo) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*v = PreviewVideo{}
		return nil
	}
	if trimmed[0] == '"' {
		var raw string
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return err
		}
		*v = PreviewVideo{URL: strings.TrimSpace(raw)}
		return nil
	}
	type alias PreviewVideo
	var wire struct {
		alias
		URLKindCamel     string  `json:"urlKind,omitempty"`
		DurationSecCamel float64 `json:"durationSec,omitempty"`
		Duration         float64 `json:"duration,omitempty"`
	}
	if err := json.Unmarshal(trimmed, &wire); err != nil {
		return err
	}
	out := PreviewVideo(wire.alias)
	out.URL = strings.TrimSpace(out.URL)
	if out.URLKind == "" {
		out.URLKind = strings.TrimSpace(wire.URLKindCamel)
	}
	if out.DurationSec <= 0 {
		if wire.DurationSecCamel > 0 {
			out.DurationSec = wire.DurationSecCamel
		} else if wire.Duration > 0 {
			out.DurationSec = wire.Duration
		}
	}
	*v = out
	return nil
}

// PreviewFrame is one timestamped preview frame image URL (#1279).
type PreviewFrame struct {
	URL     string  `json:"url"`
	TimeSec float64 `json:"time_sec,omitempty"`
	Width   int     `json:"width,omitempty"`
	Height  int     `json:"height,omitempty"`
}

// UnmarshalJSON accepts snake_case and camelCase keys on PreviewFrame.
func (f *PreviewFrame) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = PreviewFrame{}
		return nil
	}
	if trimmed[0] == '"' {
		var raw string
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return err
		}
		*f = PreviewFrame{URL: strings.TrimSpace(raw)}
		return nil
	}
	type alias PreviewFrame
	var wire struct {
		alias
		TimeSecCamel float64 `json:"timeSec,omitempty"`
		Time         float64 `json:"time,omitempty"`
		W            int     `json:"w,omitempty"`
		H            int     `json:"h,omitempty"`
	}
	if err := json.Unmarshal(trimmed, &wire); err != nil {
		return err
	}
	out := PreviewFrame(wire.alias)
	out.URL = strings.TrimSpace(out.URL)
	if out.TimeSec == 0 {
		if wire.TimeSecCamel != 0 {
			out.TimeSec = wire.TimeSecCamel
		} else if wire.Time != 0 {
			out.TimeSec = wire.Time
		}
	}
	if out.Width == 0 && wire.W > 0 {
		out.Width = wire.W
	}
	if out.Height == 0 && wire.H > 0 {
		out.Height = wire.H
	}
	*f = out
	return nil
}

// PreviewSprites describes seekbar thumbnail / storyboard preview frames (#1279).
// A plugin may provide any of three shapes:
//  1. Sprite sheets: URLs (or URL) + Cols, Rows, Width, Height + IntervalSec/IntervalMs (or TimesSec).
//  2. Individual timestamped frames: Frames ([]PreviewFrame), or URLs with Cols<=1, Rows<=1.
//  3. Storyboard spec string: Spec (YouTube playerStoryboardSpecRenderer format).
type PreviewSprites struct {
	URL         string            `json:"url,omitempty"`
	URLs        []string          `json:"urls,omitempty"`
	Count       int               `json:"count,omitempty"`
	Cols        int               `json:"cols,omitempty"`
	Rows        int               `json:"rows,omitempty"`
	Width       int               `json:"width,omitempty"`
	Height      int               `json:"height,omitempty"`
	IntervalSec float64           `json:"interval_sec,omitempty"`
	IntervalMs  int               `json:"interval_ms,omitempty"`
	TimesSec    []float64         `json:"times_sec,omitempty"`
	Spec        string            `json:"spec,omitempty"`
	Frames      []PreviewFrame    `json:"frames,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
}

// UnmarshalJSON accepts a storyboard object (snake_case or camelCase), a raw
// array of frame objects / URL strings, or a plain storyboard spec / URL string.
func (p *PreviewSprites) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*p = PreviewSprites{}
		return nil
	}
	switch trimmed[0] {
	case '"':
		var raw string
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return err
		}
		raw = strings.TrimSpace(raw)
		if strings.Contains(raw, "|") && strings.Contains(raw, "#") {
			*p = PreviewSprites{Spec: raw}
		} else {
			*p = PreviewSprites{URL: raw}
		}
		return nil
	case '[':
		var frames []PreviewFrame
		if err := json.Unmarshal(trimmed, &frames); err != nil {
			return err
		}
		*p = PreviewSprites{Frames: frames}
		return nil
	}

	type alias PreviewSprites
	var wire struct {
		alias
		Image             string         `json:"image,omitempty"`
		Images            []string       `json:"images,omitempty"`
		Sheets            []string       `json:"sheets,omitempty"`
		N                 int            `json:"n,omitempty"`
		Total             int            `json:"total,omitempty"`
		Columns           int            `json:"columns,omitempty"`
		ImgXLen           int            `json:"img_x_len,omitempty"`
		ImgYLen           int            `json:"img_y_len,omitempty"`
		TileWidth         int            `json:"tile_width,omitempty"`
		TileWidthCamel    int            `json:"tileWidth,omitempty"`
		FrameWidth        int            `json:"frame_width,omitempty"`
		FrameWidthCamel   int            `json:"frameWidth,omitempty"`
		W                 int            `json:"w,omitempty"`
		ImgXSize          int            `json:"img_x_size,omitempty"`
		TileHeight        int            `json:"tile_height,omitempty"`
		TileHeightCamel   int            `json:"tileHeight,omitempty"`
		FrameHeight       int            `json:"frame_height,omitempty"`
		FrameHeightCamel  int            `json:"frameHeight,omitempty"`
		H                 int            `json:"h,omitempty"`
		ImgYSize          int            `json:"img_y_size,omitempty"`
		IntervalSecCamel  float64        `json:"intervalSec,omitempty"`
		Interval          float64        `json:"interval,omitempty"`
		IntervalMsCamel   int            `json:"intervalMs,omitempty"`
		TimesSecCamel     []float64      `json:"timesSec,omitempty"`
		Times             []float64      `json:"times,omitempty"`
		Index             []float64      `json:"index,omitempty"`
		StoryboardSpec    string         `json:"storyboard_spec,omitempty"`
		StoryboardSpecCam string         `json:"storyboardSpec,omitempty"`
		Items             []PreviewFrame `json:"items,omitempty"`
	}
	if err := json.Unmarshal(trimmed, &wire); err != nil {
		return err
	}
	out := PreviewSprites(wire.alias)
	if out.URL == "" {
		out.URL = strings.TrimSpace(wire.Image)
	}
	if len(out.URLs) == 0 {
		switch {
		case len(wire.Images) > 0:
			out.URLs = wire.Images
		case len(wire.Sheets) > 0:
			out.URLs = wire.Sheets
		}
	}
	if out.Count == 0 {
		out.Count = firstPositiveInt(wire.N, wire.Total)
	}
	if out.Cols == 0 {
		out.Cols = firstPositiveInt(wire.Columns, wire.ImgXLen)
	}
	if out.Rows == 0 {
		out.Rows = firstPositiveInt(wire.ImgYLen)
	}
	if out.Width == 0 {
		out.Width = firstPositiveInt(wire.TileWidth, wire.TileWidthCamel, wire.FrameWidth, wire.FrameWidthCamel, wire.W, wire.ImgXSize)
	}
	if out.Height == 0 {
		out.Height = firstPositiveInt(wire.TileHeight, wire.TileHeightCamel, wire.FrameHeight, wire.FrameHeightCamel, wire.H, wire.ImgYSize)
	}
	if out.IntervalSec == 0 {
		if wire.IntervalSecCamel > 0 {
			out.IntervalSec = wire.IntervalSecCamel
		} else if wire.Interval > 0 {
			out.IntervalSec = wire.Interval
		}
	}
	if out.IntervalMs == 0 && wire.IntervalMsCamel > 0 {
		out.IntervalMs = wire.IntervalMsCamel
	}
	if len(out.TimesSec) == 0 {
		switch {
		case len(wire.TimesSecCamel) > 0:
			out.TimesSec = wire.TimesSecCamel
		case len(wire.Times) > 0:
			out.TimesSec = wire.Times
		case len(wire.Index) > 0:
			out.TimesSec = wire.Index
		}
	}
	if out.Spec == "" {
		if strings.TrimSpace(wire.StoryboardSpec) != "" {
			out.Spec = strings.TrimSpace(wire.StoryboardSpec)
		} else {
			out.Spec = strings.TrimSpace(wire.StoryboardSpecCam)
		}
	}
	if len(out.Frames) == 0 && len(wire.Items) > 0 {
		out.Frames = wire.Items
	}
	*p = out
	return nil
}

func firstPositiveInt(vals ...int) int {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}

// UnmarshalJSON on CatalogCard accepts canonical snake_case fields as well as
// camelCase preview aliases (previewUrl, previewHeaders, previewImages, etc.).
func (c *CatalogCard) UnmarshalJSON(data []byte) error {
	type alias CatalogCard
	var wire struct {
		alias
		PreviewURLCamel     string            `json:"previewUrl,omitempty"`
		PreviewURLKindCamel string            `json:"previewUrlKind,omitempty"`
		PreviewHeadersCamel map[string]string `json:"previewHeaders,omitempty"`
		PreviewImagesCamel  []string          `json:"previewImages,omitempty"`
		PreviewVideoCamel   *PreviewVideo     `json:"previewVideo,omitempty"`
		PreviewSpritesCamel *PreviewSprites   `json:"previewSprites,omitempty"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	out := CatalogCard(wire.alias)
	if out.PreviewURL == "" {
		out.PreviewURL = strings.TrimSpace(wire.PreviewURLCamel)
	}
	if out.PreviewURLKind == "" {
		out.PreviewURLKind = strings.TrimSpace(wire.PreviewURLKindCamel)
	}
	if len(out.PreviewHeaders) == 0 && len(wire.PreviewHeadersCamel) > 0 {
		out.PreviewHeaders = wire.PreviewHeadersCamel
	}
	if len(out.PreviewImages) == 0 && len(wire.PreviewImagesCamel) > 0 {
		out.PreviewImages = wire.PreviewImagesCamel
	}
	if out.PreviewVideo == nil && wire.PreviewVideoCamel != nil {
		out.PreviewVideo = wire.PreviewVideoCamel
	}
	if out.PreviewSprites == nil && wire.PreviewSpritesCamel != nil {
		out.PreviewSprites = wire.PreviewSpritesCamel
	}
	*c = out
	return nil
}

// UnmarshalJSON on LineOption accepts camelCase previewSprites in addition to
// canonical snake_case preview_sprites / storyboard / thumbnails.
func (l *LineOption) UnmarshalJSON(data []byte) error {
	type alias LineOption
	var wire struct {
		alias
		PreviewSpritesCamel *PreviewSprites `json:"previewSprites,omitempty"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	out := LineOption(wire.alias)
	if out.PreviewSprites == nil && wire.PreviewSpritesCamel != nil {
		out.PreviewSprites = wire.PreviewSpritesCamel
	}
	*l = out
	return nil
}

// UnmarshalJSON on ResolvedStream accepts camelCase previewSprites in addition
// to canonical snake_case preview_sprites / storyboard / thumbnails.
func (r *ResolvedStream) UnmarshalJSON(data []byte) error {
	type alias ResolvedStream
	var wire struct {
		alias
		PreviewSpritesCamel *PreviewSprites `json:"previewSprites,omitempty"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	out := ResolvedStream(wire.alias)
	if out.PreviewSprites == nil && wire.PreviewSpritesCamel != nil {
		out.PreviewSprites = wire.PreviewSpritesCamel
	}
	*r = out
	return nil
}

// EffectivePreviewVideo returns the resolved hover-preview video clip for c,
// merging PreviewURL/PreviewURLKind/PreviewHeaders with PreviewVideo.
func (c CatalogCard) EffectivePreviewVideo() (PreviewVideo, bool) {
	var out PreviewVideo
	if c.PreviewVideo != nil {
		out = *c.PreviewVideo
		out.URL = strings.TrimSpace(out.URL)
		out.URLKind = strings.TrimSpace(out.URLKind)
		if len(c.PreviewVideo.Headers) > 0 {
			out.Headers = cloneStringMap(c.PreviewVideo.Headers)
		}
	}
	if u := strings.TrimSpace(c.PreviewURL); u != "" {
		out.URL = u
	}
	if k := strings.TrimSpace(c.PreviewURLKind); k != "" {
		out.URLKind = k
	}
	if len(c.PreviewHeaders) > 0 {
		merged := make(map[string]string, len(c.PreviewHeaders)+len(out.Headers))
		for k, v := range c.PreviewHeaders {
			merged[k] = v
		}
		for k, v := range out.Headers {
			merged[k] = v
		}
		out.Headers = merged
	}
	return out, out.URL != ""
}

// EffectivePreviewImages returns the non-empty hover-preview frame image URLs on c.
func (c CatalogCard) EffectivePreviewImages() []string {
	if len(c.PreviewImages) == 0 {
		return nil
	}
	out := make([]string, 0, len(c.PreviewImages))
	for _, u := range c.PreviewImages {
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, u)
		}
	}
	return out
}

// HasHoverPreview reports whether c carries any hover-preview media (video,
// frame images, or sprite sheet).
func (c CatalogCard) HasHoverPreview() bool {
	if _, ok := c.EffectivePreviewVideo(); ok {
		return true
	}
	if len(c.EffectivePreviewImages()) > 0 {
		return true
	}
	return c.PreviewSprites.HasAny()
}

// EffectivePreviewSprites returns the first valid seekbar preview sprite spec
// on this line option.
func (l LineOption) EffectivePreviewSprites() *PreviewSprites {
	for _, cand := range []*PreviewSprites{l.PreviewSprites, l.Storyboard, l.Thumbnails} {
		if cand.HasAny() {
			return cand
		}
	}
	return nil
}

// EffectivePreviewSprites returns the seekbar preview sprite spec for r,
// checking stream-level fields first and then falling back to the active line.
func (r ResolvedStream) EffectivePreviewSprites() *PreviewSprites {
	for _, cand := range []*PreviewSprites{r.PreviewSprites, r.Storyboard, r.Thumbnails} {
		if cand.HasAny() {
			return cand
		}
	}
	streamURL := strings.TrimSpace(r.StreamURL)
	if streamURL != "" {
		for _, ln := range r.Lines {
			if strings.TrimSpace(ln.URL) == streamURL {
				if ps := ln.EffectivePreviewSprites(); ps != nil {
					return ps
				}
			}
		}
	}
	for _, ln := range r.Lines {
		if ps := ln.EffectivePreviewSprites(); ps != nil {
			return ps
		}
	}
	return nil
}

// HasAny reports whether p declares at least one usable preview source.
func (p *PreviewSprites) HasAny() bool {
	if p == nil {
		return false
	}
	if strings.TrimSpace(p.Spec) != "" || strings.TrimSpace(p.URL) != "" {
		return true
	}
	for _, u := range p.URLs {
		if strings.TrimSpace(u) != "" {
			return true
		}
	}
	for _, fr := range p.Frames {
		if strings.TrimSpace(fr.URL) != "" {
			return true
		}
	}
	return false
}

func (p *PreviewSprites) collectSheetURLs() []string {
	if p == nil {
		return nil
	}
	var out []string
	for _, u := range p.URLs {
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		if u := strings.TrimSpace(p.URL); u != "" {
			out = []string{u}
		}
	}
	return out
}

func (p *PreviewSprites) collectFrames() []PreviewFrame {
	if p == nil || len(p.Frames) == 0 {
		return nil
	}
	out := make([]PreviewFrame, 0, len(p.Frames))
	hasTimes := false
	for _, fr := range p.Frames {
		u := strings.TrimSpace(fr.URL)
		if u == "" {
			continue
		}
		fr.URL = u
		if fr.TimeSec > 0 {
			hasTimes = true
		}
		out = append(out, fr)
	}
	if hasTimes && len(out) > 1 {
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].TimeSec < out[j].TimeSec
		})
	}
	return out
}

func previewDurationFromSec(sec float64) time.Duration {
	if sec <= 0 || math.IsNaN(sec) || math.IsInf(sec, 0) {
		return 0
	}
	return time.Duration(sec * float64(time.Second))
}

func (p *PreviewSprites) intervalFor(count int, dur time.Duration) time.Duration {
	if p.IntervalMs > 0 {
		return time.Duration(p.IntervalMs) * time.Millisecond
	}
	if p.IntervalSec > 0 && !math.IsNaN(p.IntervalSec) && !math.IsInf(p.IntervalSec, 0) {
		return time.Duration(p.IntervalSec * float64(time.Second))
	}
	if dur > 0 && count > 0 {
		if iv := dur / time.Duration(count); iv > 0 {
			return iv
		}
	}
	return 0
}

func (p *PreviewSprites) timesDurations() []time.Duration {
	if p == nil || len(p.TimesSec) == 0 {
		return nil
	}
	out := make([]time.Duration, len(p.TimesSec))
	for i, s := range p.TimesSec {
		out[i] = previewDurationFromSec(s)
	}
	return out
}

// ToMediaFrames converts p into Desktop's *media.Frames sprite-sheet structure.
// It returns nil when p is empty, invalid, exceeds maxPreviewSheetSide, or
// holds unsized individual frame URLs (which callers resolve via WholeFrameURLAt).
func (p *PreviewSprites) ToMediaFrames(dur time.Duration) *media.Frames {
	if !p.HasAny() {
		return nil
	}
	if spec := strings.TrimSpace(p.Spec); spec != "" {
		if f := media.StoryboardFrames(spec, dur, 480); f != nil {
			return f
		}
	}
	if frames := p.collectFrames(); len(frames) > 0 {
		w, h := p.Width, p.Height
		for _, fr := range frames {
			if fr.Width > 0 && fr.Height > 0 {
				w, h = fr.Width, fr.Height
				break
			}
		}
		if w <= 0 || h <= 0 || w > maxPreviewSheetSide || h > maxPreviewSheetSide {
			return nil
		}
		urls := make([]string, len(frames))
		var times []time.Duration
		hasTimes := false
		for i, fr := range frames {
			urls[i] = fr.URL
			if fr.TimeSec > 0 {
				hasTimes = true
			}
		}
		if hasTimes {
			times = make([]time.Duration, len(frames))
			for i, fr := range frames {
				times[i] = previewDurationFromSec(fr.TimeSec)
			}
		} else if ts := p.timesDurations(); len(ts) > 0 {
			times = ts
		}
		var interval time.Duration
		if len(times) == 0 {
			interval = p.intervalFor(len(urls), dur)
			if interval <= 0 {
				interval = time.Second
			}
		}
		n := len(urls)
		if len(times) > 0 && n > len(times) {
			n = len(times)
		}
		f := &media.Frames{
			URLs:     urls,
			N:        n,
			Cols:     1,
			Rows:     1,
			W:        w,
			H:        h,
			Interval: interval,
			Times:    times,
		}
		if _, _, _, _, _, ok := f.At(0); ok {
			return f
		}
		return nil
	}

	urls := p.collectSheetURLs()
	if len(urls) == 0 {
		return nil
	}
	cols, rows := p.Cols, p.Rows
	if cols <= 0 && rows <= 0 {
		cols, rows = 1, 1
	} else if cols <= 0 {
		cols = 1
	} else if rows <= 0 {
		rows = 1
	}
	w, h := p.Width, p.Height
	if w <= 0 || h <= 0 || cols*w > maxPreviewSheetSide || rows*h > maxPreviewSheetSide {
		return nil
	}
	maxN := len(urls) * cols * rows
	n := p.Count
	if n <= 0 || n > maxN {
		n = maxN
	}
	times := p.timesDurations()
	var interval time.Duration
	if len(times) > 0 {
		// Handle Bilibili-style leading sentinel 0 when len(times) == n+1 and
		// the first two entries are both 0.
		if len(times) == n+1 && times[0] == 0 && times[1] == 0 {
			times = times[1:]
		}
		if n > len(times) {
			n = len(times)
		}
	} else {
		interval = p.intervalFor(n, dur)
		if interval <= 0 {
			interval = 5 * time.Second
		}
	}
	f := &media.Frames{
		URLs:     urls,
		N:        n,
		Cols:     cols,
		Rows:     rows,
		W:        w,
		H:        h,
		Interval: interval,
		Times:    times,
	}
	if _, _, _, _, _, ok := f.At(0); !ok {
		return nil
	}
	return f
}

// WholeFrameURLAt resolves the individual image URL for moment d when p holds
// standalone frame URLs (Frames or single-cell URLs without sprite dimensions).
func (p *PreviewSprites) WholeFrameURLAt(d, dur time.Duration) (string, bool) {
	if !p.HasAny() {
		return "", false
	}
	if d < 0 {
		d = 0
	}
	if frames := p.collectFrames(); len(frames) > 0 {
		hasTimes := false
		for _, fr := range frames {
			if fr.TimeSec > 0 {
				hasTimes = true
				break
			}
		}
		var idx int
		switch {
		case hasTimes:
			idx = sort.Search(len(frames), func(i int) bool {
				return previewDurationFromSec(frames[i].TimeSec) > d
			}) - 1
		case len(p.TimesSec) > 0:
			ts := p.timesDurations()
			idx = sort.Search(len(ts), func(i int) bool { return ts[i] > d }) - 1
		default:
			if iv := p.intervalFor(len(frames), dur); iv > 0 {
				idx = int(d / iv)
			}
		}
		idx = min(max(idx, 0), len(frames)-1)
		return frames[idx].URL, frames[idx].URL != ""
	}
	if p.Cols > 1 || p.Rows > 1 {
		return "", false
	}
	urls := p.collectSheetURLs()
	if len(urls) == 0 {
		return "", false
	}
	var idx int
	if ts := p.timesDurations(); len(ts) > 0 {
		idx = sort.Search(len(ts), func(i int) bool { return ts[i] > d }) - 1
	} else if iv := p.intervalFor(len(urls), dur); iv > 0 {
		idx = int(d / iv)
	}
	idx = min(max(idx, 0), len(urls)-1)
	return urls[idx], urls[idx] != ""
}

// WholeFrameURLAtFraction picks a standalone frame URL by normalized [0,1]
// scrub position (used for hover preview on cards when duration is unknown).
func (p *PreviewSprites) WholeFrameURLAtFraction(frac float32) (string, bool) {
	if !p.HasAny() {
		return "", false
	}
	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}
	if frames := p.collectFrames(); len(frames) > 0 {
		idx := min(len(frames)-1, int(frac*float32(len(frames))))
		return frames[idx].URL, frames[idx].URL != ""
	}
	if p.Cols > 1 || p.Rows > 1 {
		return "", false
	}
	urls := p.collectSheetURLs()
	if len(urls) == 0 {
		return "", false
	}
	idx := min(len(urls)-1, int(frac*float32(len(urls))))
	return urls[idx], urls[idx] != ""
}
