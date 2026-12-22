package plugin

import "strings"

func cloneNoteUsers(in []NoteUser) []NoteUser {
	if len(in) == 0 {
		return nil
	}
	out := make([]NoteUser, len(in))
	for i, u := range in {
		out[i] = NoteUser{ID: strings.Clone(u.ID), Name: strings.Clone(u.Name), Token: strings.Clone(u.Token)}
	}
	return out
}

func cloneStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.Clone(s)
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[strings.Clone(k)] = strings.Clone(v)
	}
	return out
}

func cloneFilterOptions(in []FilterOption) []FilterOption {
	if len(in) == 0 {
		return nil
	}
	out := make([]FilterOption, len(in))
	for i, o := range in {
		out[i] = FilterOption{
			Value:      strings.Clone(o.Value),
			Label:      strings.Clone(o.Label),
			CardAspect: strings.Clone(o.CardAspect),
		}
	}
	return out
}

func cloneFilterGroups(in []FilterGroup) []FilterGroup {
	if len(in) == 0 {
		return nil
	}
	out := make([]FilterGroup, len(in))
	for i, g := range in {
		out[i] = FilterGroup{
			Key:     strings.Clone(g.Key),
			Label:   strings.Clone(g.Label),
			Options: cloneFilterOptions(g.Options),
		}
	}
	return out
}

func cloneBytes(in []byte) []byte {
	if in == nil {
		return nil
	}
	out := make([]byte, len(in))
	copy(out, in)
	return out
}

func cloneBytesMap(in map[string][]byte) map[string][]byte {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]byte, len(in))
	for k, v := range in {
		out[strings.Clone(k)] = cloneBytes(v)
	}
	return out
}

func cloneChannelViewOptions(in *ChannelViewOptions) *ChannelViewOptions {
	if in == nil {
		return nil
	}
	out := *in
	out.CardAspect = strings.Clone(in.CardAspect)
	out.CardStyle = strings.Clone(in.CardStyle)
	return &out
}

func cloneAuthSpec(in *AuthSpec) *AuthSpec {
	if in == nil {
		return nil
	}
	return &AuthSpec{
		WebSign:         in.WebSign,
		PreferWebQR:     in.PreferWebQR,
		LoginURL:        strings.Clone(in.LoginURL),
		WarmupURL:       strings.Clone(in.WarmupURL),
		ClearCookies:    cloneStringSlice(in.ClearCookies),
		VolatileCookies: cloneStringSlice(in.VolatileCookies),
		PopupHosts:      cloneStringSlice(in.PopupHosts),
	}
}

func cloneChannelSpecs(in []ChannelSpec) []ChannelSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]ChannelSpec, len(in))
	for i, ch := range in {
		out[i] = ChannelSpec{
			ID:          strings.Clone(ch.ID),
			Title:       strings.Clone(ch.Title),
			Kind:        strings.Clone(ch.Kind),
			Icon:        strings.Clone(ch.Icon),
			ActiveIcon:  strings.Clone(ch.ActiveIcon),
			View:        strings.Clone(ch.View),
			CardAspect:  strings.Clone(ch.CardAspect),
			ViewOptions: cloneChannelViewOptions(ch.ViewOptions),
			Filters:     cloneFilterGroups(ch.Filters),
		}
	}
	return out
}

func cloneRouteSpecs(in []RouteSpec) []RouteSpec {
	if len(in) == 0 {
		return nil
	}
	out := make([]RouteSpec, len(in))
	for i, r := range in {
		out[i] = RouteSpec{
			ID:         strings.Clone(r.ID),
			Name:       strings.Clone(r.Name),
			ProviderID: strings.Clone(r.ProviderID),
		}
	}
	return out
}

