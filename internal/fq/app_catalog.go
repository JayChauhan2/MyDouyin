// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// app_catalog.go reads table of contents, book metadata, and search results
// from the anonymous Fanqie app endpoints (/reading/bookapi/directory/all_items/v
// and /reading/bookapi/search/tab/v). The directory endpoint carries no
// web-reader lock flags — chapters that fanqienovel.com walls behind the app QR
// are plain entries here. Paid books are marked from book_info instead.

const (
	appSearchTabBook        = 3
	maxAppSearchCellDepth   = 16
	appMultiDetailBatchSize = 30
)

type appDirectoryRaw struct {
	ItemDataList []appDirectoryItem `json:"item_data_list"`
	BookInfo     *appDirectoryBook  `json:"book_info"`
}

type appDirectoryItem struct {
	ItemID            flexString `json:"item_id"`
	Title             string     `json:"title"`
	VolumeName        string     `json:"volume_name"`
	ChapterWordNumber flexInt    `json:"chapter_word_number"`
	ChapterType       flexString `json:"chapter_type"`
	ContentMD5        string     `json:"content_md5"`
	Version           string     `json:"version"`
	IsReview          bool       `json:"is_review"`
	FirstPassTime     flexInt    `json:"first_pass_time"`
}

type appDirectoryBook struct {
	BookID               flexString `json:"book_id"`
	BookName             string     `json:"book_name"`
	OriginalBookName     string     `json:"original_book_name"`
	VipBook              flexInt    `json:"vip_book"`
	NeedPay              flexInt    `json:"need_pay"`
	SaleType             flexString `json:"sale_type"`
	CreationStatus       flexString `json:"creation_status"`
	UpdateStatus         flexString `json:"update_status"`
	SerialCount          flexInt    `json:"serial_count"`
	ContentChapterNumber flexInt    `json:"content_chapter_number"`
	Category             string     `json:"category"`
	CategoryV2           flexString `json:"category_v2"`
	PureCategoryTags     string     `json:"pure_category_tags"`
	ThumbURL             string     `json:"thumb_url"`
	ExpandThumbURL       string     `json:"expand_thumb_url"`
	Author               string     `json:"author"`
	Abstract             string     `json:"abstract"`
	BookAbstractV2       string     `json:"book_abstract_v2"`
	Genre                flexString `json:"genre"`
	WordNumber           flexInt64  `json:"word_number"`
	Score                flexString `json:"score"`
	ReadCount            flexString `json:"read_count"`
	ReadCntText          string     `json:"read_cnt_text"`
	AddBookshelfCount    flexString `json:"add_bookshelf_count"`
	LastChapterTitle     string     `json:"last_chapter_title"`
	LastChapterItemID    flexString `json:"last_chapter_item_id"`
	LastPublishTime      flexString `json:"last_publish_time"`
	BookType             flexInt    `json:"book_type"`
	IsStory              flexInt    `json:"is_story"`
	Tags                 string     `json:"tags"`
	URL                  string     `json:"url"`
}

