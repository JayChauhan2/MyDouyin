package app

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"douyin/internal/hub"
)

// Douyin mix/series collection, watched-episode tracking, unwatched/update
// reminders, and high/low brightness watched styling (#1189).

const (
	dyMixProgressFilename = "dy-mix-progress.json"
	savesMixesTabID       = "__dy_mix_collect__"
)

type dyMixEntry struct {
	ID                string   `json:"id"`
	Name              string   `json:"name,omitempty"`
	Cover             string   `json:"cover,omitempty"`
	Author            string   `json:"author,omitempty"`
	AuthorID          string   `json:"author_id,omitempty"`
	IsSeries          bool     `json:"is_series,omitempty"`
	Updated           int      `json:"updated,omitempty"`
	Total             int      `json:"total,omitempty"`
	CurrentEpisode    int      `json:"current_episode,omitempty"`
	HasUpdatedEpisode int      `json:"has_updated_episode,omitempty"`
	LocallyCollected  bool     `json:"locally_collected,omitempty"`
	Uncollected       bool     `json:"uncollected,omitempty"`
	WatchedVideoIDs   []string `json:"watched_video_ids,omitempty"`
	WatchedEpisodes   []int    `json:"watched_episodes,omitempty"`
	SeenUpdated       int      `json:"seen_updated,omitempty"`
	CollectedAt       int64    `json:"collected_at,omitempty"`
	UpdatedAt         int64    `json:"updated_at,omitempty"`
}

type dyMixProgressFile struct {
	Version int                    `json:"version"`
	Mixes   map[string]*dyMixEntry `json:"mixes"`
}

type dyMixStatus struct {
	Total       int  // max(updated, total)
	Updated     int  // latest episode number known
	Watched     int  // watched episode count clamped to [0, Total]
	Unwatched   int  // max(0, Total - Watched)
	NewEpisodes int  // max(0, Updated - SeenUpdated) when SeenUpdated > 0 (or cloud hint)
	HasUpdate   bool // NewEpisodes > 0
	Finished    bool // Total > 0 && Unwatched == 0
}

type dyMixStore struct {
	mu             sync.Mutex
	path           string
	loaded         bool
	rev            int
	mixes          map[string]*dyMixEntry
	cloudCollected map[string]bool
}

// dyMixStore is the app's 合集 progress, read from disk the first time.
func (a *app) dyMixStore() *dyMixStore {
	if a == nil {
		return nil
	}
	wantPath := ""
	if a.settingsFile != "" {
		wantPath = filepath.Join(filepath.Dir(a.settingsFile), dyMixProgressFilename)
	}
	s := &a.dyMixes
	s.mu.Lock()
	if s.mixes == nil {
		s.mixes = make(map[string]*dyMixEntry)
		s.cloudCollected = make(map[string]bool)
	}
	if !s.loaded || s.path != wantPath {
		s.path = wantPath
		s.loaded = true
		if wantPath != "" {
			s.loadLocked(wantPath)
		}
	}
	s.mu.Unlock()
	return s
}

func (s *dyMixStore) loadLocked(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var f dyMixProgressFile
	if err := json.Unmarshal(b, &f); err != nil {
		return
	}
	if s.mixes == nil {
		s.mixes = make(map[string]*dyMixEntry)
	}
	for id, e := range f.Mixes {
		if e == nil || id == "" {
			continue
		}
		e.ID = id
		if cur, ok := s.mixes[id]; ok {
			mergeMixEntryLocked(cur, e)
		} else {
			s.mixes[id] = e
		}
	}
}

