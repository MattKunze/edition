import { useState, type FormEvent, type JSX } from 'react'
import type { SaveUrlInput, SaveUrlResult } from '../api/types'

export interface SaveUrlBarProps {
  isOffline?: boolean
  onSaveUrl: (input: SaveUrlInput) => Promise<SaveUrlResult>
}

const INVALID_URL_MESSAGE = 'Enter a full URL starting with http:// or https://.'
const GENERIC_ERROR_MESSAGE = 'Could not save that URL. Try again.'
const fieldClass = 'min-h-[44px] min-w-0 rounded-lg border border-border bg-canvas px-3 text-sm text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none sm:min-h-[34px]'
const secondaryButtonClass = 'inline-flex min-h-[44px] shrink-0 items-center rounded-lg border border-border bg-canvas px-2.5 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[34px]'
const primaryButtonClass = 'inline-flex min-h-[44px] shrink-0 items-center rounded-lg bg-cobalt-fill px-3.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-[34px]'

function validUrl(raw: string): string | null {
  const trimmed = raw.trim()
  if (!/^https?:\/\//i.test(trimmed)) return null
  try {
    const parsed = new URL(trimmed)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:' ? trimmed : null
  } catch { return null }
}

function errorText(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback
}

export function SaveUrlBar({ isOffline = false, onSaveUrl }: SaveUrlBarProps): JSX.Element {
  const [url, setUrl] = useState('')
  const [note, setNote] = useState('')
  const [noteOpen, setNoteOpen] = useState(false)
  const [pending, setPending] = useState(false)
  const [status, setStatus] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  async function handleSubmit(event: FormEvent<HTMLFormElement>): Promise<void> {
    event.preventDefault()
    if (pending || isOffline) return
    const target = validUrl(url)
    if (target === null) {
      setStatus(null)
      setError(INVALID_URL_MESSAGE)
      return
    }
    setPending(true)
    setError(null)
    setStatus('Saving & extracting...')
    try {
      const result = await onSaveUrl({ url: target, note: note.trim() || undefined, saved_via: 'web' })
      setUrl('')
      setNote('')
      setNoteOpen(false)
      setStatus(result.deduplicated ? 'Already saved — moved to top' : 'Saved')
    } catch (submitError) {
      setStatus(null)
      setError(errorText(submitError, GENERIC_ERROR_MESSAGE))
    } finally {
      setPending(false)
    }
  }

  return (
    <section aria-label="Save a URL" className="mx-auto w-full min-w-0 max-w-[780px] safe-px-stream pt-3 pb-2">
      <form noValidate onSubmit={handleSubmit} className="min-w-0 rounded-xl border border-border bg-surface/40 p-2 shadow-[0_1px_2px_rgba(17,19,24,0.04)] dark:shadow-[0_1px_2px_rgba(0,0,0,0.45)] sm:p-2.5">
        <div className="flex min-w-0 items-center gap-2">
          <input type="url" aria-label="Save URL" placeholder="Paste a URL to read later..." value={url}
            disabled={pending || isOffline}
            onChange={(event) => { setUrl(event.target.value); if (error) setError(null) }}
            className={`${fieldClass} flex-1`} />
          <button type="button" aria-expanded={noteOpen} disabled={pending || isOffline} onClick={() => setNoteOpen((current) => !current)} className={secondaryButtonClass}>+ Note</button>
          <button type="submit" disabled={pending || isOffline} className={primaryButtonClass}>Save</button>
        </div>
        {noteOpen ? <input type="text" aria-label="Personal note" placeholder="Optional note..." value={note} disabled={pending} onChange={(event) => setNote(event.target.value)} className={`${fieldClass} mt-2 w-full`} /> : null}
        {status ? <p role="status" className="mt-1.5 px-0.5 text-[13px] leading-[1.45] text-muted">{status}</p> : null}
        {error ? <p role="alert" className="mt-1.5 px-0.5 text-[13px] leading-[1.45] text-crimson">{error}</p> : null}
        {isOffline ? <p role="status" className="mt-1.5 px-0.5 text-[13px] leading-[1.45] text-muted">Connect to save new URLs</p> : null}
      </form>
    </section>
  )
}
