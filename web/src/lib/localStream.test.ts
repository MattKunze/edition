import { describe, expect, it } from 'vitest'
import type { Article, SidebarData, SyncCluster } from '../api/types'
import { queryLocalStream } from './localStream'
import type { LocalCorpus } from './offlineStore'

const NOW = Date.parse('2026-11-28T12:00:00Z')

function makeArticle(id: number, overrides: Partial<Article> = {}): Article {
  return {
    id,
    feed_id: 1,
    feed_title: 'Techmeme',
    guid: `guid-${id}`,
    url: `https://example.com/${id}`,
    title: `Article ${id}`,
    snippet: `Snippet ${id}`,
    content_text: `Body text for article ${id}`,
    published_at: '2026-11-28T10:00:00Z',
    fetched_at: '2026-11-28T10:05:00Z',
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0,
    feedback_value: 0,
    topics: [],
    ...overrides,
  }
}

const sidebar: SidebarData = {
  all_unread: 3,
  saved_count: 1,
  topics: [
    {
      id: 7,
      slug: 'photo',
      name: 'Photography',
      description: 'Cameras',
      unread_count: 2,
      feedback_value: 0,
      is_dimmed: false,
      sort_score: 2,
    },
    {
      id: 8,
      slug: 'ai',
      name: 'AI',
      description: 'AI news',
      unread_count: 1,
      feedback_value: 0,
      is_dimmed: false,
      sort_score: 1,
    },
  ],
  feeds: [
    {
      id: 1,
      kind: 'rss',
      title: 'Techmeme',
      url: 'https://techmeme.example/feed',
      unread_count: 2,
      error_count: 0,
      paused: false,
    },
    {
      id: 2,
      kind: 'rss',
      title: 'Leica Rumors',
      url: 'https://leica.example/feed',
      unread_count: 2,
      error_count: 0,
      paused: false,
    },
  ],
  categories: [],
}

const cluster: SyncCluster = {
  id: 100,
  headline: 'Leica Q3 firmware 5.0 released',
  overview_html: '<p>Focus bracketing arrives.</p>',
  published_at: '2026-11-28T11:00:00Z',
  updated_at: '2026-11-28T11:05:00Z',
  is_read: false,
  is_saved: false,
  is_dimmed: false,
  affinity_score: 0.2,
  feedback_value: 0,
  distinct_feed_count: 2,
  article_count: 2,
  topics: [{ id: 7, slug: 'photo', name: 'Photography', confidence: 0.9 }],
  article_ids: [10, 11],
}

const baseCorpus: LocalCorpus = {
  sidebar,
  clusters: [cluster],
  articles: [
    makeArticle(10, {
      feed_id: 2,
      feed_title: 'Leica Rumors',
      title: 'Leica Q3 firmware',
      topics: [{ id: 7, slug: 'photo', name: 'Photography', confidence: 0.9 }],
    }),
    makeArticle(11, {
      feed_id: 1,
      feed_title: 'Techmeme',
      title: 'Leica update coverage',
      topics: [{ id: 7, slug: 'photo', name: 'Photography', confidence: 0.8 }],
    }),
    makeArticle(20, {
      feed_id: 1,
      feed_title: 'Techmeme',
      title: 'OpenAI ships new reasoning model',
      published_at: '2026-11-28T11:30:00Z',
      topics: [{ id: 8, slug: 'ai', name: 'AI', confidence: 0.95 }],
    }),
    makeArticle(30, {
      feed_id: 2,
      feed_title: 'Leica Rumors',
      title: 'Saved camera guide',
      is_read: true,
      is_saved: true,
      published_at: '2026-11-20T09:00:00Z',
      topics: [{ id: 7, slug: 'photo', name: 'Photography', confidence: 0.85 }],
    }),
  ],
  syncMeta: null,
  outbox: [],
}

