import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type {
  Category,
  DiscoveredFeed,
  SidebarData,
  SidebarFeed,
  SidebarTopic,
  StreamScope,
} from '../api/types'
import { FeedManagerModal, type FeedManagerModalProps } from './FeedManagerModal'
import { Sidebar, type SidebarProps } from './Sidebar'
import { TopicPills } from './TopicPills'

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

function makeActions() {
  return {
    onDiscover: vi.fn<(url: string) => Promise<DiscoveredFeed[]>>(async () => []),
    onCreateFeed: vi.fn<
      (input: { url: string; title?: string; category_id?: number | null }) => Promise<void>
    >(async () => {}),
    onUpdateFeed: vi.fn<
      (id: number, patch: { title?: string; paused?: boolean; category_id?: number | null }) => Promise<void>
    >(async () => {}),
    onDeleteFeed: vi.fn<(id: number) => Promise<void>>(async () => {}),
    onImportOPML: vi.fn<(file: File) => Promise<void>>(async () => {}),
  }
}

function renderModal(overrides: Partial<FeedManagerModalProps> = {}) {
  const actions = makeActions()
  const props: FeedManagerModalProps = {
    ...actions,
    open: true,
    feeds: makeSidebar().feeds,
    categories: makeSidebar().categories,
    onClose: vi.fn(),
    ...overrides,
  }
  render(<FeedManagerModal {...props} />)
  return { actions, props }
}

