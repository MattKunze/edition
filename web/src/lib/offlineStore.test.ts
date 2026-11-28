import { describe, expect, it } from 'vitest'
import type { Article, SidebarData, StreamPage, SyncSnapshot } from '../api/types'
import { createMemoryOfflineStore, streamCacheKey } from './offlineStore'

function makeArticle(id: number, overrides: Partial<Article> = {}): Article {
  return {
    id,
    feed_id: 1,
    feed_title: 'Feed',
    guid: `guid-${id}`,
    url: `https://example.com/${id}`,
    title: `Article ${id}`,
    content_html: `<p>Body ${id}</p>`,
    published_at: '2026-11-28T09:00:00Z',
    fetched_at: '2026-11-28T09:05:00Z',
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0,
    feedback_value: 0,
    topics: [],
    ...overrides,
  }
}

describe('offlineStore', () => {
  it('stores and retrieves sidebar, stream pages, and articles', async () => {
    const store = createMemoryOfflineStore()
    const sidebar: SidebarData = {
      all_unread: 4,
      saved_count: 1,
      topics: [],
      feeds: [],
      categories: [],
    }
    const page: StreamPage = {
      items: [],
      has_more: false,
    }
    const key = streamCacheKey({
      scope: 'topic',
      id: 7,
      sort: 'ranked',
      filter: 'unread',
    })

    await store.saveSidebar(sidebar)
    await store.saveStream(key, page)
    await store.saveArticles([makeArticle(10), makeArticle(11)])

    expect(await store.loadSidebar()).toEqual(sidebar)
    expect(await store.loadStream(key)).toEqual(page)
    expect((await store.loadArticle(10))?.title).toBe('Article 10')
    expect(await store.loadArticle(999)).toBeNull()
  })

  it('applies full and incremental sync snapshots and prunes inactive clusters', async () => {
    const store = createMemoryOfflineStore()
    const fullSnap: SyncSnapshot = {
      server_time: '2026-11-28T10:00:00Z',
      full: true,
      sidebar: {
        all_unread: 2,
        saved_count: 0,
        topics: [],
        feeds: [],
        categories: [],
      },
      active_cluster_ids: [100, 101],
      clusters: [
        {
          id: 100,
          headline: 'Cluster A',
          published_at: '2026-11-28T09:00:00Z',
          updated_at: '2026-11-28T09:30:00Z',
          is_read: false,
          is_saved: false,
          is_dimmed: false,
          affinity_score: 0,
          feedback_value: 0,
          distinct_feed_count: 2,
          article_count: 1,
          article_ids: [10],
        },
        {
          id: 101,
          headline: 'Cluster B',
          published_at: '2026-11-28T08:00:00Z',
          updated_at: '2026-11-28T08:30:00Z',
          is_read: false,
          is_saved: false,
          is_dimmed: false,
          affinity_score: 0,
          feedback_value: 0,
          distinct_feed_count: 1,
          article_count: 1,
          article_ids: [11],
        },
      ],
      articles: [makeArticle(10), makeArticle(11)],
    }

    const meta1 = await store.applySyncSnapshot(fullSnap)
    expect(meta1.cursor).toBe('2026-11-28T10:00:00Z')
    expect(meta1.clusterCount).toBe(2)
    expect(meta1.articleCount).toBe(2)

    // Delta sync drops cluster 101 from active_cluster_ids and updates article 10.
    const deltaSnap: SyncSnapshot = {
      server_time: '2026-11-28T10:05:00Z',
      full: false,
      sidebar: {
        all_unread: 1,
        saved_count: 0,
        topics: [],
        feeds: [],
        categories: [],
      },
      active_cluster_ids: [100],
      clusters: [],
      articles: [makeArticle(10, { is_read: true })],
    }

    const meta2 = await store.applySyncSnapshot(deltaSnap)
    expect(meta2.cursor).toBe('2026-11-28T10:05:00Z')
    expect(meta2.clusterCount).toBe(1)
    const corpus = await store.loadCorpus()
    expect(corpus.clusters.map((c) => c.id)).toEqual([100])
    expect(corpus.articles.find((a) => a.id === 10)?.is_read).toBe(true)
  })

  it('coalesces repeated mutations for the same target and clears all on clearAll', async () => {
    const store = createMemoryOfflineStore()

    await store.enqueueMutation({ kind: 'article_read', articleId: 42, isRead: true })
    await store.enqueueMutation({ kind: 'article_save', articleId: 42, isSaved: true })
    await store.enqueueMutation({ kind: 'article_read', articleId: 42, isRead: false })
    await store.enqueueMutation({
      kind: 'feedback',
      targetType: 'cluster',
      targetId: 9,
      value: -1,
    })

    const queued = await store.listMutations()
    expect(queued).toHaveLength(3)
    const readOp = queued.find((m) => m.key === 'article_read:42')
    expect(readOp).toMatchObject({ kind: 'article_read', articleId: 42, isRead: false })

    await store.removeMutation('article_read:42')
    expect((await store.listMutations()).map((m) => m.key)).not.toContain('article_read:42')

    await store.clearAll()
    expect(await store.listMutations()).toHaveLength(0)
    expect(await store.loadSyncMeta()).toBeNull()
  })
})
