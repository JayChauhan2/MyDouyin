// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/atomicfile"
)

const (
	cacheSubdirName = "cache"
	dirCacheSubdir  = "dir"
	fontCacheSubdir = "fonts"
	maxSafeIDLen    = 128
)

type cacheEntry struct {
	path  string
	size  int64
	atime time.Time
}

// DiskCache manages bounded LRU disk caching for decoded chapters, book
// directories (with TTL), and unpacked fallback fonts under <dir>/cache/.
type DiskCache struct {
	mu           sync.Mutex
	root         string
	limitBytes   int64
	directoryTTL time.Duration
	now          func() time.Time
	entries      map[string]cacheEntry
	totalBytes   int64
}

// NewDiskCache initializes a disk cache under <dir>/cache/.
// Passing dir == "" or limitBytes <= 0 disables disk caching.
func NewDiskCache(dir string, limitBytes int64, directoryTTL time.Duration, now func() time.Time) (*DiskCache, error) {
	if now == nil {
		now = time.Now
	}
	if directoryTTL <= 0 {
		directoryTTL = DefaultDirectoryTTL
	}
	if limitBytes < 0 {
		limitBytes = 0
	}
	c := &DiskCache{
		limitBytes:   limitBytes,
		directoryTTL: directoryTTL,
		now:          now,
		entries:      make(map[string]cacheEntry),
	}
	dir = strings.TrimSpace(dir)
	if dir != "" {
		c.root = filepath.Clean(filepath.Join(dir, cacheSubdirName))
		if c.limitBytes > 0 {
			if err := c.scanLocked(); err != nil {
				return nil, err
			}
		}
	}
	return c, nil
}

func (c *DiskCache) enabledLocked() bool {
	return c != nil && c.root != "" && c.limitBytes > 0
}

func (c *DiskCache) scanLocked() error {
	clear(c.entries)
	c.totalBytes = 0
	if _, err := os.Stat(c.root); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(c.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") { // a write's temp file
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		clean := filepath.Clean(p)
		c.entries[clean] = cacheEntry{
			path:  clean,
			size:  info.Size(),
			atime: info.ModTime(),
		}
		c.totalBytes += info.Size()
		return nil
	})
}

func isSafeToken(s string) bool {
	if s == "" || len(s) > maxSafeIDLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		isAlpha := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		isDigit := ch >= '0' && ch <= '9'
		if !isAlpha && !isDigit && ch != '_' && ch != '-' {
			return false
		}
	}
	return true
}

// ValidateStrictID validates that id consists solely of [A-Za-z0-9_-].
func ValidateStrictID(id string) error {
	if !isSafeToken(id) {
		return fmt.Errorf("%w: %q", ErrInvalidID, id)
	}
	return nil
}

func safeBookSegment(sourceID, bookID string) (string, error) {
	if bookID == "" || strings.Contains(bookID, "..") || strings.ContainsRune(bookID, '\x00') {
		return "", ErrInvalidID
	}
	src := normalizeSourceID(sourceID)
	if src == BuiltinSourceID {
		if !isSafeToken(bookID) {
			return "", ErrInvalidID
		}
		lower := strings.ToLower(bookID)
		if lower == dirCacheSubdir || lower == fontCacheSubdir ||
			strings.HasPrefix(lower, "b_") || strings.HasPrefix(lower, "s_") || strings.HasPrefix(lower, "h_") {
			return "b_" + bookID, nil
		}
		return bookID, nil
	}
	if !isSafeToken(src) {
		return "", ErrInvalidID
	}
	sum := sha256.Sum256([]byte(strconv.Itoa(len(src)) + ":" + src + "\x00" + bookID))
	return "s_" + hex.EncodeToString(sum[:]), nil
}

func safeItemSegment(sourceID, itemID string) (string, error) {
	if itemID == "" || strings.Contains(itemID, "..") || strings.ContainsRune(itemID, '\x00') {
		return "", ErrInvalidID
	}
	src := normalizeSourceID(sourceID)
	if src == BuiltinSourceID {
		if !isSafeToken(itemID) {
			return "", ErrInvalidID
		}
		return itemID, nil
	}
	sum := sha256.Sum256([]byte(strconv.Itoa(len(src)) + ":" + src + "\x00" + itemID))
	return "h_" + hex.EncodeToString(sum[:]), nil
}

func (c *DiskCache) safeJoin(parts ...string) (string, error) {
	all := make([]string, 0, len(parts)+1)
	all = append(all, c.root)
	all = append(all, parts...)
	full := filepath.Clean(filepath.Join(all...))
	prefix := c.root + string(filepath.Separator)
	if !strings.HasPrefix(full, prefix) {
		return "", ErrInvalidID
	}
	return full, nil
}

