import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type DragEvent,
  type FormEvent,
} from 'react'
import type { FeedPatch } from '../api/client'
import type { Category, ConnectBlueskyInput, ConnectJSONFeedInput, DiscoveredFeed, SidebarFeed, SocialAccount, SocialSource, SocialSourcesResponse, SocialVoiceScope, UpdateSocialSourceInput } from '../api/types'
import { formatAge } from '../lib/format'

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

export interface FeedManagerModalProps extends FeedManagerActions {
  open: boolean
  feeds: SidebarFeed[]
  categories: Category[]
  initialEditFeedId?: number | null
  onClose: () => void
  exportOPMLUrl?: string
  initialTab?: 'feeds' | 'social'
  onLoadSocialSources?: () => Promise<SocialSourcesResponse>
  onConnectBluesky?: (input: ConnectBlueskyInput) => Promise<SocialSource>
  onConnectJSONFeed?: (input: ConnectJSONFeedInput) => Promise<SocialSource>
  onUpdateSocialSource?: (id: number, patch: UpdateSocialSourceInput) => Promise<SocialSource>
  onDisconnectSocialSource?: (id: number) => Promise<void>
  onSyncSocialSource?: (id: number) => Promise<void>
  onSetSocialAccountMuted?: (id: number, muted: boolean) => Promise<SocialAccount>
}

const fieldInputClass = 'mt-1 min-h-[44px] w-full rounded-md border border-border bg-canvas px-3 py-1.5 text-sm font-normal text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none sm:min-h-[36px]'
const INITIAL_CONNECT_FORM = { handle: '', password: '', voice_scope: 'follows_and_network' as SocialVoiceScope, include_reposts: true, include_replies: false }
const INITIAL_JSONFEED_FORM = { feed_url: '', label: '', treat_as_followed: true, include_reposts: true, include_replies: false }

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

function syncedLabel(timestamp?: string): string {
  if (!timestamp) return 'not yet'
  const age = formatAge(timestamp)
  return age === 'now' ? 'just now' : `${age} ago`
}

type VoiceConfigPatch = Partial<{ voice_scope: SocialVoiceScope; include_reposts: boolean; include_replies: boolean }>
function VoiceToggles({ value, disabled = false, onChange }: {
  value: { include_reposts: boolean; include_replies: boolean }; disabled?: boolean; onChange: (patch: VoiceConfigPatch) => void
}) {
  return (
    <>
      <label className="flex min-h-[44px] items-center gap-2 text-[13px] text-prose sm:min-h-[32px]"><input type="checkbox" checked={value.include_reposts} disabled={disabled} onChange={(e) => onChange({ include_reposts: e.target.checked })} />Include reposts</label>
      <label className="flex min-h-[44px] items-center gap-2 text-[13px] text-prose sm:min-h-[32px]"><input type="checkbox" checked={value.include_replies} disabled={disabled} onChange={(e) => onChange({ include_replies: e.target.checked })} />Include replies</label>
    </>
  )
}
function VoiceOptionsFields({ value, disabled = false, showScope = true, onChange }: {
  value: { voice_scope: SocialVoiceScope; include_reposts: boolean; include_replies: boolean }; disabled?: boolean; showScope?: boolean; onChange: (patch: VoiceConfigPatch) => void
}) {
  if (!showScope) return <div className="flex flex-wrap items-center gap-4"><VoiceToggles value={value} disabled={disabled} onChange={onChange} /></div>
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <label className="block text-[13px] font-medium text-prose">Social scope
        <select aria-label="Social scope" disabled={disabled} value={value.voice_scope} onChange={(e) => onChange({ voice_scope: e.target.value as SocialVoiceScope })} className={fieldInputClass}>
          <option value="follows_and_network">People I follow + wider Bluesky</option><option value="follows_only">People I follow only</option>
        </select>
      </label>
      <div className="flex flex-wrap items-center gap-4 pt-1 sm:pt-5">
        <VoiceToggles value={value} disabled={disabled} onChange={onChange} />
      </div>
    </div>
  )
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

const rowActionButton =
  'rounded-md px-2 py-1 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50'

const quietButton =
  'rounded-lg border border-border bg-canvas px-3 py-1.5 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50'

