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

  it('selects topics, feeds, and add feed from the rail', async () => {
    const user = userEvent.setup()
    const props = renderSidebar({ activeScope: 'topic', scopeId: 1 })

    expect(screen.getByRole('button', { name: 'AI 3' })).toHaveAttribute('aria-current', 'page')
    await user.click(screen.getByRole('button', { name: 'AI 3' }))
    expect(props.onSelectScope).toHaveBeenCalledWith('topic', 1)

    await user.click(screen.getByRole('button', { name: 'Feeds' }))
    await user.click(screen.getByRole('button', { name: /Ars Technica/ }))
    expect(props.onSelectScope).toHaveBeenCalledWith('feed', 10)

    await user.click(screen.getByRole('button', { name: 'Manage feeds' }))
    expect(props.onAddFeed).toHaveBeenCalledTimes(1)
  })

  it('opens settings from the footer when a handler is provided', async () => {
    const user = userEvent.setup()
    const onOpenSettings = vi.fn()
    renderSidebar({ onOpenSettings })

    const settings = screen.getByRole('button', { name: 'Settings' })
    expect(settings).toHaveClass('min-h-[44px]')
    await user.click(settings)
    expect(onOpenSettings).toHaveBeenCalledTimes(1)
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

  it('opens the Add feed panel, discovers feeds, subscribes, and clears the form', async () => {
    const user = userEvent.setup()
    const { actions } = renderModal()
    let resolveDiscover: (feeds: DiscoveredFeed[]) => void = () => {}
    actions.onDiscover.mockReturnValue(
      new Promise<DiscoveredFeed[]>((resolve) => {
        resolveDiscover = resolve
      }),
    )

    await user.click(screen.getByRole('button', { name: 'Add feed' }))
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

    await user.click(screen.getByRole('button', { name: 'Add feed' }))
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

  it('organizes feeds by category in alphabetical order with Uncategorized last and collapsible groups', async () => {
    const user = userEvent.setup()
    renderModal()

    const groups = screen.getAllByTestId(/^feed-category-group-/)
    expect(groups.map((el) => el.getAttribute('data-category-name'))).toEqual([
      'News',
      'Science',
      'Tech',
      'Uncategorized',
    ])

    const techGroup = screen.getByTestId('feed-category-group-id:1')
    expect(within(techGroup).getByTestId('manage-feed-10')).toBeInTheDocument()

    const uncatGroup = screen.getByTestId('feed-category-group-__uncategorized__')
    expect(within(uncatGroup).getByTestId('manage-feed-13')).toBeInTheDocument()

    // Clicking the category header collapses and expands its feed list.
    await user.click(within(techGroup).getByRole('button', { name: /^Tech\b/ }))
    expect(within(techGroup).queryByTestId('manage-feed-10')).not.toBeInTheDocument()
    await user.click(within(techGroup).getByRole('button', { name: /^Tech\b/ }))
    expect(within(techGroup).getByTestId('manage-feed-10')).toBeInTheDocument()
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

  it('shows Removing... and blocks double-submit while unsubscribe is pending', async () => {
    const user = userEvent.setup()
    let resolveDelete: () => void = () => {}
    const pending = new Promise<void>((resolve) => {
      resolveDelete = resolve
    })
    const onDeleteFeed = vi.fn(() => pending)
    renderModal({ onDeleteFeed })

    const feedRow = screen.getByTestId('manage-feed-10')
    expect(feedRow).toHaveAttribute('draggable', 'true')

    await user.click(within(feedRow).getByRole('button', { name: 'Unsubscribe Ars Technica' }))
    expect(feedRow).toHaveAttribute('draggable', 'false')

    const confirm = within(feedRow).getByRole('button', {
      name: 'Confirm unsubscribe Ars Technica',
    })
    await user.click(confirm)

    expect(confirm).toHaveTextContent('Removing...')
    expect(confirm).toBeDisabled()
    expect(
      within(feedRow).getByRole('button', { name: 'Cancel unsubscribe Ars Technica' }),
    ).toBeDisabled()
    expect(feedRow).toHaveAttribute('draggable', 'false')

    await user.keyboard('{Escape}')
    expect(confirm).toBeInTheDocument()
    expect(feedRow).toHaveAttribute('draggable', 'false')

    const otherRow = screen.getByTestId('manage-feed-12')
    expect(
      within(otherRow).getByRole('button', { name: 'Unsubscribe Local Gazette' }),
    ).toBeDisabled()

    await user.click(confirm)
    expect(onDeleteFeed).toHaveBeenCalledTimes(1)

    await act(async () => {
      resolveDelete()
      await pending
    })
    expect(
      within(feedRow).queryByRole('button', { name: 'Confirm unsubscribe Ars Technica' }),
    ).not.toBeInTheDocument()
  })

  it('navigates categories and Issues in the rail, filters by text, shows feed errors in editor, and supports drag-and-drop categorization', async () => {
    const user = userEvent.setup()
    const { actions } = renderModal({ initialEditFeedId: 11 })

    const natureRow = screen.getByTestId('manage-feed-11')
    expect(within(natureRow).getByLabelText('Feed name')).toHaveValue('Nature Daily')
    expect(within(natureRow).getByLabelText('Feed URL')).toHaveValue(
      'https://nature.example.com/feed',
    )
    expect(within(natureRow).getByText(/Timeout talking to server/)).toBeInTheDocument()

    // Text filter narrows across categories.
    await user.type(screen.getByLabelText('Filter feeds'), 'gazette')
    expect(screen.getByTestId('manage-feed-12')).toBeInTheDocument()
    expect(screen.queryByTestId('manage-feed-10')).not.toBeInTheDocument()
    await user.clear(screen.getByLabelText('Filter feeds'))

    // Left category rail selects Issues (showing inline error on collapsed row), named categories, Uncategorized, and All feeds.
    const rail = screen.getByRole('navigation', { name: 'Feed categories' })
    await user.keyboard('{Escape}') // close initial inline editor so collapsed row shows error
    await user.click(within(rail).getByRole('button', { name: /Issues/ }))
    const issuesNatureRow = screen.getByTestId('manage-feed-11')
    expect(within(issuesNatureRow).getByText('Timeout talking to server')).toBeInTheDocument()
    expect(screen.queryByTestId('manage-feed-10')).not.toBeInTheDocument()

    await user.click(within(rail).getByRole('button', { name: /Tech/ }))
    expect(screen.getByTestId('manage-feed-10')).toBeInTheDocument()
    expect(screen.queryByTestId('manage-feed-12')).not.toBeInTheDocument()

    // Adding a feed while viewing a category pre-selects that category.
    actions.onDiscover.mockResolvedValue([
      { url: 'https://tech.example/rss', title: 'Tech Daily', type: 'rss' },
    ])
    await user.click(screen.getByRole('button', { name: 'Add feed' }))
    await user.type(screen.getByLabelText('Feed or site URL'), 'https://tech.example')
    await user.click(screen.getByRole('button', { name: 'Find feeds' }))
    await user.click(await screen.findByRole('button', { name: 'Subscribe to Tech Daily' }))
    expect(actions.onCreateFeed).toHaveBeenCalledWith({
      url: 'https://tech.example/rss',
      title: 'Tech Daily',
      category_id: 1,
    })

    // Escape closes the open Add feed panel before closing the modal.
    await user.keyboard('{Escape}')
    expect(screen.queryByLabelText('Feed or site URL')).not.toBeInTheDocument()

    await user.click(within(rail).getByRole('button', { name: /All feeds/ }))
    expect(screen.getByTestId('manage-feed-13')).toBeInTheDocument()

    // Drag-and-drop onto a category in the rail updates the feed's category and ignores internal dragleave.
    const dataTransfer = {
      data: {} as Record<string, string>,
      setData(type: string, value: string) {
        this.data[type] = value
      },
      getData(type: string) {
        return this.data[type] ?? ''
      },
      effectAllowed: 'move',
      dropEffect: 'move',
    }
    const { fireEvent } = await import('@testing-library/react')
    fireEvent.dragStart(screen.getByTestId('manage-feed-13'), { dataTransfer })
    const techRailButton = within(rail).getByRole('button', { name: /Tech/ })
    fireEvent.dragOver(techRailButton, { dataTransfer })
    expect(techRailButton.className).toContain('ring-blue-300')
    // Crossing into a child span must keep the drop highlight active.
    const innerSpan = techRailButton.querySelector('span')
    expect(innerSpan).not.toBeNull()
    const internalLeave = new MouseEvent('dragleave', {
      bubbles: true,
      relatedTarget: innerSpan,
    })
    fireEvent(techRailButton, internalLeave)
    expect(techRailButton.className).toContain('ring-blue-300')
    fireEvent.drop(techRailButton, { dataTransfer })
    expect(actions.onUpdateFeed).toHaveBeenCalledWith(13, { category_id: 1 })

    // Dropping onto a name-only category bucket sends category_name.
    fireEvent.dragStart(screen.getByTestId('manage-feed-13'), { dataTransfer })
    const scienceRailButton = within(rail).getByRole('button', { name: /Science/ })
    fireEvent.dragOver(scienceRailButton, { dataTransfer })
    fireEvent.drop(scienceRailButton, { dataTransfer })
    expect(actions.onUpdateFeed).toHaveBeenCalledWith(13, { category_name: 'Science' })

    fireEvent.dragStart(screen.getByTestId('manage-feed-10'), { dataTransfer })
    const uncatRailButton = within(rail).getByRole('button', { name: /Uncategorized/ })
    fireEvent.dragOver(uncatRailButton, { dataTransfer })
    fireEvent.drop(uncatRailButton, { dataTransfer })
    expect(actions.onUpdateFeed).toHaveBeenCalledWith(10, { clear_category: true })
  })

  it('clamps activeView back to All feeds when Issues, Paused, or Uncategorized becomes empty', async () => {
    const user = userEvent.setup()
    const actions = {
      onDiscover: vi.fn().mockResolvedValue([]),
      onCreateFeed: vi.fn().mockResolvedValue(undefined),
      onUpdateFeed: vi.fn().mockResolvedValue(undefined),
      onDeleteFeed: vi.fn().mockResolvedValue(undefined),
      onImportOPML: vi.fn().mockResolvedValue(undefined),
    }
    const baseProps: FeedManagerModalProps = {
      open: true,
      feeds: FEEDS.map((feed) => ({ ...feed })),
      categories: CATEGORIES.map((category) => ({ ...category })),
      onClose: vi.fn(),
      ...actions,
    }
    const { rerender } = render(<FeedManagerModal {...baseProps} />)
    const rail = screen.getByRole('navigation', { name: 'Feed categories' })

    // Select Issues, then resolve the only errored feed -> resets to All feeds.
    await user.click(within(rail).getByRole('button', { name: /Issues/ }))
    expect(screen.queryByTestId('manage-feed-10')).not.toBeInTheDocument()
    rerender(
      <FeedManagerModal
        {...baseProps}
        feeds={FEEDS.map((feed) =>
          feed.id === 11 ? { ...feed, error_count: 0, last_error: '' } : { ...feed },
        )}
      />,
    )
    expect(screen.getByTestId('manage-feed-10')).toBeInTheDocument()
    expect(within(rail).getByRole('button', { name: /All feeds/ })).toHaveAttribute(
      'aria-current',
      'page',
    )

    // Select Uncategorized, then categorize the only uncategorized feed -> resets to All feeds.
    await user.click(within(rail).getByRole('button', { name: /Uncategorized/ }))
    expect(screen.queryByTestId('manage-feed-10')).not.toBeInTheDocument()
    rerender(
      <FeedManagerModal
        {...baseProps}
        feeds={FEEDS.map((feed) =>
          feed.id === 13 ? { ...feed, category_id: 1 } : { ...feed },
        )}
      />,
    )
    expect(screen.getByTestId('manage-feed-10')).toBeInTheDocument()
    expect(within(rail).getByRole('button', { name: /All feeds/ })).toHaveAttribute(
      'aria-current',
      'page',
    )
  })

  it('Escape cancels delete confirmation, exits inline edit, and then closes the modal', async () => {
    const user = userEvent.setup()
    const { props } = renderModal({ initialEditFeedId: 10 })

    const row = screen.getByTestId('manage-feed-10')
    await user.click(within(row).getByRole('button', { name: 'Unsubscribe Ars Technica' }))
    expect(
      within(row).getByRole('button', { name: 'Confirm unsubscribe Ars Technica' }),
    ).toBeInTheDocument()

    // 1st Escape cancels delete confirmation while keeping inline edit open.
    await user.keyboard('{Escape}')
    expect(
      within(row).queryByRole('button', { name: 'Confirm unsubscribe Ars Technica' }),
    ).not.toBeInTheDocument()
    expect(screen.getByLabelText('Feed name')).toBeInTheDocument()
    expect(props.onClose).not.toHaveBeenCalled()

    // 2nd Escape exits inline edit.
    await user.keyboard('{Escape}')
    expect(screen.queryByLabelText('Feed name')).not.toBeInTheDocument()
    expect(props.onClose).not.toHaveBeenCalled()

    // 3rd Escape closes the modal.
    await user.keyboard('{Escape}')
    expect(props.onClose).toHaveBeenCalledTimes(1)
  })
})