func mergeMixEntryLocked(dst, src *dyMixEntry) {
	if dst.Name == "" {
		dst.Name = src.Name
	}
	if dst.Cover == "" {
		dst.Cover = src.Cover
	}
	if dst.Author == "" {
		dst.Author = src.Author
	}
	if dst.AuthorID == "" {
		dst.AuthorID = src.AuthorID
	}
	if src.IsSeries {
		dst.IsSeries = true
	}
	dst.Updated = max(dst.Updated, src.Updated)
	dst.Total = max(dst.Total, src.Total)
	dst.CurrentEpisode = max(dst.CurrentEpisode, src.CurrentEpisode)
	dst.HasUpdatedEpisode = max(dst.HasUpdatedEpisode, src.HasUpdatedEpisode)
	dst.SeenUpdated = max(dst.SeenUpdated, src.SeenUpdated)
	if src.LocallyCollected && !dst.Uncollected {
		dst.LocallyCollected = true
	}
	for _, vid := range src.WatchedVideoIDs {
		if vid != "" && !slices.Contains(dst.WatchedVideoIDs, vid) {
			dst.WatchedVideoIDs = append(dst.WatchedVideoIDs, vid)
		}
	}
	for _, ep := range src.WatchedEpisodes {
		if ep > 0 && !slices.Contains(dst.WatchedEpisodes, ep) {
			dst.WatchedEpisodes = append(dst.WatchedEpisodes, ep)
		}
	}
	slices.Sort(dst.WatchedEpisodes)
}

func (s *dyMixStore) saveLocked() {
	if s.path == "" {
		return
	}
	payload := dyMixProgressFile{Version: 1, Mixes: s.mixes}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("douyin: save mix progress: %v", err)
		return
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		log.Printf("douyin: save mix progress: %v", err)
		return
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.WriteFile(s.path, b, 0o600)
		_ = os.Remove(tmp)
	}
}

func (s *dyMixStore) ensureEntryLocked(mixID string) *dyMixEntry {
	e := s.mixes[mixID]
	if e == nil {
		e = &dyMixEntry{ID: mixID}
		s.mixes[mixID] = e
	}
	return e
}

func (a *app) isMixCollected(mixID string) bool {
	if mixID == "" {
		return false
	}
	s := a.dyMixStore()
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.mixes[mixID]; e != nil {
		if e.Uncollected {
			return false
		}
		if e.LocallyCollected {
			return true
		}
	}
	return s.cloudCollected[mixID]
}

func (a *app) hasLocalCollectedMixes() bool {
	s := a.dyMixStore()
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, e := range s.mixes {
		if e != nil && !e.Uncollected && (e.LocallyCollected || s.cloudCollected[id]) {
			return true
		}
	}
	return false
}

func (a *app) setMixCollected(meta dy.CollectedMix, isSeries bool, collect bool) {
	mixID := strings.TrimSpace(meta.ID)
	if mixID == "" {
		return
	}
	s := a.dyMixStore()
	if s == nil {
		return
	}
	now := time.Now().Unix()
	s.mu.Lock()
	e := s.ensureEntryLocked(mixID)
	if meta.Name != "" {
		e.Name = meta.Name
	}
	if meta.Cover != "" {
		e.Cover = meta.Cover
	}
	if meta.Author != "" {
		e.Author = meta.Author
	}
	if meta.AuthorID != "" {
		e.AuthorID = meta.AuthorID
	}
	if isSeries {
		e.IsSeries = true
	}
	e.Updated = max(e.Updated, meta.Updated)
	e.Total = max(e.Total, meta.Total)
	e.CurrentEpisode = max(e.CurrentEpisode, meta.CurrentEpisode)
	if collect {
		e.LocallyCollected = true
		e.Uncollected = false
		if e.SeenUpdated == 0 && e.Updated > 0 {
			e.SeenUpdated = e.Updated
		}
		e.CollectedAt = now
	} else {
		e.LocallyCollected = false
		e.Uncollected = true
		delete(s.cloudCollected, mixID)
	}
	e.UpdatedAt = now
	s.rev++
	s.saveLocked()
	s.mu.Unlock()

	a.toast = onOff(collect, "已收藏合集", "已取消收藏合集")

	if !a.isTikTok() && a.c != nil && (a.signedIn || a.c.SignedIn()) {
		client := a.c
		go func() {
			if err := client.CollectMix(mixID, collect); err != nil {
				log.Printf("douyin: collect mix %s (%v): %v", mixID, collect, err)
			}
		}()
	}
}

func (a *app) toggleMixCollectFromVideo(v dy.Video) {
	if v.Mix.ID == "" {
		return
	}
	want := !a.isMixCollected(v.Mix.ID)
	meta := dy.CollectedMix{
		Mix:      v.Mix,
		Cover:    v.Cover,
		Author:   v.Author,
		AuthorID: v.AuthorID,
		Total:    v.Mix.Updated,
	}
	a.setMixCollected(meta, v.Mix.IsSeries, want)
}

