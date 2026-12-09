import {
  forwardRef,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type DragEvent,
  type FormEvent,
} from 'react'
import type { FeedPatch } from '../api/client'
import type { Category, DiscoveredFeed, SidebarFeed } from '../api/types'

export interface FeedManagerActions {
  onDiscover: (url: string) => Promise<DiscoveredFeed[]>
  onCreateFeed: (input: {
    url: string
    title?: string
    category_id?: number | null
  }) => Promise<void>
  onUpdateFeed: (id: number, patch: FeedPatch) => Promise<void>
  onDeleteFeed: (id: number) => Promise<void>
  onImportOPML: (file: File) => Promise<void>
}

export interface FeedsSettingsPaneHandle {
  handleEscape: () => boolean
  openAddFeed: () => void
}

export interface FeedsSettingsPaneProps extends FeedManagerActions {
  feeds: SidebarFeed[]
  categories: Category[]
  initialEditFeedId?: number | null
  initialAddFeedOpen?: boolean
  exportOPMLUrl?: string
  isOffline?: boolean
  onRequestClose?: () => void
}

interface EditDraft {
  title: string
  url: string
  categoryValue: string
  newCategoryName: string
}

interface CategoryBucket {
  key: string
  name: string
  categoryId: number | null
  isUncategorized: boolean
  feeds: SidebarFeed[]
}

type RailView = 'all' | 'issues' | 'paused' | string

const NEW_CATEGORY_OPTION = '__new__'
const UNCATEGORIZED_KEY = '__uncategorized__'
const CURRENT_NAMED_OPTION = '__current_named__'
const DRAG_MIME = 'application/x-edition-feed-id'

function describeError(error: unknown): string {
  if (error instanceof Error && error.message) return error.message
  return 'Something went wrong. Please try again.'
}

function hostLabel(rawURL: string): string {
  try {
    return new URL(rawURL).hostname.replace(/^www\./, '')
  } catch {
    return ''
  }
}

function feedCategoryIdentity(
  feed: SidebarFeed,
  categoriesById: Map<number, Category>,
  categoriesByLowerName: Map<string, Category>,
): { key: string; name: string; categoryId: number | null; isUncategorized: boolean } {
  if (feed.category_id != null) {
    const known = categoriesById.get(feed.category_id)
    const name = known?.name ?? feed.category_name ?? 'Uncategorized'
    return {
      key: `id:${feed.category_id}`,
      name,
      categoryId: feed.category_id,
      isUncategorized: false,
    }
  }
  const trimmedName = feed.category_name?.trim() ?? ''
  if (trimmedName) {
    const matched = categoriesByLowerName.get(trimmedName.toLowerCase())
    if (matched) {
      return {
        key: `id:${matched.id}`,
        name: matched.name,
        categoryId: matched.id,
        isUncategorized: false,
      }
    }
    return {
      key: `name:${trimmedName.toLowerCase()}`,
      name: trimmedName,
      categoryId: null,
      isUncategorized: false,
    }
  }
  return {
    key: UNCATEGORIZED_KEY,
    name: 'Uncategorized',
    categoryId: null,
    isUncategorized: true,
  }
}

function initialCategoryValue(feed: SidebarFeed, categories: Category[]): string {
  if (feed.category_id != null) {
    return String(feed.category_id)
  }
  if (feed.category_name) {
    const matched = categories.find(
      (category) => category.name.toLowerCase() === feed.category_name?.toLowerCase(),
    )
    return matched ? String(matched.id) : CURRENT_NAMED_OPTION
  }
  return ''
}

function draftForFeed(feed: SidebarFeed, categories: Category[]): EditDraft {
  return {
    title: feed.title,
    url: feed.url,
    categoryValue: initialCategoryValue(feed, categories),
    newCategoryName: '',
  }
}

const fieldInputClass =
  'mt-1 min-h-[44px] w-full rounded-md border border-border bg-canvas px-3 py-1.5 text-sm font-normal text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none sm:min-h-[36px]'

const rowActionButton =
  'inline-flex min-h-[44px] items-center rounded-md px-2.5 py-1 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-[32px] sm:px-2'

const quietButton =
  'inline-flex min-h-[44px] items-center justify-center rounded-lg border border-border bg-canvas px-3 py-1.5 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-[36px]'

const primaryButton =
  'inline-flex min-h-[44px] items-center justify-center rounded-lg bg-cobalt-fill px-3.5 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[36px]'

export const FeedsSettingsPane = forwardRef<
  FeedsSettingsPaneHandle,
  FeedsSettingsPaneProps
