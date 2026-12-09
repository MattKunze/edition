package social

import (
	"context"
	"time"
)

type Capabilities struct{ HasTimeline, HasFollows, HasBacklinks bool }
type SourceConfig struct {
	SourceID                                          int64
	Platform, AccountID, Handle, ServiceURL, AuthMode string
	Credentials                                       []byte
	IncludeReposts, IncludeReplies                    bool
	OnCredentialsUpdated                              func(ctx context.Context, credsJSON []byte) error
}
type ExtractedLink struct {
	URL, Title, Description, ImageURL string
	IsQuoteLink                       bool
}
type NormalizedAccount struct {
	Platform, RemoteID, Handle, DisplayName, AvatarURL, ProfileURL string
}
type NormalizedPost struct {
	Platform, RemoteID, PostURL                     string
	SourceKind                                      string
	Author                                          NormalizedAccount
	Text, QuotedText, QuotedURL, QuotedAuthorHandle string
	ReplyRootRemoteID                               string
	IsReply                                         bool
	RepostedBy                                      []string
	OutboundURLs                                    []ExtractedLink
	LikeCount, RepostCount, ReplyCount, QuoteCount  int
	PostedAt                                        time.Time
}
type TimelinePage struct {
	Posts      []NormalizedPost
	NextCursor string
	NewestAt   *time.Time
}
type BacklinkResult struct {
	Posts     []NormalizedPost
	HitsTotal int
	Cursor    string
}
type SocialConnector interface {
	Platform() string
	Capabilities() Capabilities
	SyncFollows(ctx context.Context, src SourceConfig) ([]NormalizedAccount, error)
	PollTimeline(ctx context.Context, src SourceConfig, cursor string, since *time.Time) (TimelinePage, error)
	SearchBacklinks(ctx context.Context, src SourceConfig, canonicalURL string, limit int) (BacklinkResult, error)
}
type BlueskyCredentials struct {
	Handle      string `json:"handle"`
	DID         string `json:"did"`
	PDSURL      string `json:"pds_url"`
	AppPassword string `json:"app_password"`
	AccessJWT   string `json:"access_jwt"`
	RefreshJWT  string `json:"refresh_jwt"`
}