func (a *app) toggleMixCollectFromDrama(d dy.Drama) {
	if d.ID == "" {
		return
	}
	want := !a.isMixCollected(d.ID)
	meta := dy.CollectedMix{
		Mix:      dy.Mix{ID: d.ID, Name: d.Title, Updated: d.Updated, IsSeries: d.Kind == dy.DramaKindSeries},
		Cover:    d.Cover,
		Author:   d.Author,
		AuthorID: d.AuthorID,
		Total:    d.Total,
	}
	a.setMixCollected(meta, d.Kind == dy.DramaKindSeries, want)
}

// recordMixWatched records a watched Douyin mix episode in dy-mix-progress.json.
func (a *app) recordMixWatched(v dy.Video) {
	if v.Mix.ID == "" || (v.ID == "" && v.Mix.Episode <= 0) {
		return
	}
	if a.hub != nil && a.hub.Paused() {
		return
	}
	s := a.dyMixStore()
	if s == nil {
		return
	}
	s.mu.Lock()
	e := s.ensureEntryLocked(v.Mix.ID)
	changed := false
	if v.Mix.Name != "" && e.Name == "" {
		e.Name = v.Mix.Name
		changed = true
	}
	if v.Cover != "" && e.Cover == "" {
		e.Cover = v.Cover
		changed = true
	}
	if v.Author != "" && e.Author == "" {
		e.Author = v.Author
		changed = true
	}
	if v.AuthorID != "" && e.AuthorID == "" {
		e.AuthorID = v.AuthorID
		changed = true
	}
	if v.Mix.IsSeries && !e.IsSeries {
		e.IsSeries = true
		changed = true
	}
	if v.Mix.Updated > e.Updated {
		e.Updated = v.Mix.Updated
		changed = true
	}
	if v.Mix.Episode > e.Updated {
		e.Updated = v.Mix.Episode
		changed = true
	}
	if v.ID != "" && !slices.Contains(e.WatchedVideoIDs, v.ID) {
		e.WatchedVideoIDs = append(e.WatchedVideoIDs, v.ID)
		changed = true
	}
	if v.Mix.Episode > 0 && !slices.Contains(e.WatchedEpisodes, v.Mix.Episode) {
		e.WatchedEpisodes = append(e.WatchedEpisodes, v.Mix.Episode)
		slices.Sort(e.WatchedEpisodes)
		changed = true
	}
	if changed {
		e.UpdatedAt = time.Now().Unix()
		s.rev++
		s.saveLocked()
	}
	s.mu.Unlock()
}

// syncMixWatchedFromHub copies a watched hit from a.hub into dy-mix-progress.json
// so unwatched counts stay accurate even when the episode list is not open.
func (a *app) syncMixWatchedFromHub(v dy.Video) {
	if v.ID == "" || v.Mix.ID == "" || a.hub == nil {
		return
	}
	if _, ok := a.hub.Get(hub.Douyin, v.ID); ok {
		a.recordMixWatched(v)
	}
}

// isMixEpisodeWatched reports whether episode v has been watched either in
// a.hub (Douyin history) or in dy-mix-progress.json.
func (a *app) isMixEpisodeWatched(v dy.Video) bool {
	if v.ID != "" && a.hub != nil {
		if _, ok := a.hub.Get(hub.Douyin, v.ID); ok {
			if v.Mix.ID != "" {
				a.recordMixWatched(v)
			}
			return true
		}
	}
	if v.Mix.ID == "" {
		return false
	}
	s := a.dyMixStore()
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.mixes[v.Mix.ID]
	if e == nil {
		return false
	}
	if v.ID != "" && slices.Contains(e.WatchedVideoIDs, v.ID) {
		return true
	}
	if v.Mix.Episode > 0 && slices.Contains(e.WatchedEpisodes, v.Mix.Episode) {
		return true
	}
	return false
}

