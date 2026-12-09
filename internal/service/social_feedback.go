package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/model"
	"github.com/obra/edition/internal/social"
)

type ConnectFeedbackInput struct {
	URL            string `json:"url"`
	Token          string `json:"token,omitempty"`
	Label          string `json:"label,omitempty"`
	IncludeReposts *bool  `json:"include_reposts,omitempty"`
	IncludeReplies *bool  `json:"include_replies,omitempty"`
}

type feedbackClient interface {
	FetchManifest(ctx context.Context, baseURL, token string) (social.FeedbackManifest, error)
	PollSourceFeed(ctx context.Context, baseURL, token, platform, slug, kind string, limit int, state social.FeedbackSyncState) ([]social.NormalizedPost, social.FeedbackSyncState, bool, error)
}

func isCuratedFeedbackKind(kind string) bool {
	switch kind {
	case "list", "mentions", "replies", "bookmarks", "profile":
		return true
	default:
		return false
	}
}

func normalizeDisabledSources(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	return out
}

func redactFeedbackText(text, token string) string {
	out := social.RedactFeedURL(text)
	if tok := strings.TrimSpace(token); len(tok) >= 4 {
		out = strings.ReplaceAll(out, tok, "***")
		if escaped := url.PathEscape(tok); len(escaped) >= 4 && escaped != tok {
			out = strings.ReplaceAll(out, escaped, "***")
		}
	}
	return out
}

func socialPlatformLinkTitle(plat string) string {
	switch plat {
	case "x":
		return "X Links"
	case "threads":
		return "Threads Links"
	case "linkedin":
		return "LinkedIn Links"
	case "bluesky":
		return "Bluesky Links"
	case "jsonfeed":
		return "Social Feed Links"
	default:
		if plat == "" {
			return "Social Links"
		}
		r, size := utf8.DecodeRuneInString(plat)
		return string(unicode.ToUpper(r)) + plat[size:] + " Links"
	}
}

