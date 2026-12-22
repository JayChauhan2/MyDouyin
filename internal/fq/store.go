// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"douyin/internal/atomicfile"
)

const (
	shelfFileName      = "fanqie-shelf.json"
	shelfSchemaVersion = 1
	maxShelfImportSize = 8 << 20
	maxShelfEntries    = 50000
)

type shelfDiskState struct {
	Version               int                  `json:"version"`
	AutoSyncCloudProgress *bool                `json:"auto_sync_cloud_progress,omitempty"`
	Items                 []ShelfItem          `json:"items"`
	Bookmarks             []Bookmark           `json:"bookmarks,omitempty"`
	VideoFavorites        []CloudVideoFavorite `json:"video_favorites,omitempty"`
}

// Store persists bookshelf membership, reading progress, and bookmarks to
// fanqie-shelf.json (or stays purely in memory when dir is empty).
type Store struct {
	mu                    sync.RWMutex
	path                  string
	now                   func() time.Time
	autoSyncCloudProgress bool
	items                 map[string]ShelfItem
	bookmarks             map[string]Bookmark
	videoFavs             map[string]CloudVideoFavorite
	recovered             string // where load moved a corrupt shelf file aside
}

// NewStore opens or initializes a Store under dir (memory-only if dir == "").
func NewStore(dir string, now func() time.Time) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	s := &Store{
		now:                   now,
		autoSyncCloudProgress: true,
		items:                 make(map[string]ShelfItem),
		bookmarks:             make(map[string]Bookmark),
		videoFavs:             make(map[string]CloudVideoFavorite),
	}
	dir = strings.TrimSpace(dir)
	if dir != "" {
		s.path = filepath.Join(dir, shelfFileName)
		if err := s.load(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func shelfBookKey(sourceID, bookID string) string {
	return normalizeSourceID(sourceID) + "\x00" + strings.TrimSpace(bookID)
}

func (s *Store) load() error {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("fq: read shelf: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	if len(raw) > maxShelfImportSize {
		return fmt.Errorf("%w: shelf file exceeds limit", ErrPayloadTooLarge)
	}
	var st shelfDiskState
	if err := json.Unmarshal(raw, &st); err != nil {
		moved, qerr := quarantineCorrupt(s.path, err, s.now())
		if qerr != nil {
			return fmt.Errorf("fq: parse shelf: %w", qerr)
		}
		s.recovered = moved
		return nil
	}
	if st.AutoSyncCloudProgress != nil {
		s.autoSyncCloudProgress = *st.AutoSyncCloudProgress
	} else {
		s.autoSyncCloudProgress = true
	}
	for _, it := range st.Items {
		it.BookID = strings.TrimSpace(it.BookID)
		if it.BookID == "" {
			continue
		}
		it.SourceID = normalizeSourceID(it.SourceID)
		it.Score = NormalizeBookScore(it.Score)
		s.items[shelfBookKey(it.SourceID, it.BookID)] = cloneShelfItem(it)
	}
	for _, bm := range st.Bookmarks {
		bm.ID = strings.TrimSpace(bm.ID)
		bm.BookID = strings.TrimSpace(bm.BookID)
		bm.ItemID = strings.TrimSpace(bm.ItemID)
		if bm.ID == "" || bm.BookID == "" || bm.ItemID == "" {
			continue
		}
		bm.SourceID = normalizeSourceID(bm.SourceID)
		s.bookmarks[bm.ID] = bm
	}
	for _, vf := range st.VideoFavorites {
		vf.SeriesID = strings.TrimSpace(vf.SeriesID)
		if vf.SeriesID == "" {
			continue
		}
		if vf.EpisodeCount < 0 {
			vf.EpisodeCount = 0
		}
		s.videoFavs[vf.SeriesID] = vf
	}
	return nil
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	autoSync := s.autoSyncCloudProgress
	st := shelfDiskState{
		Version:               shelfSchemaVersion,
		AutoSyncCloudProgress: &autoSync,
		Items:                 s.snapshotItemsLocked(),
		Bookmarks:             s.snapshotBookmarksLocked(""),
		VideoFavorites:        s.snapshotVideoFavoritesLocked(),
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path, data, 0o600)
}

// quarantineCorrupt moves a local state file that no longer parses aside to
// <path>.corrupt-<time>.bak and returns where. A power cut can leave such a
// file full of NUL bytes (#1138); moved aside, the next start opens empty
// instead of failing on it every time, and the bad copy stays for diagnosis.
func quarantineCorrupt(path string, parseErr error, now time.Time) (string, error) {
	dst := fmt.Sprintf("%s.corrupt-%s.bak", path, now.Format("20060102-150405"))
	if err := atomicfile.Rename(path, dst); err != nil {
		return "", errors.Join(parseErr, err)
	}
	log.Printf("fq: %s is corrupt (%v); moved to %s, starting empty", filepath.Base(path), parseErr, filepath.Base(dst))
	return dst, nil
}

func cloneCloudProgress(cp *CloudProgress) *CloudProgress {
	if cp == nil {
		return nil
	}
	copyVal := *cp
	return &copyVal
}

func cloneShelfItem(it ShelfItem) ShelfItem {
	it.CloudProgress = cloneCloudProgress(it.CloudProgress)
	return it
}

func (s *Store) snapshotItemsLocked() []ShelfItem {
	out := make([]ShelfItem, 0, len(s.items))
	for _, it := range s.items {
		out = append(out, cloneShelfItem(it))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		if out[i].SourceID != out[j].SourceID {
			return out[i].SourceID < out[j].SourceID
		}
		return out[i].BookID < out[j].BookID
	})
	return out
}

func (s *Store) snapshotBookmarksLocked(bookKey string) []Bookmark {
	out := make([]Bookmark, 0, len(s.bookmarks))
	for _, bm := range s.bookmarks {
		if bookKey != "" && shelfBookKey(bm.SourceID, bm.BookID) != bookKey {
			continue
		}
		out = append(out, bm)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *Store) snapshotVideoFavoritesLocked() []CloudVideoFavorite {
	out := make([]CloudVideoFavorite, 0, len(s.videoFavs))
	for _, vf := range s.videoFavs {
		out = append(out, vf)
	}
	sortCloudVideoFavorites(out)
	return out
}

func sortCloudVideoFavorites(items []CloudVideoFavorite) {
	sort.Slice(items, func(i, j int) bool {
		ti, tj := latestVideoFavTime(items[i]), latestVideoFavTime(items[j])
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return items[i].SeriesID < items[j].SeriesID
	})
}

func latestVideoFavTime(v CloudVideoFavorite) time.Time {
	if v.UpdatedAt.After(v.CollectedAt) {
		return v.UpdatedAt
	}
	return v.CollectedAt
}

func fillVideoFavoriteMeta(dst *CloudVideoFavorite, src CloudVideoFavorite) {
	if dst.Title == "" && src.Title != "" {
		dst.Title = src.Title
	}
	if dst.CoverURL == "" && src.CoverURL != "" {
		dst.CoverURL = src.CoverURL
	}
	if dst.Abstract == "" && src.Abstract != "" {
		dst.Abstract = src.Abstract
	}
	if dst.EpisodeCount <= 0 && src.EpisodeCount > 0 {
		dst.EpisodeCount = src.EpisodeCount
	}
	if dst.ContentType == 0 && src.ContentType != 0 {
		dst.ContentType = src.ContentType
	}
}

func mergeVideoFavorite(base, extra CloudVideoFavorite) CloudVideoFavorite {
	out := base
	fillVideoFavoriteMeta(&out, extra)
	if out.BookType == 0 && extra.BookType != 0 {
		out.BookType = extra.BookType
	}
	if out.CollectedAt.IsZero() || (!extra.CollectedAt.IsZero() && extra.CollectedAt.After(out.CollectedAt)) {
		out.CollectedAt = extra.CollectedAt
	}
	if out.UpdatedAt.IsZero() || (!extra.UpdatedAt.IsZero() && extra.UpdatedAt.After(out.UpdatedAt)) {
		out.UpdatedAt = extra.UpdatedAt
	}
	if out.CollectedAt.After(out.UpdatedAt) {
		out.UpdatedAt = out.CollectedAt
	}
	return out
}

func videoFavoriteEqual(a, b CloudVideoFavorite) bool {
	return a.SeriesID == b.SeriesID &&
		a.Title == b.Title &&
		a.CoverURL == b.CoverURL &&
		a.Abstract == b.Abstract &&
		a.EpisodeCount == b.EpisodeCount &&
		a.ContentType == b.ContentType &&
		a.BookType == b.BookType &&
		a.CollectedAt.Equal(b.CollectedAt) &&
		a.UpdatedAt.Equal(b.UpdatedAt)
}

func videoFavoriteMapEqual(a, b map[string]CloudVideoFavorite) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || !videoFavoriteEqual(va, vb) {
			return false
		}
	}
	return true
}

