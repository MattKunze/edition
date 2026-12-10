import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type {
  Category,
  SidebarData,
  SidebarFeed,
  SidebarTopic,
  StreamScope,
} from '../api/types'
import { Sidebar, type SidebarProps } from './Sidebar'

const TOPICS: SidebarTopic[] = [
  {
    id: 1,
    slug: 'ai',
    name: 'AI',
    description: 'Machine intelligence',
    unread_count: 3,
    feedback_value: 1,
    is_dimmed: false,
    sort_score: 9,
  },
  {
    id: 2,
    slug: 'climate',
    name: 'Climate',
    description: 'Climate science',
    unread_count: 7,
    feedback_value: 0,
    is_dimmed: false,
    sort_score: 5,
  },
  {
    id: 3,
    slug: 'dimmed-topic',
    name: 'Dimmed Topic',
    description: 'Hidden topic',
    unread_count: 4,
    feedback_value: 0,
    is_dimmed: true,
    sort_score: 100,
  },
  {
    id: 4,
    slug: 'downvoted',
    name: 'Downvoted',
    description: 'Downvoted topic',
    unread_count: 2,
    feedback_value: -1,
    is_dimmed: false,
    sort_score: 50,
  },
  {
    id: 5,
    slug: 'sports',
    name: 'Sports',
    description: 'Sports',
    unread_count: 20,
    feedback_value: 1,
    is_dimmed: false,
    sort_score: 7,
  },
  {
    id: 6,
    slug: 'health',
    name: 'Health',
    description: 'Health',
    unread_count: 9,
    feedback_value: 0,
    is_dimmed: false,
    sort_score: 5,
  },
]

const CATEGORIES: Category[] = [
  { id: 1, name: 'Tech' },
  { id: 2, name: 'News' },
]

const FEEDS: SidebarFeed[] = [
  {
    id: 10,
    kind: 'rss',
    title: 'Ars Technica',
    url: 'https://ars.example.com/feed',
    category_id: 1,
    unread_count: 5,
    error_count: 0,
    paused: false,
  },
  {
    id: 11,
    kind: 'rss',
    title: 'Nature Daily',
    url: 'https://nature.example.com/feed',
    category_name: 'Science',
    unread_count: 2,
    last_error: 'Timeout talking to server',
    error_count: 2,
    paused: false,
  },
  {
    id: 12,
    kind: 'rss',
    title: 'Local Gazette',
    url: 'https://gazette.example.com/feed',
    category_id: 2,
    unread_count: 1,
    error_count: 0,
    paused: true,
  },
  {
    id: 13,
    kind: 'rss',
    title: 'Loose Feed',
    url: 'https://loose.example.com/feed',
    unread_count: 0,
    error_count: 0,
    paused: false,
  },
]

function makeSidebar(overrides: Partial<SidebarData> = {}): SidebarData {
  return {
    all_unread: 42,
    saved_count: 7,
    topics: TOPICS.map((topic) => ({ ...topic })),
    feeds: FEEDS.map((feed) => ({ ...feed })),
    categories: CATEGORIES.map((category) => ({ ...category })),
    ...overrides,
  }
}

function renderSidebar(overrides: Partial<SidebarProps> = {}) {
  const props: SidebarProps = {
    sidebar: makeSidebar(),
    activeScope: 'all' as StreamScope,
    scopeId: null,
    onSelectScope: vi.fn(),
    onTopicFeedback: vi.fn(),
    onAddFeed: vi.fn(),
    ...overrides,
  }
  render(<Sidebar {...props} />)
  return props
}

