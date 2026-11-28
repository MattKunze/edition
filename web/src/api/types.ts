export interface Category {
  id: number
  name: string
}

export interface TopicBadge {
  id: number
  slug: string
  name: string
  confidence: number
}

export interface Article {
  id: number
  feed_id: number
  feed_title: string
  guid: string
  url: string
  canonical_url?: string
  linked_urls?: string[]
  preview_html?: string
  image_url?: string
  title: string
  author?: string
  content_html?: string
  content_text?: string
  extracted_html?: string
  extracted_text?: string
  extraction_status?: string
  snippet?: string
  published_at: string
  fetched_at: string
  is_read: boolean
  is_saved: boolean
  is_dimmed: boolean
  affinity_score: number
  feedback_value: -1 | 0 | 1
  topics: TopicBadge[]
}

export interface StreamItem {
  kind: 'cluster' | 'article'
  id: number
  headline: string
  overview_html?: string
  preview_html?: string
  image_url?: string
  snippet?: string
  published_at: string
  feed_id?: number
  feed_title?: string
  url?: string
  author?: string
  is_read: boolean
  is_saved: boolean
  is_dimmed: boolean
  affinity_score: number
  rank_score: number
  feedback_value: -1 | 0 | 1
  distinct_feed_count: number
  article_count: number
  topics: TopicBadge[]
  articles: Article[]
}

export type StreamScope = 'all' | 'topic' | 'feed' | 'saved'

export type StreamSort = 'ranked' | 'chrono'

export type StreamFilter = 'unread' | 'all'

export interface StreamPage {
  items: StreamItem[]
  next_cursor?: string
  has_more: boolean
}

export interface SidebarTopic {
  id: number
  slug: string
  name: string
  description: string
  source?: 'auto' | 'manual'
  prompt?: string
  unread_count: number
  feedback_value: -1 | 0 | 1
  is_dimmed: boolean
  sort_score: number
}

export interface TopicRecord {
  id: number
  slug: string
  name: string
  description: string
  source: 'auto' | 'manual'
  prompt?: string
  status: string
}

export interface TopicPreviewArticle {
  id: number
  title: string
  feed_title: string
  url: string
  snippet?: string
  published_at: string
  confidence: number
}

export interface TopicPreview {
  matches: TopicPreviewArticle[]
  scanned_count: number
  total_recent: number
  lookback_days: number
}

export interface SidebarFeed {
  id: number
  kind: string
  title: string
  url: string
  category_id?: number
  category_name?: string
  unread_count: number
  last_error?: string
  error_count: number
  paused: boolean
}

export interface SidebarData {
  all_unread: number
  saved_count: number
  topics: SidebarTopic[]
  feeds: SidebarFeed[]
  categories: Category[]
}

export interface DiscoveredFeed {
  url: string
  title: string
  type: string
}

export interface AuthStatus {
  auth_enabled: boolean
  authenticated: boolean
}

export interface HealthStatus {
  status: string
  db_ok: boolean
  pending_jobs: number
  feed_count: number
  article_count: number
  last_cluster_run?: string
}

export interface MarkAllReadResponse {
  affected_article_ids: number[]
}

export interface FeedbackResponse {
  target_type: 'article' | 'cluster' | 'topic'
  target_id: number
  value: -1 | 0 | 1
  is_dimmed: boolean
}

export interface ReadStateResult {
  is_read: boolean
  article_id?: number
  cluster_id?: number
  affected_article_ids?: number[]
}

export interface BulkReadResult {
  updated?: number
  affected_article_ids?: number[]
}

export interface SaveResult {
  article_id?: number
  is_saved: boolean
}

export interface SyncCluster {
  id: number
  headline: string
  overview_html?: string
  image_url?: string
  published_at: string
  updated_at: string
  is_read: boolean
  is_saved: boolean
  is_dimmed: boolean
  affinity_score: number
  feedback_value: -1 | 0 | 1
  distinct_feed_count: number
  article_count: number
  topics?: TopicBadge[]
  article_ids: number[]
}

export interface SyncSnapshot {
  server_time: string
  full: boolean
  sidebar: SidebarData | null
  clusters: SyncCluster[]
  active_cluster_ids: number[]
  articles: Article[]
}

export interface SyncMeta {
  cursor: string | null
  lastSyncedAt: string | null
  articleCount: number
  clusterCount: number
}
