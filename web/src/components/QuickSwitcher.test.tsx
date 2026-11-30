import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { SidebarFeed, SidebarTopic } from '../api/types'
import { QuickSwitcher } from './QuickSwitcher'
import type { QuickSwitcherProps } from './QuickSwitcher'

function topic(id: number, name: string): SidebarTopic {
  return {
    id,
    slug: name.toLowerCase().replace(/\s+/g, '-'),
    name,
    description: `${name} description`,
    unread_count: 1,
    feedback_value: 0,
    is_dimmed: false,
    sort_score: 0,
  }
}

function feed(id: number, title: string): SidebarFeed {
  return {
    id,
    kind: 'rss',
    title,
    url: `https://example.com/feed/${id}`,
    unread_count: 1,
    error_count: 0,
    paused: false,
  }
}

const topics = [
  topic(1, 'Photography'),
  topic(2, 'Politics'),
  topic(3, 'Technology'),
  topic(4, 'Space'),
  topic(5, 'Astronomy'),
]
const feeds = [feed(10, 'Photography Weekly'), feed(11, 'Astronomy Now'), feed(12, 'CSS Tricks')]

const photography = topics[0]
const politics = topics[1]
const cssTricks = feeds[2]

function renderSwitcher(overrides: Partial<QuickSwitcherProps> = {}): QuickSwitcherProps {
  const props: QuickSwitcherProps = {
    open: true,
    topics,
    feeds,
    onClose: vi.fn(),
    onSelectTopic: vi.fn(),
    onSelectFeed: vi.fn(),
    ...overrides,
  }
  render(<QuickSwitcher {...props} />)
  return props
}

function searchInput(): HTMLElement {
  return screen.getByLabelText('Search topics and feeds')
}