func (b *appDirectoryBook) toSummary(fallbackBookID string) BookSummary {
	bookID := firstNonEmpty(strings.TrimSpace(b.BookID.String()), strings.TrimSpace(fallbackBookID))
	catV2 := strings.TrimSpace(b.CategoryV2.String())
	cat := StripHTMLText(b.Category)
	if cat == "" && catV2 != "" {
		cat = extractPrimaryCategoryV2(catV2)
	}
	if cat == "" {
		cat = StripHTMLText(firstNonEmpty(b.PureCategoryTags, b.Tags))
	}
	chapterCount := b.SerialCount.Int()
	if chapterCount == 0 {
		chapterCount = b.ContentChapterNumber.Int()
	}
	return BookSummary{
		BookID:         bookID,
		SourceID:       BuiltinSourceID,
		Title:          StripHTMLText(firstNonEmpty(b.BookName, b.OriginalBookName)),
		Author:         StripHTMLText(b.Author),
		Abstract:       StripHTMLText(firstNonEmpty(b.BookAbstractV2, b.Abstract)),
		Category:       cat,
		CreationStatus: strings.TrimSpace(b.CreationStatus.String()),
		Genre:          strings.TrimSpace(b.Genre.String()),
		CoverURL:       strings.TrimSpace(firstNonEmpty(b.ThumbURL, b.ExpandThumbURL)),
		Score:          NormalizeBookScore(b.Score.String()),
		WordCount:      b.WordNumber.Int64(),
		ReadCount:      firstNonEmpty(strings.TrimSpace(b.ReadCntText), strings.TrimSpace(b.ReadCount.String())),
		ShelfCount:     strings.TrimSpace(b.AddBookshelfCount.String()),
		ChapterCount:   chapterCount,
		PageURL:        strings.TrimSpace(b.URL),
	}
}

func (c *appClient) fetchDirectoryRaw(ctx context.Context, bookID string) (*appDirectoryRaw, error) {
	data, err := c.get(ctx, "/reading/bookapi/directory/all_items/v", [][2]string{
		{"book_id", bookID},
		{"need_book_info", "1"},
		{"tab_type", "0"},
	})
	if err != nil {
		return nil, err
	}
	var raw appDirectoryRaw
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("fq: parse directory/all_items: %w", err)
	}
	return &raw, nil
}

func buildAppDirectory(bookID string, raw *appDirectoryRaw, fetchedAt time.Time) *Directory {
	if raw == nil || len(raw.ItemDataList) == 0 {
		return nil
	}
	// 整书层面的付费标记：vip_book 或 need_pay，出版类按 sale_type 粗判。
	bookPaid := false
	bookPaidStory := false
	if b := raw.BookInfo; b != nil {
		bookPaid = b.VipBook.Int() != 0 || b.NeedPay.Int() != 0
		bookPaidStory = b.IsStory.Int() != 0 && bookPaid
		if strings.EqualFold(b.SaleType.String(), "paid_publication") && b.BookType.Int() != 0 {
			bookPaid = true
		}
	}

	volumes := make([]Volume, 0, 4)
	chapters := make([]ChapterMeta, 0, len(raw.ItemDataList))
	volumeNames := []string{}
	allIDs := make([]string, 0, len(raw.ItemDataList))
	var vol *Volume
	seq := 0
	for _, item := range raw.ItemDataList {
		itemID := strings.TrimSpace(item.ItemID.String())
		if itemID == "" {
			continue
		}
		seq++
		volName := strings.TrimSpace(item.VolumeName)
		if vol == nil || vol.Name != volName {
			volumes = append(volumes, Volume{Name: volName})
			vol = &volumes[len(volumes)-1]
			if len(volumeNames) == 0 || volumeNames[len(volumeNames)-1] != volName {
				volumeNames = append(volumeNames, volName)
			}
		}
		locked, reason := false, ""
		if bookPaid {
			locked, reason = true, LockReasonPaid
		}
		cm := ChapterMeta{
			ItemID:          itemID,
			BookID:          bookID,
			SourceID:        BuiltinSourceID,
			Title:           strings.TrimSpace(item.Title),
			VolumeName:      vol.Name,
			Order:           seq,
			RealOrder:       seq,
			NeedPay:         0,
			Locked:          locked,
			LockReason:      reason,
			PaidPublication: bookPaid,
			PaidStory:       bookPaidStory,
			FirstPassTime:   strconv.Itoa(item.FirstPassTime.Int()),
		}
		vol.Chapters = append(vol.Chapters, cm)
		chapters = append(chapters, cm)
		allIDs = append(allIDs, itemID)
	}
	if len(chapters) == 0 {
		return nil
	}
	creationStatus := ""
	if raw.BookInfo != nil {
		creationStatus = strings.TrimSpace(raw.BookInfo.CreationStatus.String())
	}
	return &Directory{
		BookID:         bookID,
		SourceID:       BuiltinSourceID,
		CreationStatus: creationStatus,
		AllItemIDs:     allIDs,
		VolumeNames:    volumeNames,
		Volumes:        volumes,
		Chapters:       chapters,
		FetchedAt:      fetchedAt,
		SourceName:     SourceApp,
	}
}

