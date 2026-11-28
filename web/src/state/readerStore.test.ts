import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type {
  Article,
  AuthStatus,
  SidebarData,
  StreamItem,
  StreamPage,
  SyncSnapshot,
  TopicBadge,
} from '../api/types'
import { createMemoryOfflineStore } from '../lib/offlineStore'
import { useReaderStore } from './readerStore'

type FetchRoute = (context: { url: URL; init?: RequestInit }) => Response | Promise<Response>
type Routes = Record<string, FetchRoute>

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as unknown as Response
}

function installFetch(routes: Routes) {
  const mock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const raw =
      typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url
    const url = new URL(raw, 'http://localhost')
    const method = (init?.method ?? 'GET').toUpperCase()
    const key = `${method} ${url.pathname}`
    const route = routes[key]
    if (!route) {
      return Promise.reject(new Error(`No mock route for ${key}`))
    }
    return Promise.resolve(route({ url, init }))
  })
  vi.stubGlobal('fetch', mock)
  return mock
}

const authFixture: AuthStatus = { auth_enabled: false, authenticated: true }

function topicBadge(id: number, slug: string, name: string): TopicBadge {
  return { id, slug, name, confidence: 0.9 }
}

function articleFixture(id: number, feedId: number, title: string): Article {
  return {
    id,
    feed_id: feedId,
    feed_title: `Feed ${feedId}`,
    guid: `guid-${id}`,
    url: `https://example.com/${id}`,
    title,
    published_at: '2026-11-27T10:00:00Z',
    fetched_at: '2026-11-27T10:05:00Z',
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0,
    feedback_value: 0,
    topics: [],
  }
}

const nixieBadge = topicBadge(7, 'nixie', 'Nixie')
const otherBadge = topicBadge(9, 'other', 'Other')

const sidebarFixture: SidebarData = {
  all_unread: 2,
  saved_count: 0,
  topics: [
    {
      id: 7,
      slug: 'nixie',
      name: 'Nixie',
      description: '',
      unread_count: 1,
      feedback_value: 0,
      is_dimmed: false,
      sort_score: 1,
    },
    {
      id: 9,
      slug: 'other',
      name: 'Other',
      description: '',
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
      title: 'Feed One',
      url: 'https://example.com/one',
      unread_count: 2,
      error_count: 0,
      paused: false,
    },
    {
      id: 2,
      kind: 'rss',
      title: 'Feed Two',
      url: 'https://example.com/two',
      unread_count: 1,
      error_count: 0,
      paused: false,
    },
  ],
  categories: [],
}

const clusterItem: StreamItem = {
  kind: 'cluster',
  id: 100,
  headline: 'Cluster One',
  published_at: '2026-11-27T10:00:00Z',
  is_read: false,
  is_saved: false,
  is_dimmed: false,
  affinity_score: 0.5,
  rank_score: 0.9,
  feedback_value: 0,
  distinct_feed_count: 1,
  article_count: 2,
  topics: [nixieBadge],
  articles: [articleFixture(10, 1, 'Article Ten'), articleFixture(11, 1, 'Article Eleven')],
}

const articleItem: StreamItem = {
  kind: 'article',
  id: 20,
  headline: 'Article Twenty',
  published_at: '2026-11-27T09:00:00Z',
  feed_id: 2,
  feed_title: 'Feed Two',
  url: 'https://example.com/20',
  is_read: false,
  is_saved: false,
  is_dimmed: false,
  affinity_score: 0.2,
  rank_score: 0.4,
  feedback_value: 0,
  distinct_feed_count: 1,
  article_count: 1,
  topics: [otherBadge],
  articles: [articleFixture(20, 2, 'Article Twenty')],
}

const streamPageFixture: StreamPage = {
  items: [clusterItem, articleItem],
  next_cursor: 'cursor-1',
  has_more: true,
}