func cloneManifest(m Manifest) Manifest {
	out := m
	for _, s := range []*string{
		&out.ID, &out.Version, &out.Name, &out.Label, &out.Group,
		&out.AccentColor, &out.Layout, &out.CardAspect, &out.Entry, &out.Icon, &out.IconPNG,
		&out.SearchHint, &out.SourceDir,
		&out.Network.LoginURL, &out.Network.BaseURL, &out.Network.ProxyPolicy, &out.Network.ImageReferer,
		&out.Open.IDPattern,
	} {
		*s = strings.Clone(*s)
	}
	out.Aliases = cloneStringSlice(m.Aliases)
	out.Capabilities = cloneStringSlice(m.Capabilities)
	out.Channels = cloneChannelSpecs(m.Channels)
	out.Routes = cloneRouteSpecs(m.Routes)
	out.CatalogFilters = cloneFilterGroups(m.CatalogFilters)
	out.ShortSortOptions = cloneFilterOptions(m.ShortSortOptions)
	out.CalendarKinds = cloneFilterOptions(m.CalendarKinds)
	out.AIExamplePrompts = cloneStringSlice(m.AIExamplePrompts)
	out.Network.AllowedHosts = cloneStringSlice(m.Network.AllowedHosts)
	out.Open.URLHosts = cloneStringSlice(m.Open.URLHosts)
	out.Open.IDQueryParams = cloneStringSlice(m.Open.IDQueryParams)
	out.Open.SearchQueryParams = cloneStringSlice(m.Open.SearchQueryParams)
	out.Auth = cloneAuthSpec(m.Auth)
	out.IconBytes = cloneBytes(m.IconBytes)
	out.PNGBytes = cloneBytes(m.PNGBytes)
	out.Icons = cloneBytesMap(m.Icons)
	return out
}

func cloneCardBadges(in []CardBadge) []CardBadge {
	if len(in) == 0 {
		return nil
	}
	out := make([]CardBadge, len(in))
	for i, b := range in {
		out[i] = CardBadge{
			Text:     strings.Clone(b.Text),
			Icon:     strings.Clone(b.Icon),
			Position: strings.Clone(b.Position),
			Color:    strings.Clone(b.Color),
		}
	}
	return out
}

func cloneCardAuthorView(in *CardAuthorView) *CardAuthorView {
	if in == nil {
		return nil
	}
	return &CardAuthorView{
		Handle:       strings.Clone(in.Handle),
		RingColors:   cloneStringSlice(in.RingColors),
		VerifiedKind: strings.Clone(in.VerifiedKind),
	}
}

func cloneCardActions(in []CardAction) []CardAction {
	if len(in) == 0 {
		return nil
	}
	out := make([]CardAction, len(in))
	for i, a := range in {
		out[i] = CardAction{
			ID:          strings.Clone(a.ID),
			Label:       strings.Clone(a.Label),
			Icon:        strings.Clone(a.Icon),
			Count:       a.Count,
			Active:      a.Active,
			ActiveColor: strings.Clone(a.ActiveColor),
		}
	}
	return out
}

func cloneGalleryImages(in []GalleryImage) []GalleryImage {
	if len(in) == 0 {
		return nil
	}
	var out []GalleryImage
	for _, img := range in {
		if url := strings.TrimSpace(img.URL); url != "" {
			img.URL = strings.Clone(url)
			out = append(out, img)
		}
	}
	return out
}

func clonePostTranslation(in *PostTranslation) *PostTranslation {
	if in == nil {
		return nil
	}
	return &PostTranslation{
		Text:       strings.Clone(in.Text),
		SourceLang: strings.Clone(in.SourceLang),
		Provider:   strings.Clone(in.Provider),
	}
}

func cloneLinkCard(in *LinkCard) *LinkCard {
	if in == nil {
		return nil
	}
	return &LinkCard{
		Kind:        strings.Clone(in.Kind),
		URL:         strings.Clone(in.URL),
		Domain:      strings.Clone(in.Domain),
		Title:       strings.Clone(in.Title),
		Description: strings.Clone(in.Description),
		ImageURL:    strings.Clone(in.ImageURL),
		ImageAspect: in.ImageAspect,
	}
}

