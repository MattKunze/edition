import { useEffect, useState, type ChangeEvent, type FormEvent } from 'react'
import type { Category, DiscoveredFeed, SidebarFeed } from '../api/types'

export interface FeedManagerActions {
  onDiscover: (url: string) => Promise<DiscoveredFeed[]>
  onCreateFeed: (input: {
    url: string
    title?: string
    category_id?: number | null
  }) => Promise<void>
  onUpdateFeed: (
    id: number,
    patch: { title?: string; paused?: boolean; category_id?: number | null },
  ) => Promise<void>
  onDeleteFeed: (id: number) => Promise<void>
  onImportOPML: (file: File) => Promise<void>
}

export interface FeedManagerModalProps extends FeedManagerActions {
  open: boolean
  feeds: SidebarFeed[]
  categories: Category[]
  onClose: () => void
  exportOPMLUrl?: string
}

function describeError(error: unknown): string {
  if (error instanceof Error && error.message) return error.message
  return 'Something went wrong. Please try again.'
}

function categoryLabel(feed: SidebarFeed, categories: Category[]): string {
  return (
    feed.category_name ??
    categories.find((category) => category.id === feed.category_id)?.name ??
    'Uncategorized'
  )
}

const secondaryButton =
  'rounded-md border border-stone-300 bg-white px-2.5 py-1 text-xs font-medium text-stone-700 transition-colors hover:bg-stone-100 disabled:cursor-not-allowed disabled:opacity-50'