// markMixSeen advances the mix's SeenUpdated watermark when the user opens it,
// clearing any "更新 +K 集" update reminder badge.
func (a *app) markMixSeen(mixID string, updated int) {
	if mixID == "" {
		return
	}
	s := a.dyMixStore()
	if s == nil {
		return
	}
	s.mu.Lock()
	e := s.ensureEntryLocked(mixID)
	target := max(updated, e.Updated)
	changed := false
	if target > e.Updated {
		e.Updated = target
		changed = true
	}
	if target > e.SeenUpdated {
		e.SeenUpdated = target
		changed = true
	}
	if e.HasUpdatedEpisode != 0 {
		e.HasUpdatedEpisode = 0
		changed = true
	}
	if changed {
		e.UpdatedAt = time.Now().Unix()
		s.rev++
		s.saveLocked()
	}
	s.mu.Unlock()
}

// mergeCloudCollectedMixes records upstream CollectedMixes metadata in the
// store while preserving existing SeenUpdated watermarks so new episodes show
// "更新 +K 集". Returns non-uncollected Drama cards for the batch.
func (a *app) mergeCloudCollectedMixes(ms []dy.CollectedMix) []dy.Drama {
	s := a.dyMixStore()
	if s == nil {
		out := make([]dy.Drama, 0, len(ms))
		for _, m := range ms {
			out = append(out, dy.DramaFromCollectedMix(m))
		}
		return out
	}
	now := time.Now().Unix()
	s.mu.Lock()
	changed := false
	out := make([]dy.Drama, 0, len(ms))
	for _, m := range ms {
		if m.ID == "" {
			continue
		}
		e := s.mixes[m.ID]
		if e != nil && e.Uncollected {
			continue
		}
		s.cloudCollected[m.ID] = true
		if e == nil {
			e = &dyMixEntry{ID: m.ID}
			s.mixes[m.ID] = e
			// First time seeing this cloud mix: initialize SeenUpdated so we
			// only show an update badge if Douyin reports has_updated_episode
			// or when Updated advances in a future refresh.
			if m.Updated > 0 {
				if m.HasUpdatedEpisode > 0 {
					e.SeenUpdated = max(0, m.Updated-m.HasUpdatedEpisode)
				} else {
					e.SeenUpdated = m.Updated
				}
			}
			changed = true
		}
		if m.Name != "" && e.Name != m.Name {
			e.Name = m.Name
			changed = true
		}
		if m.Cover != "" && e.Cover != m.Cover {
			e.Cover = m.Cover
			changed = true
		}
		if m.Author != "" && e.Author != m.Author {
			e.Author = m.Author
			changed = true
		}
		if m.AuthorID != "" && e.AuthorID != m.AuthorID {
			e.AuthorID = m.AuthorID
			changed = true
		}
		if m.Updated > e.Updated {
			e.Updated = m.Updated
			changed = true
		}
		if m.Total > e.Total {
			e.Total = m.Total
			changed = true
		}
		if m.CurrentEpisode > e.CurrentEpisode {
			e.CurrentEpisode = m.CurrentEpisode
			changed = true
		}
		if m.HasUpdatedEpisode > 0 && e.SeenUpdated < e.Updated {
			e.HasUpdatedEpisode = max(e.HasUpdatedEpisode, m.HasUpdatedEpisode)
			changed = true
		}
		if changed {
			e.UpdatedAt = now
		}
		d := dy.DramaFromCollectedMix(m)
		d.Updated = max(d.Updated, e.Updated)
		d.Total = max(d.Total, e.Total)
		if e.IsSeries {
			d.Kind = dy.DramaKindSeries
		}
		out = append(out, d)
	}
	if changed {
		s.rev++
		s.saveLocked()
	}
	s.mu.Unlock()
	return out
}

// localCollectedMixDramas returns all locally collected mixes (plus any
// previously cached cloud mixes) not already present in exclude.
func (a *app) localCollectedMixDramas(exclude map[string]bool) []dy.Drama {
	s := a.dyMixStore()
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []dy.Drama
	for id, e := range s.mixes {
		if e == nil || e.Uncollected || (!e.LocallyCollected && !s.cloudCollected[id]) {
			continue
		}
		if exclude != nil && exclude[id] {
			continue
		}
		kind := dy.DramaKindMix
		if e.IsSeries {
			kind = dy.DramaKindSeries
		}
		out = append(out, dy.Drama{
			ID:       e.ID,
			Kind:     kind,
			Title:    e.Name,
			Cover:    e.Cover,
			Author:   e.Author,
			AuthorID: e.AuthorID,
			Updated:  e.Updated,
			Total:    e.Total,
		})
	}
	return out
}

