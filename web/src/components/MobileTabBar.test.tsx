import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { MobileTabBar } from './MobileTabBar'

describe('MobileTabBar', () => {
  it('renders Stream, Saved, Search, and Library tabs and invokes callbacks', () => {
    const onSelectStream = vi.fn()
    const onSelectSaved = vi.fn()
    const onToggleSearch = vi.fn()
    const onOpenLibrary = vi.fn()

    render(
      <MobileTabBar
        activeScope="all"
        searchOpen={false}
        libraryOpen={false}
        unreadCount={12}
        savedCount={3}
        onSelectStream={onSelectStream}
        onSelectSaved={onSelectSaved}
        onToggleSearch={onToggleSearch}
        onOpenLibrary={onOpenLibrary}
      />,
    )

    const streamBtn = screen.getByRole('button', { name: 'Stream' })
    expect(streamBtn).toHaveAttribute('aria-current', 'page')
    fireEvent.click(streamBtn)
    expect(onSelectStream).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByRole('button', { name: /Saved/ }))
    expect(onSelectSaved).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByRole('button', { name: 'Search' }))
    expect(onToggleSearch).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByRole('button', { name: 'Library' }))
    expect(onOpenLibrary).toHaveBeenCalledTimes(1)
  })
})