describe('queryLocalStream', () => {
  it('filters by topic, feed, saved, unread/all, and full-text search offline', () => {
    // All unread: cluster 100 + standalone 20 (article 30 is read, 10 & 11 are clustered).
    const allUnread = queryLocalStream(
      baseCorpus,
      { scope: 'all', sort: 'ranked', filter: 'unread' },
      NOW,
    )
    expect(allUnread.page.items.map((i) => `${i.kind}:${i.id}`)).toEqual([
      'cluster:100',
      'article:20',
    ])

    // Topic filter: Photography -> only cluster 100 when unread; includes 30 when filter='all'.
    const photoUnread = queryLocalStream(
      baseCorpus,
      { scope: 'topic', id: 7, sort: 'ranked', filter: 'unread' },
      NOW,
    )
    expect(photoUnread.page.items.map((i) => `${i.kind}:${i.id}`)).toEqual([
      'cluster:100',
    ])

    const photoAll = queryLocalStream(
      baseCorpus,
      { scope: 'topic', id: 7, sort: 'chrono', filter: 'all' },
      NOW,
    )
    expect(photoAll.page.items.map((i) => `${i.kind}:${i.id}`)).toEqual([
      'cluster:100',
      'article:30',
    ])

    // Feed filter: Leica Rumors shows flat articles including clustered member 10.
    const feedItems = queryLocalStream(
      baseCorpus,
      { scope: 'feed', id: 2, sort: 'chrono', filter: 'all' },
      NOW,
    )
    expect(feedItems.page.items.map((i) => i.id)).toEqual([10, 30])

    // Saved scope ignores unread filter and returns saved item 30.
    const saved = queryLocalStream(
      baseCorpus,
      { scope: 'saved', sort: 'chrono', filter: 'unread' },
      NOW,
    )
    expect(saved.page.items.map((i) => i.id)).toEqual([30])

    // Offline full-text search matches across headlines and overview text.
    const search = queryLocalStream(
      baseCorpus,
      { scope: 'all', sort: 'ranked', filter: 'all', q: 'focus bracketing' },
      NOW,
    )
    expect(search.page.items.map((i) => `${i.kind}:${i.id}`)).toEqual([
      'cluster:100',
    ])
  })

  it('reconciles queued outbox mutations (read, mute, save, mark_all_read) and sidebar counts', () => {
    const withOutbox: LocalCorpus = {
      ...baseCorpus,
      outbox: [
        {
          key: 'feedback:cluster:100',
          kind: 'feedback',
          targetType: 'cluster',
          targetId: 100,
          value: -1,
          updatedAt: NOW - 3000,
        },
        {
          key: 'article_save:20',
          kind: 'article_save',
          articleId: 20,
          isSaved: true,
          updatedAt: NOW - 2000,
        },
        {
          key: 'mark_all_read:topic:8',
          kind: 'mark_all_read',
          scope: 'topic',
          scopeId: 8,
          beforeTimestamp: '2026-11-28T12:00:00Z',
          articleIds: [20],
          updatedAt: NOW - 1000,
        },
      ],
    }

    // Ranked all stories puts muted cluster 100 below unmuted article 20.
    const rankedAll = queryLocalStream(
      withOutbox,
      { scope: 'all', sort: 'ranked', filter: 'all' },
      NOW,
    )
    expect(rankedAll.page.items[0].id).toBe(20)
    expect(rankedAll.page.items[0].is_read).toBe(true)
    expect(rankedAll.page.items[0].is_saved).toBe(true)
    expect(rankedAll.page.items[rankedAll.page.items.length - 1]).toMatchObject({
      kind: 'cluster',
      id: 100,
      is_dimmed: true,
    })

    // Sidebar counts reflect offline mark_all_read and offline save.
    expect(rankedAll.sidebar?.all_unread).toBe(2)
    expect(rankedAll.sidebar?.saved_count).toBe(2)
    expect(rankedAll.sidebar?.topics.find((t) => t.id === 8)?.unread_count).toBe(0)
  })
})