// mixStatusFor computes unwatched count and newly updated episode diff for a mix.
func (a *app) mixStatusFor(mixID string, updated, total, cloudCurrent, cloudHasUpdated int, loaded []dy.Video) dyMixStatus {
	var e *dyMixEntry
	s := a.dyMixStore()
	if s != nil && mixID != "" {
		s.mu.Lock()
		if raw := s.mixes[mixID]; raw != nil {
			cp := *raw
			cp.WatchedVideoIDs = slices.Clone(raw.WatchedVideoIDs)
			cp.WatchedEpisodes = slices.Clone(raw.WatchedEpisodes)
			e = &cp
		}
		s.mu.Unlock()
	}

	upd := max(updated, 0)
	tot := max(total, 0)
	ce := max(cloudCurrent, 0)
	hasUpdHint := max(cloudHasUpdated, 0)
	seenUpd := 0
	if e != nil {
		upd = max(upd, e.Updated)
		tot = max(tot, e.Total)
		ce = max(ce, e.CurrentEpisode)
		hasUpdHint = max(hasUpdHint, e.HasUpdatedEpisode)
		seenUpd = e.SeenUpdated
	}
	n := max(upd, tot)

	epSet := make(map[int]bool)
	extraIDs := make(map[string]bool)
	if e != nil {
		for _, ep := range e.WatchedEpisodes {
			if ep > 0 && (n == 0 || ep <= n) {
				epSet[ep] = true
			}
		}
	}
	for _, v := range loaded {
		vCheck := v
		if vCheck.Mix.ID == "" {
			vCheck.Mix.ID = mixID
		}
		if !a.isMixEpisodeWatched(vCheck) {
			continue
		}
		if v.Mix.Episode > 0 {
			if n == 0 || v.Mix.Episode <= n {
				epSet[v.Mix.Episode] = true
			}
		} else if v.ID != "" {
			extraIDs[v.ID] = true
		}
	}

	watched := len(epSet) + len(extraIDs)
	if e != nil && len(e.WatchedVideoIDs) > watched {
		watched = len(e.WatchedVideoIDs)
	}
	if ce > watched {
		watched = ce
	}
	if n > 0 && watched > n {
		watched = n
	}
	unwatched := max(0, n-watched)

	newEps := 0
	if seenUpd > 0 && upd > seenUpd {
		newEps = upd - seenUpd
	}
	if hasUpdHint > newEps && (seenUpd == 0 || seenUpd < upd) {
		newEps = hasUpdHint
	}

	return dyMixStatus{
		Total:       n,
		Updated:     upd,
		Watched:     watched,
		Unwatched:   unwatched,
		NewEpisodes: newEps,
		HasUpdate:   newEps > 0,
		Finished:    n > 0 && unwatched == 0,
	}
}