func (c *DiskCache) chapterPath(sourceID, bookID, itemID string) (string, error) {
	bk, err := safeBookSegment(sourceID, bookID)
	if err != nil {
		return "", err
	}
	ik, err := safeItemSegment(sourceID, itemID)
	if err != nil {
		return "", err
	}
	return c.safeJoin(bk, ik+".json")
}

func (c *DiskCache) dirPath(sourceID, bookID string) (string, error) {
	bk, err := safeBookSegment(sourceID, bookID)
	if err != nil {
		return "", err
	}
	return c.safeJoin(dirCacheSubdir, bk+".json")
}

func (c *DiskCache) fontPath(fontID, ext string) (string, error) {
	fontID = strings.ToLower(strings.TrimSpace(fontID))
	if !isSafeToken(fontID) {
		return "", ErrInvalidID
	}
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	if ext != "ttf" && ext != "woff" {
		return "", ErrInvalidID
	}
	return c.safeJoin(fontCacheSubdir, fontID+"."+ext)
}

func (c *DiskCache) removeEntryLocked(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if prev, ok := c.entries[path]; ok {
		c.totalBytes -= prev.size
		delete(c.entries, path)
		if c.totalBytes < 0 {
			c.totalBytes = 0
		}
	}
	parent := filepath.Dir(path)
	if parent != c.root {
		_ = os.Remove(parent) // succeeds only if empty
	}
	return nil
}

func (c *DiskCache) writeEntryLocked(path string, data []byte) error {
	size := int64(len(data))
	if size > c.limitBytes {
		return c.removeEntryLocked(path)
	}
	prev, hadPrev := c.entries[path]
	delta := size
	if hadPrev {
		delta = size - prev.size
	}
	if err := c.evictForLocked(delta, path); err != nil {
		return err
	}
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return err
	}
	if hadPrev {
		c.totalBytes -= prev.size
	}
	now := c.now()
	_ = os.Chtimes(path, now, now)
	c.entries[path] = cacheEntry{
		path:  path,
		size:  size,
		atime: now,
	}
	c.totalBytes += size
	if c.totalBytes < 0 {
		c.totalBytes = 0
	}
	return nil
}

func (c *DiskCache) touchLocked(path string) {
	now := c.now()
	if e, ok := c.entries[path]; ok {
		e.atime = now
		c.entries[path] = e
	}
	_ = os.Chtimes(path, now, now)
}

func (c *DiskCache) evictForLocked(incoming int64, excludePath string) error {
	if c.totalBytes+incoming <= c.limitBytes {
		return nil
	}
	list := make([]cacheEntry, 0, len(c.entries))
	for _, e := range c.entries {
		if e.path == excludePath {
			continue
		}
		list = append(list, e)
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].atime.Equal(list[j].atime) {
			return list[i].atime.Before(list[j].atime)
		}
		return list[i].path < list[j].path
	})
	var removeErr error
	for _, e := range list {
		if c.totalBytes+incoming <= c.limitBytes {
			break
		}
		if err := os.Remove(e.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			removeErr = err
			continue
		}
		delete(c.entries, e.path)
		c.totalBytes -= e.size
		parent := filepath.Dir(e.path)
		if parent != c.root {
			_ = os.Remove(parent) // succeeds only if empty
		}
	}
	if c.totalBytes < 0 {
		c.totalBytes = 0
	}
	if c.totalBytes+incoming > c.limitBytes && removeErr != nil {
		return removeErr
	}
	return nil
}

// GetChapter returns a cached ChapterContent, or (nil, false, nil) on miss.
func (c *DiskCache) GetChapter(sourceID, bookID, itemID string) (*ChapterContent, bool, error) {
	if _, err := safeBookSegment(sourceID, bookID); err != nil {
		return nil, false, err
	}
	if _, err := safeItemSegment(sourceID, itemID); err != nil {
		return nil, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.enabledLocked() {
		return nil, false, nil
	}
	p, err := c.chapterPath(sourceID, bookID, itemID)
	if err != nil {
		return nil, false, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	var ch ChapterContent
	if err := json.Unmarshal(raw, &ch); err != nil {
		_ = c.removeEntryLocked(p)
		return nil, false, nil
	}
	c.touchLocked(p)
	ch.Cached = true
	return &ch, true, nil
}

// PutChapter writes a decoded ChapterContent to the bounded LRU cache.
func (c *DiskCache) PutChapter(sourceID, bookID, itemID string, ch *ChapterContent) error {
	if ch == nil {
		return nil
	}
	if _, err := safeBookSegment(sourceID, bookID); err != nil {
		return err
	}
	if _, err := safeItemSegment(sourceID, itemID); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.enabledLocked() {
		return nil
	}
	p, err := c.chapterPath(sourceID, bookID, itemID)
	if err != nil {
		return err
	}
	cp := *ch
	cp.Cached = false
	data, err := json.Marshal(&cp)
	if err != nil {
		return err
	}
	return c.writeEntryLocked(p, data)
}

// ListCachedChapters reads all cached chapters belonging to one book.
func (c *DiskCache) ListCachedChapters(sourceID, bookID string) ([]ChapterContent, error) {
	bk, err := safeBookSegment(sourceID, bookID)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if !c.enabledLocked() {
		c.mu.Unlock()
		return nil, nil
	}
	bookDir, err := c.safeJoin(bk)
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}

	dirEntries, err := os.ReadDir(bookDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]ChapterContent, 0, len(dirEntries))
	for _, de := range dirEntries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".json") || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(bookDir, de.Name()))
		if err != nil {
			continue
		}
		var ch ChapterContent
		if err := json.Unmarshal(raw, &ch); err != nil {
			continue
		}
		ch.Cached = true
		out = append(out, ch)
	}
	sort.Slice(out, func(i, j int) bool {
		oi, oj := out[i].Order, out[j].Order
		if oi == 0 {
			oi = out[i].RealOrder
		}
		if oj == 0 {
			oj = out[j].RealOrder
		}
		if oi != oj {
			return oi < oj
		}
		return out[i].ItemID < out[j].ItemID
	})
	return out, nil
}

