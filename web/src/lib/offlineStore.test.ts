import { describe, expect, it } from 'vitest'
import type { Article, SidebarData, StreamPage } from '../api/types'
import { createMemoryOfflineStore, streamCacheKey } from './offlineStore'

function makeArticle(id: number): Article {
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

  it('coalesces repeated mutations for the same target and removes them cleanly', async () => {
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
  })
})