function standaloneItem(id: number, feedId: number): StreamItem {
  return {
    kind: 'article',
    id,
    headline: `Standalone ${id}`,
    published_at: '2026-11-27T09:00:00Z',
    feed_id: feedId,
    feed_title: `Feed ${feedId}`,
    url: `https://example.com/${id}`,
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0.1,
    rank_score: 0.1,
    feedback_value: 0,
    distinct_feed_count: 1,
    article_count: 1,
    topics: [],
    articles: [],
  }
}

function readerRoutes(overrides: Routes = {}): Routes {
  return {
    'GET /api/auth/status': () => jsonResponse(clone(authFixture)),
    'GET /api/sidebar': () => jsonResponse(clone(sidebarFixture)),
    'GET /api/stream': () => jsonResponse(clone(streamPageFixture)),
    ...overrides,
  }
}

async function renderLoadedStore() {
  const hook = renderHook(() => useReaderStore())
  await waitFor(() => expect(hook.result.current.authLoading).toBe(false))
  await act(async () => {
    await hook.result.current.refresh()
  })
  return hook
}

function findItem(items: StreamItem[], kind: StreamItem['kind'], id: number): StreamItem {
  const item = items.find((candidate) => candidate.kind === kind && candidate.id === id)
  if (!item) {
    throw new Error(`Expected ${kind} ${id} in stream`)
  }
  return item
}