// sortCollectedMixes orders collected mixes so newly updated mixes come first,
// then mixes with unwatched episodes, then finished mixes.
func (a *app) sortCollectedMixes(items []dy.Drama) {
	if len(items) < 2 {
		return
	}
	type rank struct {
		newEps      int
		unwatched   int
		collectedAt int64
	}
	s := a.dyMixStore()
	collectedAt := func(id string) int64 {
		if s == nil {
			return 0
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if e := s.mixes[id]; e != nil {
			return e.CollectedAt
		}
		return 0
	}
	ranks := make(map[string]rank, len(items))
	for _, d := range items {
		st := a.mixStatusFor(d.ID, d.Updated, d.Total, 0, 0, nil)
		ranks[d.ID] = rank{newEps: st.NewEpisodes, unwatched: st.Unwatched, collectedAt: collectedAt(d.ID)}
	}
	slices.SortStableFunc(items, func(x, y dy.Drama) int {
		rx, ry := ranks[x.ID], ranks[y.ID]
		// 1. Mixes with new updates first (most new episodes first).
		if (rx.newEps > 0) != (ry.newEps > 0) {
			return onOff(rx.newEps > 0, -1, 1)
		}
		if rx.newEps != ry.newEps {
			return ry.newEps - rx.newEps
		}
		// 2. Mixes with unwatched episodes before finished mixes.
		if (rx.unwatched > 0) != (ry.unwatched > 0) {
			return onOff(rx.unwatched > 0, -1, 1)
		}
		if rx.unwatched != ry.unwatched {
			return ry.unwatched - rx.unwatched
		}
		// 3. Most recently collected first.
		if rx.collectedAt != ry.collectedAt {
			if rx.collectedAt > ry.collectedAt {
				return -1
			}
			return 1
		}
		return 0
	})
}

// collectedMixesSummary returns total new episodes and total unwatched episodes
// across all known collected mixes without making any network calls.
func (a *app) collectedMixesSummary() (count, totalNew, totalUnwatched int) {
	items := a.localCollectedMixDramas(nil)
	count = len(items)
	for _, d := range items {
		st := a.mixStatusFor(d.ID, d.Updated, d.Total, 0, 0, nil)
		totalNew += st.NewEpisodes
		totalUnwatched += st.Unwatched
	}
	return count, totalNew, totalUnwatched
}

func (a *app) collectedMixesPager() dy.Pager[dy.Drama] {
	var cloud dy.Pager[dy.CollectedMix]
	if a.c != nil && (a.signedIn || a.c.SignedIn()) {
		cloud = a.c.CollectedMixes()
	}
	seen := make(map[string]bool)
	localEmitted := false
	return func() ([]dy.Drama, error) {
		if cloud != nil {
			ms, err := cloud()
			if err != nil {
				// If cloud fails but local mixes exist, surface local mixes first.
				if !localEmitted {
					localEmitted = true
					if locals := a.localCollectedMixDramas(seen); len(locals) > 0 {
						for _, d := range locals {
							seen[d.ID] = true
						}
						a.sortCollectedMixes(locals)
						return locals, nil
					}
				}
				return nil, err
			}
			if len(ms) > 0 {
				batch := a.mergeCloudCollectedMixes(ms)
				var out []dy.Drama
				for _, d := range batch {
					if !seen[d.ID] {
						seen[d.ID] = true
						out = append(out, d)
					}
				}
				if !localEmitted {
					localEmitted = true
					for _, d := range a.localCollectedMixDramas(seen) {
						seen[d.ID] = true
						out = append(out, d)
					}
				}
				a.sortCollectedMixes(out)
				if len(out) > 0 {
					return out, nil
				}
				return a.localCollectedMixDramas(seen), nil
			}
			cloud = nil
		}
		if !localEmitted {
			localEmitted = true
			locals := a.localCollectedMixDramas(seen)
			for _, d := range locals {
				seen[d.ID] = true
			}
			a.sortCollectedMixes(locals)
			return locals, nil
		}
		return nil, nil
	}
}

func (a *app) newCollectedMixesList(emptyText string) *dyDramaList {
	signedIn := a.signedIn || (a.c != nil && a.c.SignedIn())
	needLogin := !signedIn && !a.hasLocalCollectedMixes()
	dl := newDyDramaList(a.collectedMixesPager, needLogin, emptyText)
	dl.collectedMode = true
	if s := a.dyMixStore(); s != nil {
		s.mu.Lock()
		dl.syncedRev = s.rev
		s.mu.Unlock()
	}
	return dl
}

// mergeUniqueDramas merges incoming drama/mix items into existing without duplicates by ID.
func mergeUniqueDramas(existing, incoming []dy.Drama) []dy.Drama {
	idx := make(map[string]int, len(existing))
	out := make([]dy.Drama, 0, len(existing)+len(incoming))
	for _, d := range existing {
		if d.ID == "" {
			continue
		}
		if _, dup := idx[d.ID]; dup {
			continue
		}
		idx[d.ID] = len(out)
		out = append(out, d)
	}
	for _, d := range incoming {
		if d.ID == "" {
			continue
		}
		if pos, ok := idx[d.ID]; ok {
			cur := &out[pos]
			if d.Title != "" {
				cur.Title = d.Title
			}
			if d.Cover != "" {
				cur.Cover = d.Cover
			}
			if d.Author != "" {
				cur.Author = d.Author
			}
			if d.AuthorID != "" {
				cur.AuthorID = d.AuthorID
			}
			cur.Updated = max(cur.Updated, d.Updated)
			cur.Total = max(cur.Total, d.Total)
			if d.Plays > cur.Plays {
				cur.Plays = d.Plays
			}
			continue
		}
		idx[d.ID] = len(out)
		out = append(out, d)
	}
	return out
}

// syncCollectedMixesList reconciles dl.items with any local collect/uncollect
// or watched-progress updates that happened after the list loaded.
func (a *app) syncCollectedMixesList(dl *dyDramaList) {
	if dl == nil || !dl.collectedMode || dl.fetching {
		return
	}
	s := a.dyMixStore()
	if s == nil {
		return
	}
	s.mu.Lock()
	rev := s.rev
	s.mu.Unlock()
	if rev == dl.syncedRev {
		return
	}
	dl.syncedRev = rev
	kept := make([]dy.Drama, 0, len(dl.items))
	present := make(map[string]bool, len(dl.items))
	for _, d := range dl.items {
		if d.ID == "" || present[d.ID] || !a.isMixCollected(d.ID) {
			continue
		}
		st := a.mixStatusFor(d.ID, d.Updated, d.Total, 0, 0, nil)
		d.Updated = max(d.Updated, st.Updated)
		d.Total = max(d.Total, st.Total)
		kept = append(kept, d)
		present[d.ID] = true
	}
	kept = mergeUniqueDramas(kept, a.localCollectedMixDramas(present))
	a.sortCollectedMixes(kept)
	dl.items = kept
}

// openDyMix opens a collected mix's episode page and marks its latest episode as seen.
func (a *app) openDyMix(m dy.CollectedMix) {
	if m.ID == "" {
		return
	}
	a.markMixSeen(m.ID, max(m.Updated, m.Total))
	d := dy.DramaFromCollectedMix(m)
	if m.IsSeries {
		d.Kind = dy.DramaKindSeries
	}
	a.openDyDrama(d)
}

// mixEpisodeTitleStyle returns the high/low brightness title color & weight for
// a mix episode row or card: unwatched and active episodes render bright
// (pal.strong, 600); already-watched episodes render dim (pal.faint, 400).
func mixEpisodeTitleStyle(watched, active bool) (ui.Color, int) {
	if active || !watched {
		return pal.strong, 600
	}
	return pal.faint, 400
}

// mixCardTitleStyle returns the high/low brightness title color & weight for a
// collected mix card: mixes with unwatched or newly updated episodes render
// bright (pal.strong, 700); finished mixes render dim (pal.faint, 400).
func mixCardTitleStyle(st dyMixStatus) (ui.Color, int) {
	if st.HasUpdate || st.Unwatched > 0 || st.Total == 0 {
		return pal.strong, 700
	}
	return pal.faint, 400
}

// mixCollectButton renders the 收藏合集 / 已收藏 pill button.
func (a *app) mixCollectButton(c *ui.Context, key, mixID string, onToggle func()) {
	if a.isTikTok() || mixID == "" {
		return
	}
	saved := a.isMixCollected(mixID)
	label := onOff(saved, "已收藏", "收藏合集")
	btn := ui.ButtonBase(c.Key(key)).Height(24).PaddingX(9).Gap(4).Radius(6).Center().
		FocusRing(false).Cursor(ui.CursorPointer).Shrink(0).Label(tl(label))
	bg, tc := pal.pillBg, pal.text
	switch {
	case saved:
		bg, tc = pal.accent.Alpha(0.14), pal.accent
		btn.Border(1, pal.accent.Alpha(0.38))
	case btn.Hovered():
		bg, tc = pal.pillHoverBg, pal.strong
		btn.Border(1, pal.pillBorder)
	default:
		btn.Border(1, pal.pillBorder)
	}
	btn.Background(bg).Children(func() {
		ui.Text(c, tl(label)).FontSize(12).FontWeight(onOff(saved, 600, 500)).TextColor(tc).SingleLine()
	})
	if btn.Clicked() {
		onToggle()
	}
}

// mixSideRow renders one episode row inside sheetTabMix with high/low
// brightness contrast between unwatched/active and already-watched episodes (#1189).
func (a *app) mixSideRow(c *ui.Context, key string, v dy.Video, lead string, cover *ui.Bitmap, length string, panelW float32, active, watched bool) ui.Element {
	thumbW := float32(int(min(max((panelW-36)*0.46, 132), 184)))
	btn := ui.ButtonBase(c.Key(key)).Row().FillWidth().Padding(8, 10).Gap(12).Radius(8).
		AlignItems(ui.Start).Justify(ui.Start).FocusRing(false).Label(tl(v.Desc))
	switch {
	case active:
		btn.Background(pal.accent.Alpha(0.10))
	case btn.Hovered():
		btn.Background(pal.hover)
	}
	coverOpacity := float32(1)
	if watched && !active {
		coverOpacity = 0.68
	}
	tc, fw := mixEpisodeTitleStyle(watched, active)
	btn.Children(func() {
		ui.Box(c).Size(thumbW, thumbW*9/16).Shrink(0).Radius(6).Clip().Background(pal.press).Children(func() {
			if cover != nil {
				ui.Image(c, cover).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Opacity(coverOpacity)
			}
			if length != "" {
				ui.Box(c).Absolute().Right(5).Bottom(5).Padding(1, 5).Radius(4).Background(ui.RGBA(0, 0, 0, 0.72)).Children(func() {
					ui.Text(c, tl(length)).FontSize(11).FontWeight(600).TextColor(white).SingleLine()
				})
			}
		})
		ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(v.Desc)).FontSize(14).FontWeight(fw).LineHeight(1.4).TextColor(tc).MaxLines(2)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				switch {
				case !watched && !active:
					ui.Box(c).Size(5, 5).Radius(3).Background(pal.accent).Shrink(0)
					ui.Text(c, tl("未看")).FontSize(11).FontWeight(600).TextColor(pal.accent).SingleLine().Shrink(0)
				case watched && !active:
					ui.Text(c, tl("已看")).FontSize(11).TextColor(pal.faint).SingleLine().Shrink(0)
				}
				ui.Text(c, tl(lead)).FontSize(12).TextColor(pal.faint).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				ui.Text(c, tl("♥ "+count(v.Likes))).FontSize(12).TextColor(pal.faint).SingleLine().Shrink(0)
			})
		})
	})
	return btn
}