describe('Sidebar', () => {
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

  it('selects topics, feeds, and add feed from the rail', async () => {
    const user = userEvent.setup()
    const props = renderSidebar({ activeScope: 'topic', scopeId: 1 })

    expect(screen.getByRole('button', { name: 'AI 3' })).toHaveAttribute('aria-current', 'page')
    await user.click(screen.getByRole('button', { name: 'AI 3' }))
    expect(props.onSelectScope).toHaveBeenCalledWith('topic', 1)

    await user.click(screen.getByRole('button', { name: 'Feeds' }))
    await user.click(screen.getByRole('button', { name: /Ars Technica/ }))
    expect(props.onSelectScope).toHaveBeenCalledWith('feed', 10)

    await user.click(screen.getByRole('button', { name: 'Manage Feeds' }))
    expect(props.onAddFeed).toHaveBeenCalledTimes(1)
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
})

describe('TopicPills', () => {
  it('renders All plus active topics in score order and reports selections', async () => {
    const user = userEvent.setup()
    const onSelectScope = vi.fn()
    render(
      <TopicPills
        sidebar={makeSidebar()}
        activeScope="topic"
        scopeId={5}
        onSelectScope={onSelectScope}
      />,
    )

    const nav = screen.getByTestId('topic-pills')
    expect(nav).toHaveClass('overflow-x-auto', 'flex', 'gap-2', 'whitespace-nowrap')
    const pills = within(nav).getAllByRole('button')
    expect(pills.map((pill) => pill.textContent)).toEqual(['All', 'AI', 'Sports', 'Health', 'Climate'])
    expect(within(nav).getByRole('button', { name: 'Sports' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
    expect(within(nav).getByRole('button', { name: 'All' })).toHaveAttribute(
      'aria-pressed',
      'false',
    )
    expect(within(nav).queryByRole('button', { name: 'Dimmed Topic' })).not.toBeInTheDocument()
    expect(within(nav).queryByRole('button', { name: 'Downvoted' })).not.toBeInTheDocument()

    await user.click(within(nav).getByRole('button', { name: 'All' }))
    expect(onSelectScope).toHaveBeenCalledWith('all')
    await user.click(within(nav).getByRole('button', { name: 'AI' }))
    expect(onSelectScope).toHaveBeenCalledWith('topic', 1)
  })
})

describe('FeedManagerModal', () => {
  it('returns nothing when closed and closes from its close button', async () => {
    const user = userEvent.setup()
    renderModal({ open: false })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    const open = renderModal()
    expect(screen.getByRole('dialog', { name: 'Manage feeds' })).toHaveAttribute(
      'aria-modal',
      'true',
    )
    await user.click(screen.getByRole('button', { name: 'Close feed manager' }))
    expect(open.props.onClose).toHaveBeenCalledTimes(1)
  })

  it('discovers feeds, subscribes to a candidate, and clears the form', async () => {
    const user = userEvent.setup()
    const { actions } = renderModal()
    let resolveDiscover: (feeds: DiscoveredFeed[]) => void = () => {}
    actions.onDiscover.mockReturnValue(
      new Promise<DiscoveredFeed[]>((resolve) => {
        resolveDiscover = resolve
      }),
    )

    await user.type(screen.getByLabelText('Feed or site URL'), 'https://example.com')
    const findButton = screen.getByRole('button', { name: 'Find feeds' })
    await user.click(findButton)

    expect(actions.onDiscover).toHaveBeenCalledWith('https://example.com')
    expect(findButton).toBeDisabled()
    expect(findButton).toHaveTextContent('Finding feeds...')

    await act(async () => {
      resolveDiscover([
        { url: 'https://example.com/feed', title: 'Example Feed', type: 'rss' },
        { url: 'https://example.com/atom', title: 'Example Atom', type: 'atom' },
      ])
    })

    const exampleFeed = screen.getByRole('button', { name: 'Subscribe to Example Feed' })
    expect(screen.getByRole('button', { name: 'Subscribe to Example Atom' })).toBeInTheDocument()
    await user.click(exampleFeed)

    expect(actions.onCreateFeed).toHaveBeenCalledWith({
      url: 'https://example.com/feed',
      title: 'Example Feed',
    })
    expect(await screen.findByText('Subscribed!')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Subscribe to Example Feed' })).not.toBeInTheDocument()
    expect(screen.getByLabelText('Feed or site URL')).toHaveValue('')
  })

  it('shows discover errors in an alert', async () => {
    const user = userEvent.setup()
    const { actions } = renderModal()
    actions.onDiscover.mockRejectedValue(new Error('No feeds found at that URL'))

    await user.type(screen.getByLabelText('Feed or site URL'), 'https://nope.example.com')
    await user.click(screen.getByRole('button', { name: 'Find feeds' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('No feeds found at that URL')
  })

  it('imports OPML and links to the OPML export', async () => {
    const user = userEvent.setup()
    const { actions } = renderModal()

    const exportLink = screen.getByRole('link', { name: 'Export OPML' })
    expect(exportLink).toHaveAttribute('href', '/api/feeds/opml')
    expect(exportLink).toHaveAttribute('download')

    const file = new File(['<opml version="2.0" />'], 'feeds.opml', { type: 'text/xml' })
    await user.upload(screen.getByLabelText('OPML file'), file)
    expect(actions.onImportOPML).toHaveBeenCalledWith(file)
  })

  it('renders condensed rows, expands inline editor for name/URL/category, pauses, and confirms unsubscribe', async () => {
    const user = userEvent.setup()
    const { actions } = renderModal()

    // Condensed rows hide edit inputs until Edit is clicked.
    expect(screen.queryByLabelText('Feed name')).not.toBeInTheDocument()

    const feedRow = screen.getByTestId('manage-feed-10')
    await user.click(within(feedRow).getByRole('button', { name: 'Edit Ars Technica' }))

    const nameInput = within(feedRow).getByLabelText('Feed name')
    const urlInput = within(feedRow).getByLabelText('Feed URL')
    const categorySelect = within(feedRow).getByLabelText('Category')
    expect(nameInput).toHaveValue('Ars Technica')
    expect(urlInput).toHaveValue('https://ars.example.com/feed')
    expect(categorySelect).toHaveValue('1')

    await user.clear(nameInput)
    await user.type(nameInput, 'Ars Weekly')
    await user.clear(urlInput)
    await user.type(urlInput, 'https://ars.example.com/atom.xml')
    await user.selectOptions(categorySelect, '2')
    await user.click(within(feedRow).getByRole('button', { name: 'Save' }))

    expect(actions.onUpdateFeed).toHaveBeenCalledWith(10, {
      title: 'Ars Weekly',
      url: 'https://ars.example.com/atom.xml',
      category_id: 2,
    })
    expect(within(feedRow).queryByLabelText('Feed name')).not.toBeInTheDocument()

    // Clearing category sends clear_category: true.
    await user.click(within(feedRow).getByRole('button', { name: 'Edit Ars Technica' }))
    await user.selectOptions(within(feedRow).getByLabelText('Category'), '')
    await user.click(within(feedRow).getByRole('button', { name: 'Save' }))
    expect(actions.onUpdateFeed).toHaveBeenCalledWith(10, { clear_category: true })

    // Creating a new category sends category_name.
    const looseRow = screen.getByTestId('manage-feed-13')
    await user.click(within(looseRow).getByRole('button', { name: 'Edit Loose Feed' }))
    await user.selectOptions(within(looseRow).getByLabelText('Category'), '__new__')
    await user.type(within(looseRow).getByLabelText('New category name'), 'Newsletters')
    await user.click(within(looseRow).getByRole('button', { name: 'Save' }))
    expect(actions.onUpdateFeed).toHaveBeenCalledWith(13, {
      category_name: 'Newsletters',
    })

    await user.click(within(feedRow).getByRole('button', { name: 'Pause Ars Technica' }))
    expect(actions.onUpdateFeed).toHaveBeenCalledWith(10, { paused: true })

    const pausedRow = screen.getByTestId('manage-feed-12')
    await user.click(within(pausedRow).getByRole('button', { name: 'Resume Local Gazette' }))
    expect(actions.onUpdateFeed).toHaveBeenCalledWith(12, { paused: false })

    await user.click(within(feedRow).getByRole('button', { name: 'Unsubscribe Ars Technica' }))
    expect(actions.onDeleteFeed).not.toHaveBeenCalled()
    await user.click(
      within(feedRow).getByRole('button', { name: 'Confirm unsubscribe Ars Technica' }),
    )
    expect(actions.onDeleteFeed).toHaveBeenCalledWith(10)
  })

  it('filters feeds by text and category and opens initialEditFeedId directly in edit mode', async () => {
    const user = userEvent.setup()
    renderModal({ initialEditFeedId: 11 })

    const natureRow = screen.getByTestId('manage-feed-11')
    expect(within(natureRow).getByLabelText('Feed name')).toHaveValue('Nature Daily')
    expect(within(natureRow).getByLabelText('Feed URL')).toHaveValue(
      'https://nature.example.com/feed',
    )

    await user.type(screen.getByLabelText('Filter feeds'), 'gazette')
    expect(screen.getByTestId('manage-feed-12')).toBeInTheDocument()
    expect(screen.queryByTestId('manage-feed-10')).not.toBeInTheDocument()

    await user.clear(screen.getByLabelText('Filter feeds'))
    await user.selectOptions(screen.getByLabelText('Filter by category'), '1')
    expect(screen.getByTestId('manage-feed-10')).toBeInTheDocument()
    expect(screen.queryByTestId('manage-feed-12')).not.toBeInTheDocument()
    expect(screen.queryByTestId('manage-feed-13')).not.toBeInTheDocument()

    await user.selectOptions(screen.getByLabelText('Filter by category'), '__uncategorized__')
    expect(screen.getByTestId('manage-feed-13')).toBeInTheDocument()
    expect(screen.queryByTestId('manage-feed-10')).not.toBeInTheDocument()
  })

  it('first Escape exits inline edit and second Escape closes the modal', async () => {
    const user = userEvent.setup()
    const { props } = renderModal({ initialEditFeedId: 10 })

    expect(screen.getByLabelText('Feed name')).toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(screen.queryByLabelText('Feed name')).not.toBeInTheDocument()
    expect(props.onClose).not.toHaveBeenCalled()

    await user.keyboard('{Escape}')
    expect(props.onClose).toHaveBeenCalledTimes(1)
  })
})