describe('useReaderStore', () => {
  beforeEach(() => {
    vi.unstubAllGlobals()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('TestOptimisticReadAndRollbackOnFailure', async () => {
    let settleRead: { resolve: (response: Response) => void; reject: (error: unknown) => void }
    const readResponse = new Promise<Response>((resolve, reject) => {
      settleRead = { resolve, reject }
    })
    installFetch(
      readerRoutes({
        'POST /api/clusters/100/read': () => readResponse,
      }),
    )

    const { result } = await renderLoadedStore()
    const cluster = findItem(result.current.items, 'cluster', 100)
    expect(cluster.is_read).toBe(false)

    let mutation!: Promise<void>
    act(() => {
      mutation = result.current.toggleClusterRead(100, { item: cluster })
    })

    const optimistic = findItem(result.current.items, 'cluster', 100)
    expect(optimistic.is_read).toBe(true)
    expect(optimistic.articles.every((member) => member.is_read)).toBe(true)
    expect(result.current.sidebar?.all_unread).toBe(1)
    expect(result.current.sidebar?.topics.find((topic) => topic.id === 7)?.unread_count).toBe(0)
    expect(result.current.sidebar?.feeds.find((feed) => feed.id === 1)?.unread_count).toBe(0)

    await act(async () => {
      settleRead!.reject(new Error('network down'))
      await mutation
    })

    const rolledBack = findItem(result.current.items, 'cluster', 100)
    expect(rolledBack.is_read).toBe(false)
    expect(rolledBack.articles.every((member) => !member.is_read)).toBe(true)
    expect(result.current.sidebar?.all_unread).toBe(2)
    expect(result.current.sidebar?.topics.find((topic) => topic.id === 7)?.unread_count).toBe(1)
    expect(result.current.sidebar?.feeds.find((feed) => feed.id === 1)?.unread_count).toBe(2)
    expect(result.current.error).toBeTruthy()
    expect(result.current.error).not.toContain('network down')
  })

  it('TestSoftDimDoesNotMarkRead', async () => {
    installFetch(
      readerRoutes({
        'POST /api/feedback': () =>
          jsonResponse({
            target_type: 'cluster',
            target_id: 100,
            value: -1,
            is_dimmed: true,
          }),
      }),
    )

    const { result } = await renderLoadedStore()

    await act(async () => {
      await result.current.setFeedback('cluster', 100, -1)
    })

    const item = findItem(result.current.items, 'cluster', 100)
    expect(item.is_dimmed).toBe(true)
    expect(item.feedback_value).toBe(-1)
    expect(item.is_read).toBe(false)
    expect(result.current.sidebar?.all_unread).toBe(2)
    expect(result.current.error).toBeNull()
  })

  it('TestSortFilterScopeQueryParams', async () => {
    const fetchMock = installFetch(readerRoutes())
    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))

    act(() => {
      result.current.selectScope('topic', 7)
      result.current.setSort('chrono')
      result.current.setFilter('all')
      result.current.setQuery('nixie')
    })
    await act(async () => {
      await result.current.refresh()
    })

    const streamCalls = fetchMock.mock.calls.filter(([input]) =>
      String(input).startsWith('/api/stream'),
    )
    expect(streamCalls.length).toBeGreaterThan(0)
    const lastCall = streamCalls[streamCalls.length - 1]
    const url = new URL(String(lastCall[0]), 'http://localhost')
    expect(url.searchParams.get('scope')).toBe('topic')
    expect(url.searchParams.get('id')).toBe('7')
    expect(url.searchParams.get('sort')).toBe('chrono')
    expect(url.searchParams.get('filter')).toBe('all')
    expect(url.searchParams.get('q')).toBe('nixie')
  })

  it('TestMarkAllReadUndo', async () => {
    const fetchMock = installFetch(
      readerRoutes({
        'POST /api/stream/mark-all-read': () =>
          jsonResponse({ affected_article_ids: [10, 11, 20] }),
        'POST /api/articles/read-bulk': () =>
          jsonResponse({ affected_article_ids: [10, 11, 20] }),
      }),
    )

    const { result } = await renderLoadedStore()

    await act(async () => {
      await result.current.markAllRead()
    })

    expect(result.current.items.every((item) => item.is_read)).toBe(true)
    expect(result.current.canUndoMarkAll).toBe(true)
    expect(result.current.unreadBeforeMarkAll).toBe(2)
    expect(result.current.toast?.message).toBe('Marked 2 items read')
    expect(result.current.toast?.undo).toBeTypeOf('function')

    await act(async () => {
      await result.current.undoMarkAllRead()
    })

    const bulkCall = fetchMock.mock.calls.find(
      ([input, init]) =>
        String(input) === '/api/articles/read-bulk' && init?.method === 'POST',
    )
    expect(bulkCall).toBeDefined()
    const body = JSON.parse(String(bulkCall![1]?.body)) as {
      article_ids: number[]
      is_read: boolean
    }
    expect(body.article_ids).toEqual([10, 11, 20])
    expect(body.is_read).toBe(false)
    expect(result.current.items.every((item) => !item.is_read)).toBe(true)
    expect(result.current.canUndoMarkAll).toBe(false)
  })

  it('TestPrefetchCachesArticleBodies', async () => {
    const prefetchPage: StreamPage = {
      items: [standaloneItem(21, 2), standaloneItem(22, 2), standaloneItem(23, 2)],
      has_more: false,
    }
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/stream': () => jsonResponse(clone(prefetchPage)),
        'GET /api/articles/21': () =>
          jsonResponse(articleFixture(21, 2, 'Fetched Twenty One')),
        'GET /api/articles/22': () =>
          jsonResponse(articleFixture(22, 2, 'Fetched Twenty Two')),
        'GET /api/articles/23': () => Promise.reject(new Error('prefetch exploded')),
      }),
    )

    const { result } = await renderLoadedStore()

    await act(async () => {
      await result.current.prefetchArticles(0, 2)
    })

    expect(result.current.getCachedArticle(21)?.title).toBe('Fetched Twenty One')
    expect(result.current.getCachedArticle(22)?.title).toBe('Fetched Twenty Two')

    await act(async () => {
      await result.current.prefetchArticles(0, 2)
    })
    const refetched = fetchMock.mock.calls.filter(([input]) =>
      String(input).startsWith('/api/articles/21'),
    )
    expect(refetched).toHaveLength(1)

    await act(async () => {
      await result.current.prefetchArticles(2, 1)
    })

    expect(result.current.getCachedArticle(23)).toBeUndefined()
    expect(result.current.error).toBeNull()
  })

  it('TestLogin401AndLogoutTransitions', async () => {
    let loginStatus = 401
    let loginBody: unknown = { error: 'invalid password' }
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: false }),
        'POST /api/auth/login': () => jsonResponse(loginBody, loginStatus),
        'POST /api/auth/logout': () => jsonResponse({}),
      }),
    )

    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    expect(result.current.auth).toEqual({ auth_enabled: true, authenticated: false })

    let accepted = true
    await act(async () => {
      accepted = await result.current.login('wrong')
    })
    expect(accepted).toBe(false)
    expect(result.current.auth).toEqual({ auth_enabled: true, authenticated: false })
    expect(result.current.error).toBeNull()

    loginStatus = 200
    loginBody = { auth_enabled: true, authenticated: true }
    await act(async () => {
      accepted = await result.current.login('right')
    })
    expect(accepted).toBe(true)
    expect(result.current.auth).toEqual({ auth_enabled: true, authenticated: true })

    await act(async () => {
      await result.current.logout()
    })
    expect(result.current.auth).toEqual({ auth_enabled: true, authenticated: false })
  })

  it('TestLoadMoreAppendsAndAdvancesCursor', async () => {
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/stream': ({ url }) =>
          url.searchParams.get('cursor') === 'cursor-1'
            ? jsonResponse({ items: [standaloneItem(30, 1)], has_more: false })
            : jsonResponse(clone(streamPageFixture)),
      }),
    )

    const { result } = await renderLoadedStore()
    expect(result.current.items).toHaveLength(2)
    expect(result.current.hasMore).toBe(true)

    await act(async () => {
      await result.current.loadMore()
    })

    expect(result.current.items.map((item) => item.id)).toEqual([100, 20, 30])
    expect(result.current.hasMore).toBe(false)
    const streamCalls = fetchMock.mock.calls.filter(([input]) =>
      String(input).startsWith('/api/stream'),
    )
    expect(String(streamCalls[streamCalls.length - 1][0])).toContain('cursor=cursor-1')
  })

  it('TestArticleReadAndSaveAreOptimistic', async () => {
    installFetch(
      readerRoutes({
        'POST /api/articles/20/read': () =>
          jsonResponse({ is_read: true, article_id: 20 }),
        'POST /api/articles/20/save': () =>
          jsonResponse({ article_id: 20, is_saved: true }),
      }),
    )

    const { result } = await renderLoadedStore()

    let readPromise!: Promise<void>
    act(() => {
      readPromise = result.current.toggleArticleRead(20, true)
    })
    const optimisticRead = findItem(result.current.items, 'article', 20)
    expect(optimisticRead.is_read).toBe(true)
    expect(result.current.sidebar?.all_unread).toBe(1)
    expect(result.current.sidebar?.feeds.find((feed) => feed.id === 2)?.unread_count).toBe(0)
    expect(result.current.sidebar?.topics.find((topic) => topic.id === 9)?.unread_count).toBe(0)
    await act(async () => {
      await readPromise
    })

    await act(async () => {
      await result.current.toggleSave(20, true)
    })
    expect(findItem(result.current.items, 'article', 20).is_saved).toBe(true)
    expect(result.current.sidebar?.saved_count).toBe(1)
    expect(result.current.error).toBeNull()
  })

  it('TestMarkAllReadFailureRollsBackAndShowsBanner', async () => {
    installFetch(
      readerRoutes({
        'POST /api/stream/mark-all-read': () =>
          Promise.reject(new Error('server down')),
      }),
    )

    const { result } = await renderLoadedStore()
    await act(async () => {
      await result.current.markAllRead()
    })

    expect(result.current.items.every((item) => !item.is_read)).toBe(true)
    expect(result.current.sidebar?.all_unread).toBe(2)
    expect(result.current.canUndoMarkAll).toBe(false)
    expect(result.current.toast).toBeNull()
    expect(result.current.error).toBeTruthy()
  })

  it('TestOfflineCacheServesStreamsArticlesAndSyncsQueuedTriageOnReconnect', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)

    const syncedCalls: string[] = []
    installFetch(
      readerRoutes({
        'GET /api/articles/20': () =>
          jsonResponse({ ...articleFixture(20, 2, 'Article Twenty'), content_html: '<p>Full offline body</p>' }),
        'POST /api/articles/20/read': () => {
          syncedCalls.push('article_read:20')
          return jsonResponse({ article_id: 20, is_read: true })
        },
        'POST /api/articles/20/save': () => {
          syncedCalls.push('article_save:20')
          return jsonResponse({ article_id: 20, is_saved: true })
        },
        'POST /api/feedback': () => {
          syncedCalls.push('feedback:cluster:100')
          return jsonResponse({ target_type: 'cluster', target_id: 100, value: -1, is_dimmed: true })
        },
      }),
    )

    try {
      // 1. Prime cache while online.
      const { result, unmount } = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(result.current.authLoading).toBe(false))
      await act(async () => {
        await result.current.refresh()
        await result.current.prefetchArticles(0, 2)
      })
      expect(result.current.items).toHaveLength(2)
      unmount()

      // 2. Go offline and cold-boot a fresh store instance -> loads cached auth, sidebar, stream, and article.
      online = false
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(offlineHook.result.current.auth?.authenticated).toBe(true))
      await act(async () => {
        await offlineHook.result.current.refresh()
        await offlineHook.result.current.loadArticle(20)
      })
      expect(offlineHook.result.current.isOffline).toBe(true)
      expect(offlineHook.result.current.error).toBeNull()
      expect(offlineHook.result.current.items).toHaveLength(2)
      expect(offlineHook.result.current.articles[20]?.content_html).toBe('<p>Full offline body</p>')

      // 3. Triage offline -> optimistic updates stick and queue in outbox without rolling back.
      await act(async () => {
        await offlineHook.result.current.toggleArticleRead(20, true)
        await offlineHook.result.current.toggleSave(20, true)
        await offlineHook.result.current.setFeedback('cluster', 100, -1)
      })
      expect(findItem(offlineHook.result.current.items, 'article', 20).is_read).toBe(true)
      expect(findItem(offlineHook.result.current.items, 'article', 20).is_saved).toBe(true)
      expect(findItem(offlineHook.result.current.items, 'cluster', 100).is_dimmed).toBe(true)
      expect(offlineHook.result.current.pendingSyncCount).toBe(3)
      expect(syncedCalls).toHaveLength(0)

      // 4. Reconnect -> browser 'online' event automatically flushes all 3 queued changes.
      online = true
      await act(async () => {
        window.dispatchEvent(new Event('online'))
      })
      await waitFor(() => expect(offlineHook.result.current.pendingSyncCount).toBe(0))
      expect(syncedCalls).toEqual([
        'article_read:20',
        'article_save:20',
        'feedback:cluster:100',
      ])
      expect(offlineHook.result.current.isOffline).toBe(false)
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestOfflineReloadReappliesOutboxAndOnlineReloadAutoSyncs', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)
    const synced: string[] = []

    installFetch(
      readerRoutes({
        'POST /api/articles/20/read': () => {
          synced.push('read:20')
          return jsonResponse({ article_id: 20, is_read: true })
        },
        'POST /api/feedback': () => {
          synced.push('mute:100')
          return jsonResponse({ target_type: 'cluster', target_id: 100, value: -1, is_dimmed: true })
        },
      }),
    )

    try {
      // Prime cache online, then unmount.
      const initial = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(initial.result.current.authLoading).toBe(false))
      await act(async () => {
        await initial.result.current.refresh()
      })
      initial.unmount()

      // Go offline, perform triage, unmount (simulate closing PWA while offline).
      online = false
      const offlineSession = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(offlineSession.result.current.auth?.authenticated).toBe(true))
      await act(async () => {
        await offlineSession.result.current.refresh()
      })
      await act(async () => {
        await offlineSession.result.current.toggleArticleRead(20, true)
        await offlineSession.result.current.setFeedback('cluster', 100, -1)
      })
      offlineSession.unmount()

      // Cold-reload STILL offline -> queued edits remain visible on cached stream.
      const offlineReload = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(offlineReload.result.current.auth?.authenticated).toBe(true))
      await act(async () => {
        await offlineReload.result.current.refresh()
      })
      expect(findItem(offlineReload.result.current.items, 'article', 20).is_read).toBe(true)
      expect(findItem(offlineReload.result.current.items, 'cluster', 100).is_dimmed).toBe(true)
      expect(offlineReload.result.current.pendingSyncCount).toBe(2)
      offlineReload.unmount()

      // Cold-reload back ONLINE -> auto-sync flushes queued mutations automatically without manual click.
      online = true
      const onlineReload = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => {
        expect(synced).toEqual(['read:20', 'mute:100'])
        expect(onlineReload.result.current.pendingSyncCount).toBe(0)
      })
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestLogoutWipesOfflineCacheAnd401PreservesOutbox', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)

    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: true }),
        'POST /api/auth/logout': () => jsonResponse({ ok: true }),
        'POST /api/articles/20/read': () => jsonResponse({ error: 'unauthorized' }, 401),
      }),
    )

    try {
      // Queue an offline change, come online, hit 401 -> outbox stays intact & user prompted to sign in.
      const hook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(hook.result.current.authLoading).toBe(false))
      await act(async () => {
        await hook.result.current.refresh()
      })

      online = false
      await act(async () => {
        await hook.result.current.toggleArticleRead(20, true)
      })
      expect(hook.result.current.pendingSyncCount).toBe(1)

      online = true
      await act(async () => {
        await hook.result.current.syncNow()
      })
      expect(hook.result.current.pendingSyncCount).toBe(1)
      expect(hook.result.current.auth?.authenticated).toBe(false)
      expect(hook.result.current.toast?.message).toMatch(/Sign in to sync/i)

      // Logout clears all cached sidebar/stream/articles/outbox and marks cached auth signed out.
      await act(async () => {
        await hook.result.current.logout()
      })
      expect(await offlineStore.loadSidebar()).toBeNull()
      expect(await offlineStore.listMutations()).toHaveLength(0)
      expect(await offlineStore.loadAuth()).toEqual({
        auth_enabled: true,
        authenticated: false,
      })
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestLocalFirstBootQueriesAnyScopeSortFilterAndSearchOffline', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)

    const syncSnapshot: SyncSnapshot = {
      server_time: '2026-11-28T16:00:00Z',
      full: true,
      sidebar: clone(sidebarFixture),
      clusters: [
        {
          id: 100,
          headline: 'Cluster One',
          overview_html: '<p>Cluster overview about nixie tubes</p>',
          published_at: '2026-11-28T15:00:00Z',
          updated_at: '2026-11-28T15:00:00Z',
          is_read: false,
          is_saved: false,
          is_dimmed: false,
          affinity_score: 0.5,
          feedback_value: 0,
          distinct_feed_count: 1,
          article_count: 2,
          topics: [nixieBadge],
          article_ids: [10, 11],
        },
      ],
      active_cluster_ids: [100],
      articles: [
        {
          ...articleFixture(10, 1, 'Nixie Tube Restoration'),
          content_html: '<p>Full local body for article 10</p>',
          content_text: 'Full local body for article 10',
          topics: [nixieBadge],
        },
        {
          ...articleFixture(11, 1, 'Vintage Cathode Clocks'),
          content_html: '<p>Full local body for article 11</p>',
          topics: [nixieBadge],
        },
        {
          ...articleFixture(20, 2, 'Quantum Keyboards Deep Dive'),
          content_html: '<p>Full local body for article 20</p>',
          content_text: 'Full local body for article 20',
          is_saved: true,
          topics: [otherBadge],
        },
      ],
    }

    installFetch(
      readerRoutes({
        'GET /api/sync': () => jsonResponse(clone(syncSnapshot)),
      }),
    )

    try {
      // 1. Boot online -> background sync populates local corpus automatically.
      const onlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() =>
        expect(onlineHook.result.current.syncMeta?.articleCount).toBe(3),
      )
      onlineHook.unmount()

      // 2. Cold-boot completely OFFLINE -> every scope, feed, saved, and search works locally!
      online = false
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(offlineHook.result.current.auth?.authenticated).toBe(true))

      // Switch to topic 7 (never visited while online)
      act(() => {
        offlineHook.result.current.selectScope('topic', 7)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => `${i.kind}:${i.id}`)).toEqual([
        'cluster:100',
      ])

      // Switch to feed 2 (never visited while online)
      act(() => {
        offlineHook.result.current.selectScope('feed', 2)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => `${i.kind}:${i.id}`)).toEqual([
        'article:20',
      ])

      // Switch to Saved (never visited while online)
      act(() => {
        offlineHook.result.current.selectScope('saved', null)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => i.id)).toEqual([20])

      // Full-text offline search across all stories
      act(() => {
        offlineHook.result.current.selectScope('all', null)
        offlineHook.result.current.setQuery('quantum')
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => i.id)).toEqual([20])

      // Full article body is immediately available from local corpus with zero network calls
      expect(offlineHook.result.current.articles[10]?.content_html).toBe(
        '<p>Full local body for article 10</p>',
      )
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestOfflineMarkAllReadQueuesMutationSupportsUndoAndSyncsOnReconnect', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)
    let markAllCalled = 0

    const syncSnapshot: SyncSnapshot = {
      server_time: '2026-11-28T16:00:00Z',
      full: true,
      sidebar: clone(sidebarFixture),
      clusters: [],
      active_cluster_ids: [],
      articles: [
        articleFixture(10, 1, 'Article Ten'),
        articleFixture(20, 2, 'Article Twenty'),
      ],
    }

    installFetch(
      readerRoutes({
        'GET /api/sync': () => jsonResponse(clone(syncSnapshot)),
        'POST /api/stream/mark-all-read': () => {
          markAllCalled += 1
          return jsonResponse({ affected_article_ids: [10, 20] })
        },
      }),
    )

    try {
      const onlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() =>
        expect(onlineHook.result.current.syncMeta?.articleCount).toBe(2),
      )
      onlineHook.unmount()

      online = false
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(offlineHook.result.current.auth?.authenticated).toBe(true))
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items).toHaveLength(2)

      // Mark all read offline -> queues mutation, no error, supports offline undo
      await act(async () => {
        await offlineHook.result.current.markAllRead()
      })
      expect(offlineHook.result.current.error).toBeNull()
      expect(offlineHook.result.current.items.every((i) => i.is_read)).toBe(true)
      expect(offlineHook.result.current.pendingSyncCount).toBe(1)
      expect(offlineHook.result.current.canUndoMarkAll).toBe(true)
      expect(markAllCalled).toBe(0)

      // Undo offline -> removes queued mutation and restores unread state
      await act(async () => {
        await offlineHook.result.current.undoMarkAllRead()
      })
      expect(offlineHook.result.current.items.every((i) => !i.is_read)).toBe(true)
      expect(offlineHook.result.current.pendingSyncCount).toBe(0)

      // Mark all read offline again and reconnect -> replays POST /api/stream/mark-all-read
      await act(async () => {
        await offlineHook.result.current.markAllRead()
      })
      expect(offlineHook.result.current.pendingSyncCount).toBe(1)

      online = true
      await act(async () => {
        window.dispatchEvent(new Event('online'))
      })
      await waitFor(() => expect(offlineHook.result.current.pendingSyncCount).toBe(0))
      expect(markAllCalled).toBe(1)
    } finally {
      onLineSpy.mockRestore()
    }
  })
})