describe('QuickSwitcher', () => {
  it('renders nothing when closed', () => {
    renderSwitcher({ open: false })

    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.queryByLabelText('Search topics and feeds')).toBeNull()
  })

  it('renders a dialog with an auto-focused search input and every topic and feed', () => {
    renderSwitcher()

    const dialog = screen.getByRole('dialog', { name: 'Quick switcher' })
    expect(dialog).toHaveAttribute('aria-modal', 'true')

    const input = searchInput()
    expect(input).toHaveAttribute('placeholder', 'Jump to a topic or feed...')
    expect(input).toHaveFocus()

    expect(screen.getByText('Topics')).toBeInTheDocument()
    expect(screen.getByText('Feeds')).toBeInTheDocument()
    expect(screen.getAllByRole('option')).toHaveLength(topics.length + feeds.length)
  })

  it('filters topics and feeds by a fuzzy subsequence query', () => {
    renderSwitcher()

    fireEvent.change(searchInput(), { target: { value: 'phtg' } })

    expect(screen.getByRole('option', { name: 'Photography' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Photography Weekly' })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: 'Politics' })).toBeNull()
    expect(screen.queryByRole('option', { name: 'Technology' })).toBeNull()
    expect(screen.queryByRole('option', { name: 'Space' })).toBeNull()
    expect(screen.queryByRole('option', { name: 'Astronomy' })).toBeNull()
  })

  it('matches case-insensitively', () => {
    renderSwitcher()

    fireEvent.change(searchInput(), { target: { value: 'PHOTO' } })

    expect(screen.getByRole('option', { name: 'Photography' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Photography Weekly' })).toBeInTheDocument()
  })

  it('ranks prefix matches before earlier and later subsequence matches', () => {
    renderSwitcher()

    fireEvent.change(searchInput(), { target: { value: 's' } })

    const names = screen.getAllByRole('option').map((option) => option.textContent)
    expect(names).toEqual(['Space', 'Astronomy', 'Politics', 'Astronomy Now', 'CSS Tricks'])
  })

  it('ArrowDown moves the active option and Enter selects it', () => {
    const props = renderSwitcher()
    const input = searchInput()

    expect(screen.getByRole('option', { name: 'Photography' })).toHaveAttribute('aria-selected', 'true')

    fireEvent.keyDown(input, { key: 'ArrowDown' })

    const politicsOption = screen.getByRole('option', { name: 'Politics' })
    expect(politicsOption).toHaveAttribute('aria-selected', 'true')
    expect(politicsOption).toHaveAttribute('data-active', 'true')
    expect(screen.getByRole('option', { name: 'Photography' })).toHaveAttribute('aria-selected', 'false')

    fireEvent.keyDown(input, { key: 'Enter' })

    expect(props.onSelectTopic).toHaveBeenCalledTimes(1)
    expect(props.onSelectTopic).toHaveBeenCalledWith(politics)
    expect(props.onSelectFeed).not.toHaveBeenCalled()
  })

  it('ArrowUp wraps to the last option and Enter selects a feed', () => {
    const props = renderSwitcher()

    fireEvent.keyDown(searchInput(), { key: 'ArrowUp' })

    expect(screen.getByRole('option', { name: 'CSS Tricks' })).toHaveAttribute('aria-selected', 'true')

    fireEvent.keyDown(searchInput(), { key: 'Enter' })

    expect(props.onSelectFeed).toHaveBeenCalledTimes(1)
    expect(props.onSelectFeed).toHaveBeenCalledWith(cssTricks)
    expect(props.onSelectTopic).not.toHaveBeenCalled()
  })

  it('selects a topic on click', () => {
    const props = renderSwitcher()

    fireEvent.click(screen.getByRole('option', { name: 'Photography' }))

    expect(props.onSelectTopic).toHaveBeenCalledWith(photography)
  })

  it('Escape closes the switcher', () => {
    const props = renderSwitcher()

    fireEvent.keyDown(searchInput(), { key: 'Escape' })

    expect(props.onClose).toHaveBeenCalledTimes(1)
  })

  it('shows No matches when nothing matches', () => {
    renderSwitcher()

    fireEvent.change(searchInput(), { target: { value: 'qqqq' } })

    expect(screen.getByText('No matches')).toBeInTheDocument()
    expect(screen.queryAllByRole('option')).toHaveLength(0)
  })
})

describe('QuickSwitcher URL capture', () => {
  function renderSaveSwitcher(overrides: Partial<QuickSwitcherProps> = {}) {
    const onSaveUrl = vi.fn()
    const props = renderSwitcher({ onSaveUrl, ...overrides })
    return { props, onSaveUrl }
  }

  function saveOption(): HTMLElement {
    return screen.getByRole('option', { name: /Save URL to Edition/ })
  }

  it('prepends a trimmed Save URL entry for a pasted https URL', () => {
    renderSaveSwitcher()

    fireEvent.change(searchInput(), {
      target: { value: '  https://example.com/story?id=1  ' },
    })

    const option = saveOption()
    expect(option).toHaveAttribute('aria-selected', 'true')
    expect(option).toHaveTextContent('Save URL to Edition')
    expect(option).toHaveTextContent('https://example.com/story?id=1')
    expect(screen.getAllByRole('option')[0]).toBe(option)
  })

  it('saves on Enter and closes the switcher', () => {
    const { props, onSaveUrl } = renderSaveSwitcher()

    fireEvent.change(searchInput(), {
      target: { value: 'https://example.com/story' },
    })
    fireEvent.keyDown(searchInput(), { key: 'Enter' })

    expect(onSaveUrl).toHaveBeenCalledTimes(1)
    expect(onSaveUrl).toHaveBeenCalledWith('https://example.com/story')
    expect(props.onClose).toHaveBeenCalledTimes(1)
    expect(props.onSelectTopic).not.toHaveBeenCalled()
    expect(props.onSelectFeed).not.toHaveBeenCalled()
  })

  it('recognizes an http URL and saves it on click', () => {
    const { props, onSaveUrl } = renderSaveSwitcher()

    fireEvent.change(searchInput(), {
      target: { value: 'http://localhost:8080/items/42' },
    })
    fireEvent.click(saveOption())

    expect(onSaveUrl).toHaveBeenCalledWith('http://localhost:8080/items/42')
    expect(props.onClose).toHaveBeenCalledTimes(1)
    expect(props.onSelectTopic).not.toHaveBeenCalled()
    expect(props.onSelectFeed).not.toHaveBeenCalled()
  })

  it('keeps a fetched save URL active after the entries list changes', () => {
    const { onSaveUrl } = renderSaveSwitcher()

    fireEvent.change(searchInput(), {
      target: { value: 'https://example.com/story' },
    })
    fireEvent.keyDown(searchInput(), { key: 'ArrowDown' })
    fireEvent.keyDown(searchInput(), { key: 'ArrowUp' })

    expect(saveOption()).toHaveAttribute('aria-selected', 'true')
    fireEvent.keyDown(searchInput(), { key: 'Enter' })
    expect(onSaveUrl).toHaveBeenCalledWith('https://example.com/story')
  })

  it('offsets topic highlighting by the save entry and Enter selects the highlighted topic', () => {
    const url = 'https://photography.example/story'
    const urlTopic = topic(90, `${url} topic`)
    const { props } = renderSaveSwitcher({ topics: [urlTopic], feeds: [] })

    fireEvent.change(searchInput(), {
      target: { value: url },
    })
    fireEvent.keyDown(searchInput(), { key: 'ArrowDown' })

    expect(screen.getByRole('option', { name: urlTopic.name })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    fireEvent.keyDown(searchInput(), { key: 'Enter' })
    expect(props.onSelectTopic).toHaveBeenCalledWith(urlTopic)
  })

  it('offsets feed highlighting by the save entry and matched topics', () => {
    const url = 'https://css.example/story'
    const urlTopic = topic(91, `${url} topic`)
    const urlFeed = feed(92, `${url} feed`)
    const { props } = renderSaveSwitcher({ topics: [urlTopic], feeds: [urlFeed] })

    fireEvent.change(searchInput(), {
      target: { value: url },
    })
    fireEvent.keyDown(searchInput(), { key: 'ArrowDown' })
    expect(screen.getByRole('option', { name: urlTopic.name })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    fireEvent.keyDown(searchInput(), { key: 'ArrowDown' })

    expect(screen.getByRole('option', { name: urlFeed.title })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    fireEvent.keyDown(searchInput(), { key: 'Enter' })
    expect(props.onSelectFeed).toHaveBeenCalledWith(urlFeed)
  })

  it('does not offer the save entry without an onSaveUrl callback', () => {
    renderSwitcher()

    fireEvent.change(searchInput(), {
      target: { value: 'https://example.com/story' },
    })

    expect(screen.queryByText('Save URL to Edition')).not.toBeInTheDocument()
  })

  it('still filters topics and feeds for a non-URL query', () => {
    renderSaveSwitcher()

    fireEvent.change(searchInput(), { target: { value: 'phtg' } })

    expect(screen.getByRole('option', { name: 'Photography' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Photography Weekly' })).toBeInTheDocument()
    expect(screen.queryByText('Save URL to Edition')).not.toBeInTheDocument()
  })

  it('does not treat a URL containing whitespace as a save entry', () => {
    renderSaveSwitcher()

    fireEvent.change(searchInput(), {
      target: { value: 'https://example.com/two words' },
    })

    expect(screen.queryByText('Save URL to Edition')).not.toBeInTheDocument()
  })

  it('hints that a URL can be pasted when capture is available', () => {
    renderSaveSwitcher()

    expect(searchInput()).toHaveAttribute(
      'placeholder',
      'Jump to a topic or feed, or paste a URL...',
    )
  })
})