func cloneQuotedPost(in *QuotedPost) *QuotedPost {
	if in == nil {
		return nil
	}
	out := *in
	for _, s := range []*string{
		&out.ID, &out.AuthorID, &out.AuthorToken, &out.AuthorName,
		&out.AuthorHandle, &out.AuthorAvatar, &out.AuthorVerified,
		&out.TimeText, &out.Text, &out.PosterURL,
	} {
		*s = strings.Clone(*s)
	}
	out.Translation = clonePostTranslation(in.Translation)
	return &out
}

func cloneUserProfile(in UserProfile) UserProfile {
	out := in
	for _, s := range []*string{
		&out.ID, &out.Name, &out.Avatar, &out.Banner,
		&out.RedID, &out.Verified, &out.Location, &out.Desc,
	} {
		*s = strings.Clone(*s)
	}
	out.BioTranslation = clonePostTranslation(in.BioTranslation)
	return out
}

func clonePreviewVideo(in *PreviewVideo) *PreviewVideo {
	if in == nil {
		return nil
	}
	return &PreviewVideo{
		URL:         strings.Clone(in.URL),
		URLKind:     strings.Clone(in.URLKind),
		Headers:     cloneStringMap(in.Headers),
		DurationSec: in.DurationSec,
	}
}

func clonePreviewFrames(in []PreviewFrame) []PreviewFrame {
	if len(in) == 0 {
		return nil
	}
	out := make([]PreviewFrame, len(in))
	for i, fr := range in {
		out[i] = PreviewFrame{
			URL:     strings.Clone(fr.URL),
			TimeSec: fr.TimeSec,
			Width:   fr.Width,
			Height:  fr.Height,
		}
	}
	return out
}

func cloneFloat64Slice(in []float64) []float64 {
	if len(in) == 0 {
		return nil
	}
	out := make([]float64, len(in))
	copy(out, in)
	return out
}

func clonePreviewSprites(in *PreviewSprites) *PreviewSprites {
	if in == nil {
		return nil
	}
	return &PreviewSprites{
		URL:         strings.Clone(in.URL),
		URLs:        cloneStringSlice(in.URLs),
		Count:       in.Count,
		Cols:        in.Cols,
		Rows:        in.Rows,
		Width:       in.Width,
		Height:      in.Height,
		IntervalSec: in.IntervalSec,
		IntervalMs:  in.IntervalMs,
		TimesSec:    cloneFloat64Slice(in.TimesSec),
		Spec:        strings.Clone(in.Spec),
		Frames:      clonePreviewFrames(in.Frames),
		Headers:     cloneStringMap(in.Headers),
	}
}

// cloneCatalogCard starts from a copy of c, so a field added to CatalogCard
// is carried over even before it is listed here; the strings and slices are
// then detached from the script runtime's memory.
func cloneCatalogCard(c CatalogCard) CatalogCard {
	out := c
	for _, s := range []*string{&out.ID, &out.WorkID, &out.Title, &out.ContentKind, &out.Area, &out.Language,
		&out.PosterURL, &out.BackdropURL, &out.Remarks, &out.Description, &out.Score, &out.CoverAspect, &out.Aspect, &out.AvatarURL,
		&out.AuthorID, &out.AuthorToken, &out.AuthorHandle, &out.AuthorVerified, &out.RepostedBy, &out.TimeText,
		&out.PreviewURL, &out.PreviewURLKind} {
		*s = strings.Clone(*s)
	}
	out.Genres = cloneStringSlice(c.Genres)
	out.Actors = cloneStringSlice(c.Actors)
	out.Directors = cloneStringSlice(c.Directors)
	out.Media = cloneGalleryImages(c.Media)
	out.Social = cloneNoteSocial(c.Social)
	out.Quoted = cloneQuotedPost(c.Quoted)
	out.LinkCard = cloneLinkCard(c.LinkCard)
	out.Translation = clonePostTranslation(c.Translation)
	out.Badges = cloneCardBadges(c.Badges)
	out.AuthorView = cloneCardAuthorView(c.AuthorView)
	out.MetaItems = cloneStringSlice(c.MetaItems)
	out.Actions = cloneCardActions(c.Actions)
	out.PreviewHeaders = cloneStringMap(c.PreviewHeaders)
	out.PreviewImages = cloneStringSlice(c.PreviewImages)
	out.PreviewVideo = clonePreviewVideo(c.PreviewVideo)
	out.PreviewSprites = clonePreviewSprites(c.PreviewSprites)
	return out
}

