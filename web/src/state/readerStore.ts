import { useCallback, useEffect, useRef, useState } from 'react'
import { apiClient, ApiError } from '../api/client'
import type {
  Article,
  AuthStatus,
  ReadStateResult,
  SidebarData,
  StreamFilter,
  StreamItem,
  StreamScope,
  StreamSort,
} from '../api/types'
import {
  defaultOfflineStore,
  streamCacheKey,
  type OfflineMutation,
  type OfflineMutationInput,
  type OfflineStore,
} from '../lib/offlineStore'

export interface ReaderToast {
  message: string
  undo?: () => void | Promise<void>
}

export interface ReaderStore {
  auth: AuthStatus | null
  authLoading: boolean
  refreshAuth: () => Promise<void>
  login: (password: string) => Promise<boolean>
  logout: () => Promise<void>

  scope: StreamScope
  scopeId: number | null
  sort: StreamSort
  filter: StreamFilter
  query: string
  selectScope: (scope: StreamScope, scopeId?: number | null) => void
  setSort: (sort: StreamSort) => void
  toggleSort: () => void
  setFilter: (filter: StreamFilter) => void
  toggleFilter: () => void
  setQuery: (query: string) => void

  sidebar: SidebarData | null
  items: StreamItem[]
  articles: Record<number, Article>
  loading: boolean
  loadingMore: boolean
  hasMore: boolean
  error: string | null
  clearError: () => void
  refresh: () => Promise<void>
  refreshSidebar: () => Promise<void>
  loadMore: () => Promise<void>
  prefetchArticles: (fromIndex: number, count?: number) => Promise<void>
  getCachedArticle: (articleId: number) => Article | undefined
  loadArticle: (articleId: number) => Promise<void>

  toggleArticleRead: (articleId: number, isRead?: boolean) => Promise<void>
  toggleClusterRead: (
    clusterId: number,
    opts?: { item?: StreamItem; isRead?: boolean },
  ) => Promise<void>
  toggleSave: (articleId: number, isSaved?: boolean) => Promise<void>
  setFeedback: (
    targetType: 'article' | 'cluster' | 'topic',
    targetId: number,
    value: -1 | 0 | 1,
  ) => Promise<void>
  markAllRead: () => Promise<void>
  undoMarkAllRead: () => Promise<void>
  canUndoMarkAll: boolean
  unreadBeforeMarkAll: number

  toast: ReaderToast | null
  showToast: (toast: ReaderToast) => void
  dismissToast: () => void

  isOffline: boolean
  pendingSyncCount: number
  syncing: boolean
  syncNow: () => Promise<void>
}

interface StoreSnapshot {
  items: StreamItem[]
  articles: Record<number, Article>
  sidebar: SidebarData | null
}

interface MarkAllSnapshot {
  items: Array<{ kind: StreamItem['kind']; id: number; is_read: boolean }>
  articles: Array<{ id: number; is_read: boolean }>
}

function clampZero(value: number): number {
  return value < 0 ? 0 : value
}

function describeError(error: unknown, action: string): string {
  if (error instanceof ApiError && error.message.length > 0 && !/^HTTP \d+$/.test(error.message)) {
    return error.message
  }
  return `Couldn't ${action}. Please try again.`
}

function withItemRead(item: StreamItem, isRead: boolean): StreamItem {
  return {
    ...item,
    is_read: isRead,
    articles: item.articles.map((article) =>
      article.is_read === isRead ? article : { ...article, is_read: isRead },
    ),
  }
}

function applyArticlesRead(
  cache: Record<number, Article>,
  articleIds: number[],
  isRead: boolean,
): Record<number, Article> {
  let next = cache
  for (const id of articleIds) {
    const article = next[id]
    if (!article || article.is_read === isRead) {
      continue
    }
    if (next === cache) {
      next = { ...cache }
    }
    next[id] = { ...article, is_read: isRead }
  }
  return next
}

function applyArticlesSaved(
  cache: Record<number, Article>,
  articleIds: number[],
  isSaved: boolean,
): Record<number, Article> {
  let next = cache
  for (const id of articleIds) {
    const article = next[id]
    if (!article || article.is_saved === isSaved) {
      continue
    }
    if (next === cache) {
      next = { ...cache }
    }
    next[id] = { ...article, is_saved: isSaved }
  }
  return next
}

function withFeedback<
  T extends { is_dimmed: boolean; feedback_value: -1 | 0 | 1 },
>(target: T, value: -1 | 0 | 1, isDimmed: boolean): T {
  return { ...target, is_dimmed: isDimmed, feedback_value: value }
}

