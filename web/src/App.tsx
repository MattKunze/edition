import { useEffect, useRef, useState } from 'react'
import type { JSX } from 'react'
import { apiClient } from './api/client'
import type { Article, StreamScope } from './api/types'
import { FeedManagerModal } from './components/FeedManagerModal'
import { IconMenu, IconSearch } from './components/Icons'
import { LoginScreen } from './components/LoginScreen'
import { QuickSwitcher } from './components/QuickSwitcher'
import { ShortcutsModal } from './components/ShortcutsModal'
import { Sidebar } from './components/Sidebar'
import { StreamList } from './components/StreamList'
import { TopicManagerModal } from './components/TopicManagerModal'
import { TopicPills } from './components/TopicPills'
import { focusKey, useKeyboardNav } from './hooks/useKeyboardNav'
import type { FocusTarget } from './hooks/useKeyboardNav'
import { useSwipeTriage } from './hooks/useSwipeTriage'
import { safeExternalUrl } from './lib/url'
import { useReaderStore } from './state/readerStore'
import type { ReaderStore } from './state/readerStore'

function streamTitle(store: ReaderStore): string {
  if (store.scope === 'saved') {
    return 'Saved'
  }
  if (store.scope === 'topic') {
    return (
      store.sidebar?.topics.find((topic) => topic.id === store.scopeId)?.name ??
      'Edition'
    )
  }
  if (store.scope === 'feed') {
    return (
      store.sidebar?.feeds.find((feed) => feed.id === store.scopeId)?.title ??
      'Edition'
    )
  }
  return 'All Unread'
}

function segmentClass(active: boolean): string {
  return `rounded-[6px] px-2.5 py-1 text-[13px] transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt ${
    active
      ? 'bg-canvas font-medium text-ink shadow-[0_1px_2px_rgba(17,19,24,0.08)]'
      : 'text-muted hover:text-ink'
  }`
}

function compactSegmentClass(active: boolean): string {
  return `rounded-[6px] px-2 py-1 text-[13px] transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt ${
    active
      ? 'bg-canvas font-medium text-ink shadow-[0_1px_2px_rgba(17,19,24,0.08)]'
      : 'text-muted hover:text-ink'
  }`
}

function addToSet(current: ReadonlySet<number>, id: number): ReadonlySet<number> {
  const next = new Set(current)
  next.add(id)
  return next
}

function removeFromSet(
  current: ReadonlySet<number>,
  id: number,
): ReadonlySet<number> {
  const next = new Set(current)
  next.delete(id)
  return next
}

function toggleInSet(
  current: ReadonlySet<number>,
  id: number,
): ReadonlySet<number> {
  return current.has(id) ? removeFromSet(current, id) : addToSet(current, id)
}

export default function App(): JSX.Element {
  const store = useReaderStore()

  if (!store.auth) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-canvas text-sm text-muted">
        Loading...
      </div>
    )
  }

  if (store.auth.auth_enabled && !store.auth.authenticated) {
    return <LoginScreen onLogin={store.login} />
  }

  return <Reader store={store} />
}