// Directory reads the table of contents through the anonymous app channel.
func (c *appClient) Directory(ctx context.Context, bookID string) (*Directory, error) {
	raw, err := c.fetchDirectoryRaw(ctx, bookID)
	if err != nil {
		return nil, err
	}
	dir := buildAppDirectory(bookID, raw, c.now().UTC())
	if dir == nil {
		return nil, ErrNotFound
	}
	return dir, nil
}

// BookDetail reads book metadata and chapter list through the anonymous app
// directory endpoint (openfanqie bookInfo/catalog contract).
func (c *appClient) BookDetail(ctx context.Context, bookID string) (*BookDetail, error) {
	if err := ValidateStrictID(bookID); err != nil {
		return nil, err
	}
	raw, err := c.fetchDirectoryRaw(ctx, bookID)
	if err != nil {
		return nil, err
	}
	if raw.BookInfo == nil {
		return nil, ErrNotFound
	}
	b := raw.BookInfo
	detail := &BookDetail{
		BookSummary:      b.toSummary(bookID),
		CategoryV2:       strings.TrimSpace(b.CategoryV2.String()),
		Status:           strings.TrimSpace(b.UpdateStatus.String()),
		LastChapterID:    strings.TrimSpace(b.LastChapterItemID.String()),
		LastChapterTitle: StripHTMLText(b.LastChapterTitle),
		LastPublishTime:  strings.TrimSpace(b.LastPublishTime.String()),
		SourceName:       SourceApp,
	}
	if dir := buildAppDirectory(bookID, raw, c.now().UTC()); dir != nil {
		detail.VolumeNames = dir.VolumeNames
		detail.Volumes = dir.Volumes
		detail.Chapters = dir.Chapters
		if detail.ChapterCount == 0 {
			detail.ChapterCount = len(dir.Chapters)
		}
		last := dir.Chapters[len(dir.Chapters)-1]
		if detail.LastChapterID == "" {
			detail.LastChapterID = last.ItemID
		}
		if detail.LastChapterTitle == "" {
			detail.LastChapterTitle = last.Title
		}
		if detail.LastPublishTime == "" && last.FirstPassTime != "" && last.FirstPassTime != "0" {
			detail.LastPublishTime = last.FirstPassTime
		}
	}
	if detail.Title == "" && len(detail.Chapters) == 0 {
		return nil, ErrNotFound
	}
	return detail, nil
}

type appSearchTabRaw struct {
	SearchTabs []struct {
		TabType flexInt         `json:"tab_type"`
		Title   string          `json:"title"`
		HasMore flexBool        `json:"has_more"`
		Offset  flexInt         `json:"offset"`
		Data    []appSearchCell `json:"data"`
	} `json:"search_tabs"`
}

type appSearchCell struct {
	BookData    []appDirectoryBook `json:"book_data"`
	BookDataAlt []appDirectoryBook `json:"bookData"`
	CellData    []appSearchCell    `json:"cell_data"`
}

func collectAppSearchBooks(cells []appSearchCell, out *[]BookSummary, seen map[string]struct{}, depth int) {
	if depth >= maxAppSearchCellDepth {
		return
	}
	appendBooks := func(books []appDirectoryBook) {
		for i := range books {
			s := books[i].toSummary("")
			if s.BookID == "" || s.Title == "" {
				continue
			}
			if _, dup := seen[s.BookID]; dup {
				continue
			}
			seen[s.BookID] = struct{}{}
			*out = append(*out, s)
		}
	}
	for _, cell := range cells {
		appendBooks(cell.BookData)
		appendBooks(cell.BookDataAlt)
		if len(cell.CellData) > 0 {
			collectAppSearchBooks(cell.CellData, out, seen, depth+1)
		}
	}
}