// EnsurePlatformLinkFeedTx lazily provisions (or returns) the per-platform
// social link feed edition://social-links/<plat> assigned to the "Social Links"
// category, falling back to legacy edition://social-links when platform is empty.
func (s *SocialService) EnsurePlatformLinkFeedTx(ctx context.Context, tx *db.Tx, platform string) (int64, error) {
	plat := strings.ToLower(strings.TrimSpace(platform))
	if plat == "" {
		if _, err := tx.Exec(ctx, `INSERT OR IGNORE INTO feeds (kind, url, title, paused, poll_interval_sec) VALUES ('social', 'edition://social-links', 'Social Links', 1, 86400)`); err != nil {
			return 0, fmt.Errorf("ensure legacy social feed: %w", err)
		}
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM feeds WHERE url = 'edition://social-links'`).Scan(&id); err != nil {
			return 0, fmt.Errorf("load legacy social feed: %w", err)
		}
		return id, nil
	}

	if _, err := tx.Exec(ctx, `INSERT OR IGNORE INTO categories (name) VALUES ('Social Links')`); err != nil {
		return 0, fmt.Errorf("ensure social links category: %w", err)
	}
	var catID int64
	if err := tx.QueryRow(ctx, `SELECT id FROM categories WHERE name = 'Social Links'`).Scan(&catID); err != nil {
		return 0, fmt.Errorf("load social links category: %w", err)
	}

	feedURL := "edition://social-links/" + plat
	title := socialPlatformLinkTitle(plat)
	var feedID int64
	err := tx.WriteQueryRow(ctx, `
		INSERT INTO feeds (kind, url, title, category_id, paused, poll_interval_sec)
		VALUES ('social', ?, ?, ?, 1, 86400)
		ON CONFLICT (url) DO UPDATE SET
			category_id = COALESCE(feeds.category_id, excluded.category_id),
			unsubscribed_at = NULL
		RETURNING id`,
		feedURL, title, catID,
	).Scan(&feedID)
	if err != nil {
		return 0, fmt.Errorf("ensure platform link feed %q: %w", feedURL, err)
	}
	return feedID, nil
}

func (s *SocialService) ConnectFeedback(ctx context.Context, in ConnectFeedbackInput) (model.SocialSource, error) {
	baseURL, feedToken, err := social.ParseFeedbackInput(in.URL, in.Token)
	if err != nil {
		return model.SocialSource{}, fmt.Errorf("%w: %s", ErrInvalidInput, err.Error())
	}
	fb, ok := s.connectors["feedback"].(feedbackClient)
	if !ok {
		return model.SocialSource{}, ErrUnavailable
	}

	manifest, err := fb.FetchManifest(ctx, baseURL, feedToken)
	if err != nil {
		return model.SocialSource{}, fmt.Errorf("%w: %s", ErrInvalidInput, redactFeedbackText(err.Error(), feedToken))
	}

	key, err := social.EnsureCredentialsKey(ctx, s.db)
	if err != nil {
		return model.SocialSource{}, err
	}

	var existingHandle, existingCfgJSON string
	var existingEnc []byte
	existingErr := s.db.QueryRow(ctx, `SELECT handle, config_json, credentials_enc FROM social_sources WHERE platform = 'feedback' AND account_id = ?`, baseURL).
		Scan(&existingHandle, &existingCfgJSON, &existingEnc)
	if existingErr != nil && !errors.Is(existingErr, db.ErrNoRows) {
		return model.SocialSource{}, fmt.Errorf("lookup feedback source: %w", existingErr)
	}

	cfg, err := mergeSocialConfig(existingCfgJSON, nil, in.IncludeReposts, in.IncludeReplies, nil)
	if err != nil {
		return model.SocialSource{}, err
	}

	creds := social.FeedbackCredentials{
		BaseURL:   baseURL,
		FeedToken: feedToken,
	}
	if len(existingEnc) > 0 {
		var prev social.FeedbackCredentials
		if derr := social.DecryptJSON(key, existingEnc, &prev); derr == nil && len(prev.SourceETags) > 0 {
			creds.SourceETags = prev.SourceETags
		}
	}
	enc, err := social.EncryptJSON(key, creds)
	if err != nil {
		return model.SocialSource{}, err
	}

	discovered := make([]model.FeedbackDiscoveredSource, 0, len(manifest.Sources))
	seenPlats := make(map[string]bool)
	var discoveredPlatforms []string
	for _, ms := range manifest.Sources {
		discovered = append(discovered, model.FeedbackDiscoveredSource{
			Platform:        ms.Platform,
			Kind:            ms.Kind,
			Title:           ms.Title,
			Slug:            ms.Slug,
			StoredItemCount: ms.StoredItemCount,
		})
		if ms.Platform != "" && !seenPlats[ms.Platform] {
			seenPlats[ms.Platform] = true
			discoveredPlatforms = append(discoveredPlatforms, ms.Platform)
		}
	}
	cfg.DiscoveredSources = discovered
	cfgRaw, _ := json.Marshal(cfg)

	u, _ := url.Parse(baseURL)
	defaultLabel := "Feedback"
	if u != nil && u.Hostname() != "" {
		defaultLabel = fmt.Sprintf("Feedback (%s)", u.Hostname())
	}
	handle := cmp.Or(strings.TrimSpace(in.Label), existingHandle, defaultLabel)
	nowStr := db.FormatTime(s.now())

	var id int64
	if err := s.withTx(ctx, func(tx *db.Tx) error {
		if err := tx.WriteQueryRow(ctx, `
			INSERT INTO social_sources (platform, account_id, handle, service_url, auth_mode, credentials_enc, config_json, enabled, error_count, last_error, created_at, updated_at)
			VALUES ('feedback', ?, ?, ?, 'token', ?, ?, 1, 0, '', ?, ?)
			ON CONFLICT (platform, account_id) DO UPDATE SET
				handle = excluded.handle,
				service_url = excluded.service_url,
				auth_mode = excluded.auth_mode,
				credentials_enc = excluded.credentials_enc,
				config_json = excluded.config_json,
				enabled = 1,
				error_count = 0,
				last_error = '',
				updated_at = excluded.updated_at
			RETURNING id`,
			baseURL, handle, baseURL, enc, string(cfgRaw), nowStr, nowStr,
		).Scan(&id); err != nil {
			return fmt.Errorf("save feedback source: %w", err)
		}
		for _, plat := range discoveredPlatforms {
			if _, err := s.EnsurePlatformLinkFeedTx(ctx, tx, plat); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return model.SocialSource{}, err
	}

	if err := s.TriggerSync(ctx, id); err != nil {
		return model.SocialSource{}, err
	}
	return scanSocialSource(s.db.QueryRow(ctx, selectSocialSourceSQL+` WHERE ss.id = ?`, id))
}

func (s *SocialService) runFeedbackPollTimeline(ctx context.Context, conn social.SocialConnector, srcCfg social.SourceConfig, sc model.SocialSourceConfig) error {
	fb, ok := conn.(feedbackClient)
	if !ok {
		return ErrUnavailable
	}
	var creds social.FeedbackCredentials
	if len(srcCfg.Credentials) > 0 {
		if err := json.Unmarshal(srcCfg.Credentials, &creds); err != nil {
			return errors.New("decode feedback credentials")
		}
	}
	if strings.TrimSpace(creds.BaseURL) == "" || strings.TrimSpace(creds.FeedToken) == "" {
		return errors.New("missing feedback credentials")
	}

	manifest, err := fb.FetchManifest(ctx, creds.BaseURL, creds.FeedToken)
	if err != nil {
		return errors.New(redactFeedbackText(err.Error(), creds.FeedToken))
	}

	disabledSet := make(map[string]bool, len(sc.DisabledSources))
	for _, k := range normalizeDisabledSources(sc.DisabledSources) {
		disabledSet[k] = true
	}

	etags := make(map[string]social.FeedbackSyncState, len(creds.SourceETags))
	for k, v := range creds.SourceETags {
		etags[k] = v
	}

	now := s.now()
	cutoff7d := now.Add(-7 * 24 * time.Hour)

	type collectedSubSource struct {
		key        string
		kind       string
		posts      []social.NormalizedPost
		initialSub bool
	}
	discovered := make([]model.FeedbackDiscoveredSource, len(manifest.Sources))
	var collected []collectedSubSource
	var firstErr error
	var attempted, succeeded int
	credsChanged := false
	var newestPostAt *time.Time

	for i, ms := range manifest.Sources {
		var key string
		if ms.Platform != "" && ms.Slug != "" {
			key = strings.ToLower(ms.Platform + "/" + ms.Slug)
		}
		discovered[i] = model.FeedbackDiscoveredSource{
			Platform:        ms.Platform,
			Kind:            ms.Kind,
			Title:           ms.Title,
			Slug:            ms.Slug,
			StoredItemCount: ms.StoredItemCount,
		}
		if key != "" && disabledSet[key] {
			continue
		}

		attempted++
		prevState := etags[key]
		isInitialSub := strings.TrimSpace(prevState.LastSyncedAt) == ""
		posts, nextState, notModified, serr := fb.PollSourceFeed(ctx, creds.BaseURL, creds.FeedToken, ms.Platform, ms.Slug, ms.Kind, 100, prevState)
		if serr != nil {
			redactedErr := redactFeedbackText(serr.Error(), creds.FeedToken)
			discovered[i].LastError = redactedErr
			if firstErr == nil {
				firstErr = errors.New(redactedErr)
			}
			continue
		}
		succeeded++
		if !notModified && nextState != prevState {
			etags[key] = nextState
			credsChanged = true
		}
		if notModified || len(posts) == 0 {
			continue
		}

		keptPosts := make([]social.NormalizedPost, 0, len(posts))
		for _, p := range posts {
			if !p.PostedAt.IsZero() && (newestPostAt == nil || p.PostedAt.After(*newestPostAt)) {
				t := p.PostedAt
				newestPostAt = &t
			}
			if isInitialSub && ms.Kind != "bookmarks" && !p.PostedAt.IsZero() && p.PostedAt.Before(cutoff7d) {
				continue
			}
			keptPosts = append(keptPosts, p)
		}
		if len(keptPosts) > 0 {
			collected = append(collected, collectedSubSource{
				key:        key,
				kind:       ms.Kind,
				posts:      keptPosts,
				initialSub: isInitialSub,
			})
		}
	}

	sc.DiscoveredSources = discovered
	cfgRaw, _ := json.Marshal(sc)

	if attempted > 0 && succeeded == 0 && firstErr != nil {
		_, _ = s.db.Exec(ctx, `UPDATE social_sources SET config_json = ?, updated_at = ? WHERE id = ?`,
			string(cfgRaw), db.FormatTime(now), srcCfg.SourceID)
		return firstErr
	}

	// Lazily provision per-platform link feeds for any newly enabled Feedback platforms.
	var missingPlatforms []string
	seenActivePlats := make(map[string]bool)
	for _, ds := range discovered {
		if ds.Platform == "" || seenActivePlats[ds.Platform] || (ds.Slug != "" && disabledSet[strings.ToLower(ds.Platform+"/"+ds.Slug)]) {
			continue
		}
		seenActivePlats[ds.Platform] = true
		var exists bool
		if qerr := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM feeds WHERE url = ?)`, "edition://social-links/"+ds.Platform).Scan(&exists); qerr == nil && !exists {
			missingPlatforms = append(missingPlatforms, ds.Platform)
		}
	}
	if len(missingPlatforms) > 0 {
		if err := s.withTx(ctx, func(tx *db.Tx) error {
			for _, plat := range missingPlatforms {
				if _, terr := s.EnsurePlatformLinkFeedTx(ctx, tx, plat); terr != nil {
					return terr
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}

	type acctFlag struct {
		key               string
		isFollowed, muted bool
	}
	acctFlags, err := queryAll(ctx, s.db, `SELECT platform, remote_id, is_followed, muted FROM social_accounts WHERE is_followed = 1 OR muted = 1`, func(r rowScanner) (acctFlag, error) {
		var plat, rid string
		var f acctFlag
		if err := r.Scan(&plat, &rid, &f.isFollowed, &f.muted); err != nil {
			return acctFlag{}, err
		}
		f.key = strings.ToLower(plat) + "\x00" + rid
		return f, nil
	})
	if err != nil {
		return err
	}
	followed := make(map[string]bool, len(acctFlags))
	muted := make(map[string]bool)
	for _, f := range acctFlags {
		if f.muted {
			muted[f.key] = true
		} else if f.isFollowed {
			followed[f.key] = true
		}
	}

	batchAuthors := make(map[string]string)
	replyFollowed := make(map[string]bool, len(followed))
	for k, v := range followed {
		replyFollowed[k] = v
	}
	for _, col := range collected {
		for _, p := range col.posts {
			plat := postPlatform(p, "feedback")
			batchAuthors[plat+"\x00"+p.RemoteID] = p.Author.RemoteID
			if col.kind == "following" && len(p.RepostedBy) == 0 && !muted[plat+"\x00"+p.Author.RemoteID] {
				replyFollowed[plat+"\x00"+p.Author.RemoteID] = true
			}
		}
	}

	var freshItems, initialReadItems []socialIngestItem
	for _, col := range collected {
		for _, p := range col.posts {
			plat := postPlatform(p, "feedback")
			if !sc.IncludeReposts && len(p.RepostedBy) > 0 && !followed[plat+"\x00"+p.Author.RemoteID] {
				continue
			}
			if !sc.IncludeReplies && p.IsReply && col.kind != "mentions" && col.kind != "replies" &&
				!isFollowedReply(ctx, s.db, plat, p, batchAuthors, replyFollowed) {
				continue
			}
			followKey := ""
			if col.kind == "following" && len(p.RepostedBy) == 0 {
				followKey = col.key
			}
			initRead := col.kind == "bookmarks" && col.initialSub && !p.PostedAt.IsZero() && p.PostedAt.Before(cutoff7d)
			item := socialIngestItem{
				post:            p,
				followSourceKey: followKey,
				promoteLinks:    true,
				initialRead:     initRead,
			}
			if initRead {
				initialReadItems = append(initialReadItems, item)
			} else {
				freshItems = append(freshItems, item)
			}
		}
	}
	items := append(freshItems, initialReadItems...)

	if len(items) > 0 {
		if _, err := s.ingestItems(ctx, srcCfg.SourceID, "timeline", items, nil); err != nil {
			return errors.New(redactFeedbackText(err.Error(), creds.FeedToken))
		}
	}

	if credsChanged && srcCfg.OnCredentialsUpdated != nil {
		creds.SourceETags = etags
		encoded, err := json.Marshal(creds)
		if err != nil {
			return errors.New("encode updated feedback credentials")
		}
		if err := srcCfg.OnCredentialsUpdated(ctx, encoded); err != nil {
			return errors.New(redactFeedbackText(err.Error(), creds.FeedToken))
		}
	}

	nowStr := db.FormatTime(s.now())
	_, err = s.db.Exec(ctx, `UPDATE social_sources SET config_json = ?, last_post_at = COALESCE(?, last_post_at), last_synced_at = ?, last_error = '', error_count = 0, updated_at = ? WHERE id = ?`,
		string(cfgRaw), db.FormatNullTime(newestPostAt), nowStr, nowStr, srcCfg.SourceID)
	return err
}