export function FeedManagerModal({
  open,
  feeds,
  categories,
  initialEditFeedId = null,
  onClose,
  exportOPMLUrl,
  onDiscover,
  onCreateFeed,
  onUpdateFeed,
  onDeleteFeed,
  onImportOPML,
  initialTab = 'feeds',
  onLoadSocialSources,
  onConnectBluesky,
  onConnectJSONFeed,
  onUpdateSocialSource,
  onDisconnectSocialSource,
  onSyncSocialSource,
  onSetSocialAccountMuted,
}: FeedManagerModalProps) {
  const [activeTab, setActiveTab] = useState<'feeds' | 'social'>('feeds')
  const [activeView, setActiveView] = useState<RailView>('all')
  const [filterText, setFilterText] = useState('')
  const [collapsedGroups, setCollapsedGroups] = useState<ReadonlySet<string>>(
    () => new Set(),
  )

  const [addOpen, setAddOpen] = useState(false)
  const [url, setUrl] = useState('')
  const [addCategoryId, setAddCategoryId] = useState('')
  const [candidates, setCandidates] = useState<DiscoveredFeed[]>([])
  const [discovering, setDiscovering] = useState(false)
  const [subscribed, setSubscribed] = useState(false)

  const [editingFeedId, setEditingFeedId] = useState<number | null>(null)
  const [draft, setDraft] = useState<EditDraft | null>(null)
  const [saving, setSaving] = useState(false)
  const [confirmingDelete, setConfirmingDelete] = useState<number | null>(null)
  const [deletingFeedId, setDeletingFeedId] = useState<number | null>(null)

  const [draggingFeedId, setDraggingFeedId] = useState<number | null>(null)
  const [dropTargetKey, setDropTargetKey] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [socialData, setSocialData] = useState<{ loaded: boolean; loading: boolean; loadError: string | null; sources: SocialSource[]; muted: SocialAccount[] }>({ loaded: false, loading: false, loadError: null, sources: [], muted: [] })
  const [socialStatus, setSocialStatus] = useState<string | null>(null)
  const [connectForm, setConnectForm] = useState(INITIAL_CONNECT_FORM)
  const [jsonFeedForm, setJsonFeedForm] = useState(INITIAL_JSONFEED_FORM)
  const [socialBusy, setSocialBusy] = useState<string | null>(null)
  const [confirmDisconnectId, setConfirmDisconnectId] = useState<number | null>(null)

  const listRef = useRef<HTMLDivElement>(null)
  const addInputRef = useRef<HTMLInputElement>(null)
  const socialGenRef = useRef(0)

  const sortedCategories = useMemo(
    () => [...categories].sort((a, b) => a.name.localeCompare(b.name)),
    [categories],
  )

  const categoriesById = useMemo(
    () => new Map(categories.map((category) => [category.id, category])),
    [categories],
  )

  const categoriesByLowerName = useMemo(
    () =>
      new Map(categories.map((category) => [category.name.toLowerCase(), category])),
    [categories],
  )

  // Build ordered category buckets across all feeds for the rail and directory.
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
    for (const feed of feeds) {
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
  }, [feeds, sortedCategories, categoriesById, categoriesByLowerName])

  const issueCount = useMemo(
    () => feeds.filter((feed) => feed.error_count > 0).length,
    [feeds],
  )

  const pausedCount = useMemo(
    () => feeds.filter((feed) => feed.paused).length,
    [feeds],
  )

  // Reset modal state on open or when opening directly on a target feed.
  useEffect(() => {
    setConnectForm(INITIAL_CONNECT_FORM)
    setJsonFeedForm(INITIAL_JSONFEED_FORM)
    if (!open) return
    socialGenRef.current += 1
    setActiveTab(initialTab === 'social' && onLoadSocialSources ? 'social' : 'feeds')
    setError(null)
    setSocialData((prev) => ({ ...prev, loaded: false, loading: false, loadError: null }))
    setSocialStatus(null)
    setConfirmDisconnectId(null)
    setActiveView('all')
    setFilterText('')
    setCollapsedGroups(new Set())
    setAddOpen(false)
    setUrl('')
    setAddCategoryId('')
    setCandidates([])
    setDiscovering(false)
    setSubscribed(false)
    setConfirmingDelete(null)
    setDeletingFeedId(null)
    setSaving(false)
    setDraggingFeedId(null)
    setDropTargetKey(null)

    if (initialEditFeedId != null) {
      const target = feeds.find((feed) => feed.id === initialEditFeedId)
      if (target) {
        setEditingFeedId(target.id)
        setDraft(draftForFeed(target, categories))
        return
      }
    }
    setEditingFeedId(null)
    setDraft(null)
    // Reset only when the modal opens or target feed changes; keep drafts alive across sidebar refreshes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, initialEditFeedId, initialTab])

  async function loadSocialSources() {
    if (!onLoadSocialSources) return
    const gen = socialGenRef.current
    setSocialData((prev) => ({ ...prev, loading: true, loadError: null }))
    try {
      const data = await onLoadSocialSources()
      if (gen !== socialGenRef.current) return
      setSocialData({ loaded: true, loading: false, loadError: null, sources: data.sources, muted: data.muted_accounts })
    } catch (loadErr) {
      if (gen !== socialGenRef.current) return
      setSocialData((prev) => ({ ...prev, loading: false, loadError: describeError(loadErr) }))
    }
  }

  useEffect(() => {
    if (open && activeTab === 'social' && onLoadSocialSources && !socialData.loaded && !socialData.loading && !socialData.loadError) {
      void loadSocialSources()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, activeTab, socialData.loaded])

  useEffect(() => {
    if (!open || initialEditFeedId == null) return
    const node = listRef.current?.querySelector<HTMLElement>(
      `[data-testid="manage-feed-${initialEditFeedId}"]`,
    )
    if (node && typeof node.scrollIntoView === 'function') {
      node.scrollIntoView({ block: 'start' })
    }
  }, [open, initialEditFeedId])

  useEffect(() => {
    if (addOpen) {
      addInputRef.current?.focus()
    }
  }, [addOpen])

  useEffect(() => {
    if (!open) return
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
  }, [open, activeView, issueCount, pausedCount, allBuckets])

  useEffect(() => {
    if (!open) return
    const handleKeyDown = (event: KeyboardEvent): void => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      event.stopPropagation()
      if (activeTab === 'social') {
        if (socialBusy?.startsWith('disconnect:')) return
        if (confirmDisconnectId !== null) { setConfirmDisconnectId(null); return }
        onClose(); return
      }
      if (deletingFeedId !== null) return
      if (confirmingDelete !== null) {
        setConfirmingDelete(null)
        return
      }
      if (editingFeedId !== null) {
        setEditingFeedId(null)
        setDraft(null)
        return
      }
      if (addOpen) {
        setAddOpen(false)
        return
      }
      onClose()
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [open, activeTab, confirmDisconnectId, socialBusy, confirmingDelete, editingFeedId, addOpen, deletingFeedId, onClose])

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

  const activeBucket = useMemo(
    () => allBuckets.find((bucket) => bucket.key === activeView) ?? null,
    [allBuckets, activeView],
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
    setDraft(draftForFeed(feed, categories))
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
    if (!value) return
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
    if (!file) return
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
    if (!draft) return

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

    const originalCategoryValue = initialCategoryValue(feed, categories)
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
    setError(null)
    try {
      await onUpdateFeed(feed.id, { paused: !feed.paused })
    } catch (pauseError) {
      setError(describeError(pauseError))
    }
  }

  async function handleDelete(feed: SidebarFeed) {
    if (deletingFeedId !== null) return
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
    const feedId = Number(rawId)
    if (!Number.isFinite(feedId) || feedId <= 0) return

    const feed = feeds.find((item) => item.id === feedId)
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

  async function runSocialAction(busyKey: string, action: () => Promise<void>) {
    if (socialBusy !== null) return
    setSocialBusy(busyKey)
    setError(null)
    try { await action() } catch (err) { setError(describeError(err)) } finally { setSocialBusy(null) }
  }

  async function handleConnectBluesky(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const handle = connectForm.handle.trim()
    if (!onConnectBluesky || !handle || !connectForm.password) return
    setSocialStatus(null)
    await runSocialAction('connect', async () => {
      const { password, voice_scope, include_reposts, include_replies } = connectForm
      const source = await onConnectBluesky({ handle, app_password: password, voice_scope, include_reposts, include_replies })
      setSocialData((prev) => ({ ...prev, sources: [...prev.sources.filter((s) => s.id !== source.id), source] }))
      setConnectForm(INITIAL_CONNECT_FORM)
      setSocialStatus(`Connected @${source.handle}.`)
    })
  }

  async function handleConnectJSONFeed(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const feed_url = jsonFeedForm.feed_url.trim()
    if (!onConnectJSONFeed || !feed_url) return
    setSocialStatus(null)
    await runSocialAction('connect-jsonfeed', async () => {
      const label = jsonFeedForm.label.trim()
      const { treat_as_followed, include_reposts, include_replies } = jsonFeedForm
      const source = await onConnectJSONFeed({ feed_url, ...(label ? { label } : {}), treat_as_followed, include_reposts, include_replies })
      setSocialData((prev) => ({ ...prev, sources: [...prev.sources.filter((s) => s.id !== source.id), source] }))
      setJsonFeedForm(INITIAL_JSONFEED_FORM)
      setSocialStatus('JSON Feed connected. Syncing posts...')
    })
  }

  const updateSourceConfig = (source: SocialSource, patch: Partial<SocialSource['config']>) =>
    onUpdateSocialSource && runSocialAction(`update:${source.id}`, async () => {
      const updated = await onUpdateSocialSource(source.id, { config: { ...source.config, ...patch } })
      setSocialData((prev) => ({ ...prev, sources: prev.sources.map((s) => (s.id === updated.id ? updated : s)) }))
    })

  if (!open) return null

  const isSearching = filterText.trim() !== ''
  const showMultipleGroups = activeView === 'all' && visibleGroups.length > 1
  const allCollapsed =
    showMultipleGroups && visibleGroups.every((group) => collapsedGroups.has(group.key))

  const railItemClass = (selected: boolean, dropActive = false): string =>
    `flex shrink-0 items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-[13px] transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt ${
      dropActive
        ? 'bg-cobalt-soft font-medium text-cobalt ring-1 ring-inset ring-blue-300 dark:ring-cobalt/45'
        : selected
          ? 'bg-canvas font-medium text-ink shadow-[0_1px_2px_rgba(17,19,24,0.06)] dark:shadow-[0_1px_2px_rgba(0,0,0,0.45)] ring-1 ring-border/80'
          : 'text-prose hover:bg-surface-hover hover:text-ink'
    }`

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-scrim safe-modal-backdrop backdrop-blur-[2px]"
      onClick={(event) => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Manage feeds"
        className="flex h-full w-full flex-col overflow-hidden bg-canvas safe-modal-sheet shadow-2xl sm:h-[88dvh] sm:max-h-[820px] sm:max-w-5xl sm:rounded-xl sm:border sm:border-border"
      >
        {/* Top bar */}
        <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-border px-5 py-3.5">
          <div className="flex flex-wrap items-center gap-3">
            <h2 className="text-base font-semibold tracking-[-0.015em] text-ink">Manage feeds</h2>
            {onLoadSocialSources ? (
              <div role="tablist" aria-label="Feed sources" className="flex items-center gap-0.5 rounded-lg bg-surface p-0.5 ring-1 ring-inset ring-border/80">
                {(['feeds', 'social'] as const).map((tab) => (
                  <button key={tab} type="button" role="tab" aria-selected={activeTab === tab}
                    onClick={() => { setError(null); setActiveTab(tab) }}
                    className={`inline-flex min-h-[44px] items-center rounded-[6px] px-3 text-[13px] transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[32px] ${activeTab === tab ? 'bg-canvas font-medium text-ink shadow-[0_1px_2px_rgba(17,19,24,0.08)] dark:shadow-[0_1px_2px_rgba(0,0,0,0.45)]' : 'text-muted hover:text-ink'}`}>
                    {tab === 'feeds' ? 'RSS Feeds' : 'Social'}
                  </button>
                ))}
              </div>
            ) : (
              <span className="text-[13px] tabular-nums text-muted">
                {feeds.length}
                <span className="hidden sm:inline"> {feeds.length === 1 ? 'subscription' : 'subscriptions'}</span>
              </span>
            )}
          </div>
          <div className="flex items-center gap-2">
            {activeTab === 'feeds' ? (
              <button type="button" aria-expanded={addOpen} onClick={toggleAddPanel} className={addOpen ? quietButton : 'rounded-lg bg-cobalt-fill px-3 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt'}>Add feed</button>
            ) : null}
            <button type="button" aria-label="Close feed manager" onClick={onClose} className="flex h-11 w-11 items-center justify-center rounded-lg text-lg leading-none text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:h-8 sm:w-8">
              &times;
            </button>
          </div>
        </div>

        {activeTab === 'social' ? (
          <div className="flex min-h-0 flex-1 flex-col overflow-x-hidden overflow-y-auto px-5 py-4">
            <div className="mx-auto w-full max-w-2xl space-y-5">
              {error ? (
                <div role="alert" className="flex items-center justify-between gap-3 rounded-lg border border-crimson-border bg-crimson-soft px-3.5 py-2.5 text-[13px] font-medium text-crimson">
                  <span>{error}</span><button type="button" aria-label="Dismiss error" onClick={() => setError(null)} className="rounded px-1.5 py-0.5 text-crimson hover:bg-crimson-soft-hover">&times;</button>
                </div>
              ) : null}
              {socialStatus ? <p role="status" className="rounded-lg border border-border-subtle bg-surface px-3.5 py-2 text-[13px] text-prose">{socialStatus}</p> : null}
              {socialData.loading ? <p role="status" className="text-sm text-muted">Loading social sources...</p> : null}
              {socialData.loadError ? (
                <div role="alert" className="rounded-lg border border-crimson-border bg-crimson-soft px-4 py-3 text-[13px] text-crimson">
                  <p>{socialData.loadError}</p>
                  <button type="button" onClick={() => void loadSocialSources()} className={`${quietButton} mt-2 min-h-[44px] sm:min-h-[34px]`}>Retry</button>
                </div>
              ) : null}
              {!socialData.loading && !socialData.loadError ? (
                <>
                  {socialData.sources.map((source) => {
                    const isBluesky = source.platform === 'bluesky'
                    const hasErr = source.error_count > 0 || Boolean(source.last_error)
                    const countText = isBluesky ? `${source.follows_count} follows` : source.follows_count > 0 ? `${source.follows_count} authors` : ''
                    const summary = hasErr ? (countText ? `Error · ${countText}` : 'Error') : `Connected · ${countText ? `${countText} · ` : ''}synced ${syncedLabel(source.last_synced_at)}`
                    return (
                    <section key={source.id} data-testid={`social-source-${source.id}`} className="space-y-3 rounded-xl border border-border bg-surface/50 p-4">
                      <div className="flex flex-wrap items-start justify-between gap-2">
                        <div className="min-w-0">
                          <div className="flex flex-wrap items-center gap-2">
                            <p className="truncate text-sm font-semibold text-ink">{isBluesky ? `@${source.handle}` : source.handle}</p>
                            {!isBluesky ? <span className="shrink-0 rounded-full border border-border bg-canvas px-2 py-0.5 text-[11px] font-medium text-muted">{source.platform === 'jsonfeed' ? 'JSON Feed' : source.platform}</span> : null}
                          </div>
                          {!isBluesky && source.service_url ? <p className="mt-0.5 truncate text-[12px] text-subtle">{source.service_url}</p> : null}
                          <p className="mt-0.5 text-[13px] text-muted">{summary}</p>
                        </div>
                        <div className="flex flex-wrap items-center gap-2">
                          <button type="button" disabled={socialBusy === `sync:${source.id}`} onClick={() => onSyncSocialSource && void runSocialAction(`sync:${source.id}`, async () => { setSocialStatus(null); await onSyncSocialSource(source.id); setSocialStatus(isBluesky ? 'Bluesky sync started.' : 'JSON Feed sync started.') })} className={`${quietButton} min-h-[44px] sm:min-h-[34px]`}>
                            {socialBusy === `sync:${source.id}` ? 'Syncing...' : 'Sync now'}
                          </button>
                          {confirmDisconnectId === source.id ? (
                            <>
                              <button type="button" disabled={socialBusy === `disconnect:${source.id}`} onClick={() => onDisconnectSocialSource && void runSocialAction(`disconnect:${source.id}`, async () => { await onDisconnectSocialSource(source.id); setSocialData((prev) => ({ ...prev, sources: prev.sources.filter((s) => s.id !== source.id) })); setConfirmDisconnectId(null) })} className="min-h-[44px] rounded-lg bg-crimson-fill px-3 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-crimson-fill-hover disabled:opacity-60 sm:min-h-[34px]">
                                {socialBusy === `disconnect:${source.id}` ? 'Disconnecting...' : 'Confirm disconnect'}
                              </button>
                              <button type="button" disabled={socialBusy === `disconnect:${source.id}`} onClick={() => setConfirmDisconnectId(null)} className={`${quietButton} min-h-[44px] sm:min-h-[34px]`}>Cancel</button>
                            </>
                          ) : (
                            <button type="button" onClick={() => setConfirmDisconnectId(source.id)} className="min-h-[44px] rounded-lg border border-crimson-border px-3 py-1.5 text-[13px] font-medium text-crimson transition-colors duration-150 hover:bg-crimson-soft sm:min-h-[34px]">Disconnect</button>
                          )}
                        </div>
                      </div>
                      {source.error_count > 0 || source.last_error ? <p role="alert" className="rounded-lg border border-crimson-border bg-crimson-soft px-3 py-2 text-[13px] text-crimson">{source.last_error || 'Sync failed'}</p> : null}
                      <VoiceOptionsFields value={source.config} disabled={socialBusy === `update:${source.id}`} showScope={isBluesky} onChange={(patch) => void updateSourceConfig(source, patch)} />
                    </section>
                    )
                  })}
                  <section aria-label="Connect Bluesky" className="rounded-xl border border-border bg-surface/40 p-4">
                    <h3 className="text-sm font-semibold text-ink">{socialData.sources.some((s) => s.platform === 'bluesky') ? 'Connect another Bluesky account' : 'Connect Bluesky'}</h3>
                    <form onSubmit={(e) => void handleConnectBluesky(e)} className="mt-3 space-y-3">
                      <div className="grid gap-3 sm:grid-cols-2">
                        <label className="block text-[13px] font-medium text-prose">Bluesky handle<input type="text" aria-label="Bluesky handle" placeholder="e.g. jesse.bsky.social" value={connectForm.handle} onChange={(e) => setConnectForm((prev) => ({ ...prev, handle: e.target.value }))} className={fieldInputClass} /></label>
                        <label className="block text-[13px] font-medium text-prose">App Password<input type="password" aria-label="App Password" placeholder="xxxx-xxxx-xxxx-xxxx" value={connectForm.password} onChange={(e) => setConnectForm((prev) => ({ ...prev, password: e.target.value }))} className={fieldInputClass} /></label>
                      </div>
                      <p className="text-[12px] text-muted">
                        Generate an <a href="https://bsky.app/settings/app-passwords" target="_blank" rel="noopener noreferrer" className="font-medium text-cobalt underline hover:text-cobalt-hover">App Password in Bluesky settings</a> instead of your main password.
                      </p>
                      <VoiceOptionsFields value={connectForm} onChange={(patch) => setConnectForm((prev) => ({ ...prev, ...patch }))} />
                      <button type="submit" disabled={socialBusy === 'connect' || !connectForm.handle.trim() || !connectForm.password} className="inline-flex min-h-[44px] items-center rounded-lg bg-cobalt-fill px-4 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[36px]">
                        {socialBusy === 'connect' ? 'Connecting...' : 'Connect Bluesky'}
                      </button>
                    </form>
                  </section>
                  <section aria-label="Connect JSON Feed" className="rounded-xl border border-border bg-surface/40 p-4">
                    <h3 className="text-sm font-semibold text-ink">Connect JSON Feed / Feedback</h3>
                    <p className="mt-1 text-[12px] text-muted">Pull social commentary and shared links from a JSON Feed 1.1 URL (such as Feedback for X, Threads, and LinkedIn).</p>
                    <form onSubmit={(e) => void handleConnectJSONFeed(e)} className="mt-3 space-y-3">
                      <div className="grid gap-3 sm:grid-cols-2">
                        <label className="block text-[13px] font-medium text-prose">JSON Feed URL<input type="url" aria-label="JSON Feed URL" placeholder="https://.../feeds/.../x/following.json" value={jsonFeedForm.feed_url} onChange={(e) => setJsonFeedForm((prev) => ({ ...prev, feed_url: e.target.value }))} className={fieldInputClass} /></label>
                        <label className="block text-[13px] font-medium text-prose">Label (optional)<input type="text" aria-label="Feed label" placeholder="e.g. X Following" value={jsonFeedForm.label} onChange={(e) => setJsonFeedForm((prev) => ({ ...prev, label: e.target.value }))} className={fieldInputClass} /></label>
                      </div>
                      <div className="flex flex-wrap items-center gap-4">
                        <label className="flex min-h-[44px] items-center gap-2 text-[13px] text-prose sm:min-h-[32px]"><input type="checkbox" checked={jsonFeedForm.treat_as_followed} onChange={(e) => setJsonFeedForm((prev) => ({ ...prev, treat_as_followed: e.target.checked }))} />Treat authors as people I follow</label>
                        <VoiceToggles value={jsonFeedForm} onChange={(patch) => setJsonFeedForm((prev) => ({ ...prev, ...patch }))} />
                      </div>
                      <button type="submit" disabled={socialBusy === 'connect-jsonfeed' || !jsonFeedForm.feed_url.trim()} className="inline-flex min-h-[44px] items-center rounded-lg bg-cobalt-fill px-4 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[36px]">
                        {socialBusy === 'connect-jsonfeed' ? 'Connecting...' : 'Connect JSON Feed'}
                      </button>
                    </form>
                  </section>
                  <section aria-label="Muted accounts" className="rounded-xl border border-border bg-surface/40 p-4">
                    <h3 className="text-sm font-semibold text-ink">Muted accounts</h3>
                    {socialData.muted.length === 0 ? (
                      <p className="mt-2 text-[13px] text-muted">No muted accounts.</p>
                    ) : (
                      <ul className="mt-2.5 divide-y divide-border-subtle rounded-lg border border-border-subtle bg-canvas">
                        {socialData.muted.map((account) => (
                          <li key={account.id} className="flex items-center justify-between gap-3 px-3 py-2">
                            <div className="min-w-0">
                              <p className="truncate text-sm font-medium text-ink">@{account.handle}</p>
                              {account.display_name ? <p className="truncate text-[12px] text-muted">{account.display_name}</p> : null}
                            </div>
                            <button type="button" disabled={socialBusy === `unmute:${account.id}`} aria-label={`Unmute @${account.handle}`} onClick={() => onSetSocialAccountMuted && void runSocialAction(`unmute:${account.id}`, async () => { await onSetSocialAccountMuted(account.id, false); setSocialData((prev) => ({ ...prev, muted: prev.muted.filter((a) => a.id !== account.id) })) })} className={`${quietButton} min-h-[44px] shrink-0 sm:min-h-[32px]`}>
                              {socialBusy === `unmute:${account.id}` ? 'Unmuting...' : 'Unmute'}
                            </button>
                          </li>
                        ))}
                      </ul>
                    )}
                  </section>
                </>
              ) : null}
            </div>
          </div>
        ) : (
          <>
        {/* Two-pane workspace: category rail + grouped feed directory */}
        <div className="flex min-h-0 flex-1 flex-col md:flex-row">
          <aside className="flex shrink-0 flex-col border-b border-border bg-surface md:w-56 md:border-b-0 md:border-r">
            <nav
              aria-label="Feed categories"
              className="no-scrollbar flex flex-1 flex-row items-center gap-1 overflow-x-auto px-3 py-2 md:flex-col md:items-stretch md:gap-0.5 md:overflow-y-auto md:px-2.5 md:py-3"
            >
              <button
                type="button"
                aria-current={activeView === 'all' ? 'page' : undefined}
                onClick={() => setActiveView('all')}
                className={railItemClass(activeView === 'all')}
              >
                <span className="truncate">All feeds</span>
                <span className="tabular-nums text-muted">{feeds.length}</span>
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
                className="mx-1 h-4 w-px shrink-0 bg-border md:mx-0 md:my-2 md:h-px md:w-auto"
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
            {error ? (
              <div
                role="alert"
                className="flex shrink-0 items-center justify-between gap-3 border-b border-crimson-border bg-crimson-soft px-5 py-2 text-[13px] font-medium text-crimson"
              >
                <span>{error}</span>
                <button
                  type="button"
                  aria-label="Dismiss error"
                  onClick={() => setError(null)}
                  className="rounded px-1.5 py-0.5 text-crimson transition-colors duration-150 hover:bg-crimson-soft-hover"
                >
                  &times;
                </button>
              </div>
            ) : null}

            {/* Collapsible Add Feed panel */}
            {addOpen ? (
              <section
                aria-label="Add a feed"
                className="shrink-0 border-b border-border bg-surface px-5 py-3.5"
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
                    onChange={(event) => setUrl(event.target.value)}
                    className="min-w-[200px] flex-1 rounded-md border border-border bg-canvas px-3 py-1.5 text-sm text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none"
                  />
                  {sortedCategories.length > 0 ? (
                    <select
                      aria-label="Category for new feed"
                      value={addCategoryId}
                      onChange={(event) => setAddCategoryId(event.target.value)}
                      className="rounded-md border border-border bg-canvas px-2.5 py-1.5 text-[13px] text-prose focus:border-cobalt focus:outline-none"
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
                    disabled={discovering}
                    className="rounded-md bg-cobalt-fill px-3 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover disabled:cursor-not-allowed disabled:opacity-60"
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
                          onClick={() => void handleSubscribe(candidate)}
                          className="flex w-full items-center justify-between gap-3 py-2 text-left text-sm text-prose transition-colors duration-150 hover:text-cobalt"
                        >
                          <span className="min-w-0 truncate font-medium">
                            Subscribe to {candidate.title || candidate.url}
                          </span>
                          <span className="shrink-0 text-[13px] text-muted">
                            {candidate.url}
                          </span>
                        </button>
                      </li>
                    ))}
                  </ul>
                ) : null}
              </section>
            ) : null}

            {/* Search & directory status bar */}
            <div className="flex shrink-0 items-center gap-3 border-b border-border px-5 py-2.5">
              <div className="relative min-w-0 flex-1">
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
                  className="w-full rounded-md border border-border bg-surface/70 py-1.5 pl-8 pr-3 text-sm text-ink placeholder:text-subtle transition-colors duration-150 focus:border-cobalt focus:bg-canvas focus:outline-none"
                />
              </div>

              {draggingFeedId !== null ? (
                <span className="hidden shrink-0 text-[13px] font-medium text-cobalt md:inline">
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
                      className="hidden text-[13px] font-medium text-muted transition-colors duration-150 hover:text-ink sm:inline"
                    >
                      {allCollapsed ? 'Expand all' : 'Collapse all'}
                    </button>
                  ) : null}
                  <span className="tabular-nums">
                    {isSearching || activeView !== 'all'
                      ? `${visibleFeedCount} of ${feeds.length}`
                      : `${feeds.length} ${feeds.length === 1 ? 'feed' : 'feeds'}`}
                  </span>
                </div>
              )}
            </div>

            {/* Category-grouped scrollable directory */}
            <div ref={listRef} className="flex-1 overflow-y-auto">
              {feeds.length === 0 ? (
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
                        <div className="sticky top-0 z-10 border-b border-border bg-canvas/95 px-5 py-2 backdrop-blur-sm">
                          <button
                            type="button"
                            aria-expanded={!collapsed}
                            onClick={() => toggleGroupCollapsed(group.key)}
                            className="flex w-full items-center gap-2 text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt"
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
                                      className="border-l-2 border-l-cobalt bg-surface px-5 py-4"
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
                                            onChange={(event) =>
                                              setDraft((prev) =>
                                                prev
                                                  ? { ...prev, title: event.target.value }
                                                  : prev,
                                              )
                                            }
                                            className="mt-1 w-full rounded-md border border-border bg-canvas px-3 py-1.5 text-sm font-normal text-ink focus:border-cobalt focus:outline-none"
                                          />
                                        </label>

                                        <label className="block text-[13px] font-medium text-prose">
                                          Category
                                          <select
                                            aria-label="Category"
                                            value={draft.categoryValue}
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
                                            className="mt-1 w-full rounded-md border border-border bg-canvas px-3 py-1.5 text-sm font-normal text-ink focus:border-cobalt focus:outline-none"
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
                                            className="mt-1 w-full rounded-md border border-border bg-canvas px-3 py-1.5 text-sm font-normal text-ink focus:border-cobalt focus:outline-none"
                                          />
                                        </label>
                                      ) : null}

                                      <label className="mt-3 block text-[13px] font-medium text-prose">
                                        Feed URL
                                        <input
                                          type="url"
                                          aria-label="Feed URL"
                                          value={draft.url}
                                          onChange={(event) =>
                                            setDraft((prev) =>
                                              prev
                                                ? { ...prev, url: event.target.value }
                                                : prev,
                                            )
                                          }
                                          className="mt-1 w-full rounded-md border border-border bg-canvas px-3 py-1.5 text-sm font-normal text-ink focus:border-cobalt focus:outline-none"
                                        />
                                      </label>

                                      <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
                                        <div className="flex items-center gap-2">
                                          <button
                                            type="submit"
                                            disabled={saving}
                                            className="rounded-md bg-cobalt-fill px-3.5 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover disabled:cursor-not-allowed disabled:opacity-60"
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

                                        <div className="flex items-center gap-1">
                                          <button
                                            type="button"
                                            aria-label={`${feed.paused ? 'Resume' : 'Pause'} ${feed.title}`}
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
                                                disabled={deletingFeedId === feed.id}
                                                className="rounded-md bg-crimson-fill px-2.5 py-1 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-crimson-fill-hover disabled:cursor-not-allowed disabled:opacity-60"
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
                                                className={`${rowActionButton} disabled:cursor-not-allowed disabled:opacity-60`}
                                              >
                                                Cancel
                                              </button>
                                            </>
                                          ) : (
                                            <button
                                              type="button"
                                              aria-label={`Unsubscribe ${feed.title}`}
                                              disabled={deletingFeedId !== null}
                                              onClick={() =>
                                                setConfirmingDelete(feed.id)
                                              }
                                              className="rounded px-2 py-1 text-[13px] font-medium text-crimson transition-colors duration-150 hover:bg-crimson-soft"
                                            >
                                              Unsubscribe
                                            </button>
                                          )}
                                        </div>
                                      </div>
                                    </form>
                                  ) : (
                                    <div className="group relative flex min-h-[42px] items-center gap-3 px-5 py-2 transition-colors duration-150 hover:bg-surface-hover">
                                      <button
                                        type="button"
                                        onClick={() => startEditing(feed)}
                                        className="flex min-w-0 flex-1 items-center gap-2.5 text-left focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt"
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
                                              disabled={deletingFeedId === feed.id}
                                              className="rounded-md bg-crimson-fill px-2.5 py-1 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-crimson-fill-hover disabled:cursor-not-allowed disabled:opacity-60"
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
                                              className={`${rowActionButton} disabled:cursor-not-allowed disabled:opacity-60`}
                                            >
                                              Cancel
                                            </button>
                                          </>
                                        ) : (
                                          <button
                                            type="button"
                                            aria-label={`Unsubscribe ${feed.title}`}
                                            disabled={deletingFeedId !== null}
                                            onClick={() =>
                                              setConfirmingDelete(feed.id)
                                            }
                                            className="hidden rounded px-2 py-1 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-crimson-soft hover:text-crimson md:inline-flex"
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

        {/* Single shared OPML & organization footer */}
        <div className="flex shrink-0 items-center justify-between gap-4 border-t border-border bg-surface px-5 py-2.5">
          <div className="flex items-center gap-4">
            <label className="cursor-pointer text-[13px] font-medium text-prose transition-colors duration-150 hover:text-ink focus-within:underline">
              Import OPML
              <input
                type="file"
                aria-label="OPML file"
                accept=".opml,.xml,text/xml,application/xml"
                onChange={handleImport}
                className="sr-only"
              />
            </label>
            <a
              href={exportOPMLUrl ?? '/api/feeds/opml'}
              download
              className="text-[13px] font-medium text-prose transition-colors duration-150 hover:text-ink"
            >
              Export OPML
            </a>
          </div>
          <p className="hidden text-[13px] text-muted md:block">
            Click a feed to edit or drag it onto a category on the left.
          </p>
        </div>
          </>
        )}
      </div>
    </div>
  )
}