export function FeedManagerModal({
  open,
  feeds,
  categories,
  onClose,
  exportOPMLUrl,
  onDiscover,
  onCreateFeed,
  onUpdateFeed,
  onDeleteFeed,
  onImportOPML,
}: FeedManagerModalProps) {
  const [url, setUrl] = useState('')
  const [candidates, setCandidates] = useState<DiscoveredFeed[]>([])
  const [discovering, setDiscovering] = useState(false)
  const [subscribed, setSubscribed] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [renameDrafts, setRenameDrafts] = useState<Record<number, string>>({})
  const [confirmingDelete, setConfirmingDelete] = useState<number | null>(null)

  useEffect(() => {
    if (!open) return
    setError(null)
    setCandidates([])
    setDiscovering(false)
    setSubscribed(false)
    setUrl('')
    setConfirmingDelete(null)
  }, [open])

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
      await onCreateFeed({ url: candidate.url, title: candidate.title })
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

  async function handleRename(feed: SidebarFeed) {
    const title = (renameDrafts[feed.id] ?? feed.title).trim()
    if (!title) return
    setError(null)
    try {
      await onUpdateFeed(feed.id, { title })
    } catch (renameError) {
      setError(describeError(renameError))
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
    } catch (deleteError) {
      setError(describeError(deleteError))
    }
  }

  if (!open) return null

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-stone-900/40 p-4">
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Manage feeds"
        className="flex max-h-[90vh] w-full max-w-2xl flex-col overflow-hidden rounded-lg border border-stone-200 bg-white shadow-xl"
      >
        <div className="flex items-center justify-between border-b border-stone-200 px-5 py-3">
          <h2 className="text-lg font-semibold text-stone-900">Manage feeds</h2>
          <button
            type="button"
            aria-label="Close feed manager"
            onClick={onClose}
            className="flex h-7 w-7 items-center justify-center rounded text-lg leading-none text-stone-500 transition-colors hover:bg-stone-100 hover:text-stone-800"
          >
            &times;
          </button>
        </div>

        <div className="flex-1 overflow-y-auto px-5 py-4">
          {error ? (
            <p
              role="alert"
              className="mb-3 rounded-md border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700"
            >
              {error}
            </p>
          ) : null}

          <section>
            <h3 className="text-sm font-semibold text-stone-900">Add a feed</h3>
            <form onSubmit={handleDiscover} className="mt-2 flex gap-2">
              <input
                type="text"
                aria-label="Feed or site URL"
                placeholder="https://example.com/feed"
                value={url}
                onChange={(event) => setUrl(event.target.value)}
                className="min-w-0 flex-1 rounded-md border border-stone-300 bg-white px-3 py-1.5 text-sm text-stone-800 placeholder:text-stone-400 focus:border-stone-400 focus:outline-none"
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
              <p role="status" className="mt-2 text-sm font-medium text-green-700">
                Subscribed!
              </p>
            ) : null}

            {candidates.length > 0 ? (
              <ul className="mt-2 space-y-1">
                {candidates.map((candidate) => (
                  <li key={candidate.url}>
                    <button
                      type="button"
                      aria-label={`Subscribe to ${candidate.title || candidate.url}`}
                      onClick={() => handleSubscribe(candidate)}
                      className="flex w-full items-center justify-between gap-3 rounded-md border border-stone-200 px-3 py-2 text-left text-sm text-stone-800 transition-colors hover:border-stone-300 hover:bg-stone-50"
                    >
                      <span className="min-w-0 truncate">
                        Subscribe to {candidate.title || candidate.url}
                      </span>
                      <span className="shrink-0 text-xs text-stone-500">{candidate.url}</span>
                    </button>
                  </li>
                ))}
              </ul>
            ) : null}
          </section>

          <section className="mt-5 border-t border-stone-200 pt-4">
            <h3 className="text-sm font-semibold text-stone-900">OPML</h3>
            <div className="mt-2 flex flex-wrap items-center gap-3">
              <input
                type="file"
                aria-label="OPML file"
                accept=".opml,.xml,text/xml,application/xml"
                onChange={handleImport}
                className="text-xs text-stone-600 file:mr-2 file:rounded-md file:border file:border-stone-300 file:bg-white file:px-2 file:py-1 file:text-xs file:font-medium file:text-stone-700 hover:file:bg-stone-100"
              />
              <a
                href={exportOPMLUrl ?? '/api/feeds/opml'}
                download
                className="rounded-md border border-stone-300 bg-white px-2.5 py-1 text-xs font-medium text-stone-700 transition-colors hover:bg-stone-100"
              >
                Export OPML
              </a>
            </div>
          </section>

          <section className="mt-5 border-t border-stone-200 pt-4">
            <h3 className="text-sm font-semibold text-stone-900">Your feeds</h3>
            {feeds.length === 0 ? (
              <p className="mt-2 text-sm text-stone-500">No feeds yet.</p>
            ) : (
              <ul className="mt-2 divide-y divide-stone-100">
                {feeds.map((feed) => {
                  const confirming = confirmingDelete === feed.id
                  return (
                    <li key={feed.id} data-testid={`manage-feed-${feed.id}`} className="py-3">
                      <div className="flex items-start justify-between gap-3">
                        <div className="min-w-0">
                          <p className="truncate text-sm font-medium text-stone-900">
                            {feed.title}
                          </p>
                          <p className="truncate text-xs text-stone-500">{feed.url}</p>
                          <p className="truncate text-xs text-stone-400">
                            {categoryLabel(feed, categories)}
                          </p>
                        </div>
                        <div className="flex shrink-0 gap-1">
                          <button
                            type="button"
                            aria-label={`${feed.paused ? 'Resume' : 'Pause'} ${feed.title}`}
                            onClick={() => handleTogglePause(feed)}
                            className={secondaryButton}
                          >
                            {feed.paused ? 'Resume' : 'Pause'}
                          </button>
                          {confirming ? (
                            <>
                              <button
                                type="button"
                                aria-label={`Confirm unsubscribe ${feed.title}`}
                                onClick={() => handleDelete(feed)}
                                className="rounded-md bg-red-600 px-2.5 py-1 text-xs font-medium text-white transition-colors hover:bg-red-700"
                              >
                                Confirm
                              </button>
                              <button
                                type="button"
                                aria-label={`Cancel unsubscribe ${feed.title}`}
                                onClick={() => setConfirmingDelete(null)}
                                className={secondaryButton}
                              >
                                Cancel
                              </button>
                            </>
                          ) : (
                            <button
                              type="button"
                              aria-label={`Unsubscribe ${feed.title}`}
                              onClick={() => setConfirmingDelete(feed.id)}
                              className={secondaryButton}
                            >
                              Unsubscribe
                            </button>
                          )}
                        </div>
                      </div>

                      <form
                        className="mt-2 flex gap-2"
                        onSubmit={(event) => {
                          event.preventDefault()
                          handleRename(feed)
                        }}
                      >
                        <input
                          type="text"
                          aria-label={`Rename ${feed.title}`}
                          value={renameDrafts[feed.id] ?? feed.title}
                          onChange={(event) =>
                            setRenameDrafts((previous) => ({
                              ...previous,
                              [feed.id]: event.target.value,
                            }))
                          }
                          className="min-w-0 flex-1 rounded-md border border-stone-300 bg-white px-2 py-1 text-sm text-stone-800 focus:border-stone-400 focus:outline-none"
                        />
                        <button type="submit" className={secondaryButton}>
                          Save name
                        </button>
                      </form>
                    </li>
                  )
                })}
              </ul>
            )}
          </section>
        </div>
      </div>
    </div>
  )
}