function adjustSidebarReadCounts(
  sidebar: SidebarData | null,
  item: StreamItem,
  isRead: boolean,
  feedIdOverride?: number,
): SidebarData | null {
  if (!sidebar) {
    return sidebar
  }
  const delta = isRead ? -1 : 1
  const topicIds = new Set(item.topics.map((topic) => topic.id))
  const feedDeltas = new Map<number, number>()
  if (feedIdOverride !== undefined) {
    feedDeltas.set(feedIdOverride, delta)
  } else if (item.articles.length > 0) {
    for (const article of item.articles) {
      feedDeltas.set(article.feed_id, (feedDeltas.get(article.feed_id) ?? 0) + delta)
    }
  } else if (item.feed_id !== undefined) {
    feedDeltas.set(item.feed_id, delta)
  }
  return {
    ...sidebar,
    all_unread: clampZero(sidebar.all_unread + delta),
    topics: sidebar.topics.map((topic) =>
      topicIds.has(topic.id)
        ? { ...topic, unread_count: clampZero(topic.unread_count + delta) }
        : topic,
    ),
    feeds: sidebar.feeds.map((feed) => {
      const feedDelta = feedDeltas.get(feed.id)
      return feedDelta === undefined
        ? feed
        : { ...feed, unread_count: clampZero(feed.unread_count + feedDelta) }
    }),
  }
}

function isBrowserOffline(): boolean {
  return typeof navigator !== 'undefined' && navigator.onLine === false
}

function applyQueuedMutationsToItems(
  items: StreamItem[],
  mutations: OfflineMutation[],
): StreamItem[] {
  if (mutations.length === 0 || items.length === 0) {
    return items
  }
  let next = items
  for (const m of mutations) {
    if (m.kind === 'article_read') {
      next = next.map((item) => {
        if (item.kind === 'article' && item.id === m.articleId) {
          return withItemRead(item, m.isRead)
        }
        if (!item.articles.some((a) => a.id === m.articleId)) {
          return item
        }
        const members = item.articles.map((a) =>
          a.id === m.articleId ? { ...a, is_read: m.isRead } : a,
        )
        const allRead = members.length > 0 && members.every((a) => a.is_read)
        return { ...item, is_read: allRead, articles: members }
      })
    } else if (m.kind === 'cluster_read') {
      next = next.map((item) =>
        item.kind === 'cluster' && item.id === m.clusterId
          ? withItemRead(item, m.isRead)
          : item,
      )
    } else if (m.kind === 'article_save') {
      next = next.map((item) => {
        if (item.kind === 'article' && item.id === m.articleId) {
          return { ...item, is_saved: m.isSaved }
        }
        if (!item.articles.some((a) => a.id === m.articleId)) {
          return item
        }
        return {
          ...item,
          articles: item.articles.map((a) =>
            a.id === m.articleId ? { ...a, is_saved: m.isSaved } : a,
          ),
        }
      })
    } else if (m.kind === 'feedback') {
      if (m.targetType === 'cluster') {
        next = next.map((item) =>
          item.kind === 'cluster' && item.id === m.targetId
            ? withFeedback(item, m.value, m.value === -1)
            : item,
        )
      } else if (m.targetType === 'article') {
        next = next.map((item) => {
          if (item.kind === 'article' && item.id === m.targetId) {
            return withFeedback(item, m.value, m.value === -1)
          }
          if (!item.articles.some((a) => a.id === m.targetId)) {
            return item
          }
          return {
            ...item,
            articles: item.articles.map((a) =>
              a.id === m.targetId
                ? withFeedback(a, m.value, m.value === -1)
                : a,
            ),
          }
        })
      }
    }
  }
  return next
}

function applyQueuedMutationsToArticle(
  article: Article,
  mutations: OfflineMutation[],
): Article {
  let next = article
  for (const m of mutations) {
    if (m.kind === 'article_read' && m.articleId === article.id) {
      next = { ...next, is_read: m.isRead }
    } else if (m.kind === 'article_save' && m.articleId === article.id) {
      next = { ...next, is_saved: m.isSaved }
    } else if (
      m.kind === 'feedback' &&
      m.targetType === 'article' &&
      m.targetId === article.id
    ) {
      next = withFeedback(next, m.value, m.value === -1)
    }
  }
  return next
}

function applyQueuedMutationsToSidebar(
  sidebar: SidebarData | null,
  mutations: OfflineMutation[],
): SidebarData | null {
  if (!sidebar || mutations.length === 0) {
    return sidebar
  }
  let next = sidebar
  for (const m of mutations) {
    if (m.kind === 'feedback' && m.targetType === 'topic') {
      next = {
        ...next,
        topics: next.topics.map((topic) =>
          topic.id === m.targetId
            ? withFeedback(topic, m.value, m.value === -1)
            : topic,
        ),
      }
    }
  }
  return next
}

async function clearServiceWorkerAPICache(): Promise<void> {
  if (typeof caches !== 'undefined') {
    await caches.delete('edition-api-v1').catch(() => {})
  }
  if (typeof navigator !== 'undefined' && navigator.serviceWorker?.controller) {
    navigator.serviceWorker.controller.postMessage({ type: 'CLEAR_API_CACHE' })
  }
}

