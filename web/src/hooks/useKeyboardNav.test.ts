import { act, fireEvent, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useKeyboardNav } from './useKeyboardNav'
import type { KeyboardNavOptions } from './useKeyboardNav'

function makeCallbacks() {
  return {
    onMoveSelection: vi.fn<(index: number) => void>(),
    onNavigate: vi.fn<(delta: 1 | -1) => void>(),
    onLeaveExpandedCluster: vi.fn<() => void>(),
    onToggleExpand: vi.fn<() => void>(),
    onTabChange: vi.fn<(delta: 1 | -1) => void>(),
    onToggleRead: vi.fn<() => void>(),
    onToggleSave: vi.fn<() => void>(),
    onToggleInto: vi.fn<() => void>(),
    onToggleNotInto: vi.fn<() => void>(),
    onOpenOriginal: vi.fn<() => void>(),
    onToggleSort: vi.fn<() => void>(),
    onMarkAllRead: vi.fn<() => void>(),
    onJumpAllUnread: vi.fn<() => void>(),
    onJumpSaved: vi.fn<() => void>(),
    onOpenQuickSwitcher: vi.fn<() => void>(),
    onFocusSearch: vi.fn<() => void>(),
    onToggleShortcuts: vi.fn<() => void>(),
    onEscape: vi.fn<() => void>(),
  }
}

type Callbacks = ReturnType<typeof makeCallbacks>

function makeOptions(overrides: Partial<KeyboardNavOptions> = {}): {
  callbacks: Callbacks
  options: KeyboardNavOptions
} {
  const callbacks = makeCallbacks()
  return {
    callbacks,
    options: {
      itemCount: 5,
      selectedIndex: 2,
      expandedKey: null,
      ...callbacks,
      ...overrides,
    },
  }
}

function setup(overrides: Partial<KeyboardNavOptions> = {}): Callbacks {
  const { callbacks, options } = makeOptions(overrides)
  renderHook(() => useKeyboardNav(options))
  return callbacks
}

function press(key: string, init: KeyboardEventInit = {}): KeyboardEvent {
  const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...init })
  act(() => {
    document.dispatchEvent(event)
  })
  return event
}

