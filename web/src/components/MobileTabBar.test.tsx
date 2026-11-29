import { fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { StreamScope } from '../api/types'
import { MobileTabBar } from './MobileTabBar'

function renderTabBar(
  overrides: {
    activeScope?: StreamScope
    libraryOpen?: boolean
    unreadCount?: number
    savedCount?: number
    placement?: 'bottom' | 'gutter-right' | 'gutter-left'
    searchOpen?: boolean
    onToggleSearch?: () => void
  } = {},
) {
  const onSelectFrontPage = vi.fn()
  const onSelectStream = vi.fn()
  const onSelectSaved = vi.fn()
  const onOpenLibrary = vi.fn()
  const onToggleSearch = overrides.onToggleSearch
  render(
    <MobileTabBar
      activeScope={overrides.activeScope ?? 'frontpage'}
      libraryOpen={overrides.libraryOpen ?? false}
      unreadCount={overrides.unreadCount ?? 12}
      savedCount={overrides.savedCount ?? 3}
      placement={overrides.placement}
      searchOpen={overrides.searchOpen}
      onSelectFrontPage={onSelectFrontPage}
      onSelectStream={onSelectStream}
      onSelectSaved={onSelectSaved}
      onOpenLibrary={onOpenLibrary}
      onToggleSearch={onToggleSearch}
    />,
  )
  return {
    onSelectFrontPage,
    onSelectStream,
    onSelectSaved,
    onOpenLibrary,
    onToggleSearch,
  }
}

describe('MobileTabBar', () => {
  it('renders Edition, Unread, Saved, and Library tabs and invokes callbacks', () => {
    const callbacks = renderTabBar()

    const tabBar = screen.getByTestId('mobile-tab-bar')
    expect(within(tabBar).getAllByRole('button')).toHaveLength(4)
    expect(tabBar).toHaveClass('edition-glass-bar')

    const edition = within(tabBar).getByRole('button', { name: 'Edition' })
    expect(edition).toHaveAttribute('aria-current', 'page')
    fireEvent.click(edition)
    expect(callbacks.onSelectFrontPage).toHaveBeenCalledTimes(1)

    const unread = within(tabBar).getByRole('button', { name: 'Unread' })
    expect(screen.getByTestId('mobile-unread-dot')).toBeInTheDocument()
    fireEvent.click(unread)
    expect(callbacks.onSelectStream).toHaveBeenCalledTimes(1)

    fireEvent.click(within(tabBar).getByRole('button', { name: /Saved/ }))
    expect(callbacks.onSelectSaved).toHaveBeenCalledTimes(1)

    const library = within(tabBar).getByRole('button', { name: 'Library' })
    expect(library).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(library)
    expect(callbacks.onOpenLibrary).toHaveBeenCalledTimes(1)
    expect(
      within(tabBar).queryByRole('button', { name: 'Search' }),
    ).not.toBeInTheDocument()
  })

  it('moves the active tab with the active scope and hides the unread dot when caught up', () => {
    renderTabBar({ activeScope: 'all', unreadCount: 0 })

    expect(
      screen.getByRole('button', { name: 'Unread' }),
    ).toHaveAttribute('aria-current', 'page')
    expect(
      screen.getByRole('button', { name: 'Edition' }),
    ).not.toHaveAttribute('aria-current')
    expect(screen.queryByTestId('mobile-unread-dot')).not.toBeInTheDocument()
  })

  it('renders the five-button vertical gutter rail on the right with Search and unread dot', () => {
    const onToggleSearch = vi.fn()
    renderTabBar({
      activeScope: 'all',
      placement: 'gutter-right',
      searchOpen: true,
      onToggleSearch,
    })

    const tabBar = screen.getByTestId('mobile-tab-bar')
    expect(tabBar).toHaveAttribute('data-duo-gutter', 'right')
    expect(tabBar).toHaveClass('edition-duo-gutter-rail')
    expect(within(tabBar).getAllByRole('button')).toHaveLength(5)

    expect(
      within(tabBar).getByRole('button', { name: 'Edition' }),
    ).not.toHaveAttribute('aria-current')
    expect(
      within(tabBar).getByRole('button', { name: 'Unread' }),
    ).toHaveAttribute('aria-current', 'page')
    expect(screen.getByTestId('mobile-unread-dot')).toBeInTheDocument()

    const search = within(tabBar).getByRole('button', { name: 'Search' })
    expect(search).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(search)
    expect(onToggleSearch).toHaveBeenCalledTimes(1)

    expect(
      within(tabBar).getByRole('button', { name: 'Library' }),
    ).toHaveAttribute('aria-expanded', 'false')
  })

  it('renders the gutter rail on the left edge with the Saved tab active', () => {
    const onToggleSearch = vi.fn()
    renderTabBar({
      activeScope: 'saved',
      unreadCount: 0,
      placement: 'gutter-left',
      searchOpen: false,
      onToggleSearch,
    })

    const tabBar = screen.getByTestId('mobile-tab-bar')
    expect(tabBar).toHaveAttribute('data-duo-gutter', 'left')
    expect(tabBar).toHaveClass('edition-duo-gutter-rail')
    expect(
      within(tabBar).getByRole('button', { name: /Saved/ }),
    ).toHaveAttribute('aria-current', 'page')
    expect(
      within(tabBar).getByRole('button', { name: 'Search' }),
    ).toHaveAttribute('aria-pressed', 'false')
    expect(screen.queryByTestId('mobile-unread-dot')).not.toBeInTheDocument()
  })

  it('marks the active gutter tab with data-active inside the Liquid Glass dock', () => {
    renderTabBar({ activeScope: 'all', placement: 'gutter-right' })

    const tabBar = screen.getByTestId('mobile-tab-bar')
    expect(tabBar.querySelector('.edition-duo-dock')).not.toBeNull()

    const unread = within(tabBar).getByRole('button', { name: 'Unread' })
    expect(unread).toHaveClass('edition-duo-dock-btn')
    expect(unread).toHaveAttribute('data-active', 'true')

    const edition = within(tabBar).getByRole('button', { name: 'Edition' })
    expect(edition).toHaveClass('edition-duo-dock-btn')
    expect(edition).not.toHaveAttribute('data-active')
  })
})