export function useReaderStore(
  offlineStore: OfflineStore = defaultOfflineStore,
): ReaderStore {
  const [auth, setAuth] = useState<AuthStatus | null>(null)
  const [authLoading, setAuthLoading] = useState(true)

  const [scope, setScopeState] = useState<StreamScope>('all')
  const [scopeId, setScopeIdState] = useState<number | null>(null)
  const [sort, setSortState] = useState<StreamSort>('ranked')
  const [filter, setFilterState] = useState<StreamFilter>('unread')
  const [query, setQueryState] = useState('')

  const [sidebar, setSidebar] = useState<SidebarData | null>(null)
  const [items, setItems] = useState<StreamItem[]>([])
  const [articles, setArticles] = useState<Record<number, Article>>({})
  const [loading, setLoading] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [hasMore, setHasMore] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const [toast, setToast] = useState<ReaderToast | null>(null)
  const [undoIds, setUndoIds] = useState<number[]>([])
  const [unreadBeforeMarkAll, setUnreadBeforeMarkAll] = useState(0)

  const [isOffline, setIsOffline] = useState<boolean>(() => isBrowserOffline())
  const [pendingSyncCount, setPendingSyncCount] = useState(0)
  const [syncing, setSyncing] = useState(false)

  const cursorRef = useRef<string | null>(null)
  const loadingMoreRef = useRef(false)
  const flushingRef = useRef(false)
  const itemsRef = useRef(items)
  const articlesRef = useRef(articles)
  const sidebarRef = useRef(sidebar)
  const undoIdsRef = useRef<number[]>(undoIds)
  const markAllSnapshotRef = useRef<MarkAllSnapshot | null>(null)

  itemsRef.current = items
  articlesRef.current = articles
  sidebarRef.current = sidebar
  undoIdsRef.current = undoIds

  const queueOfflineMutation = useCallback(
    async (input: OfflineMutationInput) => {
      await offlineStore.enqueueMutation(input)
      const queued = await offlineStore.listMutations()
      setPendingSyncCount(queued.length)
    },
    [offlineStore],
  )

  const replayMutation = useCallback(async (mutation: OfflineMutation) => {
    switch (mutation.kind) {
      case 'article_read':
        await apiClient.setArticleRead(mutation.articleId, mutation.isRead)
        return
      case 'cluster_read':
        await apiClient.setClusterRead(mutation.clusterId, mutation.isRead)
        return
      case 'article_save':
        await apiClient.setArticleSaved(mutation.articleId, mutation.isSaved)
        return
      case 'feedback':
        await apiClient.setFeedback(
          mutation.targetType,
          mutation.targetId,
          mutation.value,
        )
        return
    }
  }, [])

  const flushOutbox = useCallback(async (): Promise<number> => {
    if (flushingRef.current || isBrowserOffline()) {
      return 0
    }
    const queued = await offlineStore.listMutations()
    setPendingSyncCount(queued.length)
    if (queued.length === 0) {
      return 0
    }
    flushingRef.current = true
    setSyncing(true)
    let synced = 0
    try {
      for (const mutation of queued) {
        try {
          await replayMutation(mutation)
          await offlineStore.removeMutation(mutation.key)
          synced++
        } catch (err) {
          if (err instanceof ApiError && err.status === 401) {
            // Preserve queued edits when session expired; prompt sign-in.
            setAuth((prev) =>
              prev && prev.auth_enabled ? { ...prev, authenticated: false } : prev,
            )
            setToast({ message: 'Sign in to sync your offline changes' })
            break
          }
          if (err instanceof ApiError && err.status >= 400 && err.status < 500) {
            // Drop permanently invalid/deleted client mutations (e.g. 404/410)
            // so they do not stall subsequent offline changes.
            await offlineStore.removeMutation(mutation.key)
            continue
          }
          setIsOffline(true)
          break
        }
      }
      const remaining = await offlineStore.listMutations()
      setPendingSyncCount(remaining.length)
      if (remaining.length === 0) {
        setIsOffline(false)
      }
      return synced
    } finally {
      flushingRef.current = false
      setSyncing(false)
    }
  }, [offlineStore, replayMutation])

  useEffect(() => {
    void offlineStore.listMutations().then((queued) => {
      setPendingSyncCount(queued.length)
    })
  }, [offlineStore])

  const captureSnapshot = useCallback(
    (): StoreSnapshot => ({
      items: itemsRef.current,
      articles: articlesRef.current,
      sidebar: sidebarRef.current,
    }),
    [],
  )

  const restoreSnapshot = useCallback((snapshot: StoreSnapshot) => {
    setItems(snapshot.items)
    setArticles(snapshot.articles)
    setSidebar(snapshot.sidebar)
  }, [])

  const showToast = useCallback((nextToast: ReaderToast) => {
    setToast(nextToast)
  }, [])

  const dismissToast = useCallback(() => {
    setToast(null)
  }, [])

  const clearError = useCallback(() => {
    setError(null)
  }, [])

  const refreshAuth = useCallback(async () => {
    setAuthLoading(true)
    try {
      const status = await apiClient.getAuthStatus()
      setAuth(status)
      setIsOffline(false)
      void offlineStore.saveAuth(status)
    } catch (err) {
      const cached = await offlineStore.loadAuth()
      if (cached && !(err instanceof ApiError)) {
        setAuth(cached)
        setIsOffline(true)
      } else {
        setError(describeError(err, 'check sign-in status'))
      }
    } finally {
      setAuthLoading(false)
    }
  }, [offlineStore])

  useEffect(() => {
    void refreshAuth()
  }, [refreshAuth])

  const login = useCallback(async (password: string): Promise<boolean> => {
    try {
      const status = await apiClient.login(password)
      setAuth(status)
      setError(null)
      return true
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        return false
      }
      setError(describeError(err, 'sign in'))
      return false
    }
  }, [])

  const logout = useCallback(async () => {
    try {
      await apiClient.logout()
      await offlineStore.clearAll()
      await clearServiceWorkerAPICache()
      setPendingSyncCount(0)
      setItems([])
      setArticles({})
      setSidebar(null)
      setAuth((prev) => {
        const next =
          prev && prev.auth_enabled ? { ...prev, authenticated: false } : prev
        if (next) {
          void offlineStore.saveAuth(next)
        }
        return next
      })
    } catch (err) {
      setError(describeError(err, 'sign out'))
    }
  }, [offlineStore])

  const selectScope = useCallback(
    (nextScope: StreamScope, nextScopeId: number | null = null) => {
      setScopeState(nextScope)
      setScopeIdState(nextScopeId)
    },
    [],
  )

  const setSort = useCallback((nextSort: StreamSort) => {
    setSortState(nextSort)
  }, [])

  const toggleSort = useCallback(() => {
    setSortState((prev) => (prev === 'ranked' ? 'chrono' : 'ranked'))
  }, [])

  const setFilter = useCallback((nextFilter: StreamFilter) => {
    setFilterState(nextFilter)
  }, [])

  const toggleFilter = useCallback(() => {
    setFilterState((prev) => (prev === 'unread' ? 'all' : 'unread'))
  }, [])

  const setQuery = useCallback((nextQuery: string) => {
    setQueryState(nextQuery)
  }, [])

  const refreshSidebar = useCallback(async () => {
    try {
      const fresh = await apiClient.getSidebar()
      setSidebar(fresh)
      setIsOffline(false)
      void offlineStore.saveSidebar(fresh)
    } catch (err) {
      const cached = await offlineStore.loadSidebar()
      if (cached && !(err instanceof ApiError)) {
        setSidebar(cached)
        setIsOffline(true)
        return
      }
      setError(describeError(err, 'refresh the sidebar'))
    }
  }, [offlineStore])

  const refresh = useCallback(async () => {
    setLoading(true)
    setError(null)
    const streamQuery = {
      scope,
      id: scopeId ?? undefined,
      sort,
      filter,
      q: query || undefined,
    }
    const cacheKey = streamCacheKey(streamQuery)

    if (isBrowserOffline()) {
      const [cachedSidebar, cachedPage, queued] = await Promise.all([
        offlineStore.loadSidebar(),
        offlineStore.loadStream(cacheKey),
        offlineStore.listMutations(),
      ])
      setIsOffline(true)
      setPendingSyncCount(queued.length)
      if (cachedSidebar) {
        setSidebar(applyQueuedMutationsToSidebar(cachedSidebar, queued))
      }
      if (cachedPage) {
        const reconciled = applyQueuedMutationsToItems(cachedPage.items, queued)
        itemsRef.current = reconciled
        setItems(reconciled)
        cursorRef.current = null
        setHasMore(false)
      }
      setLoading(false)
      return
    }

    const [sidebarResult, streamResult] = await Promise.allSettled([
      apiClient.getSidebar(),
      apiClient.getStream(streamQuery),
    ])
    if (sidebarResult.status === 'fulfilled') {
      setSidebar(sidebarResult.value)
      void offlineStore.saveSidebar(sidebarResult.value)
    }
    if (streamResult.status === 'fulfilled') {
      setItems(streamResult.value.items)
      cursorRef.current = streamResult.value.next_cursor ?? null
      setHasMore(streamResult.value.has_more)
      setIsOffline(false)
      void offlineStore.saveStream(cacheKey, streamResult.value)
    }
    const failure =
      streamResult.status === 'rejected'
        ? streamResult.reason
        : sidebarResult.status === 'rejected'
          ? sidebarResult.reason
          : null
    if (failure !== null) {
      if (!(failure instanceof ApiError)) {
        const [cachedSidebar, cachedPage, queued] = await Promise.all([
          sidebarResult.status === 'rejected'
            ? offlineStore.loadSidebar()
            : Promise.resolve(null),
          streamResult.status === 'rejected'
            ? offlineStore.loadStream(cacheKey)
            : Promise.resolve(null),
          offlineStore.listMutations(),
        ])
        let servedFromCache = false
        if (cachedSidebar) {
          setSidebar(applyQueuedMutationsToSidebar(cachedSidebar, queued))
          servedFromCache = true
        }
        if (cachedPage) {
          setItems(applyQueuedMutationsToItems(cachedPage.items, queued))
          cursorRef.current = null
          setHasMore(false)
          servedFromCache = true
        }
        if (servedFromCache) {
          setIsOffline(true)
          setLoading(false)
          return
        }
      }
      setError(describeError(failure, 'load the stream'))
    }
    setLoading(false)
  }, [scope, scopeId, sort, filter, query, offlineStore])

  const syncNow = useCallback(async () => {
    const synced = await flushOutbox()
    if (!isBrowserOffline()) {
      await refresh()
      if (synced > 0) {
        setToast({
          message: `Synced ${synced} offline ${synced === 1 ? 'change' : 'changes'}`,
        })
      }
    }
  }, [flushOutbox, refresh])

  const autoSyncedRef = useRef(false)
  useEffect(() => {
    if (!auth?.authenticated || isBrowserOffline() || autoSyncedRef.current) {
      return
    }
    autoSyncedRef.current = true
    void offlineStore.listMutations().then((queued) => {
      setPendingSyncCount(queued.length)
      if (queued.length > 0) {
        void syncNow()
      }
    })
  }, [auth?.authenticated, offlineStore, syncNow])

  useEffect(() => {
    if (typeof window === 'undefined') return
    const handleOffline = () => {
      setIsOffline(true)
    }
    const handleOnline = () => {
      setIsOffline(false)
      void syncNow()
    }
    window.addEventListener('offline', handleOffline)
    window.addEventListener('online', handleOnline)
    return () => {
      window.removeEventListener('offline', handleOffline)
      window.removeEventListener('online', handleOnline)
    }
  }, [syncNow])

  const loadMore = useCallback(async () => {
    const cursor = cursorRef.current
    if (!cursor || !hasMore || loadingMoreRef.current) {
      return
    }
    loadingMoreRef.current = true
    setLoadingMore(true)
    setError(null)
    try {
      const page = await apiClient.getStream({
        scope,
        id: scopeId ?? undefined,
        sort,
        filter,
        q: query || undefined,
        cursor,
      })
      setItems((prev) => [...prev, ...page.items])
      cursorRef.current = page.next_cursor ?? null
      setHasMore(page.has_more)
    } catch (err) {
      setError(describeError(err, 'load more items'))
    } finally {
      loadingMoreRef.current = false
      setLoadingMore(false)
    }
  }, [scope, scopeId, sort, filter, query, hasMore])

  const prefetchArticles = useCallback(async (fromIndex: number, count = 3) => {
    if (isBrowserOffline()) {
      return
    }
    const targets = itemsRef.current.slice(fromIndex, fromIndex + count)
    const cachedIds = new Set(Object.keys(articlesRef.current).map(Number))
    const ids: number[] = []
    for (const item of targets) {
      const candidates =
        item.kind === 'cluster' ? item.articles.map((article) => article.id) : [item.id]
      for (const id of candidates) {
        if (cachedIds.has(id) || ids.includes(id)) {
          continue
        }
        ids.push(id)
      }
    }
    if (ids.length === 0) {
      return
    }
    const results = await Promise.allSettled(ids.map((id) => apiClient.getArticle(id)))
    const loaded: Article[] = []
    setArticles((prev) => {
      let next = prev
      for (const result of results) {
        if (result.status !== 'fulfilled') {
          continue
        }
        loaded.push(result.value)
        if (next === prev) {
          next = { ...prev }
        }
        next[result.value.id] = result.value
      }
      return next
    })
    if (loaded.length > 0) {
      void offlineStore.saveArticles(loaded)
    }
  }, [offlineStore])

  const getCachedArticle = useCallback(
    (articleId: number): Article | undefined => articles[articleId],
    [articles],
  )

  const loadArticle = useCallback(
    async (articleId: number): Promise<void> => {
      if (articlesRef.current[articleId]) {
        return
      }
      setError(null)
      if (isBrowserOffline()) {
        const [cached, queued] = await Promise.all([
          offlineStore.loadArticle(articleId),
          offlineStore.listMutations(),
        ])
        if (cached) {
          const reconciled = applyQueuedMutationsToArticle(cached, queued)
          setArticles((prev) =>
            prev[reconciled.id] ? prev : { ...prev, [reconciled.id]: reconciled },
          )
          return
        }
      }
      try {
        const article = await apiClient.getArticle(articleId)
        setArticles((prev) =>
          prev[article.id] ? prev : { ...prev, [article.id]: article },
        )
        void offlineStore.saveArticles([article])
      } catch (err) {
        const [cached, queued] = await Promise.all([
          offlineStore.loadArticle(articleId),
          offlineStore.listMutations(),
        ])
        if (cached && !(err instanceof ApiError)) {
          const reconciled = applyQueuedMutationsToArticle(cached, queued)
          setArticles((prev) =>
            prev[reconciled.id] ? prev : { ...prev, [reconciled.id]: reconciled },
          )
          setIsOffline(true)
          return
        }
        setError(describeError(err, 'load the article'))
      }
    },
    [offlineStore],
  )

  const applyFeedbackState = useCallback(
    (
      targetType: 'article' | 'cluster' | 'topic',
      targetId: number,
      value: -1 | 0 | 1,
      isDimmed: boolean,
    ) => {
      if (targetType === 'cluster') {
        setItems((prev) =>
          prev.map((item) =>
            item.kind === 'cluster' && item.id === targetId
              ? withFeedback(item, value, isDimmed)
              : item,
          ),
        )
        return
      }
      if (targetType === 'article') {
        setArticles((prev) => {
          const article = prev[targetId]
          if (!article) {
            return prev
          }
          return { ...prev, [targetId]: withFeedback(article, value, isDimmed) }
        })
        setItems((prev) =>
          prev.map((item) => {
            if (item.kind === 'article' && item.id === targetId) {
              return withFeedback(item, value, isDimmed)
            }
            if (!item.articles.some((article) => article.id === targetId)) {
              return item
            }
            return {
              ...item,
              articles: item.articles.map((article) =>
                article.id === targetId
                  ? withFeedback(article, value, isDimmed)
                  : article,
              ),
            }
          }),
        )
        return
      }
      setSidebar((prev) =>
        prev
          ? {
              ...prev,
              topics: prev.topics.map((topic) =>
                topic.id === targetId
                  ? withFeedback(topic, value, isDimmed)
                  : topic,
              ),
            }
          : prev,
      )
    },
    [],
  )

  const setFeedback = useCallback(
    async (
      targetType: 'article' | 'cluster' | 'topic',
      targetId: number,
      value: -1 | 0 | 1,
    ) => {
      const snapshot = captureSnapshot()
      setError(null)
      applyFeedbackState(targetType, targetId, value, value === -1)
      if (isBrowserOffline()) {
        setIsOffline(true)
        await queueOfflineMutation({
          kind: 'feedback',
          targetType,
          targetId,
          value,
        })
        return
      }
      try {
        const response = await apiClient.setFeedback(targetType, targetId, value)
        applyFeedbackState(
          response.target_type,
          response.target_id,
          response.value,
          response.is_dimmed,
        )
      } catch (err) {
        restoreSnapshot(snapshot)
        setError(describeError(err, 'update feedback'))
      }
    },
    [applyFeedbackState, captureSnapshot, queueOfflineMutation, restoreSnapshot],
  )

  const reconcileArticleRead = useCallback(
    (articleId: number, result: ReadStateResult) => {
      const isRead = result.is_read
      const affected = result.affected_article_ids
      setArticles((prev) => {
        let next = applyArticlesRead(prev, [articleId], isRead)
        if (affected && affected.length > 0) {
          next = applyArticlesRead(next, affected, isRead)
        }
        return next
      })
      setItems((prev) =>
        prev.map((item) => {
          const direct = item.kind === 'article' && item.id === articleId
          const member = item.articles.some((article) => article.id === articleId)
          if (!direct && !member) {
            return item
          }
          const articlesNext = item.articles.map((article) =>
            article.id === articleId || affected?.includes(article.id)
              ? { ...article, is_read: isRead }
              : article,
          )
          const itemRead = direct
            ? isRead
            : articlesNext.length > 0 && articlesNext.every((article) => article.is_read)
          return { ...item, is_read: itemRead, articles: articlesNext }
        }),
      )
    },
    [],
  )

  const toggleArticleRead = useCallback(
    async (articleId: number, isRead?: boolean) => {
      const snapshot = captureSnapshot()
      const directItem = itemsRef.current.find(
        (item) => item.kind === 'article' && item.id === articleId,
      )
      const clusterItem = directItem
        ? undefined
        : itemsRef.current.find(
            (item) =>
              item.kind === 'cluster' &&
              item.articles.some((article) => article.id === articleId),
          )
      const cached = articlesRef.current[articleId]
      if (!directItem && !clusterItem && !cached) {
        return
      }
      const memberArticle = clusterItem?.articles.find(
        (article) => article.id === articleId,
      )
      const currentRead =
        directItem?.is_read ?? memberArticle?.is_read ?? cached?.is_read ?? false
      const nextRead = isRead ?? !currentRead
      if (currentRead === nextRead) {
        return
      }
      setError(null)
      setArticles((prev) => applyArticlesRead(prev, [articleId], nextRead))
      if (directItem) {
        setItems((prev) =>
          prev.map((item) =>
            item.kind === 'article' && item.id === articleId
              ? withItemRead(item, nextRead)
              : item,
          ),
        )
        setSidebar((prev) =>
          directItem.is_read === nextRead
            ? prev
            : adjustSidebarReadCounts(prev, directItem, nextRead),
        )
      } else if (clusterItem) {
        setItems((prev) =>
          prev.map((item) => {
            if (item.kind !== 'cluster' || item.id !== clusterItem.id) {
              return item
            }
            const members = item.articles.map((article) =>
              article.id === articleId
                ? { ...article, is_read: nextRead }
                : article,
            )
            const clusterRead =
              members.length > 0 && members.every((article) => article.is_read)
            return { ...item, is_read: clusterRead, articles: members }
          }),
        )
        setSidebar((prev) => {
          if (clusterItem.is_read === nextRead) {
            return prev
          }
          const updatedMembers = clusterItem.articles.map((article) =>
            article.id === articleId
              ? { ...article, is_read: nextRead }
              : article,
          )
          const clusterRead =
            updatedMembers.length > 0 &&
            updatedMembers.every((article) => article.is_read)
          return clusterRead === clusterItem.is_read
            ? prev
            : adjustSidebarReadCounts(
                prev,
                clusterItem,
                clusterRead,
                memberArticle?.feed_id,
              )
        })
      }
      if (isBrowserOffline()) {
        setIsOffline(true)
        await queueOfflineMutation({
          kind: 'article_read',
          articleId,
          isRead: nextRead,
        })
        return
      }
      try {
        reconcileArticleRead(articleId, await apiClient.setArticleRead(articleId, nextRead))
      } catch (err) {
        restoreSnapshot(snapshot)
        setError(describeError(err, 'update read state'))
      }
    },
    [captureSnapshot, queueOfflineMutation, reconcileArticleRead, restoreSnapshot],
  )

  const toggleClusterRead = useCallback(
    async (clusterId: number, opts?: { item?: StreamItem; isRead?: boolean }) => {
      const snapshot = captureSnapshot()
      const target =
        opts?.item && opts.item.kind === 'cluster' && opts.item.id === clusterId
          ? opts.item
          : itemsRef.current.find(
              (item) => item.kind === 'cluster' && item.id === clusterId,
            )
      if (!target) {
        return
      }
      const nextRead = opts?.isRead ?? !target.is_read
      if (nextRead === target.is_read) {
        return
      }
      setError(null)
      const memberIds = target.articles.map((article) => article.id)
      setItems((prev) =>
        prev.map((item) =>
          item.kind === 'cluster' && item.id === clusterId
            ? withItemRead(item, nextRead)
            : item,
        ),
      )
      setArticles((prev) => applyArticlesRead(prev, memberIds, nextRead))
      setSidebar((prev) => adjustSidebarReadCounts(prev, target, nextRead))
      if (isBrowserOffline()) {
        setIsOffline(true)
        await queueOfflineMutation({
          kind: 'cluster_read',
          clusterId,
          isRead: nextRead,
        })
        return
      }
      try {
        const result = await apiClient.setClusterRead(clusterId, nextRead)
        if (result.is_read !== nextRead) {
          setItems((prev) =>
            prev.map((item) =>
              item.kind === 'cluster' && item.id === clusterId
                ? withItemRead(item, result.is_read)
                : item,
            ),
          )
          setArticles((prev) =>
            applyArticlesRead(
              prev,
              result.affected_article_ids ?? memberIds,
              result.is_read,
            ),
          )
        }
      } catch (err) {
        restoreSnapshot(snapshot)
        setError(describeError(err, 'update read state'))
      }
    },
    [captureSnapshot, queueOfflineMutation, restoreSnapshot],
  )

  const toggleSave = useCallback(
    async (articleId: number, isSaved?: boolean) => {
      const snapshot = captureSnapshot()
      const cached = articlesRef.current[articleId]
      const directItem = itemsRef.current.find(
        (item) => item.kind === 'article' && item.id === articleId,
      )
      const current = cached?.is_saved ?? directItem?.is_saved
      const nextSaved = isSaved ?? !(current ?? false)
      setError(null)
      setArticles((prev) => applyArticlesSaved(prev, [articleId], nextSaved))
      setItems((prev) =>
        prev.map((item) => {
          if (item.kind === 'article' && item.id === articleId) {
            return { ...item, is_saved: nextSaved }
          }
          if (!item.articles.some((article) => article.id === articleId)) {
            return item
          }
          return {
            ...item,
            articles: item.articles.map((article) =>
              article.id === articleId
                ? { ...article, is_saved: nextSaved }
                : article,
            ),
          }
        }),
      )
      if (current !== undefined && current !== nextSaved) {
        const delta = nextSaved ? 1 : -1
        setSidebar((prev) =>
          prev ? { ...prev, saved_count: clampZero(prev.saved_count + delta) } : prev,
        )
      }
      if (isBrowserOffline()) {
        setIsOffline(true)
        await queueOfflineMutation({
          kind: 'article_save',
          articleId,
          isSaved: nextSaved,
        })
        return
      }
      try {
        const result = await apiClient.setArticleSaved(articleId, nextSaved)
        const resultId = result.article_id ?? articleId
        setArticles((prev) =>
          applyArticlesSaved(prev, [resultId], result.is_saved),
        )
        setItems((prev) =>
          prev.map((item) => {
            if (item.kind === 'article' && item.id === resultId) {
              return { ...item, is_saved: result.is_saved }
            }
            if (!item.articles.some((article) => article.id === resultId)) {
              return item
            }
            return {
              ...item,
              articles: item.articles.map((article) =>
                article.id === resultId
                  ? { ...article, is_saved: result.is_saved }
                  : article,
              ),
            }
          }),
        )
      } catch (err) {
        restoreSnapshot(snapshot)
        setError(describeError(err, 'save article'))
      }
    },
    [captureSnapshot, queueOfflineMutation, restoreSnapshot],
  )

  const undoMarkAllRead = useCallback(async () => {
    const ids = undoIdsRef.current
    if (ids.length === 0) {
      return
    }
    const snapshot = markAllSnapshotRef.current
    setError(null)
    try {
      await apiClient.setArticlesRead(ids, false)
      if (snapshot) {
        const itemFlags = new Map(
          snapshot.items.map((entry) => [
            `${entry.kind}:${entry.id}`,
            entry.is_read,
          ]),
        )
        const articleFlags = new Map(
          snapshot.articles.map((entry) => [entry.id, entry.is_read]),
        )
        setItems((prev) =>
          prev.map((item) => {
            const flag = itemFlags.get(`${item.kind}:${item.id}`)
            return flag === undefined ? item : withItemRead(item, flag)
          }),
        )
        setArticles((prev) => {
          let next = prev
          for (const [id, flag] of articleFlags) {
            const article = next[id]
            if (!article || article.is_read === flag) {
              continue
            }
            if (next === prev) {
              next = { ...prev }
            }
            next[id] = { ...article, is_read: flag }
          }
          return next
        })
      }
      markAllSnapshotRef.current = null
      undoIdsRef.current = []
      setUndoIds([])
      setToast(null)
      await refreshSidebar()
    } catch (err) {
      setError(describeError(err, 'undo mark all as read'))
    }
  }, [refreshSidebar])

  const markAllRead = useCallback(async () => {
    const snapshotSidebar = sidebarRef.current
    const snapshotItems = itemsRef.current
    const snapshotArticles = articlesRef.current
    const wasUnread = snapshotItems.filter((item) => !item.is_read)
    const markSnapshot: MarkAllSnapshot = {
      items: snapshotItems.map((item) => ({
        kind: item.kind,
        id: item.id,
        is_read: item.is_read,
      })),
      articles: Object.values(snapshotArticles).map((article) => ({
        id: article.id,
        is_read: article.is_read,
      })),
    }
    setError(null)
    let nextSidebar = snapshotSidebar
    for (const item of wasUnread) {
      nextSidebar = adjustSidebarReadCounts(nextSidebar, item, true)
    }
    setItems(snapshotItems.map((item) => withItemRead(item, true)))
    setArticles((prev) =>
      applyArticlesRead(
        prev,
        Object.values(prev).map((article) => article.id),
        true,
      ),
    )
    setSidebar(nextSidebar)
    setUnreadBeforeMarkAll(snapshotSidebar?.all_unread ?? wasUnread.length)
    try {
      const result = await apiClient.markAllRead({
        scope,
        id: scopeId,
        before_timestamp: new Date().toISOString(),
      })
      const affected = Array.isArray(result.affected_article_ids)
        ? result.affected_article_ids
        : []
      markAllSnapshotRef.current = markSnapshot
      undoIdsRef.current = affected
      setUndoIds(affected)
      const markedCount = wasUnread.length
      setToast({
        message: `Marked ${markedCount} ${markedCount === 1 ? 'item' : 'items'} read`,
        undo: undoMarkAllRead,
      })
      await refreshSidebar()
    } catch (err) {
      restoreSnapshot({
        items: snapshotItems,
        articles: snapshotArticles,
        sidebar: snapshotSidebar,
      })
      setError(describeError(err, 'mark all as read'))
    }
  }, [scope, scopeId, refreshSidebar, restoreSnapshot, undoMarkAllRead])

  return {
    auth,
    authLoading,
    refreshAuth,
    login,
    logout,

    scope,
    scopeId,
    sort,
    filter,
    query,
    selectScope,
    setSort,
    toggleSort,
    setFilter,
    toggleFilter,
    setQuery,

    sidebar,
    items,
    articles,
    loading,
    loadingMore,
    hasMore,
    error,
    clearError,
    refresh,
    refreshSidebar,
    loadMore,
    prefetchArticles,
    getCachedArticle,
    loadArticle,

    toggleArticleRead,
    toggleClusterRead,
    toggleSave,
    setFeedback,
    markAllRead,
    undoMarkAllRead,
    canUndoMarkAll: undoIds.length > 0,
    unreadBeforeMarkAll,

    toast,
    showToast,
    dismissToast,

    isOffline,
    pendingSyncCount,
    syncing,
    syncNow,
  }
}
