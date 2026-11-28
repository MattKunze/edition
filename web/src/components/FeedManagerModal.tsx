import { useEffect, useMemo, useRef, useState, type ChangeEvent, type FormEvent } from 'react'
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

export interface FeedManagerModalProps extends FeedManagerActions {
  open: boolean
  feeds: SidebarFeed[]
  categories: Category[]
  initialEditFeedId?: number | null
  onClose: () => void
  exportOPMLUrl?: string
}

interface EditDraft {
  title: string
  url: string
  categoryValue: string
  newCategoryName: string
}

const NEW_CATEGORY_OPTION = '__new__'
const UNCATEGORIZED_FILTER = '__uncategorized__'
const CURRENT_NAMED_OPTION = '__current_named__'

function describeError(error: unknown): string {
  if (error instanceof Error && error.message) return error.message
  return 'Something went wrong. Please try again.'
}

function categoryLabel(feed: SidebarFeed, categories: Category[]): string {
  return (
    feed.category_name ??
    categories.find((category) => category.id === feed.category_id)?.name ??
    ''
  )
}

function hostLabel(rawURL: string): string {
  try {
    return new URL(rawURL).hostname.replace(/^www\./, '')
  } catch {
    return ''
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

const subtleButton =
  'rounded px-2 py-1 text-xs font-medium text-stone-600 transition-colors hover:bg-stone-100 hover:text-stone-900 disabled:cursor-not-allowed disabled:opacity-50'

const secondaryButton =
  'rounded-md border border-stone-300 bg-white px-2.5 py-1 text-xs font-medium text-stone-700 transition-colors hover:bg-stone-100 disabled:cursor-not-allowed disabled:opacity-50'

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
}: FeedManagerModalProps) {
  const [url, setUrl] = useState('')
  const [addCategoryId, setAddCategoryId] = useState('')
  const [candidates, setCandidates] = useState<DiscoveredFeed[]>([])
  const [discovering, setDiscovering] = useState(false)
  const [subscribed, setSubscribed] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const [filterText, setFilterText] = useState('')
  const [categoryFilter, setCategoryFilter] = useState('')
  const [editingFeedId, setEditingFeedId] = useState<number | null>(null)
  const [draft, setDraft] = useState<EditDraft | null>(null)
  const [saving, setSaving] = useState(false)
  const [confirmingDelete, setConfirmingDelete] = useState<number | null>(null)

  const listRef = useRef<HTMLDivElement>(null)

  const sortedCategories = useMemo(
    () => [...categories].sort((a, b) => a.name.localeCompare(b.name)),
    [categories],
  )

  useEffect(() => {
    if (!open) return
    setError(null)
    setCandidates([])
    setDiscovering(false)
    setSubscribed(false)
    setUrl('')
    setAddCategoryId('')
    setFilterText('')
    setCategoryFilter('')
    setConfirmingDelete(null)
    setSaving(false)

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
  }, [open, initialEditFeedId])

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
    if (!open) return
    const handleKeyDown = (event: KeyboardEvent): void => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      event.stopPropagation()
      if (editingFeedId !== null) {
        setEditingFeedId(null)
        setDraft(null)
        return
      }
      onClose()
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [open, editingFeedId, onClose])

  const filteredFeeds = useMemo(() => {
    const query = filterText.trim().toLowerCase()
    return feeds.filter((feed) => {
      const catLabel = categoryLabel(feed, categories)
      if (categoryFilter === UNCATEGORIZED_FILTER) {
        if (feed.category_id != null || catLabel !== '') return false
      } else if (categoryFilter !== '') {
        if (String(feed.category_id ?? '') !== categoryFilter) return false
      }
      if (!query) return true
      return (
        feed.title.toLowerCase().includes(query) ||
        feed.url.toLowerCase().includes(query) ||
        catLabel.toLowerCase().includes(query)
      )
    })
  }, [feeds, categories, filterText, categoryFilter])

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
    setError(null)
    try {
      await onDeleteFeed(feed.id)
      setConfirmingDelete(null)
      if (editingFeedId === feed.id) {
        stopEditing()
      }
    } catch (deleteError) {
      setError(describeError(deleteError))
    }
  }

  if (!open) return null

  const isFiltered = filterText.trim() !== '' || categoryFilter !== ''

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-stone-900/40 p-4"
      onClick={(event) => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Manage feeds"
        className="flex h-[85vh] max-h-[780px] w-full max-w-3xl flex-col overflow-hidden rounded-lg border border-stone-200 bg-white shadow-xl"
      >
        <div className="flex items-center justify-between border-b border-stone-200 px-5 py-3">
          <div className="flex items-center gap-2">
            <h2 className="text-base font-semibold text-stone-900">Manage feeds</h2>
            <span className="rounded-full bg-stone-100 px-2 py-0.5 text-xs font-medium tabular-nums text-stone-600">
              {feeds.length}
            </span>
          </div>
          <button
            type="button"
            aria-label="Close feed manager"
            onClick={onClose}
            className="flex h-7 w-7 items-center justify-center rounded text-lg leading-none text-stone-500 transition-colors hover:bg-stone-100 hover:text-stone-800"
          >
            &times;
          </button>
        </div>

        <div className="border-b border-stone-200 bg-stone-50/70 px-5 py-3">
          {error ? (
            <p
              role="alert"
              className="mb-2.5 rounded-md border border-red-200 bg-red-50 px-3 py-1.5 text-xs font-medium text-red-700"
            >
              {error}
            </p>
          ) : null}

          <form onSubmit={handleDiscover} className="flex flex-wrap items-center gap-2">
            <input
              type="text"
              aria-label="Feed or site URL"
              placeholder="Add feed or site URL (https://example.com/feed)"
              value={url}
              onChange={(event) => setUrl(event.target.value)}
              className="min-w-[200px] flex-1 rounded-md border border-stone-300 bg-white px-2.5 py-1.5 text-sm text-stone-800 placeholder:text-stone-400 focus:border-stone-400 focus:outline-none"
            />
            <button
              type="submit"
              disabled={discovering}
              className="rounded-md bg-blue-700 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-blue-800 disabled:cursor-not-allowed disabled:opacity-60"
            >
              {discovering ? 'Finding feeds...' : 'Find feeds'}
            </button>
          </form>

          {subscribed ? (
            <p role="status" className="mt-1.5 text-xs font-medium text-green-700">
              Subscribed!
            </p>
          ) : null}

          {candidates.length > 0 ? (
            <div className="mt-2 rounded-md border border-stone-200 bg-white p-2">
              {sortedCategories.length > 0 ? (
                <div className="mb-2 flex items-center gap-2 text-xs text-stone-600">
                  <label htmlFor="add-feed-category" className="font-medium">
                    Category:
                  </label>
                  <select
                    id="add-feed-category"
                    value={addCategoryId}
                    onChange={(event) => setAddCategoryId(event.target.value)}
                    className="rounded border border-stone-300 bg-white px-2 py-0.5 text-xs text-stone-800 focus:border-stone-400 focus:outline-none"
                  >
                    <option value="">Uncategorized</option>
                    {sortedCategories.map((category) => (
                      <option key={category.id} value={String(category.id)}>
                        {category.name}
                      </option>
                    ))}
                  </select>
                </div>
              ) : null}
              <ul className="space-y-1">
                {candidates.map((candidate) => (
                  <li key={candidate.url}>
                    <button
                      type="button"
                      aria-label={`Subscribe to ${candidate.title || candidate.url}`}
                      onClick={() => handleSubscribe(candidate)}
                      className="flex w-full items-center justify-between gap-3 rounded border border-stone-200 px-2.5 py-1.5 text-left text-xs text-stone-800 transition-colors hover:border-stone-300 hover:bg-stone-50"
                    >
                      <span className="min-w-0 truncate font-medium">
                        Subscribe to {candidate.title || candidate.url}
                      </span>
                      <span className="shrink-0 text-stone-500">{candidate.url}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}

          <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 text-xs text-stone-500">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-medium text-stone-600">OPML:</span>
              <input
                type="file"
                aria-label="OPML file"
                accept=".opml,.xml,text/xml,application/xml"
                onChange={handleImport}
                className="max-w-[165px] text-xs text-stone-600 file:mr-2 file:rounded file:border file:border-stone-300 file:bg-white file:px-2 file:py-0.5 file:text-xs file:font-medium file:text-stone-700 hover:file:bg-stone-100"
              />
              <a
                href={exportOPMLUrl ?? '/api/feeds/opml'}
                download
                className="shrink-0 whitespace-nowrap rounded border border-stone-300 bg-white px-2 py-0.5 text-xs font-medium text-stone-700 transition-colors hover:bg-stone-100"
              >
                Export OPML
              </a>
            </div>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2 border-b border-stone-200 px-5 py-2.5">
          <input
            type="search"
            aria-label="Filter feeds"
            placeholder="Filter feeds by name, URL, or category..."
            value={filterText}
            onChange={(event) => setFilterText(event.target.value)}
            className="min-w-[180px] flex-1 rounded-md border border-stone-300 bg-white px-2.5 py-1 text-sm text-stone-800 placeholder:text-stone-400 focus:border-stone-400 focus:outline-none"
          />
          <select
            aria-label="Filter by category"
            value={categoryFilter}
            onChange={(event) => setCategoryFilter(event.target.value)}
            className="rounded-md border border-stone-300 bg-white px-2.5 py-1 text-sm text-stone-700 focus:border-stone-400 focus:outline-none"
          >
            <option value="">All categories</option>
            <option value={UNCATEGORIZED_FILTER}>Uncategorized</option>
            {sortedCategories.map((category) => (
              <option key={category.id} value={String(category.id)}>
                {category.name}
              </option>
            ))}
          </select>
          <span className="shrink-0 text-xs tabular-nums text-stone-400">
            {isFiltered
              ? `${filteredFeeds.length} of ${feeds.length}`
              : `${feeds.length} ${feeds.length === 1 ? 'feed' : 'feeds'}`}
          </span>
        </div>

        <div ref={listRef} className="flex-1 overflow-y-auto px-3 py-1.5">
          {feeds.length === 0 ? (
            <p className="px-2 py-6 text-center text-sm text-stone-500">No feeds yet.</p>
          ) : filteredFeeds.length === 0 ? (
            <p className="px-2 py-6 text-center text-sm text-stone-500">
              No feeds match your filter.
            </p>
          ) : (
            <ul className="divide-y divide-stone-100">
              {filteredFeeds.map((feed) => {
                const editing = editingFeedId === feed.id && draft !== null
                const confirming = confirmingDelete === feed.id
                const catName = categoryLabel(feed, categories)
                const host = hostLabel(feed.url)

                return (
                  <li key={feed.id} data-testid={`manage-feed-${feed.id}`}>
                    {editing ? (
                      <form
                        onSubmit={(event) => handleSaveEdit(feed, event)}
                        className="my-1.5 rounded-md border border-stone-200 bg-stone-50 p-3"
                      >
                        <div className="grid gap-2.5 sm:grid-cols-2">
                          <label className="block text-xs font-medium text-stone-600">
                            Feed name
                            <input
                              type="text"
                              aria-label="Feed name"
                              value={draft.title}
                              onChange={(event) =>
                                setDraft((prev) =>
                                  prev ? { ...prev, title: event.target.value } : prev,
                                )
                              }
                              className="mt-1 w-full rounded-md border border-stone-300 bg-white px-2.5 py-1.5 text-sm font-normal text-stone-900 focus:border-stone-400 focus:outline-none"
                            />
                          </label>
                          <label className="block text-xs font-medium text-stone-600">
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
                              className="mt-1 w-full rounded-md border border-stone-300 bg-white px-2.5 py-1.5 text-sm font-normal text-stone-900 focus:border-stone-400 focus:outline-none"
                            >
                              <option value="">Uncategorized</option>
                              {draft.categoryValue === CURRENT_NAMED_OPTION &&
                              feed.category_name ? (
                                <option value={CURRENT_NAMED_OPTION}>
                                  {feed.category_name}
                                </option>
                              ) : null}
                              {sortedCategories.map((category) => (
                                <option key={category.id} value={String(category.id)}>
                                  {category.name}
                                </option>
                              ))}
                              <option value={NEW_CATEGORY_OPTION}>+ New category...</option>
                            </select>
                          </label>
                        </div>

                        {draft.categoryValue === NEW_CATEGORY_OPTION ? (
                          <label className="mt-2.5 block text-xs font-medium text-stone-600">
                            New category name
                            <input
                              type="text"
                              aria-label="New category name"
                              placeholder="e.g. Newsletters"
                              value={draft.newCategoryName}
                              onChange={(event) =>
                                setDraft((prev) =>
                                  prev
                                    ? { ...prev, newCategoryName: event.target.value }
                                    : prev,
                                )
                              }
                              className="mt-1 w-full rounded-md border border-stone-300 bg-white px-2.5 py-1.5 text-sm font-normal text-stone-900 focus:border-stone-400 focus:outline-none"
                            />
                          </label>
                        ) : null}

                        <label className="mt-2.5 block text-xs font-medium text-stone-600">
                          Feed URL
                          <input
                            type="url"
                            aria-label="Feed URL"
                            value={draft.url}
                            onChange={(event) =>
                              setDraft((prev) =>
                                prev ? { ...prev, url: event.target.value } : prev,
                              )
                            }
                            className="mt-1 w-full rounded-md border border-stone-300 bg-white px-2.5 py-1.5 font-mono text-xs font-normal text-stone-800 focus:border-stone-400 focus:outline-none"
                          />
                        </label>

                        <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
                          <div className="flex items-center gap-1.5">
                            <button
                              type="submit"
                              disabled={saving}
                              className="rounded-md bg-blue-700 px-3 py-1 text-xs font-medium text-white transition-colors hover:bg-blue-800 disabled:cursor-not-allowed disabled:opacity-60"
                            >
                              {saving ? 'Saving...' : 'Save'}
                            </button>
                            <button
                              type="button"
                              onClick={stopEditing}
                              className={secondaryButton}
                            >
                              Cancel
                            </button>
                          </div>
                          <div className="flex items-center gap-1">
                            <button
                              type="button"
                              aria-label={`${feed.paused ? 'Resume' : 'Pause'} ${feed.title}`}
                              onClick={() => handleTogglePause(feed)}
                              className={subtleButton}
                            >
                              {feed.paused ? 'Resume' : 'Pause'}
                            </button>
                            {confirming ? (
                              <>
                                <button
                                  type="button"
                                  aria-label={`Confirm unsubscribe ${feed.title}`}
                                  onClick={() => handleDelete(feed)}
                                  className="rounded bg-red-600 px-2 py-1 text-xs font-medium text-white transition-colors hover:bg-red-700"
                                >
                                  Confirm
                                </button>
                                <button
                                  type="button"
                                  aria-label={`Cancel unsubscribe ${feed.title}`}
                                  onClick={() => setConfirmingDelete(null)}
                                  className={subtleButton}
                                >
                                  Cancel
                                </button>
                              </>
                            ) : (
                              <button
                                type="button"
                                aria-label={`Unsubscribe ${feed.title}`}
                                onClick={() => setConfirmingDelete(feed.id)}
                                className="rounded px-2 py-1 text-xs font-medium text-red-600 transition-colors hover:bg-red-50 hover:text-red-700"
                              >
                                Unsubscribe
                              </button>
                            )}
                          </div>
                        </div>
                      </form>
                    ) : (
                      <div className="flex items-center gap-2 rounded px-2 py-1.5 transition-colors hover:bg-stone-50">
                        <div className="flex min-w-0 flex-1 items-center gap-2">
                          {feed.error_count > 0 ? (
                            <span
                              role="img"
                              title={feed.last_error || 'Feed error'}
                              aria-label={`Error: ${feed.last_error || 'feed error'}`}
                              className="flex h-4 w-4 shrink-0 items-center justify-center rounded-full bg-red-100 text-[10px] font-bold text-red-700"
                            >
                              !
                            </span>
                          ) : null}
                          <span
                            className={`truncate text-sm font-medium ${
                              feed.paused ? 'text-stone-400' : 'text-stone-900'
                            }`}
                          >
                            {feed.title}
                          </span>
                          {host ? (
                            <span className="hidden truncate text-xs text-stone-400 sm:inline">
                              {host}
                            </span>
                          ) : null}
                          {feed.paused ? (
                            <span className="shrink-0 rounded bg-stone-100 px-1.5 py-0.5 text-[10px] font-medium uppercase tracking-wide text-stone-500">
                              paused
                            </span>
                          ) : null}
                        </div>

                        {catName ? (
                          <span className="hidden max-w-[10rem] shrink-0 truncate rounded-full bg-stone-100 px-2 py-0.5 text-[11px] font-medium text-stone-600 sm:inline-flex">
                            {catName}
                          </span>
                        ) : null}

                        <div className="flex shrink-0 items-center gap-0.5">
                          <button
                            type="button"
                            aria-label={`Edit ${feed.title}`}
                            onClick={() => startEditing(feed)}
                            className={subtleButton}
                          >
                            Edit
                          </button>
                          <button
                            type="button"
                            aria-label={`${feed.paused ? 'Resume' : 'Pause'} ${feed.title}`}
                            onClick={() => handleTogglePause(feed)}
                            className={subtleButton}
                          >
                            {feed.paused ? 'Resume' : 'Pause'}
                          </button>
                          {confirming ? (
                            <>
                              <button
                                type="button"
                                aria-label={`Confirm unsubscribe ${feed.title}`}
                                onClick={() => handleDelete(feed)}
                                className="rounded bg-red-600 px-2 py-1 text-xs font-medium text-white transition-colors hover:bg-red-700"
                              >
                                Confirm
                              </button>
                              <button
                                type="button"
                                aria-label={`Cancel unsubscribe ${feed.title}`}
                                onClick={() => setConfirmingDelete(null)}
                                className={subtleButton}
                              >
                                Cancel
                              </button>
                            </>
                          ) : (
                            <button
                              type="button"
                              aria-label={`Unsubscribe ${feed.title}`}
                              onClick={() => setConfirmingDelete(feed.id)}
                              className="rounded px-2 py-1 text-xs font-medium text-stone-400 transition-colors hover:bg-red-50 hover:text-red-600"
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
        </div>
      </div>
    </div>
  )
}