func cloneCatalogCards(in []CatalogCard) []CatalogCard {
	if in == nil {
		return nil
	}
	out := make([]CatalogCard, len(in))
	for i, c := range in {
		out[i] = cloneCatalogCard(c)
	}
	return out
}

func cloneHomeFeed(hf HomeFeed) HomeFeed {
	var secs []FeedSection
	if hf.Sections != nil {
		secs = make([]FeedSection, len(hf.Sections))
		for i, s := range hf.Sections {
			secs[i] = FeedSection{
				ID:         strings.Clone(s.ID),
				Type:       strings.Clone(s.Type),
				Title:      strings.Clone(s.Title),
				Subtitle:   strings.Clone(s.Subtitle),
				More:       strings.Clone(s.More),
				CardAspect: strings.Clone(s.CardAspect),
				Aspect:     strings.Clone(s.Aspect),
				Cards:      cloneCatalogCards(s.Cards),
			}
		}
	}
	return HomeFeed{
		Sections:   secs,
		NextCursor: strings.Clone(hf.NextCursor),
		HasMore:    hf.HasMore,
	}
}

func cloneBrowsePage(bp BrowsePage) BrowsePage {
	return BrowsePage{
		Cards:      cloneCatalogCards(bp.Cards),
		Page:       bp.Page,
		HasMore:    bp.HasMore,
		CardAspect: strings.Clone(bp.CardAspect),
		Aspect:     strings.Clone(bp.Aspect),
	}
}

func cloneSuggestions(in []Suggestion) []Suggestion {
	if in == nil {
		return nil
	}
	out := make([]Suggestion, len(in))
	for i, s := range in {
		out[i] = Suggestion{
			Label:     strings.Clone(s.Label),
			Subtitle:  strings.Clone(s.Subtitle),
			VariantID: strings.Clone(s.VariantID),
			Playable:  s.Playable,
		}
	}
	return out
}

func clonePlaybackEntry(e PlaybackEntry) PlaybackEntry {
	return PlaybackEntry{
		EpisodeID:       strings.Clone(e.EpisodeID),
		Token:           strings.Clone(e.Token),
		DisplayName:     strings.Clone(e.DisplayName),
		EpisodeNumber:   e.EpisodeNumber,
		ProviderID:      strings.Clone(e.ProviderID),
		PlayFrom:        strings.Clone(e.PlayFrom),
		ResolveRequired: e.ResolveRequired,
	}
}

func cloneShortDramaFeed(sf ShortDramaFeed) ShortDramaFeed {
	var items []ShortDramaItem
	if sf.Items != nil {
		items = make([]ShortDramaItem, len(sf.Items))
		for i, it := range sf.Items {
			items[i] = ShortDramaItem{
				Card:  cloneCatalogCard(it.Card),
				Entry: clonePlaybackEntry(it.Entry),
			}
		}
	}
	return ShortDramaFeed{
		Items:      items,
		NextCursor: strings.Clone(sf.NextCursor),
		HasMore:    sf.HasMore,
	}
}

func cloneCalendarDays(in []CalendarDay) []CalendarDay {
	if in == nil {
		return nil
	}
	out := make([]CalendarDay, len(in))
	for i, d := range in {
		out[i] = CalendarDay{
			Day:   strings.Clone(d.Day),
			Label: strings.Clone(d.Label),
			Cards: cloneCatalogCards(d.Cards),
		}
	}
	return out
}