describe('useKeyboardNav', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('j and k navigate forward and back without leaving an expanded cluster', () => {
    const c = setup()

    press('j')
    expect(c.onNavigate).toHaveBeenCalledTimes(1)
    expect(c.onNavigate).toHaveBeenCalledWith(1)
    expect(c.onLeaveExpandedCluster).not.toHaveBeenCalled()

    press('k')
    expect(c.onNavigate).toHaveBeenCalledTimes(2)
    expect(c.onNavigate).toHaveBeenLastCalledWith(-1)
    expect(c.onLeaveExpandedCluster).not.toHaveBeenCalled()
  })

  it('TestExpandedJKCallsLeaveThenNavigate', () => {
    const c = setup({ expandedKey: 'cluster:9' })

    press('j')
    expect(c.onLeaveExpandedCluster).toHaveBeenCalledTimes(1)
    expect(c.onNavigate).toHaveBeenCalledWith(1)
    expect(c.onLeaveExpandedCluster.mock.invocationCallOrder[0]).toBeLessThan(
      c.onNavigate.mock.invocationCallOrder[0],
    )

    press('k')
    expect(c.onLeaveExpandedCluster).toHaveBeenCalledTimes(2)
    expect(c.onNavigate).toHaveBeenLastCalledWith(-1)
  })

  it('n and p move the selection without navigating', () => {
    const c = setup()

    press('n')
    expect(c.onMoveSelection).toHaveBeenCalledTimes(1)
    expect(c.onMoveSelection).toHaveBeenCalledWith(3)

    press('p')
    expect(c.onMoveSelection).toHaveBeenCalledTimes(2)
    expect(c.onMoveSelection).toHaveBeenLastCalledWith(1)
    expect(c.onNavigate).not.toHaveBeenCalled()
  })

  it('n clamps to the last item', () => {
    const c = setup({ selectedIndex: 4 })

    press('n')
    expect(c.onMoveSelection).toHaveBeenCalledWith(4)
  })

  it('p clamps to the first item', () => {
    const c = setup({ selectedIndex: 0 })

    press('p')
    expect(c.onMoveSelection).toHaveBeenCalledWith(0)
  })

  it('does not move the selection when the stream is empty', () => {
    const c = setup({ itemCount: 0, selectedIndex: 0 })

    press('n')
    press('p')
    expect(c.onMoveSelection).not.toHaveBeenCalled()
  })

  it('o and Enter toggle expansion', () => {
    const c = setup()

    press('o')
    press('Enter')
    expect(c.onToggleExpand).toHaveBeenCalledTimes(2)
  })

  it('[ and ] change source tabs', () => {
    const c = setup()

    press('[')
    expect(c.onTabChange).toHaveBeenLastCalledWith(-1)

    press(']')
    expect(c.onTabChange).toHaveBeenLastCalledWith(1)
  })

  it('m, s, +, =, -, v and r invoke their callbacks', () => {
    const c = setup()

    press('m')
    press('s')
    press('+')
    press('=')
    press('-')
    press('v')
    press('r')

    expect(c.onToggleRead).toHaveBeenCalledTimes(1)
    expect(c.onToggleSave).toHaveBeenCalledTimes(1)
    expect(c.onToggleInto).toHaveBeenCalledTimes(2)
    expect(c.onToggleNotInto).toHaveBeenCalledTimes(1)
    expect(c.onOpenOriginal).toHaveBeenCalledTimes(1)
    expect(c.onToggleSort).toHaveBeenCalledTimes(1)
  })

  it('Shift+A marks all read only with shift', () => {
    const c = setup()

    press('A', { shiftKey: true })
    expect(c.onMarkAllRead).toHaveBeenCalledTimes(1)

    press('a')
    expect(c.onMarkAllRead).toHaveBeenCalledTimes(1)

    press('a', { shiftKey: true })
    expect(c.onMarkAllRead).toHaveBeenCalledTimes(2)
  })

  it('g chords jump to all unread, saved, and the quick switcher', () => {
    const c = setup()

    press('g')
    expect(c.onJumpAllUnread).not.toHaveBeenCalled()
    press('a')
    expect(c.onJumpAllUnread).toHaveBeenCalledTimes(1)

    press('g')
    press('s')
    expect(c.onJumpSaved).toHaveBeenCalledTimes(1)

    press('g')
    press('t')
    expect(c.onOpenQuickSwitcher).toHaveBeenCalledTimes(1)
  })

  it('clears a pending g chord when another key arrives', () => {
    const c = setup()

    press('g')
    press('m')
    expect(c.onToggleRead).toHaveBeenCalledTimes(1)
    expect(c.onJumpAllUnread).not.toHaveBeenCalled()

    press('a')
    expect(c.onJumpAllUnread).not.toHaveBeenCalled()
  })

  it('/ focuses search and prevents the browser default', () => {
    const c = setup()

    const event = press('/')
    expect(c.onFocusSearch).toHaveBeenCalledTimes(1)
    expect(event.defaultPrevented).toBe(true)
  })

  it('? opens shortcuts and Escape calls onEscape', () => {
    const c = setup()

    press('?')
    expect(c.onToggleShortcuts).toHaveBeenCalledTimes(1)

    press('Escape')
    expect(c.onEscape).toHaveBeenCalledTimes(1)
  })

  it('ignores shortcuts while ctrl, meta, or alt is held', () => {
    const c = setup()

    press('m', { ctrlKey: true })
    press('s', { metaKey: true })
    press('r', { altKey: true })
    press('j', { ctrlKey: true })

    expect(c.onToggleRead).not.toHaveBeenCalled()
    expect(c.onToggleSave).not.toHaveBeenCalled()
    expect(c.onToggleSort).not.toHaveBeenCalled()
    expect(c.onNavigate).not.toHaveBeenCalled()
  })

  it('does nothing when disabled', () => {
    const c = setup({ enabled: false })

    press('j')
    press('m')
    press('/')
    press('Escape')

    expect(c.onNavigate).not.toHaveBeenCalled()
    expect(c.onToggleRead).not.toHaveBeenCalled()
    expect(c.onFocusSearch).not.toHaveBeenCalled()
    expect(c.onEscape).not.toHaveBeenCalled()
  })

  it('TestShortcutsIgnoredInsideInputs', () => {
    const c = setup()
    const input = document.createElement('input')
    const textarea = document.createElement('textarea')
    document.body.append(input, textarea)

    try {
      input.focus()
      expect(document.activeElement).toBe(input)
      for (const key of ['j', 'k', 'n', 'p', 'o', 'Enter', '[', ']', 'm', 's', '+', '=', '-', 'v', 'r', 'A', '/', '?']) {
        fireEvent.keyDown(input, { key, shiftKey: key === 'A' })
      }

      textarea.focus()
      expect(document.activeElement).toBe(textarea)
      for (const key of ['j', 'm', '-', 'r']) {
        fireEvent.keyDown(textarea, { key })
      }

      expect(c.onNavigate).not.toHaveBeenCalled()
      expect(c.onMoveSelection).not.toHaveBeenCalled()
      expect(c.onToggleExpand).not.toHaveBeenCalled()
      expect(c.onTabChange).not.toHaveBeenCalled()
      expect(c.onToggleRead).not.toHaveBeenCalled()
      expect(c.onToggleSave).not.toHaveBeenCalled()
      expect(c.onToggleInto).not.toHaveBeenCalled()
      expect(c.onToggleNotInto).not.toHaveBeenCalled()
      expect(c.onOpenOriginal).not.toHaveBeenCalled()
      expect(c.onToggleSort).not.toHaveBeenCalled()
      expect(c.onMarkAllRead).not.toHaveBeenCalled()
      expect(c.onFocusSearch).not.toHaveBeenCalled()
      expect(c.onToggleShortcuts).not.toHaveBeenCalled()
      expect(c.onEscape).not.toHaveBeenCalled()

      fireEvent.keyDown(input, { key: 'Escape' })
      expect(c.onEscape).toHaveBeenCalledTimes(1)
    } finally {
      input.remove()
      textarea.remove()
    }
  })

  it('uses the latest options without rebinding the listener', () => {
    const { callbacks, options } = makeOptions()
    const { rerender } = renderHook(() => useKeyboardNav(options))
    const latestToggleRead = vi.fn<() => void>()

    options.onToggleRead = latestToggleRead
    rerender()

    press('m')
    expect(callbacks.onToggleRead).not.toHaveBeenCalled()
    expect(latestToggleRead).toHaveBeenCalledTimes(1)
  })

  it('removes the document listener on unmount', () => {
    const { callbacks, options } = makeOptions()
    const { unmount } = renderHook(() => useKeyboardNav(options))

    unmount()
    press('j')
    press('m')

    expect(callbacks.onNavigate).not.toHaveBeenCalled()
    expect(callbacks.onToggleRead).not.toHaveBeenCalled()
  })
})