func normalizeVideoFavorite(vf CloudVideoFavorite) (CloudVideoFavorite, bool) {
	vf.SeriesID = strings.TrimSpace(vf.SeriesID)
	if vf.SeriesID == "" {
		return CloudVideoFavorite{}, false
	}
	if vf.EpisodeCount < 0 {
		vf.EpisodeCount = 0
	}
	if !vf.CollectedAt.IsZero() {
		vf.CollectedAt = vf.CollectedAt.UTC()
	}
	if !vf.UpdatedAt.IsZero() {
		vf.UpdatedAt = vf.UpdatedAt.UTC()
	}
	return vf, true
}

// ListVideoFavorites returns synced cloud video favorites sorted newest first.
func (s *Store) ListVideoFavorites() []CloudVideoFavorite {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotVideoFavoritesLocked()
}

// ReplaceCloudVideoFavorites replaces stored cloud video favorites with the
// deduplicated incoming snapshot while preserving already-hydrated metadata
// for matching series IDs when incoming fields are empty.
func (s *Store) ReplaceCloudVideoFavorites(incoming []CloudVideoFavorite) (int, error) {
	nextMap := make(map[string]CloudVideoFavorite, len(incoming))
	for _, raw := range incoming {
		vf, ok := normalizeVideoFavorite(raw)
		if !ok {
			continue
		}
		if prev, dup := nextMap[vf.SeriesID]; dup {
			nextMap[vf.SeriesID] = mergeVideoFavorite(prev, vf)
		} else {
			nextMap[vf.SeriesID] = vf
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for id, vf := range nextMap {
		if existing, ok := s.videoFavs[id]; ok {
			fillVideoFavoriteMeta(&vf, existing)
			nextMap[id] = vf
		}
	}
	if videoFavoriteMapEqual(s.videoFavs, nextMap) {
		return len(nextMap), nil
	}
	prev := s.videoFavs
	s.videoFavs = nextMap
	if err := s.saveLocked(); err != nil {
		s.videoFavs = prev
		return 0, err
	}
	return len(nextMap), nil
}

// HydrateVideoFavorites fills missing metadata fields on existing video
// favorites without mutating CollectedAt or UpdatedAt timestamps.
func (s *Store) HydrateVideoFavorites(patches []CloudVideoFavorite) int {
	if len(patches) == 0 {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var prev map[string]CloudVideoFavorite
	for _, p := range patches {
		id := strings.TrimSpace(p.SeriesID)
		if id == "" {
			continue
		}
		existing, ok := s.videoFavs[id]
		if !ok {
			continue
		}
		next := existing
		fillVideoFavoriteMeta(&next, p)
		if videoFavoriteEqual(existing, next) {
			continue
		}
		if prev == nil {
			prev = make(map[string]CloudVideoFavorite, len(patches))
		}
		if _, saved := prev[id]; !saved {
			prev[id] = existing
		}
		s.videoFavs[id] = next
	}
	if len(prev) == 0 {
		return 0
	}
	if err := s.saveLocked(); err != nil {
		for id, old := range prev {
			s.videoFavs[id] = old
		}
		return 0
	}
	return len(prev)
}

// ClearCloudVideoFavorites removes all cached cloud video favorites.
func (s *Store) ClearCloudVideoFavorites() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.videoFavs) == 0 {
		return nil
	}
	prev := s.videoFavs
	s.videoFavs = make(map[string]CloudVideoFavorite)
	if err := s.saveLocked(); err != nil {
		s.videoFavs = prev
		return err
	}
	return nil
}

// AddToShelf adds or updates a book on the user's bookshelf.
func (s *Store) AddToShelf(item ShelfItem) (ShelfItem, error) {
	item.BookID = strings.TrimSpace(item.BookID)
	if item.BookID == "" {
		return ShelfItem{}, ErrInvalidID
	}
	item.SourceID = normalizeSourceID(item.SourceID)
	item.Score = NormalizeBookScore(item.Score)
	key := shelfBookKey(item.SourceID, item.BookID)

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	existing, exists := s.items[key]
	if exists {
		item = mergeShelfMetadata(existing, item)
	}
	item.InShelf = true
	if item.AddedAt.IsZero() {
		item.AddedAt = now
	}
	item.UpdatedAt = now
	s.items[key] = item
	if err := s.saveLocked(); err != nil {
		if exists {
			s.items[key] = existing
		} else {
			delete(s.items, key)
		}
		return ShelfItem{}, err
	}
	return item, nil
}

// RemoveFromShelf removes a book from the bookshelf while preserving recent
// reading progress if the book has been read.
func (s *Store) RemoveFromShelf(sourceID, bookID string) error {
	bookID = strings.TrimSpace(bookID)
	if bookID == "" {
		return ErrInvalidID
	}
	key := shelfBookKey(sourceID, bookID)

	s.mu.Lock()
	defer s.mu.Unlock()

	existing, exists := s.items[key]
	if !exists {
		return nil
	}
	if existing.LastReadAt.IsZero() {
		delete(s.items, key)
	} else {
		updated := existing
		updated.InShelf = false
		updated.UpdatedAt = s.now().UTC()
		s.items[key] = updated
	}
	if err := s.saveLocked(); err != nil {
		s.items[key] = existing
		return err
	}
	return nil
}

// MergeCloudShelf reconciles built-in Fanqie ("fanqie") bookshelf membership
// against a verified cloud snapshot. Custom book sources and all bookmarks are
// strictly untouched, local reading progress is preserved whenever present, and
// removed shelf books with reading history or bookmarks are kept with InShelf=false.
func (s *Store) MergeCloudShelf(cloud []ShelfItem) (added, removed, kept int, err error) {
	cloudMap := make(map[string]ShelfItem, len(cloud))
	for _, it := range cloud {
		it.BookID = strings.TrimSpace(it.BookID)
		if it.BookID == "" || normalizeSourceID(it.SourceID) != BuiltinSourceID {
			continue
		}
		it.SourceID = BuiltinSourceID
		it.Score = NormalizeBookScore(it.Score)
		key := shelfBookKey(BuiltinSourceID, it.BookID)
		if prev, dup := cloudMap[key]; dup {
			cloudMap[key] = mergeShelfMetadata(prev, it)
		} else {
			cloudMap[key] = it
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	prevItems := make(map[string]ShelfItem, len(s.items))
	for k, v := range s.items {
		prevItems[k] = v
	}
	bookmarkedKeys := make(map[string]bool, len(s.bookmarks))
	for _, bm := range s.bookmarks {
		bookmarkedKeys[shelfBookKey(bm.SourceID, bm.BookID)] = true
	}

	now := s.now().UTC()
	dirty := false

	for key, incoming := range cloudMap {
		existing, exists := s.items[key]
		if !exists {
			next := incoming
			next.SourceID = BuiltinSourceID
			next.InShelf = true
			if next.AddedAt.IsZero() {
				next.AddedAt = now
			} else {
				next.AddedAt = next.AddedAt.UTC()
			}
			if next.UpdatedAt.IsZero() {
				next.UpdatedAt = next.AddedAt
			} else {
				next.UpdatedAt = next.UpdatedAt.UTC()
			}
			if !next.LastReadAt.IsZero() {
				next.LastReadAt = next.LastReadAt.UTC()
			}
			s.items[key] = next
			added++
			dirty = true
			continue
		}

		if existing.InShelf {
			kept++
		} else {
			added++
		}
		next := existing
		next.SourceID = BuiltinSourceID
		next.InShelf = true
		if incoming.Title != "" {
			next.Title = incoming.Title
		}
		if incoming.Author != "" {
			next.Author = incoming.Author
		}
		if incoming.CoverURL != "" {
			next.CoverURL = incoming.CoverURL
		}
		if incoming.Category != "" {
			next.Category = incoming.Category
		}
		if incoming.Score != "" {
			next.Score = incoming.Score
		}
		if incoming.ChapterTotal > 0 {
			next.ChapterTotal = incoming.ChapterTotal
		}
		hasLocalProgress := existing.LastItemID != "" ||
			existing.LastTitle != "" ||
			existing.LastOrder > 0 ||
			existing.ParagraphIndex > 0 ||
			existing.ScrollOffset != 0 ||
			!existing.LastReadAt.IsZero()
		if !hasLocalProgress {
			if incoming.LastItemID != "" {
				next.LastItemID = incoming.LastItemID
			}
			if incoming.LastTitle != "" {
				next.LastTitle = incoming.LastTitle
			}
			if incoming.LastOrder > 0 {
				next.LastOrder = incoming.LastOrder
			}
			if incoming.ParagraphIndex > 0 {
				next.ParagraphIndex = incoming.ParagraphIndex
			}
			if incoming.ScrollOffset != 0 {
				next.ScrollOffset = incoming.ScrollOffset
			}
			if !incoming.LastReadAt.IsZero() {
				next.LastReadAt = incoming.LastReadAt.UTC()
			}
		}
		if !incoming.AddedAt.IsZero() && (next.AddedAt.IsZero() || incoming.AddedAt.Before(next.AddedAt)) {
			next.AddedAt = incoming.AddedAt.UTC()
		}
		if next.AddedAt.IsZero() {
			next.AddedAt = now
		}
		if !incoming.UpdatedAt.IsZero() && incoming.UpdatedAt.After(next.UpdatedAt) {
			next.UpdatedAt = incoming.UpdatedAt.UTC()
		}
		if !existing.InShelf && next.UpdatedAt.Equal(existing.UpdatedAt) {
			next.UpdatedAt = now
		}
		if !shelfItemEqual(existing, next) {
			s.items[key] = next
			dirty = true
		}
	}

	for key, existing := range s.items {
		if normalizeSourceID(existing.SourceID) != BuiltinSourceID || !existing.InShelf {
			continue
		}
		if _, inCloud := cloudMap[key]; inCloud {
			continue
		}
		removed++
		dirty = true
		if !existing.LastReadAt.IsZero() || existing.LastItemID != "" || bookmarkedKeys[key] {
			updated := existing
			updated.InShelf = false
			updated.UpdatedAt = now
			s.items[key] = updated
		} else {
			delete(s.items, key)
		}
	}

	if dirty {
		if err := s.saveLocked(); err != nil {
			s.items = prevItems
			return 0, 0, 0, err
		}
	}
	return added, removed, kept, nil
}

func cloudProgressEqual(a, b *CloudProgress) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.BookID == b.BookID &&
		a.ItemID == b.ItemID &&
		a.ChapterTitle == b.ChapterTitle &&
		a.ChapterOrder == b.ChapterOrder &&
		a.ProgressRate == b.ProgressRate &&
		a.ParagraphIndex == b.ParagraphIndex &&
		a.UpdatedAt.Equal(b.UpdatedAt)
}

func shelfItemEqual(a, b ShelfItem) bool {
	return a.BookID == b.BookID &&
		a.SourceID == b.SourceID &&
		a.Title == b.Title &&
		a.Author == b.Author &&
		a.CoverURL == b.CoverURL &&
		a.Category == b.Category &&
		a.Score == b.Score &&
		a.ChapterTotal == b.ChapterTotal &&
		a.LastItemID == b.LastItemID &&
		a.LastTitle == b.LastTitle &&
		a.LastOrder == b.LastOrder &&
		a.ParagraphIndex == b.ParagraphIndex &&
		a.ScrollOffset == b.ScrollOffset &&
		a.InShelf == b.InShelf &&
		a.AddedAt.Equal(b.AddedAt) &&
		a.UpdatedAt.Equal(b.UpdatedAt) &&
		a.LastReadAt.Equal(b.LastReadAt) &&
		a.LocalReadAt.Equal(b.LocalReadAt) &&
		cloudProgressEqual(a.CloudProgress, b.CloudProgress)
}

func hasLocalReadingProgress(it ShelfItem) bool {
	return it.LastItemID != "" ||
		it.LastTitle != "" ||
		it.LastOrder > 0 ||
		it.ParagraphIndex > 0 ||
		it.ScrollOffset != 0 ||
		!it.LocalReadAt.IsZero() ||
		!it.LastReadAt.IsZero()
}

func (s *Store) AutoSyncCloudProgress() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.autoSyncCloudProgress
}

func (s *Store) SetAutoSyncCloudProgress(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autoSyncCloudProgress == enabled {
		return nil
	}
	prev := s.autoSyncCloudProgress
	s.autoSyncCloudProgress = enabled
	if err := s.saveLocked(); err != nil {
		s.autoSyncCloudProgress = prev
		return err
	}
	return nil
}

// MergeCloudProgress records cloud reading progress for built-in Fanqie books.
// Unread local books always adopt the cloud position immediately. For books
// with existing local reading history, newer cloud progress advances the active
// reading position automatically when AutoSyncCloudProgress is enabled (the
// default) while preserving fresher local progress; when AutoSyncCloudProgress
// is explicitly disabled, only the CloudProgress snapshot is recorded so the
// reader can prompt the user before jumping.
func (s *Store) MergeCloudProgress(entries []CloudProgress) (int, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	byBook := make(map[string]CloudProgress, len(entries))
	for _, raw := range entries {
		cp, ok := normalizeCloudProgress(raw)
		if !ok {
			continue
		}
		if prev, dup := byBook[cp.BookID]; dup {
			byBook[cp.BookID] = mergeCloudProgressEntry(prev, cp)
		} else {
			byBook[cp.BookID] = cp
		}
	}
	if len(byBook) == 0 {
		return 0, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	prevItems := make(map[string]ShelfItem, len(s.items))
	for k, v := range s.items {
		prevItems[k] = cloneShelfItem(v)
	}

	now := s.now().UTC()
	updated := 0
	for bookID, cp := range byBook {
		key := shelfBookKey(BuiltinSourceID, bookID)
		existing, exists := s.items[key]
		if !exists || normalizeSourceID(existing.SourceID) != BuiltinSourceID {
			continue
		}
		if existing.CloudProgress != nil && existing.CloudProgress.UpdatedAt.After(cp.UpdatedAt) {
			continue
		}
		if existing.CloudProgress != nil && existing.CloudProgress.ItemID != "" && existing.CloudProgress.ItemID == cp.ItemID {
			if cp.ChapterOrder <= 0 && existing.CloudProgress.ChapterOrder > 0 {
				cp.ChapterOrder = existing.CloudProgress.ChapterOrder
			}
			if cp.ChapterTitle == "" && existing.CloudProgress.ChapterTitle != "" {
				cp.ChapterTitle = existing.CloudProgress.ChapterTitle
			}
		}
		next := cloneShelfItem(existing)
		cpCopy := cp
		if next.CloudProgress == nil || !cloudProgressEqual(next.CloudProgress, &cpCopy) {
			next.CloudProgress = &cpCopy
		}
		adopt := !hasLocalReadingProgress(existing)
		var cmp CloudProgressComparison
		if !adopt && s.autoSyncCloudProgress {
			localSnap := LocalProgressSnapshot{
				ItemID:         existing.LastItemID,
				ChapterOrder:   existing.LastOrder,
				ParagraphIndex: existing.ParagraphIndex,
				ScrollRatio:    existing.ScrollOffset,
				ReadAt:         LocalReadTime(existing),
			}
			cmp = CompareCloudProgress(localSnap, cp, nil)
			adopt = cmp.CloudNewer && cmp.Differs
		}
		if adopt {
			chapterChanged := cp.ItemID != "" && existing.LastItemID != "" && cp.ItemID != existing.LastItemID
			if cp.ItemID != "" {
				next.LastItemID = cp.ItemID
			}
			if chapterChanged {
				next.LastTitle = cp.ChapterTitle
				next.LastOrder = cp.ChapterOrder
			} else {
				if cp.ChapterTitle != "" {
					next.LastTitle = cp.ChapterTitle
				}
				if cp.ChapterOrder > 0 {
					next.LastOrder = cp.ChapterOrder
				}
			}
			next.ParagraphIndex = max(0, cp.ParagraphIndex)
			next.ScrollOffset = clampProgressRate(cp.ProgressRate)
			readAt := cp.UpdatedAt
			if readAt.IsZero() {
				readAt = now
			}
			next.LastReadAt = readAt.UTC()
			next.LocalReadAt = readAt.UTC()
			if readAt.After(next.UpdatedAt) {
				next.UpdatedAt = readAt.UTC()
			}
		} else if s.autoSyncCloudProgress && cmp.CloudNewer && cmp.SameChapter {
			if next.LastItemID == "" && cp.ItemID != "" {
				next.LastItemID = cp.ItemID
			}
			if next.LastOrder <= 0 && cp.ChapterOrder > 0 {
				next.LastOrder = cp.ChapterOrder
			}
			if next.LastTitle == "" && cp.ChapterTitle != "" {
				next.LastTitle = cp.ChapterTitle
			}
		}
		if !shelfItemEqual(existing, next) {
			s.items[key] = next
			updated++
		}
	}
	if updated > 0 {
		if err := s.saveLocked(); err != nil {
			s.items = prevItems
			return 0, err
		}
	}
	return updated, nil
}

// HydrateProgressFromDirectory fills missing chapter order or title on a stored
// built-in book's local or cloud progress using a resolved TOC without altering
// reading timestamps.
func (s *Store) HydrateProgressFromDirectory(bookID string, dir *Directory) bool {
	bookID = strings.TrimSpace(bookID)
	if bookID == "" || dir == nil || len(dir.Chapters) == 0 {
		return false
	}
	key := shelfBookKey(BuiltinSourceID, bookID)

	s.mu.Lock()
	defer s.mu.Unlock()

	existing, exists := s.items[key]
	if !exists || normalizeSourceID(existing.SourceID) != BuiltinSourceID {
		return false
	}
	next := cloneShelfItem(existing)
	if len(dir.Chapters) > 0 && next.ChapterTotal != len(dir.Chapters) {
		next.ChapterTotal = len(dir.Chapters)
	}
	if next.LastItemID != "" && (next.LastOrder <= 0 || next.LastTitle == "") {
		if ord, title, ok := lookupDirectoryChapter(dir, next.LastItemID); ok {
			if next.LastOrder <= 0 && ord > 0 {
				next.LastOrder = ord
			}
			if next.LastTitle == "" && title != "" {
				next.LastTitle = title
			}
		}
	}
	if next.CloudProgress != nil && next.CloudProgress.ItemID != "" &&
		(next.CloudProgress.ChapterOrder <= 0 || next.CloudProgress.ChapterTitle == "") {
		if ord, title, ok := lookupDirectoryChapter(dir, next.CloudProgress.ItemID); ok {
			if next.CloudProgress.ChapterOrder <= 0 && ord > 0 {
				next.CloudProgress.ChapterOrder = ord
			}
			if next.CloudProgress.ChapterTitle == "" && title != "" {
				next.CloudProgress.ChapterTitle = title
			}
		}
	}
	if shelfItemEqual(existing, next) {
		return false
	}
	s.items[key] = next
	if err := s.saveLocked(); err != nil {
		s.items[key] = existing
		return false
	}
	return true
}

func lookupDirectoryChapter(dir *Directory, itemID string) (order int, title string, ok bool) {
	if dir == nil || itemID == "" {
		return 0, "", false
	}
	for i, ch := range dir.Chapters {
		if ch.ItemID == itemID {
			ord := ch.Order
			if ord <= 0 {
				ord = ch.RealOrder
			}
			if ord <= 0 {
				ord = i + 1
			}
			return ord, ch.Title, true
		}
	}
	return 0, "", false
}

// ApplyCloudProgress commits a chosen cloud progress snapshot as the book's
// active local reading position for a built-in Fanqie book.
func (s *Store) ApplyCloudProgress(bookID string, raw CloudProgress) (ShelfItem, error) {
	id, err := validateCloudBookID(bookID)
	if err != nil {
		return ShelfItem{}, err
	}
	raw.BookID = id
	cp, ok := normalizeCloudProgress(raw)
	if !ok {
		return ShelfItem{}, ErrInvalidID
	}
	key := shelfBookKey(BuiltinSourceID, id)

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	existing, exists := s.items[key]
	next := cloneShelfItem(existing)
	if !exists {
		next = ShelfItem{
			BookID:   id,
			SourceID: BuiltinSourceID,
		}
	}
	next.SourceID = BuiltinSourceID
	if cp.ItemID != "" {
		next.LastItemID = cp.ItemID
	}
	if cp.ChapterTitle != "" {
		next.LastTitle = cp.ChapterTitle
	}
	if cp.ChapterOrder > 0 {
		next.LastOrder = cp.ChapterOrder
	}
	next.ParagraphIndex = max(0, cp.ParagraphIndex)
	next.ScrollOffset = clampProgressRate(cp.ProgressRate)
	readAt := now
	if cp.UpdatedAt.After(readAt) {
		readAt = cp.UpdatedAt.UTC()
	}
	next.LastReadAt = readAt
	next.LocalReadAt = readAt
	next.UpdatedAt = now
	cpCopy := cp
	next.CloudProgress = &cpCopy

	s.items[key] = next
	if err := s.saveLocked(); err != nil {
		if exists {
			s.items[key] = existing
		} else {
			delete(s.items, key)
		}
		return ShelfItem{}, err
	}
	return cloneShelfItem(next), nil
}

// SetProgress updates a book's reading position and recent-read timestamp.
func (s *Store) SetProgress(item ShelfItem) (ShelfItem, error) {
	item.BookID = strings.TrimSpace(item.BookID)
	if item.BookID == "" {
		return ShelfItem{}, ErrInvalidID
	}
	item.SourceID = normalizeSourceID(item.SourceID)
	item.Score = NormalizeBookScore(item.Score)
	key := shelfBookKey(item.SourceID, item.BookID)

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	existing, exists := s.items[key]
	merged := item
	if exists {
		merged = mergeShelfMetadata(existing, item)
		merged.InShelf = existing.InShelf || item.InShelf
		merged.AddedAt = existing.AddedAt
	}
	if item.LastItemID != "" {
		merged.LastItemID = item.LastItemID
	}
	if item.LastTitle != "" {
		merged.LastTitle = item.LastTitle
	}
	if item.LastOrder > 0 || item.LastItemID != "" {
		merged.LastOrder = item.LastOrder
	}
	merged.ParagraphIndex = item.ParagraphIndex
	merged.ScrollOffset = item.ScrollOffset
	if item.LastReadAt.IsZero() {
		merged.LastReadAt = now
	} else {
		merged.LastReadAt = item.LastReadAt.UTC()
	}
	if !item.LocalReadAt.IsZero() {
		merged.LocalReadAt = item.LocalReadAt.UTC()
	} else {
		merged.LocalReadAt = merged.LastReadAt
	}
	if item.CloudProgress != nil {
		merged.CloudProgress = cloneCloudProgress(item.CloudProgress)
	} else if exists {
		merged.CloudProgress = cloneCloudProgress(existing.CloudProgress)
	}
	merged.UpdatedAt = now

	s.items[key] = cloneShelfItem(merged)
	if err := s.saveLocked(); err != nil {
		if exists {
			s.items[key] = existing
		} else {
			delete(s.items, key)
		}
		return ShelfItem{}, err
	}
	return cloneShelfItem(merged), nil
}

func mergeShelfMetadata(base, patch ShelfItem) ShelfItem {
	out := cloneShelfItem(base)
	if patch.Title != "" {
		out.Title = patch.Title
	}
	if patch.Author != "" {
		out.Author = patch.Author
	}
	if patch.CoverURL != "" {
		out.CoverURL = patch.CoverURL
	}
	if patch.Category != "" {
		out.Category = patch.Category
	}
	if patch.Score != "" {
		out.Score = patch.Score
	}
	if patch.ChapterTotal > 0 {
		out.ChapterTotal = patch.ChapterTotal
	}
	if patch.LastItemID != "" {
		out.LastItemID = patch.LastItemID
	}
	if patch.LastTitle != "" {
		out.LastTitle = patch.LastTitle
	}
	if patch.LastOrder > 0 {
		out.LastOrder = patch.LastOrder
	}
	if !patch.LastReadAt.IsZero() && patch.LastReadAt.After(out.LastReadAt) {
		out.LastReadAt = patch.LastReadAt
	}
	if !patch.LocalReadAt.IsZero() && patch.LocalReadAt.After(out.LocalReadAt) {
		out.LocalReadAt = patch.LocalReadAt
	}
	if patch.CloudProgress != nil {
		out.CloudProgress = cloneCloudProgress(patch.CloudProgress)
	}
	if !patch.AddedAt.IsZero() && (out.AddedAt.IsZero() || patch.AddedAt.Before(out.AddedAt)) {
		out.AddedAt = patch.AddedAt
	}
	return out
}

// GetShelfItem returns the stored entry for a book, if any.
func (s *Store) GetShelfItem(sourceID, bookID string) (ShelfItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	it, ok := s.items[shelfBookKey(sourceID, bookID)]
	if !ok {
		return ShelfItem{}, false
	}
	return cloneShelfItem(it), true
}

// UpdateBookScore updates the stored Score for an existing shelf/recent entry
// without changing reading or shelf ordering timestamps.
func (s *Store) UpdateBookScore(sourceID, bookID, rawScore string) bool {
	bookID = strings.TrimSpace(bookID)
	score := NormalizeBookScore(rawScore)
	if bookID == "" || score == "" {
		return false
	}
	return s.UpdateBookScores(sourceID, map[string]string{bookID: score}) > 0
}

// UpdateBookScores batch-updates Score on existing shelf/recent entries with a
// single disk write, without altering UpdatedAt or LastReadAt timestamps.
func (s *Store) UpdateBookScores(sourceID string, scores map[string]string) int {
	if len(scores) == 0 {
		return 0
	}
	src := normalizeSourceID(sourceID)
	s.mu.Lock()
	defer s.mu.Unlock()

	var prev map[string]ShelfItem
	updated := 0
	for rawID, rawScore := range scores {
		id := strings.TrimSpace(rawID)
		score := NormalizeBookScore(rawScore)
		if id == "" || score == "" {
			continue
		}
		key := shelfBookKey(src, id)
		existing, ok := s.items[key]
		if !ok || existing.Score == score {
			continue
		}
		if prev == nil {
			prev = make(map[string]ShelfItem, len(scores))
		}
		prev[key] = existing
		next := cloneShelfItem(existing)
		next.Score = score
		s.items[key] = next
		updated++
	}
	if updated == 0 {
		return 0
	}
	if err := s.saveLocked(); err != nil {
		for key, old := range prev {
			s.items[key] = old
		}
		return 0
	}
	return updated
}

// ListShelf returns all books currently on the bookshelf, newest updated first.
func (s *Store) ListShelf() []ShelfItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ShelfItem, 0, len(s.items))
	for _, it := range s.items {
		if it.InShelf && !IsExternalSource(it.SourceID) {
			out = append(out, cloneShelfItem(it))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		if !out[i].AddedAt.Equal(out[j].AddedAt) {
			return out[i].AddedAt.After(out[j].AddedAt)
		}
		return out[i].BookID < out[j].BookID
	})
	return out
}

