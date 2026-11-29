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
  } = {},
) {
  const onSelectFrontPage = vi.fn()
  const onSelectStream = vi.fn()
  const onSelectSaved = vi.fn()
  const onOpenLibrary = vi.fn()
  render(
    <MobileTabBar
      activeScope={overrides.activeScope ?? 'frontpage'}
      libraryOpen={overrides.libraryOpen ?? false}
      unreadCount={overrides.unreadCount ?? 12}
      savedCount={overrides.savedCount ?? 3}
      onSelectFrontPage={onSelectFrontPage}
      onSelectStream={onSelectStream}
      onSelectSaved={onSelectSaved}
      onOpenLibrary={onOpenLibrary}
    />,
  )
  return {
    onSelectFrontPage,
    onSelectStream,
    onSelectSaved,
    onOpenLibrary,
  }
}

describe('MobileTabBar', () => {
  it('renders Edition, Unread, Saved, and Library tabs and invokes callbacks', () => {
    const callbacks = renderTabBar()

    const tabBar = screen.getByTestId('mobile-tab-bar')
    expect(within(tabBar).getAllByRole('button')).toHaveLength(4)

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
})