func cloneTagLinks(in []TagLink) []TagLink {
	if len(in) == 0 {
		return nil
	}
	out := make([]TagLink, len(in))
	for i, t := range in {
		out[i] = TagLink{
			Label:     strings.Clone(t.Label),
			Namespace: strings.Clone(t.Namespace),
			Action:    strings.Clone(t.Action),
			Query:     strings.Clone(t.Query),
			Category:  strings.Clone(t.Category),
			Param:     strings.Clone(t.Param),
			SourceKey: strings.Clone(t.SourceKey),
			List:      strings.Clone(t.List),
			URL:       strings.Clone(t.URL),
		}
	}
	return out
}

func cloneWorkDetail(wd WorkDetail) WorkDetail {
	images := cloneGalleryImages(wd.Images)
	var vars []SeasonVariant
	if wd.Variants != nil {
		vars = make([]SeasonVariant, len(wd.Variants))
		for i, v := range wd.Variants {
			vars[i] = SeasonVariant{
				ID:        strings.Clone(v.ID),
				Title:     strings.Clone(v.Title),
				Season:    strings.Clone(v.Season),
				Remarks:   strings.Clone(v.Remarks),
				PosterURL: strings.Clone(v.PosterURL),
			}
		}
	}
	return WorkDetail{
		Card:                cloneCatalogCard(wd.Card),
		Images:              images,
		Description:         strings.Clone(wd.Description),
		QuestionDesc:        strings.Clone(wd.QuestionDesc),
		QuestionImages:      cloneGalleryImages(wd.QuestionImages),
		FollowerCount:       wd.FollowerCount,
		Translation:         clonePostTranslation(wd.Translation),
		CurrentEpisodeCount: wd.CurrentEpisodeCount,
		TotalEpisodeCount:   wd.TotalEpisodeCount,
		EpisodeProgressText: strings.Clone(wd.EpisodeProgressText),
		Variants:            vars,
		Tags:                cloneTagLinks(wd.Tags),
		Social:              cloneNoteSocial(wd.Social),
	}
}

func cloneNoteSocial(in *NoteSocial) *NoteSocial {
	if in == nil {
		return nil
	}
	out := *in
	for _, s := range []*string{&out.AuthorID, &out.AuthorName, &out.AuthorHandle, &out.AuthorAvatar, &out.AuthorVerified, &out.TimeText, &out.Location} {
		*s = strings.Clone(*s)
	}
	out.Tags = cloneStringSlice(in.Tags)
	out.AuthorToken = strings.Clone(in.AuthorToken)
	out.AtUsers = cloneNoteUsers(in.AtUsers)
	return &out
}

func cloneSubtitleTracks(in []SubtitleTrack) []SubtitleTrack {
	if len(in) == 0 {
		return nil
	}
	out := make([]SubtitleTrack, len(in))
	for i, st := range in {
		out[i] = SubtitleTrack{
			ID:      strings.Clone(st.ID),
			Label:   strings.Clone(st.Label),
			Lang:    strings.Clone(st.Lang),
			Format:  strings.Clone(st.Format),
			URL:     strings.Clone(st.URL),
			Headers: cloneStringMap(st.Headers),
			Default: st.Default,
			Forced:  st.Forced,
		}
	}
	return out
}

func cloneAudioTracks(in []AudioTrack) []AudioTrack {
	if len(in) == 0 {
		return nil
	}
	out := make([]AudioTrack, len(in))
	for i, at := range in {
		out[i] = AudioTrack{
			ID:        strings.Clone(at.ID),
			Index:     at.Index,
			Label:     strings.Clone(at.Label),
			Lang:      strings.Clone(at.Lang),
			Codec:     strings.Clone(at.Codec),
			Channels:  at.Channels,
			StreamURL: strings.Clone(at.StreamURL),
			Default:   at.Default,
		}
	}
	return out
}

func cloneEpisodeItem(ep EpisodeItem) EpisodeItem {
	return EpisodeItem{
		ID:              strings.Clone(ep.ID),
		Number:          ep.Number,
		Track:           strings.Clone(ep.Track),
		Key:             strings.Clone(ep.Key),
		Title:           strings.Clone(ep.Title),
		Token:           strings.Clone(ep.Token),
		PlaybackCount:   ep.PlaybackCount,
		DurationSec:     ep.DurationSec,
		PositionSec:     ep.PositionSec,
		ProgressPercent: ep.ProgressPercent,
		Watched:         ep.Watched,
	}
}

