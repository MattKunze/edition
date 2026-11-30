import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { Article, SaveUrlResult } from '../api/types'
import { SaveUrlBar } from './SaveUrlBar'
import type { SaveUrlBarProps } from './SaveUrlBar'

function article(): Article {
  return {
    id: 1,
    feed_id: 1,
    feed_title: 'Example',
    guid: 'https://example.com/story',
    url: 'https://example.com/story',
    title: 'Story',
    published_at: '2026-11-30T10:00:00Z',
    fetched_at: '2026-11-30T10:00:00Z',
    is_read: false,
    is_saved: true,
    is_dimmed: false,
    affinity_score: 0,
    feedback_value: 0,
    topics: [],
  }
}

function savedResult(overrides: Partial<SaveUrlResult> = {}): SaveUrlResult {
  return { article: article(), created: true, deduplicated: false, ...overrides }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

function renderBar(overrides: Partial<SaveUrlBarProps> = {}) {
  const props: SaveUrlBarProps = {
    onSaveUrl: vi.fn().mockResolvedValue(savedResult()),
    ...overrides,
  }
  render(<SaveUrlBar {...props} />)
  return props
}

function urlInput(): HTMLElement {
  return screen.getByLabelText('Save URL')
}

describe('SaveUrlBar', () => {
  it('renders a URL field, a hidden note field, and the Save button', () => {
    renderBar()

    const input = urlInput()
    expect(input).toHaveAttribute('type', 'url')
    expect(input).toHaveAttribute('placeholder', 'Paste a URL to read later...')
    expect(input).toHaveValue('')

    const noteToggle = screen.getByRole('button', { name: '+ Note' })
    expect(noteToggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByLabelText('Personal note')).not.toBeInTheDocument()

    const save = screen.getByRole('button', { name: 'Save' })
    expect(save).toHaveAttribute('type', 'submit')
    expect(save.className).toContain('min-h-[44px]')
    expect(save.className).toContain('sm:min-h-[34px]')
  })

  it('reveals and hides the optional note field', async () => {
    const user = userEvent.setup()
    renderBar()

    const noteToggle = screen.getByRole('button', { name: '+ Note' })
    await user.click(noteToggle)

    expect(noteToggle).toHaveAttribute('aria-expanded', 'true')
    const note = screen.getByLabelText('Personal note')
    expect(note).toHaveAttribute('placeholder', 'Optional note...')

    await user.click(noteToggle)
    expect(noteToggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByLabelText('Personal note')).not.toBeInTheDocument()
  })

  it('rejects a URL without an http or https scheme without submitting', async () => {
    const user = userEvent.setup()
    const props = renderBar()

    await user.type(urlInput(), 'example.com/story')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Enter a full URL starting with http:// or https://.',
    )
    expect(props.onSaveUrl).not.toHaveBeenCalled()
    expect(urlInput()).toHaveValue('example.com/story')
  })

  it('rejects a non-http scheme', async () => {
    const user = userEvent.setup()
    const props = renderBar()

    await user.type(urlInput(), 'ftp://example.com/story')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Enter a full URL starting with http:// or https://.',
    )
    expect(props.onSaveUrl).not.toHaveBeenCalled()
  })

  it('trims the URL and note and submits them as a web save', async () => {
    const user = userEvent.setup()
    const props = renderBar()

    await user.type(urlInput(), '  https://example.com/story  ')
    await user.click(screen.getByRole('button', { name: '+ Note' }))
    await user.type(screen.getByLabelText('Personal note'), '  Read this later  ')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(props.onSaveUrl).toHaveBeenCalledTimes(1))
    const payload = vi.mocked(props.onSaveUrl).mock.calls[0][0]
    expect(payload.url).toBe('https://example.com/story')
    expect(payload.note).toBe('Read this later')
    expect(payload.saved_via).toBe('web')
  })

  it('omits the note when it is blank', async () => {
    const user = userEvent.setup()
    const props = renderBar()

    await user.type(urlInput(), 'http://example.com/story')
    await user.click(screen.getByRole('button', { name: '+ Note' }))
    await user.type(screen.getByLabelText('Personal note'), '   ')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(props.onSaveUrl).toHaveBeenCalledTimes(1))
    const payload = vi.mocked(props.onSaveUrl).mock.calls[0][0]
    expect(payload.url).toBe('http://example.com/story')
    expect(payload.note).toBeUndefined()
    expect(payload.saved_via).toBe('web')
  })

  it('shows a pending status and disables Save while the save is in flight', async () => {
    const user = userEvent.setup()
    const pending = deferred<SaveUrlResult>()
    const props = renderBar({ onSaveUrl: vi.fn().mockReturnValue(pending.promise) })

    await user.type(urlInput(), 'https://example.com/story')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(props.onSaveUrl).toHaveBeenCalledTimes(1)
    expect(screen.getByRole('status')).toHaveTextContent('Saving & extracting...')
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()

    await act(async () => {
      pending.resolve(savedResult())
      await pending.promise
    })

    expect(screen.getByRole('status')).toHaveTextContent('Saved')
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('disables the URL and note inputs while a save is in flight', async () => {
    const user = userEvent.setup()
    const pending = deferred<SaveUrlResult>()
    renderBar({ onSaveUrl: vi.fn().mockReturnValue(pending.promise) })

    await user.type(urlInput(), 'https://example.com/story')
    await user.click(screen.getByRole('button', { name: '+ Note' }))
    await user.type(screen.getByLabelText('Personal note'), 'A note')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(urlInput()).toBeDisabled()
    expect(screen.getByLabelText('Personal note')).toBeDisabled()
    expect(screen.getByRole('button', { name: '+ Note' })).toBeDisabled()

    await act(async () => {
      pending.resolve(savedResult())
      await pending.promise
    })

    expect(urlInput()).toBeEnabled()
  })

  it('clears the form and collapses the note after a successful save', async () => {
    const user = userEvent.setup()
    renderBar()

    await user.type(urlInput(), 'https://example.com/story')
    await user.click(screen.getByRole('button', { name: '+ Note' }))
    await user.type(screen.getByLabelText('Personal note'), 'A note')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText('Saved')).toBeInTheDocument()
    expect(urlInput()).toHaveValue('')
    expect(screen.queryByLabelText('Personal note')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '+ Note' })).toHaveAttribute(
      'aria-expanded',
      'false',
    )
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('reports when the URL was already saved', async () => {
    const user = userEvent.setup()
    const props = renderBar({
      onSaveUrl: vi.fn().mockResolvedValue(savedResult({ created: false, deduplicated: true })),
    })

    await user.type(urlInput(), 'https://example.com/story')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByText('Already saved — moved to top')).toBeInTheDocument()
    expect(urlInput()).toHaveValue('')
    expect(props.onSaveUrl).toHaveBeenCalledTimes(1)
  })

  it('shows the rejection message and keeps the typed URL', async () => {
    const user = userEvent.setup()
    renderBar({
      onSaveUrl: vi.fn().mockRejectedValueOnce(new Error('Extraction failed')),
    })

    await user.type(urlInput(), 'https://example.com/story')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Extraction failed')
    expect(urlInput()).toHaveValue('https://example.com/story')
    expect(screen.queryByText('Saved')).not.toBeInTheDocument()
  })

  it('falls back to a generic error for a non-Error rejection', async () => {
    const user = userEvent.setup()
    renderBar({ onSaveUrl: vi.fn().mockRejectedValueOnce('nope') })

    await user.type(urlInput(), 'https://example.com/story')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not save that URL. Try again.',
    )
    expect(urlInput()).toHaveValue('https://example.com/story')
  })

  it('disables Save and explains that a connection is required while offline', async () => {
    const user = userEvent.setup()
    const props = renderBar({ isOffline: true })

    expect(screen.getByText('Connect to save new URLs')).toBeInTheDocument()
    expect(urlInput()).toBeDisabled()
    expect(screen.getByRole('button', { name: '+ Note' })).toBeDisabled()
    const save = screen.getByRole('button', { name: 'Save' })
    expect(save).toBeDisabled()

    await user.click(save)

    expect(props.onSaveUrl).not.toHaveBeenCalled()
  })
})
