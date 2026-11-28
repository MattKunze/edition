import { useEffect, useRef, useState } from 'react'
import type { JSX } from 'react'
import { apiClient } from './api/client'
import type { Article, StreamItem, StreamScope } from './api/types'
import { FeedManagerModal } from './components/FeedManagerModal'
import { LoginScreen } from './components/LoginScreen'
import { QuickSwitcher } from './components/QuickSwitcher'
import { ShortcutsModal } from './components/ShortcutsModal'
import { Sidebar } from './components/Sidebar'
import { StreamList, itemKey } from './components/StreamList'
import { TopicPills } from './components/TopicPills'
import { useKeyboardNav } from './hooks/useKeyboardNav'
import { useSwipeTriage } from './hooks/useSwipeTriage'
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
  return `rounded px-2.5 py-1 text-sm font-medium transition-colors ${
    active
      ? 'bg-zinc-900 text-white'
      : 'text-zinc-500 hover:bg-zinc-100 hover:text-zinc-900'
  }`
}

function compactSegmentClass(active: boolean): string {
  return `rounded px-2 py-0.5 text-xs font-medium transition-colors ${
    active
      ? 'bg-zinc-900 text-white'
      : 'text-zinc-500 hover:bg-zinc-100 hover:text-zinc-900'
  }`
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
  const [selectedIndex, setSelectedIndex] = useState(0)
  const [expandedKey, setExpandedKey] = useState<string | null>(null)
  const [activeTabIndex, setActiveTabIndex] = useState(0)
  const [shortcutsOpen, setShortcutsOpen] = useState(false)
  const [quickSwitcherOpen, setQuickSwitcherOpen] = useState(false)
  const [feedManagerOpen, setFeedManagerOpen] = useState(false)
  const [mobileOpen, setMobileOpen] = useState(false)
  const searchRef = useRef<HTMLInputElement>(null)
  const leavingExpandedRef = useRef(false)

  const { auth, scope, scopeId, sort, filter, query, refresh } = store

  useEffect(() => {
    if (!auth) return
    if (auth.auth_enabled && !auth.authenticated) return
    void refresh()
  }, [auth, scope, scopeId, sort, filter, query, refresh])

  const { items, prefetchArticles } = store

  useEffect(() => {
    void prefetchArticles(selectedIndex, 2)
  }, [selectedIndex, items, prefetchArticles])

  useEffect(() => {
    setSelectedIndex((index) => Math.min(index, Math.max(items.length - 1, 0)))
    setExpandedKey((current) => {
      if (current === null) return current
      return items.some((item) => itemKey(item) === current) ? current : null
    })
  }, [items])

  const currentItem = items[selectedIndex]

  function selectScope(nextScope: StreamScope, nextScopeId?: number | null): void {
    store.selectScope(nextScope, nextScopeId ?? null)
    setMobileOpen(false)
  }

  function expandedSourceArticle(item: StreamItem): Article | undefined {
    if (expandedKey !== itemKey(item) || item.kind !== 'cluster') {
      return undefined
    }
    const hasOverview = Boolean(item.overview_html?.trim())
    const sourceIndex = hasOverview ? activeTabIndex - 1 : activeTabIndex
    return sourceIndex >= 0 ? item.articles[sourceIndex] : undefined
  }

  function toggleExpand(index: number): void {
    const item = items[index]
    if (!item) return
    const key = itemKey(item)
    if (expandedKey === key) {
      setExpandedKey(null)
      return
    }
    setExpandedKey(key)
    setActiveTabIndex(0)
    if (item.kind === 'article') {
      void store.toggleArticleRead(item.id, true)
    }
  }

  function leaveExpandedCluster(): void {
    const expanded = items.find((item) => itemKey(item) === expandedKey)
    if (expanded && expanded.kind === 'cluster') {
      void store.toggleClusterRead(expanded.id, { item: expanded, isRead: true })
    }
    setExpandedKey(null)
    leavingExpandedRef.current = true
  }

  function navigate(delta: 1 | -1): void {
    if (items.length === 0) return
    const next = Math.min(Math.max(selectedIndex + delta, 0), items.length - 1)
    setSelectedIndex(next)
    if (leavingExpandedRef.current) {
      leavingExpandedRef.current = false
      const item = items[next]
      if (item) {
        setExpandedKey(itemKey(item))
        setActiveTabIndex(0)
      }
    }
  }

  function changeTab(delta: 1 | -1): void {
    const item = items[selectedIndex]
    if (!item || item.kind !== 'cluster' || expandedKey !== itemKey(item)) {
      setActiveTabIndex(0)
      return
    }
    const tabCount = (item.overview_html?.trim() ? 1 : 0) + item.articles.length
    if (tabCount === 0) return
    setActiveTabIndex((index) => Math.min(Math.max(index + delta, 0), tabCount - 1))
  }

  function toggleRead(): void {
    if (!currentItem) return
    if (currentItem.kind === 'cluster') {
      void store.toggleClusterRead(currentItem.id, {
        item: currentItem,
        isRead: !currentItem.is_read,
      })
    } else {
      void store.toggleArticleRead(currentItem.id, !currentItem.is_read)
    }
  }

  function toggleSave(): void {
    if (!currentItem) return
    if (currentItem.kind === 'cluster') {
      const source = expandedSourceArticle(currentItem) ?? currentItem.articles[0]
      if (source) void store.toggleSave(source.id)
      return
    }
    void store.toggleSave(currentItem.id)
  }

  function toggleFeedback(value: 1 | -1): void {
    if (!currentItem) return
    const next = currentItem.feedback_value === value ? 0 : value
    if (currentItem.kind === 'cluster') {
      void store.setFeedback('cluster', currentItem.id, next)
    } else {
      void store.setFeedback('article', currentItem.id, next)
    }
  }

  function openOriginal(): void {
    if (!currentItem) return
    const source =
      currentItem.kind === 'cluster' ? expandedSourceArticle(currentItem) : undefined
    const url =
      currentItem.kind === 'cluster'
        ? (source?.url ?? currentItem.url ?? currentItem.articles[0]?.url)
        : (currentItem.url ?? currentItem.articles[0]?.url)
    if (url) {
      window.open(url, '_blank', 'noopener,noreferrer')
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
      return
    }
    if (expandedKey !== null) {
      setExpandedKey(null)
      return
    }
    if (document.activeElement instanceof HTMLElement) {
      document.activeElement.blur()
    }
  }

  useKeyboardNav({
    itemCount: items.length,
    selectedIndex,
    expandedKey,
    onMoveSelection: setSelectedIndex,
    onNavigate: navigate,
    onLeaveExpandedCluster: leaveExpandedCluster,
    onToggleExpand: () => toggleExpand(selectedIndex),
    onTabChange: changeTab,
    onToggleRead: toggleRead,
    onToggleSave: toggleSave,
    onToggleInto: () => toggleFeedback(1),
    onToggleNotInto: () => toggleFeedback(-1),
    onOpenOriginal: openOriginal,
    onToggleSort: store.toggleSort,
    onMarkAllRead: markAll,
    onJumpAllUnread: () => store.selectScope('all'),
    onJumpSaved: () => store.selectScope('saved'),
    onOpenQuickSwitcher: () => setQuickSwitcherOpen(true),
    onFocusSearch: () => searchRef.current?.focus(),
    onToggleShortcuts: () => setShortcutsOpen((open) => !open),
    onEscape: handleEscape,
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

  return (
    <div className="flex min-h-screen bg-white text-zinc-900">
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
        onAddFeed={() => setFeedManagerOpen(true)}
      />

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-20 hidden items-center gap-3 border-b border-zinc-200 bg-white/95 px-5 py-2.5 backdrop-blur md:flex">
          <h1 className="min-w-0 truncate text-base font-semibold tracking-tight text-zinc-900">
            {title}
          </h1>
          <div
            role="group"
            aria-label="Sort order"
            className="flex shrink-0 items-center rounded-md border border-zinc-200 bg-white p-0.5"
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
            className="flex shrink-0 items-center rounded-md border border-zinc-200 bg-white p-0.5"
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
            <input
              ref={searchRef}
              type="search"
              aria-label="Search"
              placeholder="Search…"
              value={query}
              onChange={(event) => store.setQuery(event.target.value)}
              className="w-44 rounded-md border border-zinc-200 bg-white px-3 py-1.5 text-sm text-zinc-900 placeholder:text-zinc-400 focus:border-cobalt focus:outline-none"
            />
            <button
              type="button"
              onClick={markAll}
              className="shrink-0 rounded-md px-2.5 py-1.5 text-sm font-medium text-zinc-600 transition-colors hover:bg-zinc-100 hover:text-zinc-900"
            >
              Mark all read
            </button>
            <button
              type="button"
              aria-label="Keyboard shortcuts"
              onClick={() => setShortcutsOpen((open) => !open)}
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-zinc-200 text-sm font-medium text-zinc-600 transition-colors hover:bg-zinc-100 hover:text-zinc-900"
            >
              ?
            </button>
            {auth?.auth_enabled ? (
              <button
                type="button"
                aria-label="Sign out"
                onClick={() => void store.logout()}
                className="shrink-0 rounded-md px-2.5 py-1.5 text-sm font-medium text-zinc-500 transition-colors hover:bg-zinc-100 hover:text-zinc-900"
              >
                Sign out
              </button>
            ) : null}
          </div>
        </header>

        <header className="sticky top-0 z-20 border-b border-zinc-200 bg-white/95 backdrop-blur md:hidden">
          <div className="flex items-center gap-2 px-4 py-2">
            <button
              type="button"
              aria-label="Open sidebar"
              onClick={() => setMobileOpen(true)}
              className="flex h-8 w-8 items-center justify-center rounded-md text-lg leading-none text-zinc-500 transition-colors hover:bg-zinc-100 hover:text-zinc-900"
            >
              ☰
            </button>
            <h1 className="min-w-0 flex-1 truncate text-base font-semibold tracking-tight text-zinc-900">
              {title}
            </h1>
            <div
              role="group"
              aria-label="Sort order"
              className="flex shrink-0 items-center rounded-md border border-zinc-200 bg-white p-0.5"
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
        <div className="border-b border-zinc-100 bg-white md:hidden">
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
            selectedIndex={selectedIndex}
            expandedKey={expandedKey}
            activeTabIndex={activeTabIndex}
            articlesById={store.articles}
            loading={store.loading}
            swipe={swipe}
            onSelect={setSelectedIndex}
            onToggleExpand={toggleExpand}
            onTabChange={setActiveTabIndex}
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
            <div className="border-t border-zinc-100 px-6 py-4">
              <button
                type="button"
                onClick={() => void store.loadMore()}
                disabled={store.loadingMore}
                className="rounded-md border border-zinc-200 px-3 py-1.5 text-sm font-medium text-zinc-700 transition-colors hover:bg-zinc-50 disabled:cursor-not-allowed disabled:opacity-50"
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
        onClose={() => setFeedManagerOpen(false)}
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
        onDeleteFeed={async (id) => {
          await apiClient.deleteFeed(id)
          await store.refreshSidebar()
        }}
        onImportOPML={async (file) => {
          await apiClient.importOPML(file)
          await store.refreshSidebar()
        }}
      />

      {store.toast ? (
        <div
          role="status"
          className="fixed bottom-4 left-1/2 z-50 flex -translate-x-1/2 items-center gap-3 rounded-md bg-zinc-900 px-4 py-2 text-sm text-white shadow-lg"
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