// Search queries the anonymous app book search tab (/reading/bookapi/search/tab/v).
func (c *appClient) Search(ctx context.Context, query string, offset, count int) (*SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return &SearchResult{SourceName: SourceApp}, nil
	}
	if offset < 0 {
		offset = 0
	}
	if count <= 0 {
		count = 20
	}
	data, err := c.get(ctx, "/reading/bookapi/search/tab/v", [][2]string{
		{"query", query},
		{"offset", strconv.Itoa(offset)},
		{"count", strconv.Itoa(count)},
		{"tab_type", strconv.Itoa(appSearchTabBook)},
		{"search_source", "1"},
		{"tab_name", "feed"},
		{"user_is_login", "0"},
	})
	if err != nil {
		return nil, err
	}
	var raw appSearchTabRaw
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("fq: parse search/tab: %w", err)
	}
	if len(raw.SearchTabs) == 0 {
		return &SearchResult{Offset: offset, Cursor: strconv.Itoa(offset), SourceName: SourceApp}, nil
	}
	selected := raw.SearchTabs[0]
	for _, tab := range raw.SearchTabs {
		if tab.TabType.Int() == appSearchTabBook {
			selected = tab
			break
		}
	}
	items := make([]BookSummary, 0, len(selected.Data))
	seen := make(map[string]struct{}, len(selected.Data))
	collectAppSearchBooks(selected.Data, &items, seen, 0)

	nextOffset := selected.Offset.Int()
	if nextOffset <= offset {
		nextOffset = offset + len(items)
	}
	return &SearchResult{
		Items:      items,
		Offset:     nextOffset,
		Cursor:     strconv.Itoa(nextOffset),
		HasMore:    bool(selected.HasMore),
		SourceName: SourceApp,
	}, nil
}

// FetchBookScores batch-fetches normalized Fanqie ratings for built-in numeric
// book IDs via the anonymous /reading/bookapi/multi-detail/v endpoint. Returned
// books with no valid rating are mapped to "" so callers can negative-cache
// them without repeated roundtrips.
func (c *appClient) FetchBookScores(ctx context.Context, bookIDs []string) (map[string]string, error) {
	if c == nil || len(bookIDs) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(bookIDs))
	valid := make([]string, 0, len(bookIDs))
	for _, raw := range bookIDs {
		id := strings.TrimSpace(raw)
		if id == "" || !isCommentNumericID(id) {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		valid = append(valid, id)
	}
	if len(valid) == 0 {
		return nil, nil
	}

	out := make(map[string]string, len(valid))
	var firstErr error
	for start := 0; start < len(valid); start += appMultiDetailBatchSize {
		if err := ctx.Err(); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			break
		}
		end := min(start+appMultiDetailBatchSize, len(valid))
		chunk := valid[start:end]
		data, err := c.get(ctx, "/reading/bookapi/multi-detail/v", [][2]string{
			{"book_id", strings.Join(chunk, ",")},
		})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		var rows []struct {
			BookID flexString `json:"book_id"`
			Score  flexString `json:"score"`
		}
		if err := json.Unmarshal(data, &rows); err != nil {
			// Some responses wrap the array inside an object.
			var wrapped struct {
				Data []struct {
					BookID flexString `json:"book_id"`
					Score  flexString `json:"score"`
				} `json:"data"`
			}
			if werr := json.Unmarshal(data, &wrapped); werr != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("fq: parse multi-detail: %w", err)
				}
				continue
			}
			rows = wrapped.Data
		}
		for _, r := range rows {
			id := strings.TrimSpace(r.BookID.String())
			if id == "" {
				continue
			}
			out[id] = NormalizeBookScore(r.Score.String())
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}