func cloneEpisodeItems(in []EpisodeItem) []EpisodeItem {
	if in == nil {
		return nil
	}
	out := make([]EpisodeItem, len(in))
	for i, ep := range in {
		out[i] = cloneEpisodeItem(ep)
	}
	return out
}

func cloneEpisodePage(ep EpisodePage) EpisodePage {
	return EpisodePage{
		Episodes:   cloneEpisodeItems(ep.Episodes),
		Offset:     ep.Offset,
		Limit:      ep.Limit,
		TotalCount: ep.TotalCount,
		HasMore:    ep.HasMore,
	}
}

func cloneLineOption(lo LineOption) LineOption {
	return LineOption{
		ID:               strings.Clone(lo.ID),
		ProviderID:       strings.Clone(lo.ProviderID),
		Label:            strings.Clone(lo.Label),
		URL:              strings.Clone(lo.URL),
		URLKind:          strings.Clone(lo.URLKind),
		BackupURLs:       cloneStringSlice(lo.BackupURLs),
		ResolveRequired:  lo.ResolveRequired,
		PreferenceWeight: lo.PreferenceWeight,
		Quality:          strings.Clone(lo.Quality),
		MediaSourceID:    strings.Clone(lo.MediaSourceID),
		PlaySessionID:    strings.Clone(lo.PlaySessionID),
		Subtitles:        cloneSubtitleTracks(lo.Subtitles),
		AudioTracks:      cloneAudioTracks(lo.AudioTracks),
		PreviewSprites:   clonePreviewSprites(lo.PreviewSprites),
		Storyboard:       clonePreviewSprites(lo.Storyboard),
		Thumbnails:       clonePreviewSprites(lo.Thumbnails),
	}
}

func cloneLineOptions(in []LineOption) []LineOption {
	if in == nil {
		return nil
	}
	out := make([]LineOption, len(in))
	for i, lo := range in {
		out[i] = cloneLineOption(lo)
	}
	return out
}

func cloneEpisodeResolve(er EpisodeResolve) EpisodeResolve {
	return EpisodeResolve{
		EpisodeID:        strings.Clone(er.EpisodeID),
		EpisodeToken:     strings.Clone(er.EpisodeToken),
		DisplayName:      strings.Clone(er.DisplayName),
		EpisodeNumber:    er.EpisodeNumber,
		PrevEpisodeToken: strings.Clone(er.PrevEpisodeToken),
		NextEpisodeToken: strings.Clone(er.NextEpisodeToken),
		Lines:            cloneLineOptions(er.Lines),
	}
}

func cloneResolvedStream(rs ResolvedStream) ResolvedStream {
	return ResolvedStream{
		StreamURL:           strings.Clone(rs.StreamURL),
		URLKind:             strings.Clone(rs.URLKind),
		IsLive:              rs.IsLive,
		ProviderID:          strings.Clone(rs.ProviderID),
		Label:               strings.Clone(rs.Label),
		Headers:             cloneStringMap(rs.Headers),
		SniffContainerMagic: rs.SniffContainerMagic,
		EpisodeID:           strings.Clone(rs.EpisodeID),
		EpisodeToken:        strings.Clone(rs.EpisodeToken),
		DisplayName:         strings.Clone(rs.DisplayName),
		NextEpisodeToken:    strings.Clone(rs.NextEpisodeToken),
		Lines:               cloneLineOptions(rs.Lines),
		Subtitles:           cloneSubtitleTracks(rs.Subtitles),
		AudioTracks:         cloneAudioTracks(rs.AudioTracks),
		ResumePositionSec:   rs.ResumePositionSec,
		DurationSec:         rs.DurationSec,
		PlaySessionID:       strings.Clone(rs.PlaySessionID),
		MediaSourceID:       strings.Clone(rs.MediaSourceID),
		PreviewSprites:      clonePreviewSprites(rs.PreviewSprites),
		Storyboard:          clonePreviewSprites(rs.Storyboard),
		Thumbnails:          clonePreviewSprites(rs.Thumbnails),
	}
}

