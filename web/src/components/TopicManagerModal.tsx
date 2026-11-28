import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import type { TopicCreateInput, TopicPatch } from '../api/client'
import type { SidebarTopic } from '../api/types'

export interface TopicManagerModalProps {
  open: boolean
  topics: SidebarTopic[]
  initialEditTopicId?: number | null
  onClose: () => void
  onCreateTopic: (input: TopicCreateInput) => Promise<void>
  onUpdateTopic: (id: number, patch: TopicPatch) => Promise<void>
  onDeleteTopic: (id: number) => Promise<void>
}

interface EditDraft {
  name: string
  prompt: string
}

function describeError(error: unknown): string {
  if (error instanceof Error && error.message) return error.message
  return 'Something went wrong. Please try again.'
}

const quietButton =
  'rounded-lg border border-border bg-canvas px-3 py-1.5 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50'

const rowActionButton =
  'rounded-md px-2 py-1 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50'

export function TopicManagerModal({
  open,
  topics,
  initialEditTopicId = null,
  onClose,
  onCreateTopic,
  onUpdateTopic,
  onDeleteTopic,
}: TopicManagerModalProps) {
  const [name, setName] = useState('')
  const [prompt, setPrompt] = useState('')
  const [creating, setCreating] = useState(false)
  const [statusMessage, setStatusMessage] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  const [editingTopicId, setEditingTopicId] = useState<number | null>(null)
  const [draft, setDraft] = useState<EditDraft | null>(null)
  const [saving, setSaving] = useState(false)
  const [confirmingDelete, setConfirmingDelete] = useState<number | null>(null)

  const dialogRef = useRef<HTMLDivElement>(null)
  const nameInputRef = useRef<HTMLInputElement>(null)
  const previousFocusRef = useRef<HTMLElement | null>(null)

  const { customTopics, autoTopics } = useMemo(() => {
    const manual: SidebarTopic[] = []
    const auto: SidebarTopic[] = []
    for (const topic of topics) {
      if (topic.source === 'manual') {
        manual.push(topic)
      } else {
        auto.push(topic)
      }
    }
    manual.sort((a, b) => a.name.localeCompare(b.name))
    auto.sort((a, b) => a.name.localeCompare(b.name))
    return { customTopics: manual, autoTopics: auto }
  }, [topics])

  useEffect(() => {
    if (!open) return
    setError(null)
    setStatusMessage(null)
    setName('')
    setPrompt('')
    setCreating(false)
    setSaving(false)
    setConfirmingDelete(null)

    if (initialEditTopicId != null) {
      const target = topics.find(
        (topic) => topic.id === initialEditTopicId && topic.source === 'manual',
      )
      if (target) {
        setEditingTopicId(target.id)
        setDraft({
          name: target.name,
          prompt: target.prompt || target.description,
        })
        return
      }
    }
    setEditingTopicId(null)
    setDraft(null)
    // Reset only on open or target change so drafts survive sidebar refreshes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, initialEditTopicId])

  useEffect(() => {
    if (!open) return
    previousFocusRef.current =
      document.activeElement instanceof HTMLElement ? document.activeElement : null
    const focusTimer = window.setTimeout(() => {
      if (initialEditTopicId != null) {
        const editInput = dialogRef.current?.querySelector<HTMLElement>(
          '[aria-label="Edit topic name"]',
        )
        if (editInput) {
          editInput.focus()
          return
        }
      }
      nameInputRef.current?.focus()
    }, 0)
    return () => {
      window.clearTimeout(focusTimer)
      previousFocusRef.current?.focus()
      previousFocusRef.current = null
    }
  }, [open, initialEditTopicId])

  useEffect(() => {
    if (!open) return
    const handleKeyDown = (event: KeyboardEvent): void => {
      if (event.key === 'Tab') {
        const container = dialogRef.current
        if (!container) return
        const focusables = Array.from(
          container.querySelectorAll<HTMLElement>(
            'a[href], button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])',
          ),
        )
        if (focusables.length === 0) return
        const first = focusables[0]
        const last = focusables[focusables.length - 1]
        if (event.shiftKey) {
          if (
            document.activeElement === first ||
            !container.contains(document.activeElement)
          ) {
            event.preventDefault()
            last.focus()
          }
        } else if (
          document.activeElement === last ||
          !container.contains(document.activeElement)
        ) {
          event.preventDefault()
          first.focus()
        }
        return
      }
      if (event.key !== 'Escape') return
      event.preventDefault()
      event.stopPropagation()
      if (confirmingDelete !== null) {
        setConfirmingDelete(null)
        return
      }
      if (editingTopicId !== null) {
        setEditingTopicId(null)
        setDraft(null)
        return
      }
      onClose()
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [open, confirmingDelete, editingTopicId, onClose])

  function startEditing(topic: SidebarTopic) {
    setError(null)
    setStatusMessage(null)
    setConfirmingDelete(null)
    setEditingTopicId(topic.id)
    setDraft({
      name: topic.name,
      prompt: topic.prompt || topic.description,
    })
  }

  function stopEditing() {
    setEditingTopicId(null)
    setDraft(null)
  }

  async function handleCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const cleanName = name.trim()
    const cleanPrompt = prompt.trim()
    if (!cleanName) {
      setError('Enter a topic name.')
      return
    }
    if (!cleanPrompt) {
      setError('Describe what posts belong in this topic.')
      return
    }
    setCreating(true)
    setError(null)
    setStatusMessage(null)
    try {
      await onCreateTopic({ name: cleanName, prompt: cleanPrompt })
      setName('')
      setPrompt('')
      setStatusMessage(
        `Created "${cleanName}". Scanning recent posts in the background...`,
      )
      nameInputRef.current?.focus()
    } catch (createError) {
      setError(describeError(createError))
    } finally {
      setCreating(false)
    }
  }

  async function handleSaveEdit(
    topic: SidebarTopic,
    event: FormEvent<HTMLFormElement>,
  ) {
    event.preventDefault()
    if (!draft) return
    const nextName = draft.name.trim()
    const nextPrompt = draft.prompt.trim()
    if (!nextName) {
      setError('Topic name cannot be empty.')
      return
    }
    if (!nextPrompt) {
      setError('Clustering prompt cannot be empty.')
      return
    }
    const patch: TopicPatch = {}
    if (nextName !== topic.name) {
      patch.name = nextName
    }
    const existingPrompt = topic.prompt || topic.description
    if (nextPrompt !== existingPrompt) {
      patch.prompt = nextPrompt
    }
    if (Object.keys(patch).length === 0) {
      stopEditing()
      return
    }

    setSaving(true)
    setError(null)
    setStatusMessage(null)
    try {
      await onUpdateTopic(topic.id, patch)
      stopEditing()
      if (patch.prompt) {
        setStatusMessage(
          `Updated "${nextName}". Rescanning recent posts in the background...`,
        )
      }
    } catch (saveError) {
      setError(describeError(saveError))
    } finally {
      setSaving(false)
    }
  }

  async function handleDelete(topic: SidebarTopic) {
    setError(null)
    setStatusMessage(null)
    try {
      await onDeleteTopic(topic.id)
      setConfirmingDelete(null)
      if (editingTopicId === topic.id) {
        stopEditing()
      }
    } catch (deleteError) {
      setError(describeError(deleteError))
    }
  }

  if (!open) return null

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-ink/35 safe-modal-backdrop backdrop-blur-[2px]"
      onClick={(event) => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="Manage topics"
        className="flex h-full w-full flex-col overflow-hidden bg-canvas safe-modal-sheet shadow-2xl sm:h-[86dvh] sm:max-h-[780px] sm:max-w-2xl sm:rounded-xl sm:border sm:border-border"
      >
        {/* Header */}
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-border px-5 py-3.5">
          <div className="flex items-baseline gap-2.5">
            <h2 className="text-base font-semibold tracking-[-0.015em] text-ink">
              Manage topics
            </h2>
            <span className="text-[13px] tabular-nums text-muted">
              {customTopics.length} custom · {autoTopics.length} discovered
            </span>
          </div>
          <button
            type="button"
            aria-label="Close topic manager"
            onClick={onClose}
            className="flex h-8 w-8 items-center justify-center rounded-lg text-lg leading-none text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt"
          >
            &times;
          </button>
        </div>

        <div className="flex-1 overflow-y-auto">
          {error ? (
            <div
              role="alert"
              className="flex items-center justify-between gap-3 border-b border-red-200 bg-red-50 px-5 py-2.5 text-[13px] font-medium text-crimson"
            >
              <span>{error}</span>
              <button
                type="button"
                aria-label="Dismiss error"
                onClick={() => setError(null)}
                className="rounded px-1.5 py-0.5 text-crimson transition-colors duration-150 hover:bg-red-100"
              >
                &times;
              </button>
            </div>
          ) : null}

          {statusMessage ? (
            <p
              role="status"
              className="border-b border-border bg-cobalt-soft/60 px-5 py-2.5 text-[13px] font-medium text-cobalt"
            >
              {statusMessage}
            </p>
          ) : null}

          {/* Create custom prompt-driven topic */}
          <section
            aria-label="Create custom topic"
            className="border-b border-border bg-surface px-5 py-4"
          >
            <h3 className="text-sm font-semibold text-ink">
              Add a custom topic
            </h3>
            <p className="mt-1 text-[13px] text-muted">
              Describe what belongs in this stream. Edition checks every incoming
              post and scans the last 14 days automatically.
            </p>
            <form onSubmit={(event) => void handleCreate(event)} className="mt-3.5 space-y-3">
              <label className="block text-[13px] font-medium text-prose">
                Topic name
                <input
                  ref={nameInputRef}
                  type="text"
                  aria-label="Topic name"
                  placeholder="e.g. Mechanical keyboards, Outage postmortems"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  className="mt-1 w-full rounded-lg border border-border bg-canvas px-3 py-1.5 text-sm font-normal text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none"
                />
              </label>
              <label className="block text-[13px] font-medium text-prose">
                Clustering prompt
                <textarea
                  aria-label="Clustering prompt"
                  rows={2}
                  placeholder="Include posts about split ergonomic keyboards, QMK or ZMK firmware, custom keycaps, and DIY keyboard builds."
                  value={prompt}
                  onChange={(event) => setPrompt(event.target.value)}
                  className="mt-1 w-full resize-y rounded-lg border border-border bg-canvas px-3 py-2 text-sm font-normal leading-relaxed text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none"
                />
              </label>
              <div className="flex items-center justify-end">
                <button
                  type="submit"
                  disabled={creating}
                  className="rounded-lg bg-cobalt px-3.5 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-hover disabled:cursor-not-allowed disabled:opacity-60"
                >
                  {creating ? 'Creating...' : 'Create topic'}
                </button>
              </div>
            </form>
          </section>

          {/* Custom topics list */}
          <section className="border-b border-border">
            <div className="border-b border-border-subtle px-5 py-2.5">
              <h3 className="text-sm font-semibold text-ink">
                Your custom topics
              </h3>
            </div>
            {customTopics.length === 0 ? (
              <p className="px-5 py-6 text-[13px] text-muted">
                No custom topics yet. Create one above to cluster posts around a
                specific subject or filter.
              </p>
            ) : (
              <ul className="divide-y divide-border-subtle">
                {customTopics.map((topic) => {
                  const editing = editingTopicId === topic.id && draft !== null
                  const confirming = confirmingDelete === topic.id
                  const displayPrompt = topic.prompt || topic.description

                  return (
                    <li key={topic.id} data-testid={`manage-topic-${topic.id}`}>
                      {editing ? (
                        <form
                          onSubmit={(event) => void handleSaveEdit(topic, event)}
                          className="border-l-2 border-l-cobalt bg-surface px-5 py-4"
                        >
                          <label className="block text-[13px] font-medium text-prose">
                            Topic name
                            <input
                              type="text"
                              aria-label="Edit topic name"
                              value={draft.name}
                              onChange={(event) =>
                                setDraft((prev) =>
                                  prev ? { ...prev, name: event.target.value } : prev,
                                )
                              }
                              className="mt-1 w-full rounded-lg border border-border bg-canvas px-3 py-1.5 text-sm font-normal text-ink focus:border-cobalt focus:outline-none"
                            />
                          </label>
                          <label className="mt-3 block text-[13px] font-medium text-prose">
                            Clustering prompt
                            <textarea
                              aria-label="Edit clustering prompt"
                              rows={3}
                              value={draft.prompt}
                              onChange={(event) =>
                                setDraft((prev) =>
                                  prev ? { ...prev, prompt: event.target.value } : prev,
                                )
                              }
                              className="mt-1 w-full resize-y rounded-lg border border-border bg-canvas px-3 py-2 text-sm font-normal leading-relaxed text-ink focus:border-cobalt focus:outline-none"
                            />
                          </label>
                          <div className="mt-3.5 flex flex-wrap items-center justify-between gap-2">
                            <div className="flex items-center gap-2">
                              <button
                                type="submit"
                                disabled={saving}
                                className="rounded-lg bg-cobalt px-3.5 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-hover disabled:cursor-not-allowed disabled:opacity-60"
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
                              {confirming ? (
                                <>
                                  <button
                                    type="button"
                                    aria-label={`Confirm delete ${topic.name}`}
                                    onClick={() => void handleDelete(topic)}
                                    className="rounded-md bg-crimson px-2.5 py-1 text-[13px] font-medium text-white transition-colors duration-150 hover:opacity-90"
                                  >
                                    Confirm
                                  </button>
                                  <button
                                    type="button"
                                    onClick={() => setConfirmingDelete(null)}
                                    className={rowActionButton}
                                  >
                                    Cancel
                                  </button>
                                </>
                              ) : (
                                <button
                                  type="button"
                                  aria-label={`Delete ${topic.name}`}
                                  onClick={() => setConfirmingDelete(topic.id)}
                                  className="rounded-md px-2 py-1 text-[13px] font-medium text-crimson transition-colors duration-150 hover:bg-red-50"
                                >
                                  Delete
                                </button>
                              )}
                            </div>
                          </div>
                        </form>
                      ) : (
                        <div className="flex items-start justify-between gap-4 px-5 py-3.5 transition-colors duration-150 hover:bg-surface/70">
                          <div className="min-w-0 flex-1">
                            <div className="flex items-baseline gap-2">
                              <span
                                aria-hidden="true"
                                className="h-2 w-2 shrink-0 rounded-full bg-cobalt"
                              />
                              <p className="truncate text-sm font-medium text-ink">
                                {topic.name}
                              </p>
                              <span className="shrink-0 text-[13px] tabular-nums text-muted">
                                {topic.unread_count} unread
                              </span>
                            </div>
                            <p className="mt-1 text-[13px] leading-relaxed text-muted">
                              {displayPrompt}
                            </p>
                          </div>
                          <div className="flex shrink-0 items-center gap-1">
                            <button
                              type="button"
                              aria-label={`Edit ${topic.name}`}
                              onClick={() => startEditing(topic)}
                              className={rowActionButton}
                            >
                              Edit
                            </button>
                            {confirming ? (
                              <>
                                <button
                                  type="button"
                                  aria-label={`Confirm delete ${topic.name}`}
                                  onClick={() => void handleDelete(topic)}
                                  className="rounded-md bg-crimson px-2.5 py-1 text-[13px] font-medium text-white transition-colors duration-150 hover:opacity-90"
                                >
                                  Confirm
                                </button>
                                <button
                                  type="button"
                                  onClick={() => setConfirmingDelete(null)}
                                  className={rowActionButton}
                                >
                                  Cancel
                                </button>
                              </>
                            ) : (
                              <button
                                type="button"
                                aria-label={`Delete ${topic.name}`}
                                onClick={() => setConfirmingDelete(topic.id)}
                                className="rounded-md px-2 py-1 text-[13px] font-medium text-subtle transition-colors duration-150 hover:bg-red-50 hover:text-crimson"
                              >
                                Delete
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

          {/* Auto-discovered topics reference */}
          {autoTopics.length > 0 ? (
            <section>
              <div className="border-b border-border-subtle px-5 py-2.5">
                <h3 className="text-sm font-semibold text-ink">
                  Auto-discovered topics
                </h3>
                <p className="mt-0.5 text-[13px] text-muted">
                  Maintained automatically from your recent feeds. Use + and
                  &minus; in the sidebar to tune them.
                </p>
              </div>
              <ul className="divide-y divide-border-subtle">
                {autoTopics.map((topic) => (
                  <li
                    key={topic.id}
                    data-testid={`auto-topic-${topic.id}`}
                    className="flex items-baseline justify-between gap-4 px-5 py-2.5"
                  >
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-sm font-medium text-prose">
                        {topic.name}
                      </p>
                      {topic.description ? (
                        <p className="mt-0.5 truncate text-[13px] text-muted">
                          {topic.description}
                        </p>
                      ) : null}
                    </div>
                    <span className="shrink-0 text-[13px] tabular-nums text-subtle">
                      {topic.unread_count}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
        </div>
      </div>
    </div>
  )
}