describe('Sidebar', () => {
  it('shows Front Page as the top scope and selects it', async () => {
    const user = userEvent.setup()
    const props = renderSidebar({ activeScope: 'frontpage' })

    const frontPage = screen.getByTestId('scope-frontpage')
    expect(frontPage).toHaveTextContent('Front Page')
    expect(frontPage).toHaveAttribute('aria-current', 'page')
    expect(screen.getByTestId('scope-all')).not.toHaveAttribute('aria-current')

    await user.click(frontPage)
    expect(props.onSelectScope).toHaveBeenCalledWith('frontpage')
  })

  it('renders All Unread and Saved with counts and selects both scopes', async () => {
    const user = userEvent.setup()
    const props = renderSidebar()

    expect(screen.getByTestId('sidebar')).toBeInTheDocument()
    const allUnread = screen.getByRole('button', { name: 'All Unread 42' })
    const saved = screen.getByRole('button', { name: 'Saved 7' })
    expect(allUnread).toHaveAttribute('aria-current', 'page')
    expect(saved).not.toHaveAttribute('aria-current')

    await user.click(saved)
    expect(props.onSelectScope).toHaveBeenCalledWith('saved')

    await user.click(allUnread)
    expect(props.onSelectScope).toHaveBeenCalledWith('all')
  })

  it('orders active topics by score then unread count and puts muted topics last', () => {
    renderSidebar()

    const rows = screen.getAllByTestId('topic-row')
    expect(rows.map((row) => row.getAttribute('data-topic-id'))).toEqual([
      '1',
      '5',
      '6',
      '2',
      '3',
      '4',
    ])
    expect(rows[0].className).not.toContain('opacity-50')
    expect(rows[4].className).toContain('opacity-50')
    expect(rows[5].className).toContain('opacity-50')
    expect(within(rows[4]).getByText('4')).toBeInTheDocument()
    expect(within(rows[5]).getByText('2')).toBeInTheDocument()
  })

  it('sends the correct next feedback value and does not select the topic', async () => {
    const user = userEvent.setup()
    const props = renderSidebar()

    await user.click(screen.getByRole('button', { name: 'Into AI' }))
    expect(props.onTopicFeedback).toHaveBeenCalledWith(1, 0)
    await user.click(screen.getByRole('button', { name: 'Not into AI' }))
    expect(props.onTopicFeedback).toHaveBeenCalledWith(1, -1)

    await user.click(screen.getByRole('button', { name: 'Into Climate' }))
    expect(props.onTopicFeedback).toHaveBeenCalledWith(2, 1)
    await user.click(screen.getByRole('button', { name: 'Not into Climate' }))
    expect(props.onTopicFeedback).toHaveBeenCalledWith(2, -1)

    await user.click(screen.getByRole('button', { name: 'Into Downvoted' }))
    expect(props.onTopicFeedback).toHaveBeenCalledWith(4, 1)
    await user.click(screen.getByRole('button', { name: 'Not into Downvoted' }))
    expect(props.onTopicFeedback).toHaveBeenCalledWith(4, 0)

    expect(props.onSelectScope).not.toHaveBeenCalled()
  })

  it('keeps feeds collapsed until toggled, then searches and shows feed errors', async () => {
    const user = userEvent.setup()
    renderSidebar()

    const toggle = screen.getByRole('button', { name: 'Feeds' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByLabelText('Search feeds')).not.toBeInTheDocument()

    await user.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    const search = screen.getByLabelText('Search feeds')
    expect(search).toHaveAttribute('placeholder', 'Search feeds')

    const groupHeadings = screen.getAllByRole('heading', { level: 3 })
    expect(groupHeadings.map((heading) => heading.textContent)).toEqual([
      'News',
      'Science',
      'Tech',
      'Uncategorized',
    ])

    const errorBadge = screen.getByTitle('Timeout talking to server')
    expect(errorBadge).toHaveAttribute('aria-label', 'Error: Timeout talking to server')

    await user.type(search, 'nature')
    expect(screen.getByRole('button', { name: /Nature Daily/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Ars Technica/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Loose Feed/ })).not.toBeInTheDocument()

    await user.clear(search)
    expect(screen.getByRole('button', { name: /Ars Technica/ })).toBeInTheDocument()
  })

  it('selects topics, feeds, and triggers Add feed from the Feeds section header without toggling collapse', async () => {
    const user = userEvent.setup()
    const props = renderSidebar({ activeScope: 'topic', scopeId: 1 })

    expect(screen.getByRole('button', { name: 'AI 3' })).toHaveAttribute('aria-current', 'page')
    await user.click(screen.getByRole('button', { name: 'AI 3' }))
    expect(props.onSelectScope).toHaveBeenCalledWith('topic', 1)

    const feedsToggle = screen.getByRole('button', { name: 'Feeds' })
    const addFeedButton = screen.getByRole('button', { name: 'Add feed' })
    expect(feedsToggle).toHaveAttribute('aria-expanded', 'false')
    await user.click(addFeedButton)
    expect(props.onAddFeed).toHaveBeenCalledTimes(1)
    expect(feedsToggle).toHaveAttribute('aria-expanded', 'false')

    await user.click(screen.getByRole('button', { name: 'Feeds' }))
    await user.click(screen.getByRole('button', { name: /Ars Technica/ }))
    expect(props.onSelectScope).toHaveBeenCalledWith('feed', 10)

    expect(screen.queryByRole('button', { name: 'Manage feeds' })).not.toBeInTheDocument()
  })

  it('opens settings from the footer when a handler is provided', async () => {
    const user = userEvent.setup()
    const onOpenSettings = vi.fn()
    renderSidebar({ onOpenSettings })

    const settingsButtons = screen.getAllByRole('button', { name: 'Settings' })
    expect(settingsButtons).toHaveLength(1)
    const [settings] = settingsButtons
    expect(settings).toHaveClass('min-h-[44px]')
    await user.click(settings)
    expect(onOpenSettings).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('button', { name: 'Manage feeds' })).not.toBeInTheDocument()
  })

  it('hides the settings button when no handler is provided', () => {
    renderSidebar()

    expect(screen.queryByRole('button', { name: 'Settings' })).not.toBeInTheDocument()
  })

  it('renders a mobile drawer with a close backdrop', async () => {
    const user = userEvent.setup()
    const onCloseMobile = vi.fn()
    renderSidebar({ mobileOpen: true, onCloseMobile })

    const sidebar = screen.getByTestId('sidebar')
    expect(sidebar).toHaveClass('fixed', 'inset-y-0', 'left-0', 'z-40', 'w-60', 'translate-x-0')
    await user.click(screen.getByRole('button', { name: 'Close sidebar' }))
    expect(onCloseMobile).toHaveBeenCalledTimes(1)
  })

  it('hides the mobile drawer and backdrop when closed', () => {
    renderSidebar()

    expect(screen.getByTestId('sidebar')).toHaveClass('-translate-x-full', 'md:translate-x-0')
    expect(screen.queryByRole('button', { name: 'Close sidebar' })).not.toBeInTheDocument()
  })

  it('shows synced offline story count and triggers manual sync', async () => {
    const user = userEvent.setup()
    const onSyncNow = vi.fn()
    renderSidebar({
      syncMeta: {
        cursor: '2026-11-28T20:00:00Z',
        lastSyncedAt: new Date().toISOString(),
        articleCount: 412,
        clusterCount: 18,
      },
      syncing: false,
      isOffline: false,
      pendingSyncCount: 0,
      onSyncNow,
    })

    expect(screen.getByTestId('sidebar-sync-status')).toHaveTextContent(
      '412 offline · just now',
    )
    const syncButton = screen.getByRole('button', { name: 'Sync offline library' })
    expect(syncButton).toBeEnabled()
    await user.click(syncButton)
    expect(onSyncNow).toHaveBeenCalledTimes(1)
  })

  it('shows Social Links below Saved only when social_connected is true, displays social_unread, and selects social scope', async () => {
    const user = userEvent.setup()
    const disconnected = renderSidebar({
      sidebar: makeSidebar({ social_connected: false, social_unread: 3 }),
    })
    expect(screen.queryByTestId('scope-social')).not.toBeInTheDocument()
    expect(disconnected.onSelectScope).not.toHaveBeenCalled()

    const onSelectScope = vi.fn()
    render(
      <Sidebar
        sidebar={makeSidebar({ social_connected: true, social_unread: 5 })}
        activeScope="social"
        scopeId={null}
        onSelectScope={onSelectScope}
        onTopicFeedback={vi.fn()}
        onAddFeed={vi.fn()}
      />,
    )

    const socialButton = screen.getByTestId('scope-social')
    expect(socialButton).toHaveTextContent('Social Links')
    expect(socialButton).toHaveTextContent('5')
    expect(socialButton).toHaveAttribute('aria-current', 'page')
    expect(screen.getAllByTestId('scope-saved')[1].compareDocumentPosition(socialButton)).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    )

    await user.click(socialButton)
    expect(onSelectScope).toHaveBeenCalledWith('social')
  })

  it('renders per-platform social link feeds inside the Social Links category with unread counts', async () => {
    const user = userEvent.setup()
    const props = renderSidebar({
      sidebar: makeSidebar({
        social_connected: true,
        social_unread: 11,
        categories: [...CATEGORIES, { id: 9, name: 'Social Links' }],
        feeds: [
          ...FEEDS,
          {
            id: 50,
            kind: 'social',
            title: 'X Links',
            url: 'edition://social-links/x',
            category_id: 9,
            category_name: 'Social Links',
            unread_count: 8,
            error_count: 0,
            paused: false,
          },
          {
            id: 51,
            kind: 'social',
            title: 'LinkedIn Links',
            url: 'edition://social-links/linkedin',
            category_id: 9,
            category_name: 'Social Links',
            unread_count: 3,
            error_count: 0,
            paused: false,
          },
        ],
      }),
    })

    await user.click(screen.getByRole('button', { name: 'Feeds' }))
    const groupHeading = screen.getByRole('heading', { level: 3, name: 'Social Links' })
    const group = groupHeading.parentElement!
    expect(within(group).getByRole('button', { name: 'LinkedIn Links 3' })).toBeInTheDocument()
    const xFeedRow = within(group).getByRole('button', { name: 'X Links 8' })
    await user.click(xFeedRow)
    expect(props.onSelectScope).toHaveBeenCalledWith('feed', 50)
  })

  it('hides the Paused badge and dimming for social link feeds even when paused is true', async () => {
    const user = userEvent.setup()
    renderSidebar({
      sidebar: makeSidebar({
        social_connected: true,
        social_unread: 4,
        categories: [...CATEGORIES, { id: 9, name: 'Social Links' }],
        feeds: [
          ...FEEDS,
          {
            id: 50,
            kind: 'social',
            title: 'X Links',
            url: 'edition://social-links/x',
            category_id: 9,
            category_name: 'Social Links',
            unread_count: 4,
            error_count: 0,
            paused: true,
          },
        ],
      }),
    })

    await user.click(screen.getByRole('button', { name: 'Feeds' }))

    const gazetteRow = screen.getByTestId('feed-row-12')
    expect(within(gazetteRow).getByText('Paused')).toBeInTheDocument()
    expect(within(gazetteRow).getByText('Local Gazette')).toHaveClass('text-subtle')

    const xRow = screen.getByTestId('feed-row-50')
    expect(within(xRow).queryByText('Paused')).not.toBeInTheDocument()
    expect(within(xRow).getByText('X Links')).not.toHaveClass('text-subtle')
    expect(xRow).toHaveAccessibleName('X Links 4')
  })
})