function Reader({ store }: { store: ReaderStore }): JSX.Element {
  const [focus, setFocus] = useState<FocusTarget>({
    itemIndex: 0,
    subIndex: null,
  })
  const [openSubArticles, setOpenSubArticles] = useState<ReadonlySet<number>>(
    new Set<number>(),
  )
  const [openArticles, setOpenArticles] = useState<ReadonlySet<number>>(
    new Set<number>(),
  )
  const [foldedClusters, setFoldedClusters] = useState<ReadonlySet<number>>(
    new Set<number>(),
  )
  const [peekUnfolded, setPeekUnfolded] = useState<ReadonlySet<number>>(
    new Set<number>(),
  )
  const [loadingArticleIds, setLoadingArticleIds] = useState<
    ReadonlySet<number>
  >(new Set<number>())
  const [shortcutsOpen, setShortcutsOpen] = useState(false)
  const [quickSwitcherOpen, setQuickSwitcherOpen] = useState(false)
  const [feedManagerOpen, setFeedManagerOpen] = useState(false)
  const [editFeedId, setEditFeedId] = useState<number | null>(null)
  const [confirmingHeaderDelete, setConfirmingHeaderDelete] = useState(false)
  const [deletingHeaderFeed, setDeletingHeaderFeed] = useState(false)
  const [topicManagerOpen, setTopicManagerOpen] = useState(false)
  const [editTopicId, setEditTopicId] = useState<number | null>(null)
  const [confirmingHeaderTopicDelete, setConfirmingHeaderTopicDelete] = useState(false)
  const [deletingHeaderTopic, setDeletingHeaderTopic] = useState(false)
  const [mobileOpen, setMobileOpen] = useState(false)
  const searchRef = useRef<HTMLInputElement>(null)
  const navLockRef = useRef(false)

  const { auth, scope, scopeId, sort, filter, query, refresh } = store
  const { items, prefetchArticles, articles } = store

  useEffect(() => {
    if (!auth) return
    if (auth.auth_enabled && !auth.authenticated) return
    void refresh()
  }, [auth, scope, scopeId, sort, filter, query, refresh])

  useEffect(() => {
    void prefetchArticles(focus.itemIndex, 2)
  }, [focus.itemIndex, items, prefetchArticles])

  useEffect(() => {
    setFocus({ itemIndex: 0, subIndex: null })
    setOpenSubArticles(new Set())
    setOpenArticles(new Set())
    setFoldedClusters(new Set())
    setPeekUnfolded(new Set())
  }, [scope, scopeId, sort, filter, query])

  useEffect(() => {
    setFocus((current) => {
      if (items.length === 0) {
        return current.itemIndex === 0 && current.subIndex === null
          ? current
          : { itemIndex: 0, subIndex: null }
      }
      const itemIndex = Math.min(current.itemIndex, items.length - 1)
      if (itemIndex !== current.itemIndex) {
        return { itemIndex, subIndex: null }
      }
      if (current.subIndex === null) {
        return current
      }
      const item = items[itemIndex]
      const subCount = item?.kind === 'cluster' ? item.articles.length : 0
      return current.subIndex < subCount
        ? current
        : { itemIndex, subIndex: null }
    })
  }, [items])

  useEffect(() => {
    if (typeof IntersectionObserver === 'undefined') return
    const nodes = Array.from(
      document.querySelectorAll<HTMLElement>('[data-focus-key^="item-"]'),
    )
    if (nodes.length === 0) return
    const observer = new IntersectionObserver(
      (entries) => {
        if (navLockRef.current) return
        const visible = entries.filter((entry) => entry.isIntersecting)
        if (visible.length === 0) return
        const best = visible.reduce((left, right) =>
          right.intersectionRatio > left.intersectionRatio ? right : left,
        )
        const index = Number((best.target as HTMLElement).dataset.focusIndex)
        if (Number.isNaN(index)) return
        setFocus((current) =>
          current.itemIndex === index
            ? current
            : { itemIndex: index, subIndex: null },
        )
      },
      { rootMargin: '-64px 0px -65% 0px' },
    )
    for (const node of nodes) {
      observer.observe(node)
    }
    return () => observer.disconnect()
  }, [items])

  function selectScope(nextScope: StreamScope, nextScopeId?: number | null): void {
    store.selectScope(nextScope, nextScopeId ?? null)
    setMobileOpen(false)
  }

  function subCount(index: number): number {
    const item = items[index]
    if (!item || item.kind !== 'cluster') return 0
    if (item.is_dimmed && !peekUnfolded.has(item.id)) return 0
    if (foldedClusters.has(item.id)) return 0
    return item.articles.length
  }

  function revealFocus(target: FocusTarget): void {
    navLockRef.current = true
    window.setTimeout(() => {
      navLockRef.current = false
    }, 350)
    const node = document.querySelector<HTMLElement>(
      `[data-focus-key="${focusKey(target)}"]`,
    )
    if (node && typeof node.scrollIntoView === 'function') {
      node.scrollIntoView({ block: 'start' })
    }
  }

  function ensureArticle(articleId: number): void {
    if (articles[articleId]) return
    setLoadingArticleIds((current) => addToSet(current, articleId))
    void store.loadArticle(articleId).finally(() => {
      setLoadingArticleIds((current) => removeFromSet(current, articleId))
    })
  }

  function openSubArticle(articleId: number): void {
    setOpenSubArticles((current) => addToSet(current, articleId))
    ensureArticle(articleId)
  }

  function closeSubArticle(articleId: number): void {
    setOpenSubArticles((current) => removeFromSet(current, articleId))
  }

  function toggleSubArticle(articleId: number): void {
    if (openSubArticles.has(articleId)) {
      closeSubArticle(articleId)
    } else {
      openSubArticle(articleId)
    }
  }

  function toggleStandalone(itemId: number): void {
    if (openArticles.has(itemId)) {
      setOpenArticles((current) => removeFromSet(current, itemId))
    } else {
      setOpenArticles((current) => addToSet(current, itemId))
      ensureArticle(itemId)
    }
  }

  function toggleClusterSources(clusterId: number): void {
    setFoldedClusters((current) => toggleInSet(current, clusterId))
  }

  function peekItem(itemId: number): void {
    setPeekUnfolded((current) => addToSet(current, itemId))
  }

  function articleForFocus(): Article | undefined {
    const item = items[focus.itemIndex]
    if (!item) return undefined
    if (item.kind === 'article') {
      return articles[item.id] ?? item.articles[0]
    }
    if (focus.subIndex !== null) {
      return item.articles[focus.subIndex]
    }
    return item.articles[0]
  }

  function markAdvancedPast(index: number): void {
    const item = items[index]
    if (!item || item.is_read) return
    if (item.kind === 'cluster') {
      void store.toggleClusterRead(item.id, { item, isRead: true })
    } else {
      void store.toggleArticleRead(item.id, true)
    }
  }

  function expandFocused(): void {
    const item = items[focus.itemIndex]
    if (!item) return

    if (item.is_dimmed && !peekUnfolded.has(item.id)) {
      peekItem(item.id)
      return
    }

    if (focus.subIndex !== null) {
      if (item.kind !== 'cluster') return
      const article = item.articles[focus.subIndex]
      if (!article || openSubArticles.has(article.id)) return
      openSubArticle(article.id)
      return
    }

    if (item.kind === 'cluster') {
      if (foldedClusters.has(item.id)) {
        setFoldedClusters((current) => removeFromSet(current, item.id))
        return
      }
      if (item.articles.length > 0) {
        const target: FocusTarget = { itemIndex: focus.itemIndex, subIndex: 0 }
        setFocus(target)
        openSubArticle(item.articles[0].id)
        window.setTimeout(() => revealFocus(target), 0)
      }
      return
    }

    if (!openArticles.has(item.id)) {
      setOpenArticles((current) => addToSet(current, item.id))
      ensureArticle(item.id)
    }
  }

  function collapseFocused(): void {
    const item = items[focus.itemIndex]
    if (!item) return

    if (item.is_dimmed && peekUnfolded.has(item.id)) {
      setPeekUnfolded((current) => removeFromSet(current, item.id))
      const anchor = focus
      window.setTimeout(() => revealFocus(anchor), 0)
      return
    }

    if (focus.subIndex !== null) {
      const article =
        item.kind === 'cluster' ? item.articles[focus.subIndex] : undefined
      if (!article) return
      if (openSubArticles.has(article.id)) {
        closeSubArticle(article.id)
        const anchor = focus
        window.setTimeout(() => revealFocus(anchor), 0)
        return
      }
      const target: FocusTarget = { itemIndex: focus.itemIndex, subIndex: null }
      setFocus(target)
      revealFocus(target)
      return
    }

    if (item.kind === 'cluster') {
      if (!foldedClusters.has(item.id)) {
        setFoldedClusters((current) => addToSet(current, item.id))
      }
      return
    }

    if (openArticles.has(item.id)) {
      setOpenArticles((current) => removeFromSet(current, item.id))
      const anchor = focus
      window.setTimeout(() => revealFocus(anchor), 0)
    }
  }

  function toggleOpenFocused(): void {
    const item = items[focus.itemIndex]
    if (!item) return

    if (item.is_dimmed && !peekUnfolded.has(item.id)) {
      peekItem(item.id)
      return
    }

    if (focus.subIndex !== null) {
      const article =
        item.kind === 'cluster' ? item.articles[focus.subIndex] : undefined
      if (article) toggleSubArticle(article.id)
      return
    }

    if (item.kind === 'cluster') {
      toggleClusterSources(item.id)
      return
    }

    toggleStandalone(item.id)
  }

  function toggleReadFocused(): void {
    const item = items[focus.itemIndex]
    if (!item) return
    if (focus.subIndex !== null) {
      const article =
        item.kind === 'cluster' ? item.articles[focus.subIndex] : undefined
      if (article) void store.toggleArticleRead(article.id, !article.is_read)
      return
    }
    if (item.kind === 'cluster') {
      void store.toggleClusterRead(item.id, { item, isRead: !item.is_read })
    } else {
      void store.toggleArticleRead(item.id, !item.is_read)
    }
  }

  function toggleSaveFocused(): void {
    const item = items[focus.itemIndex]
    if (!item) return
    const article = articleForFocus()
    const articleId = article?.id ?? item.id
    const isSaved = article?.is_saved ?? item.is_saved
    void store.toggleSave(articleId, !isSaved)
  }

  function toggleFeedbackFocused(value: 1 | -1): void {
    const item = items[focus.itemIndex]
    if (!item) return
    const next = item.feedback_value === value ? 0 : value
    if (item.kind === 'cluster') {
      void store.setFeedback('cluster', item.id, next)
    } else {
      void store.setFeedback('article', item.id, next)
    }
    if (value === -1 && next === -1) {
      setPeekUnfolded((current) => removeFromSet(current, item.id))
      if (focus.subIndex !== null) {
        setFocus({ itemIndex: focus.itemIndex, subIndex: null })
      }
    }
  }

  function openOriginalFocused(): void {
    const item = items[focus.itemIndex]
    if (!item) return
    const article = articleForFocus()
    const url =
      article?.url ??
      (item.kind === 'article' ? item.url : undefined) ??
      item.articles[0]?.url
    const safe = safeExternalUrl(url)
    if (safe) {
      window.open(safe, '_blank', 'noopener,noreferrer')
    }
  }

  function markAll(): void {
    if (items.length > 50) {
      const confirmed = window.confirm(
        `Mark all ${items.length} items in this stream read?`,
      )
      if (!confirmed) return
    }
    void store.markAllRead()
  }

  function handleEscape(): void {
    if (quickSwitcherOpen) {
      setQuickSwitcherOpen(false)
      return
    }
    if (shortcutsOpen) {
      setShortcutsOpen(false)
      return
    }
    if (feedManagerOpen) {
      setFeedManagerOpen(false)
      setEditFeedId(null)
      return
    }
    const item = items[focus.itemIndex]
    if (item && focus.subIndex !== null) {
      const article =
        item.kind === 'cluster' ? item.articles[focus.subIndex] : undefined
      if (article && openSubArticles.has(article.id)) {
        closeSubArticle(article.id)
        return
      }
      if (article) {
        setFocus({ itemIndex: focus.itemIndex, subIndex: null })
        return
      }
    }
    if (item?.kind === 'article' && openArticles.has(item.id)) {
      setOpenArticles((current) => removeFromSet(current, item.id))
      return
    }
    if (item?.is_dimmed && peekUnfolded.has(item.id)) {
      setPeekUnfolded((current) => removeFromSet(current, item.id))
      return
    }
    if (document.activeElement instanceof HTMLElement) {
      document.activeElement.blur()
    }
  }

  useEffect(() => {
    if (!shortcutsOpen) return
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key === 'Escape') {
        event.preventDefault()
        setShortcutsOpen(false)
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [shortcutsOpen])

  useKeyboardNav({
    enabled:
      !feedManagerOpen &&
      !topicManagerOpen &&
      !shortcutsOpen &&
      !quickSwitcherOpen,
    focus,
    itemCount: items.length,
    getSubCount: subCount,
    onFocusChange: setFocus,
    onAdvancePast: markAdvancedPast,
    onExpand: expandFocused,
    onCollapse: collapseFocused,
    onToggleOpen: toggleOpenFocused,
    onToggleRead: toggleReadFocused,
    onToggleSave: toggleSaveFocused,
    onToggleInto: () => toggleFeedbackFocused(1),
    onToggleNotInto: () => toggleFeedbackFocused(-1),
    onOpenOriginal: openOriginalFocused,
    onToggleSort: store.toggleSort,
    onMarkAllRead: markAll,
    onJumpAllUnread: () => store.selectScope('all'),
    onJumpSaved: () => store.selectScope('saved'),
    onOpenQuickSwitcher: () => setQuickSwitcherOpen(true),
    onFocusSearch: () => searchRef.current?.focus(),
    onToggleShortcuts: () => setShortcutsOpen((open) => !open),
    onEscape: handleEscape,
    navLock: navLockRef,
  })

  const swipe = useSwipeTriage({
    onSwipeRight: (index) => {
      const item = items[index]
      if (!item) return
      if (item.kind === 'cluster') {
        void store.toggleClusterRead(item.id, { item, isRead: true })
      } else {
        void store.toggleArticleRead(item.id, true)
      }
      store.showToast({ message: 'Marked read' })
    },
    onSwipeLeft: (index) => {
      const item = items[index]
      if (!item) return
      if (item.kind === 'cluster') {
        void store.setFeedback('cluster', item.id, -1)
      } else {
        void store.setFeedback('article', item.id, -1)
      }
      store.showToast({ message: 'Noted. Dimmed.' })
    },
  })

  const title = streamTitle(store)
  const activeFeed =
    store.scope === 'feed' && store.scopeId != null
      ? (store.sidebar?.feeds.find((feed) => feed.id === store.scopeId) ?? null)
      : null
  const activeCustomTopic =
    store.scope === 'topic' && store.scopeId != null
      ? (store.sidebar?.topics.find(
          (topic) => topic.id === store.scopeId && topic.source === 'manual',
        ) ?? null)
      : null

  useEffect(() => {
    setConfirmingHeaderDelete(false)
    setConfirmingHeaderTopicDelete(false)
  }, [store.scope, store.scopeId])

  function openFeedManager(feedId: number | null = null): void {
    setEditFeedId(feedId)
    setFeedManagerOpen(true)
  }

  function openTopicManager(topicId: number | null = null): void {
    setEditTopicId(topicId)
    setTopicManagerOpen(true)
  }

  async function deleteTopicById(id: number): Promise<void> {
    const topicName =
      store.sidebar?.topics.find((topic) => topic.id === id)?.name ?? 'topic'
    await apiClient.deleteTopic(id)
    setConfirmingHeaderTopicDelete(false)
    await store.refreshSidebar()
    if (store.scope === 'topic' && store.scopeId === id) {
      selectScope('all', null)
    }
    store.showToast({ message: `Deleted topic ${topicName}` })
  }

  async function handleHeaderTopicDelete(id: number): Promise<void> {
    if (deletingHeaderTopic) return
    setDeletingHeaderTopic(true)
    try {
      await deleteTopicById(id)
    } catch (error) {
      setConfirmingHeaderTopicDelete(false)
      const message =
        error instanceof Error && error.message
          ? error.message
          : 'Could not delete topic'
      store.showToast({ message })
    } finally {
      setDeletingHeaderTopic(false)
    }
  }

  async function deleteFeedById(id: number): Promise<void> {
    const feedTitle =
      store.sidebar?.feeds.find((feed) => feed.id === id)?.title ?? 'feed'
    await apiClient.deleteFeed(id)
    setConfirmingHeaderDelete(false)
    await store.refreshSidebar()
    if (store.scope === 'feed' && store.scopeId === id) {
      selectScope('all', null)
    }
    store.showToast({ message: `Unsubscribed from ${feedTitle}` })
  }

  async function handleHeaderDelete(id: number): Promise<void> {
    if (deletingHeaderFeed) return
    setDeletingHeaderFeed(true)
    try {
      await deleteFeedById(id)
    } catch (error) {
      setConfirmingHeaderDelete(false)
      const message =
        error instanceof Error && error.message
          ? error.message
          : 'Could not unsubscribe from feed'
      store.showToast({ message })
    } finally {
      setDeletingHeaderFeed(false)
    }
  }

  return (
    <div className="flex min-h-screen bg-canvas text-ink">
      <Sidebar
        sidebar={store.sidebar}
        activeScope={store.scope}
        scopeId={store.scopeId}
        mobileOpen={mobileOpen}
        onCloseMobile={() => setMobileOpen(false)}
        onSelectScope={selectScope}
        onTopicFeedback={(topicId, value) =>
          void store.setFeedback('topic', topicId, value)
        }
        onAddFeed={() => openFeedManager(null)}
        onManageTopics={() => openTopicManager(null)}
      />

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-20 hidden h-14 items-center gap-3 border-b border-border bg-canvas/92 px-6 backdrop-blur-md md:flex">
          <h1 className="min-w-0 truncate text-base font-semibold tracking-[-0.015em] text-ink">
            {title}
          </h1>
          <div
            role="group"
            aria-label="Sort order"
            className="flex shrink-0 items-center rounded-lg bg-surface p-0.5 ring-1 ring-inset ring-border/80"
          >
            <button
              type="button"
              aria-pressed={sort === 'ranked'}
              onClick={() => store.setSort('ranked')}
              className={segmentClass(sort === 'ranked')}
            >
              Ranked
            </button>
            <button
              type="button"
              aria-pressed={sort === 'chrono'}
              onClick={() => store.setSort('chrono')}
              className={segmentClass(sort === 'chrono')}
            >
              Chronological
            </button>
          </div>
          <div
            role="group"
            aria-label="Read filter"
            className="flex shrink-0 items-center rounded-lg bg-surface p-0.5 ring-1 ring-inset ring-border/80"
          >
            <button
              type="button"
              aria-pressed={filter === 'unread'}
              onClick={() => store.setFilter('unread')}
              className={segmentClass(filter === 'unread')}
            >
              Unread
            </button>
            <button
              type="button"
              aria-pressed={filter === 'all'}
              onClick={() => store.setFilter('all')}
              className={segmentClass(filter === 'all')}
            >
              All
            </button>
          </div>
          <div className="ml-auto flex min-w-0 items-center gap-2">
            {activeFeed ? (
              <div className="flex shrink-0 items-center gap-1">
                <button
                  type="button"
                  aria-label="Edit feed"
                  onClick={() => openFeedManager(activeFeed.id)}
                  className="h-8 shrink-0 rounded-lg border border-border bg-canvas px-2.5 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink"
                >
                  Edit
                </button>
                {confirmingHeaderDelete ? (
                  <>
                    <button
                      type="button"
                      disabled={deletingHeaderFeed}
                      aria-label={`Confirm unsubscribe from ${activeFeed.title}`}
                      onClick={() => void handleHeaderDelete(activeFeed.id)}
                      className="h-8 shrink-0 rounded-lg bg-crimson px-2.5 text-[13px] font-medium text-white transition-colors duration-150 hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-60"
                    >
                      {deletingHeaderFeed ? 'Removing...' : 'Confirm'}
                    </button>
                    <button
                      type="button"
                      disabled={deletingHeaderFeed}
                      onClick={() => setConfirmingHeaderDelete(false)}
                      className="h-8 shrink-0 rounded-lg px-2 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink disabled:cursor-not-allowed disabled:opacity-50"
                    >
                      Cancel
                    </button>
                  </>
                ) : (
                  <button
                    type="button"
                    aria-label={`Unsubscribe from ${activeFeed.title}`}
                    onClick={() => setConfirmingHeaderDelete(true)}
                    className="h-8 shrink-0 rounded-lg px-2 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-red-50 hover:text-crimson"
                  >
                    Unsubscribe
                  </button>
                )}
              </div>
            ) : null}
            {activeCustomTopic ? (
              <div className="flex shrink-0 items-center gap-1">
                <button
                  type="button"
                  aria-label="Edit topic"
                  onClick={() => openTopicManager(activeCustomTopic.id)}
                  className="h-8 shrink-0 rounded-lg border border-border bg-canvas px-2.5 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink"
                >
                  Edit
                </button>
                {confirmingHeaderTopicDelete ? (
                  <>
                    <button
                      type="button"
                      disabled={deletingHeaderTopic}
                      aria-label={`Confirm delete topic ${activeCustomTopic.name}`}
                      onClick={() => void handleHeaderTopicDelete(activeCustomTopic.id)}
                      className="h-8 shrink-0 rounded-lg bg-crimson px-2.5 text-[13px] font-medium text-white transition-colors duration-150 hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-60"
                    >
                      {deletingHeaderTopic ? 'Deleting...' : 'Confirm'}
                    </button>
                    <button
                      type="button"
                      disabled={deletingHeaderTopic}
                      onClick={() => setConfirmingHeaderTopicDelete(false)}
                      className="h-8 shrink-0 rounded-lg px-2 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink disabled:cursor-not-allowed disabled:opacity-50"
                    >
                      Cancel
                    </button>
                  </>
                ) : (
                  <button
                    type="button"
                    aria-label={`Delete topic ${activeCustomTopic.name}`}
                    onClick={() => setConfirmingHeaderTopicDelete(true)}
                    className="h-8 shrink-0 rounded-lg px-2 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-red-50 hover:text-crimson"
                  >
                    Delete
                  </button>
                )}
              </div>
            ) : null}
            <div className="relative">
              <IconSearch className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-subtle" />
              <input
                ref={searchRef}
                type="search"
                aria-label="Search"
                placeholder="Search..."
                value={query}
                onChange={(event) => store.setQuery(event.target.value)}
                className="h-8 w-44 rounded-lg border border-transparent bg-surface pl-8 pr-3 text-[13px] text-ink placeholder:text-subtle transition-colors duration-150 focus:border-cobalt focus:bg-canvas focus:outline-none"
              />
            </div>
            <button
              type="button"
              onClick={markAll}
              className="h-8 shrink-0 rounded-lg px-2.5 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink"
            >
              Mark all read
            </button>
            <button
              type="button"
              aria-label="Keyboard shortcuts"
              onClick={() => setShortcutsOpen((open) => !open)}
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink"
            >
              ?
            </button>
            {auth?.auth_enabled ? (
              <button
                type="button"
                aria-label="Sign out"
                onClick={() => void store.logout()}
                className="h-8 shrink-0 rounded-lg px-2.5 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink"
              >
                Sign out
              </button>
            ) : null}
          </div>
        </header>

        <header className="sticky top-0 z-20 border-b border-border bg-canvas/95 backdrop-blur-md md:hidden">
          <div className="flex h-13 items-center gap-2 px-3">
            <button
              type="button"
              aria-label="Open sidebar"
              onClick={() => setMobileOpen(true)}
              className="flex h-9 w-9 items-center justify-center rounded-lg text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink"
            >
              <IconMenu />
            </button>
            <h1 className="min-w-0 flex-1 truncate text-base font-semibold tracking-[-0.015em] text-ink">
              {title}
            </h1>
            {activeFeed ? (
              <button
                type="button"
                aria-label="Edit feed"
                onClick={() => openFeedManager(activeFeed.id)}
                className="shrink-0 rounded-lg border border-border bg-canvas px-2.5 py-1 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover"
              >
                Edit
              </button>
            ) : null}
            {activeCustomTopic ? (
              <button
                type="button"
                aria-label="Edit topic"
                onClick={() => openTopicManager(activeCustomTopic.id)}
                className="shrink-0 rounded-lg border border-border bg-canvas px-2.5 py-1 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover"
              >
                Edit
              </button>
            ) : null}
            <div
              role="group"
              aria-label="Sort order"
              className="flex shrink-0 items-center rounded-lg bg-surface p-0.5 ring-1 ring-inset ring-border/80"
            >
              <button
                type="button"
                aria-pressed={sort === 'ranked'}
                onClick={() => store.setSort('ranked')}
                className={compactSegmentClass(sort === 'ranked')}
              >
                Ranked
              </button>
              <button
                type="button"
                aria-pressed={sort === 'chrono'}
                onClick={() => store.setSort('chrono')}
                className={compactSegmentClass(sort === 'chrono')}
              >
                Chrono
              </button>
            </div>
          </div>
        </header>
        <div className="border-b border-border bg-canvas md:hidden">
          <TopicPills
            sidebar={store.sidebar}
            activeScope={store.scope}
            scopeId={store.scopeId}
            onSelectScope={selectScope}
          />
        </div>

        {store.error ? (
          <div
            role="alert"
            className="flex items-center justify-between gap-3 border-b border-red-200 bg-red-50 px-6 py-2 text-sm text-red-700"
          >
            <span>{store.error}</span>
            <button
              type="button"
              aria-label="Dismiss error"
              onClick={store.clearError}
              className="flex h-6 w-6 shrink-0 items-center justify-center rounded text-base leading-none text-red-600 transition-colors hover:bg-red-100"
            >
              ×
            </button>
          </div>
        ) : null}

        <main className="flex-1">
          <StreamList
            items={items}
            sort={store.sort}
            focus={focus}
            openSubArticles={openSubArticles}
            openArticles={openArticles}
            foldedClusters={foldedClusters}
            peekUnfolded={peekUnfolded}
            articlesById={store.articles}
            loadingArticleIds={loadingArticleIds}
            loading={store.loading}
            swipe={swipe}
            onSelect={setFocus}
            onToggleSubArticles={toggleClusterSources}
            onToggleSubArticle={toggleSubArticle}
            onToggleStandalone={toggleStandalone}
            onPeek={peekItem}
            onArticleRead={(articleId, isRead) =>
              void store.toggleArticleRead(articleId, isRead)
            }
            onClusterRead={(item, isRead) =>
              void store.toggleClusterRead(item.id, { item, isRead })
            }
            onSave={(articleId, isSaved) =>
              void store.toggleSave(articleId, isSaved)
            }
            onFeedback={(targetType, targetId, value) =>
              void store.setFeedback(targetType, targetId, value)
            }
          />
          {store.hasMore ? (
            <div className="mx-auto max-w-[780px] border-t border-border px-4 py-6 sm:px-8">
              <button
                type="button"
                onClick={() => void store.loadMore()}
                disabled={store.loadingMore}
                className="rounded-lg border border-border bg-canvas px-4 py-2 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink disabled:cursor-not-allowed disabled:opacity-50"
              >
                {store.loadingMore ? 'Loading...' : 'Load more'}
              </button>
            </div>
          ) : null}
        </main>
      </div>

      <ShortcutsModal
        open={shortcutsOpen}
        onClose={() => setShortcutsOpen(false)}
      />
      <QuickSwitcher
        open={quickSwitcherOpen}
        topics={store.sidebar?.topics ?? []}
        feeds={store.sidebar?.feeds ?? []}
        onClose={() => setQuickSwitcherOpen(false)}
        onSelectTopic={(topic) => {
          selectScope('topic', topic.id)
          setQuickSwitcherOpen(false)
        }}
        onSelectFeed={(feed) => {
          selectScope('feed', feed.id)
          setQuickSwitcherOpen(false)
        }}
      />
      <FeedManagerModal
        open={feedManagerOpen}
        feeds={store.sidebar?.feeds ?? []}
        categories={store.sidebar?.categories ?? []}
        initialEditFeedId={editFeedId}
        onClose={() => {
          setFeedManagerOpen(false)
          setEditFeedId(null)
        }}
        exportOPMLUrl={apiClient.exportOPMLUrl}
        onDiscover={apiClient.discoverFeeds}
        onCreateFeed={async (input) => {
          await apiClient.createFeed(input)
          await store.refreshSidebar()
        }}
        onUpdateFeed={async (id, patch) => {
          await apiClient.updateFeed(id, patch)
          await store.refreshSidebar()
        }}
        onDeleteFeed={deleteFeedById}
        onImportOPML={async (file) => {
          await apiClient.importOPML(file)
          await store.refreshSidebar()
        }}
      />
      <TopicManagerModal
        open={topicManagerOpen}
        topics={store.sidebar?.topics ?? []}
        initialEditTopicId={editTopicId}
        onClose={() => {
          setTopicManagerOpen(false)
          setEditTopicId(null)
        }}
        onCreateTopic={async (input) => {
          await apiClient.createTopic(input)
          await store.refreshSidebar()
        }}
        onUpdateTopic={async (id, patch) => {
          await apiClient.updateTopic(id, patch)
          await store.refreshSidebar()
        }}
        onDeleteTopic={deleteTopicById}
      />

      {store.toast ? (
        <div
          role="status"
          className="fixed bottom-5 left-1/2 z-50 flex -translate-x-1/2 items-center gap-3 rounded-lg bg-ink px-4 py-2.5 text-[13px] text-white shadow-lg"
        >
          <span>{store.toast.message}</span>
          {store.toast.undo ? (
            <button
              type="button"
              onClick={() => {
                const undo = store.toast?.undo
                if (undo) void undo()
                store.dismissToast()
              }}
              className="font-medium text-blue-200 transition-colors hover:text-white"
            >
              Undo
            </button>
          ) : null}
          <button
            type="button"
            aria-label="Dismiss notification"
            onClick={store.dismissToast}
            className="flex h-5 w-5 items-center justify-center rounded text-base leading-none text-zinc-400 transition-colors hover:text-white"
          >
            ×
          </button>
        </div>
      ) : null}
    </div>
  )
}