>(function FeedsSettingsPane(
  {
    feeds,
    categories,
    initialEditFeedId = null,
    initialAddFeedOpen = false,
    exportOPMLUrl,
    isOffline = false,
    onRequestClose,
    onDiscover,
    onCreateFeed,
    onUpdateFeed,
    onDeleteFeed,
    onImportOPML,
  },
  ref,
) {
  const managedFeeds = useMemo(
    () => feeds.filter((feed) => feed.kind !== 'social' && feed.kind !== 'manual'),
    [feeds],
  )

  const visibleCategories = useMemo(() => {
    const rssCategoryIds = new Set<number>()
    for (const feed of managedFeeds) {
      if (feed.category_id != null) {
        rssCategoryIds.add(feed.category_id)
      }
    }
    return categories.filter(
      (cat) =>
        cat.name.toLowerCase() !== 'social links' || rssCategoryIds.has(cat.id),
    )
  }, [categories, managedFeeds])

  const [activeView, setActiveView] = useState<RailView>('all')
  const [filterText, setFilterText] = useState('')
  const [collapsedGroups, setCollapsedGroups] = useState<ReadonlySet<string>>(
    () => new Set(),
  )

  const [addOpen, setAddOpen] = useState(initialAddFeedOpen)
  const [url, setUrl] = useState('')
  const [addCategoryId, setAddCategoryId] = useState('')
  const [candidates, setCandidates] = useState<DiscoveredFeed[]>([])
  const [discovering, setDiscovering] = useState(false)
  const [subscribed, setSubscribed] = useState(false)

  const [editingFeedId, setEditingFeedId] = useState<number | null>(() => {
    if (initialEditFeedId == null) return null
    return managedFeeds.some((feed) => feed.id === initialEditFeedId)
      ? initialEditFeedId
      : null
  })
  const [draft, setDraft] = useState<EditDraft | null>(() => {
    if (initialEditFeedId == null) return null
    const target = managedFeeds.find((feed) => feed.id === initialEditFeedId)
    return target ? draftForFeed(target, visibleCategories) : null
  })
  const [saving, setSaving] = useState(false)
  const [confirmingDelete, setConfirmingDelete] = useState<number | null>(null)
  const [deletingFeedId, setDeletingFeedId] = useState<number | null>(null)

  const [draggingFeedId, setDraggingFeedId] = useState<number | null>(null)
  const [dropTargetKey, setDropTargetKey] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  const listRef = useRef<HTMLDivElement>(null)
  const addInputRef = useRef<HTMLInputElement>(null)

  const nestedStateRef = useRef({
    deletingFeedId,
    confirmingDelete,
    editingFeedId,
    addOpen,
  })
  nestedStateRef.current = {
    deletingFeedId,
    confirmingDelete,
    editingFeedId,
    addOpen,
  }

  const sortedCategories = useMemo(
    () => [...visibleCategories].sort((a, b) => a.name.localeCompare(b.name)),
    [visibleCategories],
  )

  const categoriesById = useMemo(
    () => new Map(visibleCategories.map((category) => [category.id, category])),
    [visibleCategories],
  )

  const categoriesByLowerName = useMemo(
    () =>
      new Map(
        visibleCategories.map((category) => [category.name.toLowerCase(), category]),
      ),
    [visibleCategories],
  )

  const allBuckets = useMemo<CategoryBucket[]>(() => {
    const map = new Map<string, CategoryBucket>()
    for (const category of sortedCategories) {
      map.set(`id:${category.id}`, {
        key: `id:${category.id}`,
        name: category.name,
        categoryId: category.id,
        isUncategorized: false,
        feeds: [],
      })
    }
    for (const feed of managedFeeds) {
      const id = feedCategoryIdentity(feed, categoriesById, categoriesByLowerName)
      let bucket = map.get(id.key)
      if (!bucket) {
        bucket = {
          key: id.key,
          name: id.name,
          categoryId: id.categoryId,
          isUncategorized: id.isUncategorized,
          feeds: [],
        }
        map.set(id.key, bucket)
      }
      bucket.feeds.push(feed)
    }

    const buckets = Array.from(map.values()).filter(
      (bucket) => bucket.feeds.length > 0 || !bucket.isUncategorized,
    )
    for (const bucket of buckets) {
      bucket.feeds.sort((a, b) => a.title.localeCompare(b.title))
    }
    buckets.sort((a, b) => {
      const aUncat = a.isUncategorized || a.name.toLowerCase() === 'uncategorized'
      const bUncat = b.isUncategorized || b.name.toLowerCase() === 'uncategorized'
      if (aUncat !== bUncat) {
        return aUncat ? 1 : -1
      }
      return a.name.localeCompare(b.name)
    })
    return buckets
  }, [managedFeeds, sortedCategories, categoriesById, categoriesByLowerName])

  const issueCount = useMemo(
    () => managedFeeds.filter((feed) => feed.error_count > 0).length,
    [managedFeeds],
  )

  const pausedCount = useMemo(
    () => managedFeeds.filter((feed) => feed.paused).length,
    [managedFeeds],
  )

  const activeBucket = useMemo(
    () => allBuckets.find((bucket) => bucket.key === activeView) ?? null,
    [allBuckets, activeView],
  )

  function handleEscape(): boolean {
    const cur = nestedStateRef.current
    if (cur.deletingFeedId !== null) return true
    if (cur.confirmingDelete !== null) {
      setConfirmingDelete(null)
      return true
    }
    if (cur.editingFeedId !== null) {
      setEditingFeedId(null)
      setDraft(null)
      return true
    }
    if (cur.addOpen) {
      setAddOpen(false)
      return true
    }
    return false
  }

  function openAddFeed() {
    setError(null)
    setSubscribed(false)
    setAddCategoryId(
      activeBucket?.categoryId != null ? String(activeBucket.categoryId) : '',
    )
    setAddOpen(true)
  }

  useImperativeHandle(ref, () => ({
    handleEscape,
    openAddFeed,
  }))

  useEffect(() => {
    if (initialEditFeedId == null) return
    const target = managedFeeds.find((feed) => feed.id === initialEditFeedId)
    if (target) {
      setEditingFeedId(target.id)
      setDraft(draftForFeed(target, visibleCategories))
    }
    // Sync only when requested initialEditFeedId changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialEditFeedId])

  useEffect(() => {
    if (initialAddFeedOpen) {
      openAddFeed()
    }
    // Sync only when requested initialAddFeedOpen changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialAddFeedOpen])

  useEffect(() => {
    if (initialEditFeedId == null) return
    const node = listRef.current?.querySelector<HTMLElement>(
      `[data-testid="manage-feed-${initialEditFeedId}"]`,
    )
    if (node && typeof node.scrollIntoView === 'function') {
      node.scrollIntoView({ block: 'start' })
    }
  }, [initialEditFeedId])

  useEffect(() => {
    if (addOpen) {
      addInputRef.current?.focus()
    }
  }, [addOpen])

  useEffect(() => {
    if (activeView === 'issues' && issueCount === 0) {
      setActiveView('all')
    } else if (activeView === 'paused' && pausedCount === 0) {
      setActiveView('all')
    } else if (
      activeView !== 'all' &&
      activeView !== 'issues' &&
      activeView !== 'paused' &&
      !allBuckets.some((bucket) => bucket.key === activeView)
    ) {
      setActiveView('all')
    }
  }, [activeView, issueCount, pausedCount, allBuckets])

  const onRequestCloseRef = useRef(onRequestClose)
  onRequestCloseRef.current = onRequestClose

  useEffect(() => {
    if (!onRequestClose) return
    const handleKeyDown = (event: KeyboardEvent): void => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      event.stopPropagation()
      if (handleEscape()) return
      onRequestCloseRef.current?.()
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [onRequestClose])

  const visibleGroups = useMemo<CategoryBucket[]>(() => {
    const query = filterText.trim().toLowerCase()
    const matchesFeed = (feed: SidebarFeed, bucketName: string): boolean => {
      if (activeView === 'issues' && feed.error_count <= 0) return false
      if (activeView === 'paused' && !feed.paused) return false
      if (!query) return true
      return (
        feed.title.toLowerCase().includes(query) ||
        feed.url.toLowerCase().includes(query) ||
        bucketName.toLowerCase().includes(query)
      )
    }

    const groups: CategoryBucket[] = []
    for (const bucket of allBuckets) {
      if (
        activeView !== 'all' &&
        activeView !== 'issues' &&
        activeView !== 'paused' &&
        bucket.key !== activeView
      ) {
        continue
      }
      const matched = bucket.feeds.filter((feed) => matchesFeed(feed, bucket.name))
      if (matched.length > 0) {
        groups.push({ ...bucket, feeds: matched })
      }
    }
    return groups
  }, [allBuckets, activeView, filterText])

  const visibleFeedCount = useMemo(
    () => visibleGroups.reduce((sum, group) => sum + group.feeds.length, 0),
    [visibleGroups],
  )

  function toggleAddPanel() {
    setError(null)
    setSubscribed(false)
    setAddOpen((wasOpen) => {
      const next = !wasOpen
      if (next) {
        setAddCategoryId(
          activeBucket?.categoryId != null ? String(activeBucket.categoryId) : '',
        )
      }
      return next
    })
  }

  function startEditing(feed: SidebarFeed) {
    setError(null)
    setConfirmingDelete(null)
    setEditingFeedId(feed.id)
    setDraft(draftForFeed(feed, visibleCategories))
  }

  function stopEditing() {
    setEditingFeedId(null)
    setDraft(null)
  }

  function toggleGroupCollapsed(key: string) {
    setCollapsedGroups((prev) => {
      const next = new Set(prev)
      if (next.has(key)) {
        next.delete(key)
      } else {
        next.add(key)
      }
      return next
    })
  }

  async function handleDiscover(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const value = url.trim()
    if (!value || isOffline) return
    setDiscovering(true)
    setError(null)
    setSubscribed(false)
    try {
      const found = await onDiscover(value)
      setCandidates(found)
    } catch (discoverError) {
      setCandidates([])
      setError(describeError(discoverError))
    } finally {
      setDiscovering(false)
    }
  }

  async function handleSubscribe(candidate: DiscoveredFeed) {
    if (isOffline) return
    setError(null)
    try {
      const payload: { url: string; title?: string; category_id?: number | null } = {
        url: candidate.url,
        title: candidate.title,
      }
      if (addCategoryId) {
        payload.category_id = Number(addCategoryId)
      }
      await onCreateFeed(payload)
      setSubscribed(true)
      setCandidates([])
      setUrl('')
    } catch (subscribeError) {
      setError(describeError(subscribeError))
    }
  }

  async function handleImport(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    if (!file || isOffline) return
    setError(null)
    try {
      await onImportOPML(file)
    } catch (importError) {
      setError(describeError(importError))
    } finally {
      event.target.value = ''
    }
  }

  async function handleSaveEdit(feed: SidebarFeed, event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!draft || isOffline) return

    const nextTitle = draft.title.trim()
    const nextUrl = draft.url.trim()
    if (!nextTitle) {
      setError('Feed name cannot be empty.')
      return
    }
    if (!nextUrl) {
      setError('Feed URL cannot be empty.')
      return
    }

    const patch: FeedPatch = {}
    if (nextTitle !== feed.title) {
      patch.title = nextTitle
    }
    if (nextUrl !== feed.url) {
      patch.url = nextUrl
    }

    const originalCategoryValue = initialCategoryValue(feed, visibleCategories)
    if (draft.categoryValue === NEW_CATEGORY_OPTION) {
      const nextCategoryName = draft.newCategoryName.trim()
      if (!nextCategoryName) {
        setError('Enter a category name.')
        return
      }
      patch.category_name = nextCategoryName
    } else if (draft.categoryValue !== originalCategoryValue) {
      if (draft.categoryValue === '') {
        patch.clear_category = true
      } else if (draft.categoryValue !== CURRENT_NAMED_OPTION) {
        patch.category_id = Number(draft.categoryValue)
      }
    }

    if (Object.keys(patch).length === 0) {
      stopEditing()
      return
    }

    setSaving(true)
    setError(null)
    try {
      await onUpdateFeed(feed.id, patch)
      stopEditing()
    } catch (saveError) {
      setError(describeError(saveError))
    } finally {
      setSaving(false)
    }
  }

  async function handleTogglePause(feed: SidebarFeed) {
    if (isOffline) return
    setError(null)
    try {
      await onUpdateFeed(feed.id, { paused: !feed.paused })
    } catch (pauseError) {
      setError(describeError(pauseError))
    }
  }

  async function handleDelete(feed: SidebarFeed) {
    if (deletingFeedId !== null || isOffline) return
    setError(null)
    setDeletingFeedId(feed.id)
    try {
      await onDeleteFeed(feed.id)
      setConfirmingDelete(null)
      if (editingFeedId === feed.id) {
        stopEditing()
      }
    } catch (deleteError) {
      setError(describeError(deleteError))
    } finally {
      setDeletingFeedId(null)
    }
  }

  function handleFeedDragStart(feed: SidebarFeed, event: DragEvent<HTMLLIElement>) {
    setDraggingFeedId(feed.id)
    event.dataTransfer.setData(DRAG_MIME, String(feed.id))
    event.dataTransfer.setData('text/plain', String(feed.id))
    event.dataTransfer.effectAllowed = 'move'
  }

  function handleFeedDragEnd() {
    setDraggingFeedId(null)
    setDropTargetKey(null)
  }

  async function handleDropOnCategory(
    bucket: CategoryBucket,
    event: DragEvent<HTMLButtonElement>,
  ) {
    event.preventDefault()
    setDropTargetKey(null)
    const rawId =
      event.dataTransfer.getData(DRAG_MIME) ||
      event.dataTransfer.getData('text/plain') ||
      (draggingFeedId != null ? String(draggingFeedId) : '')
    setDraggingFeedId(null)
    if (isOffline) return
    const feedId = Number(rawId)
    if (!Number.isFinite(feedId) || feedId <= 0) return

    const feed = managedFeeds.find((item) => item.id === feedId)
    if (!feed) return

    const currentIdentity = feedCategoryIdentity(
      feed,
      categoriesById,
      categoriesByLowerName,
    )
    if (currentIdentity.key === bucket.key) return

    setError(null)
    try {
      if (bucket.isUncategorized) {
        await onUpdateFeed(feed.id, { clear_category: true })
      } else if (bucket.categoryId != null) {
        await onUpdateFeed(feed.id, { category_id: bucket.categoryId })
      } else {
        await onUpdateFeed(feed.id, { category_name: bucket.name })
      }
    } catch (dropError) {
      setError(describeError(dropError))
    }
  }

  const isSearching = filterText.trim() !== ''
  const showMultipleGroups = activeView === 'all' && visibleGroups.length > 1
  const allCollapsed =
    showMultipleGroups && visibleGroups.every((group) => collapsedGroups.has(group.key))

  const railItemClass = (selected: boolean, dropActive = false): string =>
    `flex min-h-[44px] shrink-0 items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-[13px] transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[34px] ${
      dropActive
        ? 'bg-cobalt-soft font-medium text-cobalt ring-1 ring-inset ring-cobalt/45'
        : selected
          ? 'bg-canvas font-medium text-ink shadow-[0_1px_2px_rgba(17,19,24,0.06)] dark:shadow-[0_1px_2px_rgba(0,0,0,0.45)] ring-1 ring-border/80'
          : 'text-prose hover:bg-surface-hover hover:text-ink'
    }`

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-x-hidden">
      {/* Two-pane workspace: category rail + grouped feed directory */}
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <aside className="flex shrink-0 flex-col border-b border-border bg-surface lg:w-48 lg:border-b-0 lg:border-r">
          <nav
            aria-label="Feed categories"
            className="no-scrollbar flex flex-1 flex-row items-center gap-1 overflow-x-auto px-3 py-2 lg:flex-col lg:items-stretch lg:gap-0.5 lg:overflow-y-auto lg:px-2.5 lg:py-3"
          >
            <button
              type="button"
              aria-current={activeView === 'all' ? 'page' : undefined}
              onClick={() => setActiveView('all')}
              className={railItemClass(activeView === 'all')}
            >
              <span className="truncate">All feeds</span>
              <span className="tabular-nums text-muted">{managedFeeds.length}</span>
            </button>

            {issueCount > 0 ? (
              <button
                type="button"
                aria-current={activeView === 'issues' ? 'page' : undefined}
                onClick={() => setActiveView('issues')}
                className={railItemClass(activeView === 'issues')}
              >
                <span className="flex items-center gap-2 truncate">
                  <span
                    aria-hidden="true"
                    className="h-1.5 w-1.5 shrink-0 rounded-full bg-crimson"
                  />
                  Issues
                </span>
                <span className="tabular-nums text-crimson">{issueCount}</span>
              </button>
            ) : null}

            {pausedCount > 0 ? (
              <button
                type="button"
                aria-current={activeView === 'paused' ? 'page' : undefined}
                onClick={() => setActiveView('paused')}
                className={railItemClass(activeView === 'paused')}
              >
                <span className="truncate">Paused</span>
                <span className="tabular-nums text-muted">{pausedCount}</span>
              </button>
            ) : null}

            <div
              aria-hidden="true"
              className="mx-1 h-4 w-px shrink-0 bg-border lg:mx-0 lg:my-2 lg:h-px lg:w-auto"
            />

            {allBuckets.map((bucket) => {
              const selected = activeView === bucket.key
              const dropActive = dropTargetKey === bucket.key
              return (
                <button
                  key={bucket.key}
                  type="button"
                  aria-current={selected ? 'page' : undefined}
                  onClick={() => setActiveView(bucket.key)}
                  onDragOver={(event) => {
                    event.preventDefault()
                    event.dataTransfer.dropEffect = 'move'
                    if (dropTargetKey !== bucket.key) {
                      setDropTargetKey(bucket.key)
                    }
                  }}
                  onDragLeave={(event) => {
                    if (
                      event.relatedTarget instanceof Node &&
                      event.currentTarget.contains(event.relatedTarget)
                    ) {
                      return
                    }
                    if (dropTargetKey === bucket.key) {
                      setDropTargetKey(null)
                    }
                  }}
                  onDrop={(event) => void handleDropOnCategory(bucket, event)}
                  className={railItemClass(selected, dropActive)}
                >
                  <span className="pointer-events-none truncate">{bucket.name}</span>
                  <span className="pointer-events-none tabular-nums text-muted">
                    {bucket.feeds.length}
                  </span>
                </button>
              )
            })}
          </nav>
        </aside>

        {/* Main feed directory pane */}
        <div className="flex min-h-0 min-w-0 flex-1 flex-col bg-canvas">
          {isOffline ? (
            <p
              role="status"
              className="shrink-0 border-b border-border-subtle bg-surface/60 px-4 py-2.5 text-[13px] text-muted sm:px-5"
            >
              Connect to the server to subscribe, edit, or import feeds.
            </p>
          ) : null}

          {error ? (
            <div
              role="alert"
              className="flex shrink-0 items-center justify-between gap-3 border-b border-crimson-border bg-crimson-soft px-4 py-2 text-[13px] font-medium text-crimson sm:px-5"
            >
              <span>{error}</span>
              <button
                type="button"
                aria-label="Dismiss error"
                onClick={() => setError(null)}
                className="flex min-h-[44px] min-w-[44px] items-center justify-center rounded text-crimson transition-colors duration-150 hover:bg-crimson-soft-hover sm:min-h-[28px] sm:min-w-[28px]"
              >
                &times;
              </button>
            </div>
          ) : null}

          {/* Search, directory status, and Add feed trigger */}
          <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-border px-4 py-2.5 sm:px-5">
            <div className="relative min-w-[180px] flex-1">
              <svg
                aria-hidden="true"
                viewBox="0 0 20 20"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.6"
                className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-subtle"
              >
                <circle cx="9" cy="9" r="5.75" />
                <path d="M13.5 13.5L17 17" strokeLinecap="round" />
              </svg>
              <input
                type="search"
                aria-label="Filter feeds"
                placeholder="Filter by name, domain, or category..."
                value={filterText}
                onChange={(event) => setFilterText(event.target.value)}
                className="min-h-[44px] w-full rounded-md border border-border bg-surface/70 py-1.5 pl-8 pr-3 text-sm text-ink placeholder:text-subtle transition-colors duration-150 focus:border-cobalt focus:bg-canvas focus:outline-none sm:min-h-[36px]"
              />
            </div>

            {draggingFeedId !== null ? (
              <span className="hidden shrink-0 text-[13px] font-medium text-cobalt lg:inline">
                Drop onto a category on the left
              </span>
            ) : (
              <div className="flex shrink-0 items-center gap-3 text-[13px] text-muted">
                {showMultipleGroups && !isSearching ? (
                  <button
                    type="button"
                    onClick={() =>
                      setCollapsedGroups(
                        allCollapsed
                          ? new Set()
                          : new Set(visibleGroups.map((group) => group.key)),
                      )
                    }
                    className="hidden min-h-[36px] items-center text-[13px] font-medium text-muted transition-colors duration-150 hover:text-ink sm:inline-flex"
                  >
                    {allCollapsed ? 'Expand all' : 'Collapse all'}
                  </button>
                ) : null}
                <span className="tabular-nums">
                  {isSearching || activeView !== 'all'
                    ? `${visibleFeedCount} of ${managedFeeds.length}`
                    : `${managedFeeds.length} ${managedFeeds.length === 1 ? 'feed' : 'feeds'}`}
                </span>
              </div>
            )}

            <button
              type="button"
              aria-expanded={addOpen}
              disabled={isOffline}
              onClick={toggleAddPanel}
              className={addOpen ? quietButton : primaryButton}
            >
              Add feed
            </button>
          </div>

          {/* Collapsible Add Feed panel */}
          {addOpen ? (
            <section
              aria-label="Add a feed"
              className="shrink-0 border-b border-border bg-surface px-4 py-3.5 sm:px-5"
            >
              <form
                onSubmit={handleDiscover}
                className="flex flex-wrap items-center gap-2"
              >
                <input
                  ref={addInputRef}
                  type="text"
                  aria-label="Feed or site URL"
                  placeholder="Enter a site or feed URL (https://example.com)"
                  value={url}
                  disabled={isOffline}
                  onChange={(event) => setUrl(event.target.value)}
                  className="min-h-[44px] min-w-[200px] flex-1 rounded-md border border-border bg-canvas px-3 py-1.5 text-sm text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none sm:min-h-[36px]"
                />
                {sortedCategories.length > 0 ? (
                  <select
                    aria-label="Category for new feed"
                    value={addCategoryId}
                    disabled={isOffline}
                    onChange={(event) => setAddCategoryId(event.target.value)}
                    className="min-h-[44px] rounded-md border border-border bg-canvas px-2.5 py-1.5 text-[13px] text-prose focus:border-cobalt focus:outline-none sm:min-h-[36px]"
                  >
                    <option value="">Uncategorized</option>
                    {sortedCategories.map((category) => (
                      <option key={category.id} value={String(category.id)}>
                        {category.name}
                      </option>
                    ))}
                  </select>
                ) : null}
                <button
                  type="submit"
                  disabled={discovering || isOffline}
                  className={primaryButton}
                >
                  {discovering ? 'Finding feeds...' : 'Find feeds'}
                </button>
              </form>

              {subscribed ? (
                <p
                  role="status"
                  className="mt-2 text-[13px] font-medium text-emerald"
                >
                  Subscribed!
                </p>
              ) : null}

              {candidates.length > 0 ? (
                <ul className="mt-2.5 divide-y divide-border border-t border-border">
                  {candidates.map((candidate) => (
                    <li key={candidate.url}>
                      <button
                        type="button"
                        aria-label={`Subscribe to ${candidate.title || candidate.url}`}
                        disabled={isOffline}
                        onClick={() => void handleSubscribe(candidate)}
                        className="flex min-h-[44px] w-full items-center justify-between gap-3 py-2 text-left text-sm text-prose transition-colors duration-150 hover:text-cobalt sm:min-h-[36px]"
                      >
                        <span className="min-w-0 truncate font-medium">
                          Subscribe to {candidate.title || candidate.url}
                        </span>
                        <span className="shrink-0 truncate text-[13px] text-muted">
                          {candidate.url}
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              ) : null}
            </section>
          ) : null}

          {/* Category-grouped scrollable directory */}
          <div ref={listRef} className="min-h-0 flex-1 overflow-y-auto">
            {managedFeeds.length === 0 ? (
              <div className="px-5 py-12 text-center">
                <p className="text-sm font-medium text-ink">No feeds yet</p>
                <p className="mt-1 text-[13px] text-muted">
                  Add a feed URL above or import an OPML file to start reading.
                </p>
              </div>
            ) : visibleGroups.length === 0 ? (
              <div className="px-5 py-12 text-center">
                <p className="text-sm font-medium text-ink">
                  No matching feeds
                </p>
                <p className="mt-1 text-[13px] text-muted">
                  Try a different filter or choose another category.
                </p>
              </div>
            ) : (
              <div>
                {visibleGroups.map((group) => {
                  const collapsed =
                    !isSearching &&
                    activeView === 'all' &&
                    collapsedGroups.has(group.key)

                  return (
                    <section
                      key={group.key}
                      data-testid={`feed-category-group-${group.key}`}
                      data-category-name={group.name}
                    >
                      <div className="sticky top-0 z-10 border-b border-border bg-canvas/95 px-4 py-1.5 backdrop-blur-sm sm:px-5 sm:py-2">
                        <button
                          type="button"
                          aria-expanded={!collapsed}
                          onClick={() => toggleGroupCollapsed(group.key)}
                          className="flex min-h-[44px] w-full items-center gap-2 text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt sm:min-h-[28px]"
                        >
                          <span
                            aria-hidden="true"
                            className="w-3 text-[13px] text-subtle"
                          >
                            {collapsed ? '▸' : '▾'}
                          </span>
                          <h3 className="text-sm font-semibold tracking-tight text-ink">
                            {group.name}
                          </h3>
                          <span className="text-[13px] tabular-nums text-muted">
                            {group.feeds.length}
                          </span>
                        </button>
                      </div>

                      {collapsed ? null : (
                        <ul className="divide-y divide-border-subtle">
                          {group.feeds.map((feed) => {
                            const editing =
                              editingFeedId === feed.id && draft !== null
                            const confirming = confirmingDelete === feed.id
                            const host = hostLabel(feed.url)

                            return (
                              <li
                                key={feed.id}
                                data-testid={`manage-feed-${feed.id}`}
                                draggable={!editing && !confirming}
                                onDragStart={(event) =>
                                  handleFeedDragStart(feed, event)
                                }
                                onDragEnd={handleFeedDragEnd}
                                className={
                                  draggingFeedId === feed.id ? 'opacity-50' : ''
                                }
                              >
                                {editing ? (
                                  <form
                                    onSubmit={(event) =>
                                      void handleSaveEdit(feed, event)
                                    }
                                    className="border-l-2 border-l-cobalt bg-surface px-4 py-4 sm:px-5"
                                  >
                                    {feed.error_count > 0 ? (
                                      <p className="mb-3 text-[13px] text-crimson">
                                        Last fetch error:{' '}
                                        {feed.last_error || 'Unable to fetch feed'}
                                      </p>
                                    ) : null}

                                    <div className="grid gap-3 sm:grid-cols-2">
                                      <label className="block text-[13px] font-medium text-prose">
                                        Feed name
                                        <input
                                          type="text"
                                          aria-label="Feed name"
                                          value={draft.title}
                                          disabled={isOffline}
                                          onChange={(event) =>
                                            setDraft((prev) =>
                                              prev
                                                ? { ...prev, title: event.target.value }
                                                : prev,
                                            )
                                          }
                                          className={fieldInputClass}
                                        />
                                      </label>

                                      <label className="block text-[13px] font-medium text-prose">
                                        Category
                                        <select
                                          aria-label="Category"
                                          value={draft.categoryValue}
                                          disabled={isOffline}
                                          onChange={(event) =>
                                            setDraft((prev) =>
                                              prev
                                                ? {
                                                    ...prev,
                                                    categoryValue: event.target.value,
                                                  }
                                                : prev,
                                            )
                                          }
                                          className={fieldInputClass}
                                        >
                                          <option value="">Uncategorized</option>
                                          {draft.categoryValue ===
                                            CURRENT_NAMED_OPTION &&
                                          feed.category_name ? (
                                            <option value={CURRENT_NAMED_OPTION}>
                                              {feed.category_name}
                                            </option>
                                          ) : null}
                                          {sortedCategories.map((category) => (
                                            <option
                                              key={category.id}
                                              value={String(category.id)}
                                            >
                                              {category.name}
                                            </option>
                                          ))}
                                          <option value={NEW_CATEGORY_OPTION}>
                                            + New category...
                                          </option>
                                        </select>
                                      </label>
                                    </div>

                                    {draft.categoryValue === NEW_CATEGORY_OPTION ? (
                                      <label className="mt-3 block text-[13px] font-medium text-prose">
                                        New category name
                                        <input
                                          type="text"
                                          aria-label="New category name"
                                          placeholder="e.g. Newsletters"
                                          value={draft.newCategoryName}
                                          disabled={isOffline}
                                          onChange={(event) =>
                                            setDraft((prev) =>
                                              prev
                                                ? {
                                                    ...prev,
                                                    newCategoryName:
                                                      event.target.value,
                                                  }
                                                : prev,
                                            )
                                          }
                                          className={fieldInputClass}
                                        />
                                      </label>
                                    ) : null}

                                    <label className="mt-3 block text-[13px] font-medium text-prose">
                                      Feed URL
                                      <input
                                        type="url"
                                        aria-label="Feed URL"
                                        value={draft.url}
                                        disabled={isOffline}
                                        onChange={(event) =>
                                          setDraft((prev) =>
                                            prev
                                              ? { ...prev, url: event.target.value }
                                              : prev,
                                          )
                                        }
                                        className={fieldInputClass}
                                      />
                                    </label>

                                    <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
                                      <div className="flex items-center gap-2">
                                        <button
                                          type="submit"
                                          disabled={saving || isOffline}
                                          className={primaryButton}
                                        >
                                          {saving ? 'Saving...' : 'Save'}
                                        </button>
                                        <button
                                          type="button"
                                          onClick={stopEditing}
                                          className={quietButton}
                                        >
                                          Cancel
                                        </button>
                                      </div>

                                      <div className="flex flex-wrap items-center gap-1">
                                        <button
                                          type="button"
                                          aria-label={`${feed.paused ? 'Resume' : 'Pause'} ${feed.title}`}
                                          disabled={isOffline}
                                          onClick={() => void handleTogglePause(feed)}
                                          className={rowActionButton}
                                        >
                                          {feed.paused ? 'Resume' : 'Pause'}
                                        </button>
                                        {confirming ? (
                                          <>
                                            <button
                                              type="button"
                                              aria-label={`Confirm unsubscribe ${feed.title}`}
                                              onClick={() => void handleDelete(feed)}
                                              disabled={deletingFeedId === feed.id || isOffline}
                                              className="inline-flex min-h-[44px] items-center rounded-md bg-crimson-fill px-3 py-1 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-crimson-fill-hover disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[32px] sm:px-2.5"
                                            >
                                              {deletingFeedId === feed.id ? 'Removing...' : 'Confirm'}
                                            </button>
                                            <button
                                              type="button"
                                              aria-label={`Cancel unsubscribe ${feed.title}`}
                                              disabled={deletingFeedId === feed.id}
                                              onClick={() =>
                                                setConfirmingDelete(null)
                                              }
                                              className={rowActionButton}
                                            >
                                              Cancel
                                            </button>
                                          </>
                                        ) : (
                                          <button
                                            type="button"
                                            aria-label={`Unsubscribe ${feed.title}`}
                                            disabled={deletingFeedId !== null || isOffline}
                                            onClick={() =>
                                              setConfirmingDelete(feed.id)
                                            }
                                            className="inline-flex min-h-[44px] items-center rounded px-2.5 py-1 text-[13px] font-medium text-crimson transition-colors duration-150 hover:bg-crimson-soft disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-[32px] sm:px-2"
                                          >
                                            Unsubscribe
                                          </button>
                                        )}
                                      </div>
                                    </div>
                                  </form>
                                ) : (
                                  <div className="group relative flex min-h-[44px] items-center gap-3 px-4 py-2 transition-colors duration-150 hover:bg-surface-hover sm:min-h-[42px] sm:px-5">
                                    <button
                                      type="button"
                                      onClick={() => startEditing(feed)}
                                      className="flex min-h-[44px] min-w-0 flex-1 items-center gap-2.5 text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt sm:min-h-[34px]"
                                    >
                                      {feed.error_count > 0 ? (
                                        <span
                                          role="img"
                                          title={feed.last_error || 'Feed error'}
                                          aria-label={`Error: ${feed.last_error || 'feed error'}`}
                                          className="h-2 w-2 shrink-0 rounded-full bg-crimson"
                                        />
                                      ) : feed.paused ? (
                                        <span
                                          aria-hidden="true"
                                          className="h-2 w-2 shrink-0 rounded-full border border-subtle"
                                        />
                                      ) : null}

                                      <span className="min-w-0 flex-1">
                                        <span className="flex items-baseline gap-2.5">
                                          <span
                                            className={`truncate text-sm font-medium ${
                                              feed.paused
                                                ? 'text-muted'
                                                : 'text-ink'
                                            }`}
                                          >
                                            {feed.title}
                                          </span>
                                          {host ? (
                                            <span className="hidden shrink-0 truncate text-[13px] text-muted sm:inline">
                                              {host}
                                            </span>
                                          ) : null}
                                          {feed.paused ? (
                                            <span className="shrink-0 text-[13px] italic text-muted">
                                              Paused
                                            </span>
                                          ) : null}
                                        </span>
                                        {activeView === 'issues' &&
                                        feed.last_error ? (
                                          <span className="mt-0.5 block truncate text-[13px] text-crimson">
                                            {feed.last_error}
                                          </span>
                                        ) : null}
                                      </span>
                                    </button>

                                    {feed.unread_count > 0 && !confirming ? (
                                      <span className="shrink-0 text-[13px] tabular-nums text-muted transition-opacity duration-150 md:group-hover:opacity-0 md:group-focus-within:opacity-0">
                                        {feed.unread_count}
                                      </span>
                                    ) : null}

                                    <div
                                      className={`flex shrink-0 items-center gap-0.5 transition-opacity duration-150 ${
                                        confirming
                                          ? 'opacity-100'
                                          : 'opacity-100 md:pointer-events-none md:absolute md:right-4 md:top-1/2 md:-translate-y-1/2 md:bg-surface-hover md:pl-3 md:opacity-0 md:group-hover:pointer-events-auto md:group-hover:opacity-100 md:group-focus-within:pointer-events-auto md:group-focus-within:opacity-100'
                                      }`}
                                    >
                                      <button
                                        type="button"
                                        aria-label={`Edit ${feed.title}`}
                                        onClick={() => startEditing(feed)}
                                        className={rowActionButton}
                                      >
                                        Edit
                                      </button>
                                      <button
                                        type="button"
                                        aria-label={`${feed.paused ? 'Resume' : 'Pause'} ${feed.title}`}
                                        disabled={isOffline}
                                        onClick={() => void handleTogglePause(feed)}
                                        className={`${rowActionButton} hidden md:inline-flex`}
                                      >
                                        {feed.paused ? 'Resume' : 'Pause'}
                                      </button>
                                      {confirming ? (
                                        <>
                                          <button
                                            type="button"
                                            aria-label={`Confirm unsubscribe ${feed.title}`}
                                            onClick={() => void handleDelete(feed)}
                                            disabled={deletingFeedId === feed.id || isOffline}
                                            className="inline-flex min-h-[44px] items-center rounded-md bg-crimson-fill px-3 py-1 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-crimson-fill-hover disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[32px] sm:px-2.5"
                                          >
                                            {deletingFeedId === feed.id ? 'Removing...' : 'Confirm'}
                                          </button>
                                          <button
                                            type="button"
                                            aria-label={`Cancel unsubscribe ${feed.title}`}
                                            disabled={deletingFeedId === feed.id}
                                            onClick={() =>
                                              setConfirmingDelete(null)
                                            }
                                            className={rowActionButton}
                                          >
                                            Cancel
                                          </button>
                                        </>
                                      ) : (
                                        <button
                                          type="button"
                                          aria-label={`Unsubscribe ${feed.title}`}
                                          disabled={deletingFeedId !== null || isOffline}
                                          onClick={() =>
                                            setConfirmingDelete(feed.id)
                                          }
                                          className="hidden min-h-[32px] items-center rounded px-2 py-1 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-crimson-soft hover:text-crimson disabled:cursor-not-allowed disabled:opacity-50 md:inline-flex"
                                        >
                                          Unsubscribe
                                        </button>
                                      )}
                                    </div>
                                  </div>
                                )}
                              </li>
                            )
                          })}
                        </ul>
                      )}
                    </section>
                  )
                })}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Shared OPML import/export footer */}
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-4 border-t border-border bg-surface px-4 py-2 sm:px-5 sm:py-2.5">
        <div className="flex items-center gap-4">
          <label
            className={`inline-flex min-h-[44px] items-center text-[13px] font-medium text-prose transition-colors duration-150 sm:min-h-[32px] ${
              isOffline
                ? 'cursor-not-allowed opacity-50'
                : 'cursor-pointer hover:text-ink focus-within:underline'
            }`}
          >
            Import OPML
            <input
              type="file"
              aria-label="OPML file"
              accept=".opml,.xml,text/xml,application/xml"
              disabled={isOffline}
              onChange={handleImport}
              className="sr-only"
            />
          </label>
          <a
            href={exportOPMLUrl ?? '/api/feeds/opml'}
            download
            className="inline-flex min-h-[44px] items-center text-[13px] font-medium text-prose transition-colors duration-150 hover:text-ink sm:min-h-[32px]"
          >
            Export OPML
          </a>
        </div>
        <p className="hidden text-[13px] text-muted lg:block">
          Click a feed to edit or drag it onto a category on the left.
        </p>
      </div>
    </div>
  )
})