// savesMixesPill renders the 合集收藏 filter pill inside Douyin's 我的收藏 bar.
func (a *app) savesMixesPill(c *ui.Context, active bool) bool {
	_, totalNew, totalUnwatched := a.collectedMixesSummary()
	btn := ui.ButtonBase(c.Key("dy-saves-mixes")).Height(30).PaddingX(12).Gap(5).Radius(6).Center().
		FocusRing(false).Label(tl("合集收藏"))
	bg, tc := pal.pillBg, pal.muted
	switch {
	case active:
		bg, tc = pal.accent.Alpha(0.14), pal.accent
		btn.Border(1, pal.accent.Alpha(0.38))
	case btn.Hovered():
		bg, tc = pal.pillHoverBg, pal.text
	}
	btn.Background(bg).Children(func() {
		ui.Text(c, tl("合集收藏")).FontSize(12.5).FontWeight(onOff(active, 600, 500)).TextColor(tc).SingleLine()
		switch {
		case totalNew > 0:
			ui.Box(c).Padding(1, 5).Radius(4).Background(pal.accent).Children(func() {
				ui.Text(c, fmt.Sprintf("+%d", totalNew)).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
			})
		case totalUnwatched > 0:
			badgeColor := onOff(active, pal.accent.Alpha(0.85), pal.accent)
			ui.Text(c, strconv.Itoa(totalUnwatched)).FontSize(11.5).FontWeight(600).TextColor(badgeColor).SingleLine()
		}
	})
	return btn.Clicked()
}