// ListReadOf returns one source's books with a reading position, in no
// order: an external source's (MyWXRead) records, which ListRecent leaves out.
func (s *Store) ListReadOf(sourceID string) []ShelfItem {
	src := normalizeSourceID(sourceID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []ShelfItem
	for _, it := range s.items {
		if normalizeSourceID(it.SourceID) == src && it.LastItemID != "" {
			out = append(out, cloneShelfItem(it))
		}
	}
	return out
}

// ListRecent returns recently read books ordered by LastReadAt descending.
// Neither list holds external sources' books (MyWXRead): they only borrow
// the store for their reading position and list on their own plugin page.
func (s *Store) ListRecent(limit int) []ShelfItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ShelfItem, 0, len(s.items))
	for _, it := range s.items {
		if !it.LastReadAt.IsZero() && !IsExternalSource(it.SourceID) {
			out = append(out, cloneShelfItem(it))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastReadAt.Equal(out[j].LastReadAt) {
			return out[i].LastReadAt.After(out[j].LastReadAt)
		}
		return out[i].BookID < out[j].BookID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// AddBookmark saves a bookmark, generating a random ID when empty.
func (s *Store) AddBookmark(bm Bookmark) (Bookmark, error) {
	bm.BookID = strings.TrimSpace(bm.BookID)
	bm.ItemID = strings.TrimSpace(bm.ItemID)
	if bm.BookID == "" || bm.ItemID == "" {
		return Bookmark{}, ErrInvalidID
	}
	if bm.ParagraphIndex < 0 {
		bm.ParagraphIndex = 0
	}
	bm.SourceID = normalizeSourceID(bm.SourceID)
	bm.ID = strings.TrimSpace(bm.ID)
	if bm.ID == "" {
		bm.ID = newRandomID()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	prev, existed := s.bookmarks[bm.ID]
	if bm.CreatedAt.IsZero() {
		if existed && !prev.CreatedAt.IsZero() {
			bm.CreatedAt = prev.CreatedAt
		} else {
			bm.CreatedAt = now
		}
	}
	bm.UpdatedAt = now
	s.bookmarks[bm.ID] = bm
	if err := s.saveLocked(); err != nil {
		if existed {
			s.bookmarks[bm.ID] = prev
		} else {
			delete(s.bookmarks, bm.ID)
		}
		return Bookmark{}, err
	}
	return bm, nil
}

// DeleteBookmark removes a bookmark by ID.
func (s *Store) DeleteBookmark(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrInvalidID
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, existed := s.bookmarks[id]
	if !existed {
		return nil
	}
	delete(s.bookmarks, id)
	if err := s.saveLocked(); err != nil {
		s.bookmarks[id] = prev
		return err
	}
	return nil
}

// ListBookmarks returns bookmarks for a book (or all bookmarks when bookID is empty).
func (s *Store) ListBookmarks(sourceID, bookID string) []Bookmark {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var key string
	if strings.TrimSpace(bookID) != "" {
		key = shelfBookKey(sourceID, bookID)
	}
	return s.snapshotBookmarksLocked(key)
}

// ExportJSON returns a versioned JSON backup of all shelf items, bookmarks, and video favorites.
func (s *Store) ExportJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	exp := ShelfExport{
		Version:        shelfSchemaVersion,
		ExportedAt:     s.now().UTC(),
		Items:          s.snapshotItemsLocked(),
		Bookmarks:      s.snapshotBookmarksLocked(""),
		VideoFavorites: s.snapshotVideoFavoritesLocked(),
	}
	return json.MarshalIndent(exp, "", "  ")
}

// ImportJSON validates and merges a JSON backup, keeping entries with newer timestamps.
func (s *Store) ImportJSON(data []byte) (importedItems, importedBookmarks int, err error) {
	if len(data) > maxShelfImportSize {
		return 0, 0, fmt.Errorf("%w: shelf backup exceeds %d MiB", ErrPayloadTooLarge, maxShelfImportSize>>20)
	}
	var exp ShelfExport
	if err := json.Unmarshal(data, &exp); err != nil {
		return 0, 0, fmt.Errorf("%w: %v", ErrNotShelfBackup, err)
	}
	// A book source export also carries "version": 1, so the items key is what
	// tells a shelf backup apart; ExportJSON always writes it.
	var keys struct {
		Items json.RawMessage `json:"items"`
	}
	_ = json.Unmarshal(data, &keys)
	if keys.Items == nil {
		return 0, 0, fmt.Errorf("%w: no items field", ErrNotShelfBackup)
	}
	if exp.Version != shelfSchemaVersion {
		return 0, 0, fmt.Errorf("%w: unsupported version %d", ErrNotShelfBackup, exp.Version)
	}
	if len(exp.Items) > maxShelfEntries || len(exp.Bookmarks) > maxShelfEntries || len(exp.VideoFavorites) > maxShelfEntries {
		return 0, 0, ErrPayloadTooLarge
	}
	for i := range exp.Items {
		exp.Items[i].BookID = strings.TrimSpace(exp.Items[i].BookID)
		if exp.Items[i].BookID == "" {
			return 0, 0, fmt.Errorf("%w: shelf item %d missing book_id", ErrInvalidID, i)
		}
		exp.Items[i].SourceID = normalizeSourceID(exp.Items[i].SourceID)
		exp.Items[i].Score = NormalizeBookScore(exp.Items[i].Score)
	}
	for i := range exp.Bookmarks {
		exp.Bookmarks[i].BookID = strings.TrimSpace(exp.Bookmarks[i].BookID)
		exp.Bookmarks[i].ItemID = strings.TrimSpace(exp.Bookmarks[i].ItemID)
		exp.Bookmarks[i].ID = strings.TrimSpace(exp.Bookmarks[i].ID)
		if exp.Bookmarks[i].BookID == "" || exp.Bookmarks[i].ItemID == "" {
			return 0, 0, fmt.Errorf("%w: bookmark %d missing book_id/item_id", ErrInvalidID, i)
		}
		exp.Bookmarks[i].SourceID = normalizeSourceID(exp.Bookmarks[i].SourceID)
		if exp.Bookmarks[i].ID == "" {
			exp.Bookmarks[i].ID = fmt.Sprintf("%s:%s:%s:%d", exp.Bookmarks[i].SourceID, exp.Bookmarks[i].BookID, exp.Bookmarks[i].ItemID, exp.Bookmarks[i].ParagraphIndex)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	prevItems := make(map[string]ShelfItem, len(s.items))
	for k, v := range s.items {
		prevItems[k] = v
	}
	prevBookmarks := make(map[string]Bookmark, len(s.bookmarks))
	for k, v := range s.bookmarks {
		prevBookmarks[k] = v
	}
	prevVideoFavs := make(map[string]CloudVideoFavorite, len(s.videoFavs))
	for k, v := range s.videoFavs {
		prevVideoFavs[k] = v
	}

	for _, incoming := range exp.Items {
		key := shelfBookKey(incoming.SourceID, incoming.BookID)
		cur, exists := s.items[key]
		if !exists {
			s.items[key] = incoming
			importedItems++
			continue
		}
		if latestShelfTime(incoming).After(latestShelfTime(cur)) {
			merged := incoming
			if cur.InShelf && incoming.InShelf && !cur.AddedAt.IsZero() && (merged.AddedAt.IsZero() || cur.AddedAt.Before(merged.AddedAt)) {
				merged.AddedAt = cur.AddedAt
			}
			if merged.Title == "" {
				merged.Title = cur.Title
			}
			if merged.Author == "" {
				merged.Author = cur.Author
			}
			if merged.CoverURL == "" {
				merged.CoverURL = cur.CoverURL
			}
			if merged.Score == "" {
				merged.Score = cur.Score
			}
			s.items[key] = merged
			importedItems++
		}
	}

	for _, incoming := range exp.Bookmarks {
		cur, exists := s.bookmarks[incoming.ID]
		if !exists || latestBookmarkTime(incoming).After(latestBookmarkTime(cur)) {
			s.bookmarks[incoming.ID] = incoming
			importedBookmarks++
		}
	}

	importedVideoFavs := 0
	for _, raw := range exp.VideoFavorites {
		incoming, ok := normalizeVideoFavorite(raw)
		if !ok {
			continue
		}
		cur, exists := s.videoFavs[incoming.SeriesID]
		if !exists {
			s.videoFavs[incoming.SeriesID] = incoming
			importedVideoFavs++
			continue
		}
		if latestVideoFavTime(incoming).After(latestVideoFavTime(cur)) {
			merged := incoming
			fillVideoFavoriteMeta(&merged, cur)
			if merged.BookType == 0 {
				merged.BookType = cur.BookType
			}
			if merged.CollectedAt.IsZero() {
				merged.CollectedAt = cur.CollectedAt
			}
			s.videoFavs[incoming.SeriesID] = merged
			importedVideoFavs++
		}
	}

	if importedItems > 0 || importedBookmarks > 0 || importedVideoFavs > 0 {
		if err := s.saveLocked(); err != nil {
			s.items = prevItems
			s.bookmarks = prevBookmarks
			s.videoFavs = prevVideoFavs
			return 0, 0, err
		}
	}
	return importedItems, importedBookmarks, nil
}

func latestShelfTime(it ShelfItem) time.Time {
	best := it.UpdatedAt
	if it.LastReadAt.After(best) {
		best = it.LastReadAt
	}
	if it.LocalReadAt.After(best) {
		best = it.LocalReadAt
	}
	if it.AddedAt.After(best) {
		best = it.AddedAt
	}
	return best
}

func latestBookmarkTime(bm Bookmark) time.Time {
	if bm.UpdatedAt.After(bm.CreatedAt) {
		return bm.UpdatedAt
	}
	return bm.CreatedAt
}

func newRandomID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("bm_%d", time.Now().UnixNano())
	}
	return "bm_" + hex.EncodeToString(b[:])
}
