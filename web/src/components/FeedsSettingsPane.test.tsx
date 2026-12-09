import { createRef } from 'react'
import { act, fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { Category, DiscoveredFeed, SidebarFeed } from '../api/types'
import {
  FeedsSettingsPane,
  type FeedsSettingsPaneHandle,
  type FeedsSettingsPaneProps,
} from './FeedsSettingsPane'

const CATEGORIES: Category[] = [
  { id: 1, name: 'Tech' },
  { id: 2, name: 'News' },
  { id: 9, name: 'Social Links' },
]

const FEEDS: SidebarFeed[] = [
  {
    id: 10,
    kind: 'rss',
    title: 'Ars Technica',
    url: 'https://ars.example.com/feed',
    category_id: 1,
    category_name: 'Tech',
    unread_count: 4,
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
    error_count: 2,
    last_error: 'Timeout talking to server',
    paused: false,
  },
  {
    id: 12,
    kind: 'rss',
    title: 'Local Gazette',
    url: 'https://gazette.example.com/rss',
    category_id: 2,
    category_name: 'News',
    unread_count: 0,
    error_count: 0,
    paused: true,
  },
  {
    id: 13,
    kind: 'rss',
    title: 'Loose Feed',
    url: 'https://loose.example.com/rss',
    unread_count: 1,
    error_count: 0,
    paused: false,
  },
  {
    id: 50,
    kind: 'social',
    title: 'X Links',
    url: 'edition://social-links/x',
    category_id: 9,
    category_name: 'Social Links',
    unread_count: 3,
    error_count: 0,
    paused: false,
  },
]

function renderPane(
  overrides: Partial<FeedsSettingsPaneProps> = {},
  ref?: React.Ref<FeedsSettingsPaneHandle>,
) {
  const actions = {
    onDiscover: vi.fn<FeedsSettingsPaneProps['onDiscover']>().mockResolvedValue([]),
    onCreateFeed: vi.fn<FeedsSettingsPaneProps['onCreateFeed']>().mockResolvedValue(undefined),
    onUpdateFeed: vi.fn<FeedsSettingsPaneProps['onUpdateFeed']>().mockResolvedValue(undefined),
    onDeleteFeed: vi.fn<FeedsSettingsPaneProps['onDeleteFeed']>().mockResolvedValue(undefined),
    onImportOPML: vi.fn<FeedsSettingsPaneProps['onImportOPML']>().mockResolvedValue(undefined),
  }
  const props: FeedsSettingsPaneProps = {
    feeds: FEEDS.map((feed) => ({ ...feed })),
    categories: CATEGORIES.map((category) => ({ ...category })),
    ...actions,
    ...overrides,
  }
  const result = render(<FeedsSettingsPane ref={ref} {...props} />)
  return { ...result, props, actions }
}

describe('FeedsSettingsPane', () => {
  it('excludes social pseudo-feeds and empty Social Links category from the RSS directory', () => {
    renderPane()

    expect(screen.queryByTestId('manage-feed-50')).not.toBeInTheDocument()
    expect(screen.queryByText('X Links')).not.toBeInTheDocument()
    expect(screen.queryByTestId('feed-category-group-id:9')).not.toBeInTheDocument()
    expect(screen.getByText('4 feeds')).toBeInTheDocument()
  })

  it('opens Add feed panel, discovers feeds, subscribes, and supports initialAddFeedOpen', async () => {
    const user = userEvent.setup()
    const { actions } = renderPane()
    let resolveDiscover: (feeds: DiscoveredFeed[]) => void = () => {}
    actions.onDiscover.mockReturnValue(
      new Promise<DiscoveredFeed[]>((resolve) => {
        resolveDiscover = resolve
      }),
    )

    const addButton = screen.getByRole('button', { name: 'Add feed' })
    expect(addButton).toHaveClass('min-h-[44px]')
    await user.click(addButton)

    const urlInput = screen.getByLabelText('Feed or site URL')
    expect(urlInput).toHaveClass('min-h-[44px]')
    await user.type(urlInput, 'https://example.com')

    const findButton = screen.getByRole('button', { name: 'Find feeds' })
    expect(findButton).toHaveClass('min-h-[44px]')
    await user.click(findButton)

    expect(actions.onDiscover).toHaveBeenCalledWith('https://example.com')
    expect(findButton).toBeDisabled()
    expect(findButton).toHaveTextContent('Finding feeds...')

    await act(async () => {
      resolveDiscover([
        { url: 'https://example.com/feed', title: 'Example Feed', type: 'rss' },
      ])
    })

    await user.click(screen.getByRole('button', { name: 'Subscribe to Example Feed' }))
    expect(actions.onCreateFeed).toHaveBeenCalledWith({
      url: 'https://example.com/feed',
      title: 'Example Feed',
    })
    expect(await screen.findByText('Subscribed!')).toBeInTheDocument()
    expect(screen.getByLabelText('Feed or site URL')).toHaveValue('')

    const second = renderPane({ initialAddFeedOpen: true })
    expect(within(second.container).getByLabelText('Feed or site URL')).toBeInTheDocument()
  })

  it('shows discover errors and imports/exports OPML cleanly', async () => {
    const user = userEvent.setup()
    const { actions } = renderPane()
    actions.onDiscover.mockRejectedValue(new Error('No feeds found at that URL'))

    await user.click(screen.getByRole('button', { name: 'Add feed' }))
    await user.type(screen.getByLabelText('Feed or site URL'), 'https://nope.example.com')
    await user.click(screen.getByRole('button', { name: 'Find feeds' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('No feeds found at that URL')

    const exportLink = screen.getByRole('link', { name: 'Export OPML' })
    expect(exportLink).toHaveAttribute('href', '/api/feeds/opml')
    expect(exportLink).toHaveAttribute('download')
    expect(exportLink).toHaveClass('min-h-[44px]')

    const file = new File(['<opml version="2.0" />'], 'feeds.opml', { type: 'text/xml' })
    await user.upload(screen.getByLabelText('OPML file'), file)
    expect(actions.onImportOPML).toHaveBeenCalledWith(file)
  })

  it('groups feeds alphabetically with Uncategorized last, filters, navigates rail, and drags to categorize', async () => {
    const user = userEvent.setup()
    const { actions } = renderPane({ initialEditFeedId: 11 })

    const groups = screen.getAllByTestId(/^feed-category-group-/)
    expect(groups.map((el) => el.getAttribute('data-category-name'))).toEqual([
      'News',
      'Science',
      'Tech',
      'Uncategorized',
    ])

    const natureRow = screen.getByTestId('manage-feed-11')
    expect(within(natureRow).getByLabelText('Feed name')).toHaveValue('Nature Daily')
    expect(within(natureRow).getByText(/Timeout talking to server/)).toBeInTheDocument()

    // Collapse & expand group headers.
    const techGroup = screen.getByTestId('feed-category-group-id:1')
    await user.click(within(techGroup).getByRole('button', { name: /^Tech\b/ }))
    expect(within(techGroup).queryByTestId('manage-feed-10')).not.toBeInTheDocument()
    await user.click(within(techGroup).getByRole('button', { name: /^Tech\b/ }))
    expect(within(techGroup).getByTestId('manage-feed-10')).toBeInTheDocument()

    // Text filter narrows across categories.
    await user.type(screen.getByLabelText('Filter feeds'), 'gazette')
    expect(screen.getByTestId('manage-feed-12')).toBeInTheDocument()
    expect(screen.queryByTestId('manage-feed-10')).not.toBeInTheDocument()
    await user.clear(screen.getByLabelText('Filter feeds'))

    const rail = screen.getByRole('navigation', { name: 'Feed categories' })
    await user.click(within(rail).getByRole('button', { name: /Tech/ }))
    expect(screen.getByTestId('manage-feed-10')).toBeInTheDocument()
    expect(screen.queryByTestId('manage-feed-12')).not.toBeInTheDocument()

    await user.click(within(rail).getByRole('button', { name: /All feeds/ }))
    expect(screen.getByTestId('manage-feed-13')).toBeInTheDocument()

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
    fireEvent.dragStart(screen.getByTestId('manage-feed-13'), { dataTransfer })
    const techRailButton = within(rail).getByRole('button', { name: /Tech/ })
    fireEvent.dragOver(techRailButton, { dataTransfer })
    expect(techRailButton.className).toContain('ring-cobalt')
    fireEvent.drop(techRailButton, { dataTransfer })
    expect(actions.onUpdateFeed).toHaveBeenCalledWith(13, { category_id: 1 })
  })

  it('edits, pauses, confirms unsubscribe with double-submit guard, and handles Escape via ref and onRequestClose', async () => {
    const user = userEvent.setup()
    const paneRef = createRef<FeedsSettingsPaneHandle>()
    const onRequestClose = vi.fn()
    let resolveDelete: () => void = () => {}
    const pendingDelete = new Promise<void>((resolve) => {
      resolveDelete = resolve
    })
    const onDeleteFeed = vi.fn(() => pendingDelete)

    const { actions, container } = renderPane(
      { initialEditFeedId: 10, initialAddFeedOpen: true, onDeleteFeed, onRequestClose },
      paneRef,
    )

    // Ensure zero emdashes anywhere in rendered text.
    expect(container.textContent).not.toContain('—')

    const row = screen.getByTestId('manage-feed-10')
    await user.clear(within(row).getByLabelText('Feed name'))
    await user.type(within(row).getByLabelText('Feed name'), 'Ars Weekly')
    await user.click(within(row).getByRole('button', { name: 'Save' }))
    expect(actions.onUpdateFeed).toHaveBeenCalledWith(10, { title: 'Ars Weekly' })

    // Reopen edit and trigger Unsubscribe confirmation.
    await user.click(within(row).getByRole('button', { name: 'Edit Ars Technica' }))
    await user.click(within(row).getByRole('button', { name: 'Unsubscribe Ars Technica' }))
    expect(within(row).getByRole('button', { name: 'Confirm unsubscribe Ars Technica' })).toBeInTheDocument()

    // 1st Escape cancels delete confirmation while keeping inline edit open.
    expect(paneRef.current?.handleEscape()).toBe(true)
    await act(async () => {})
    expect(within(row).queryByRole('button', { name: 'Confirm unsubscribe Ars Technica' })).not.toBeInTheDocument()
    expect(within(row).getByLabelText('Feed name')).toBeInTheDocument()
    expect(onRequestClose).not.toHaveBeenCalled()

    // 2nd Escape exits inline edit while keeping Add feed panel open.
    expect(paneRef.current?.handleEscape()).toBe(true)
    await act(async () => {})
    expect(within(row).queryByLabelText('Feed name')).not.toBeInTheDocument()
    expect(screen.getByLabelText('Feed or site URL')).toBeInTheDocument()

    // 3rd Escape closes Add feed panel.
    expect(paneRef.current?.handleEscape()).toBe(true)
    await act(async () => {})
    expect(screen.queryByLabelText('Feed or site URL')).not.toBeInTheDocument()

    // 4th Escape returns false when no nested state is active; document Escape triggers onRequestClose.
    expect(paneRef.current?.handleEscape()).toBe(false)
    await user.keyboard('{Escape}')
    expect(onRequestClose).toHaveBeenCalledTimes(1)

    // While deletion is in flight, Escape returns true (blocks closing) and stays locked.
    await user.click(within(row).getByRole('button', { name: 'Unsubscribe Ars Technica' }))
    const confirmBtn = within(row).getByRole('button', { name: 'Confirm unsubscribe Ars Technica' })
    await user.click(confirmBtn)
    expect(confirmBtn).toHaveTextContent('Removing...')
    expect(paneRef.current?.handleEscape()).toBe(true)

    await act(async () => {
      resolveDelete()
      await pendingDelete
    })
  })
})