func cloneDanmakuItems(in []DanmakuItem) []DanmakuItem {
	if in == nil {
		return nil
	}
	out := make([]DanmakuItem, len(in))
	for i, d := range in {
		out[i] = DanmakuItem{
			TimeMs: d.TimeMs,
			Text:   strings.Clone(d.Text),
			Color:  d.Color,
			Mode:   d.Mode,
		}
	}
	return out
}

func cloneAISearchResult(res AISearchResult) AISearchResult {
	return AISearchResult{
		Answer: strings.Clone(res.Answer),
		Cards:  cloneCatalogCards(res.Cards),
	}
}

func cloneAuthInfo(ai AuthInfo) AuthInfo {
	return AuthInfo{
		SignedIn:  ai.SignedIn,
		IsGuest:   ai.IsGuest,
		UserID:    strings.Clone(ai.UserID),
		Nickname:  strings.Clone(ai.Nickname),
		Avatar:    strings.Clone(ai.Avatar),
		QuotaUsed: ai.QuotaUsed,
		QuotaMax:  ai.QuotaMax,
	}
}

func cloneCommentItem(in CommentItem) CommentItem {
	out := in
	for _, s := range []*string{
		&out.ID, &out.Author, &out.AuthorHandle, &out.AuthorVerified, &out.Avatar, &out.Text, &out.TimeText, &out.Location,
		&out.AuthorID, &out.AuthorToken, &out.ReplyCursor,
	} {
		*s = strings.Clone(*s)
	}
	out.Images = cloneStringSlice(in.Images)
	out.AtUsers = cloneNoteUsers(in.AtUsers)
	out.Translation = clonePostTranslation(in.Translation)
	out.Replies = cloneCommentReplyItems(in.Replies)
	return out
}

func cloneCommentReplyItems(in []CommentReplyItem) []CommentReplyItem {
	if in == nil {
		return nil
	}
	out := make([]CommentReplyItem, len(in))
	for i, r := range in {
		out[i] = CommentReplyItem{
			CommentItem: cloneCommentItem(r.CommentItem),
			ReplyTo:     strings.Clone(r.ReplyTo),
		}
	}
	return out
}

func cloneCommentsPage(in CommentsPage) CommentsPage {
	var comments []CommentItem
	if in.Comments != nil {
		comments = make([]CommentItem, len(in.Comments))
		for i, c := range in.Comments {
			comments[i] = cloneCommentItem(c)
		}
	}
	return CommentsPage{
		Comments:     comments,
		Cursor:       strings.Clone(in.Cursor),
		HasMore:      in.HasMore,
		RootID:       strings.Clone(in.RootID),
		Replies:      cloneCommentReplyItems(in.Replies),
		ReplyCursor:  strings.Clone(in.ReplyCursor),
		ReplyHasMore: in.ReplyHasMore,
	}
}

func cloneComicPage(in ComicPage) ComicPage {
	return ComicPage{
		Index:    in.Index,
		URL:      strings.Clone(in.URL),
		Width:    in.Width,
		Height:   in.Height,
		ImageKey: strings.Clone(in.ImageKey),
	}
}

func cloneComicPages(in []ComicPage) []ComicPage {
	if in == nil {
		return nil
	}
	out := make([]ComicPage, len(in))
	for i, p := range in {
		out[i] = cloneComicPage(p)
	}
	return out
}

func cloneComicChapter(in ComicChapter) ComicChapter {
	return ComicChapter{
		BookID:    strings.Clone(in.BookID),
		BookTitle: strings.Clone(in.BookTitle),
		ChapterID: strings.Clone(in.ChapterID),
		Title:     strings.Clone(in.Title),
		Index:     in.Index,
		Total:     in.Total,
		PrevID:    strings.Clone(in.PrevID),
		NextID:    strings.Clone(in.NextID),
		PageIndex: in.PageIndex,
		Pages:     cloneComicPages(in.Pages),
	}
}