// GetDirectory returns a fresh cached Directory if within DirectoryTTL.
func (c *DiskCache) GetDirectory(sourceID, bookID string) (*Directory, bool, error) {
	return c.getDirectory(sourceID, bookID, false)
}

// GetStaleDirectory returns a cached Directory even if past DirectoryTTL,
// for offline fallback when a live refresh fails.
func (c *DiskCache) GetStaleDirectory(sourceID, bookID string) (*Directory, bool, error) {
	return c.getDirectory(sourceID, bookID, true)
}

func (c *DiskCache) getDirectory(sourceID, bookID string, allowStale bool) (*Directory, bool, error) {
	if _, err := safeBookSegment(sourceID, bookID); err != nil {
		return nil, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.enabledLocked() {
		return nil, false, nil
	}
	p, err := c.dirPath(sourceID, bookID)
	if err != nil {
		return nil, false, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	var dir Directory
	if err := json.Unmarshal(raw, &dir); err != nil {
		_ = c.removeEntryLocked(p)
		return nil, false, nil
	}
	if !allowStale && !dir.FetchedAt.IsZero() && c.now().Sub(dir.FetchedAt) > c.directoryTTL {
		return nil, false, nil
	}
	c.touchLocked(p)
	dir.Cached = true
	return &dir, true, nil
}

// PutDirectory writes a Directory snapshot to cache/dir/<bookID>.json.
func (c *DiskCache) PutDirectory(sourceID, bookID string, dir *Directory) error {
	if dir == nil {
		return nil
	}
	if _, err := safeBookSegment(sourceID, bookID); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.enabledLocked() {
		return nil
	}
	p, err := c.dirPath(sourceID, bookID)
	if err != nil {
		return err
	}
	cp := *dir
	cp.Cached = false
	if cp.FetchedAt.IsZero() {
		cp.FetchedAt = c.now().UTC()
	}
	data, err := json.Marshal(&cp)
	if err != nil {
		return err
	}
	return c.writeEntryLocked(p, data)
}

// GetFont returns cached font bytes (.ttf or .woff) for fontID.
func (c *DiskCache) GetFont(fontID, ext string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.enabledLocked() {
		return nil, false, nil
	}
	p, err := c.fontPath(fontID, ext)
	if err != nil {
		return nil, false, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	c.touchLocked(p)
	return raw, true, nil
}

// PutFont writes font bytes (.ttf or .woff) into the bounded LRU cache.
func (c *DiskCache) PutFont(fontID, ext string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.enabledLocked() {
		return nil
	}
	p, err := c.fontPath(fontID, ext)
	if err != nil {
		return err
	}
	return c.writeEntryLocked(p, data)
}

// Clear removes all cached files under <dir>/cache/.
func (c *DiskCache) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
	c.totalBytes = 0
	if c.root == "" {
		return nil
	}
	if err := os.RemoveAll(c.root); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Stats returns current cache size, file count, configured limit, and enabled flag.
func (c *DiskCache) Stats() CacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return CacheStats{
		Bytes:      c.totalBytes,
		Files:      len(c.entries),
		LimitBytes: c.limitBytes,
		Enabled:    c.enabledLocked(),
	}
}

// SetLimitBytes updates the cache byte limit, evicting older entries if needed.
func (c *DiskCache) SetLimitBytes(limitBytes int64) error {
	if limitBytes < 0 {
		limitBytes = 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	wasEnabled := c.enabledLocked()
	c.limitBytes = limitBytes
	if !c.enabledLocked() {
		return nil
	}
	if !wasEnabled {
		if err := c.scanLocked(); err != nil {
			return err
		}
	}
	return c.evictForLocked(0, "")
}
