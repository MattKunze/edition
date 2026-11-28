import { useEffect, useRef } from 'react'

export interface KeyboardNavOptions {
  enabled?: boolean
  itemCount: number
  selectedIndex: number
  expandedKey: string | null
  onMoveSelection: (index: number) => void
  onNavigate: (delta: 1 | -1) => void
  onLeaveExpandedCluster?: () => void
  onToggleExpand: () => void
  onTabChange: (delta: 1 | -1) => void
  onToggleRead: () => void
  onToggleSave: () => void
  onToggleInto: () => void
  onToggleNotInto: () => void
  onOpenOriginal: () => void
  onToggleSort: () => void
  onMarkAllRead: () => void
  onJumpAllUnread: () => void
  onJumpSaved: () => void
  onOpenQuickSwitcher: () => void
  onFocusSearch: () => void
  onToggleShortcuts: () => void
  onEscape: () => void
}

function isEditableTarget(target: EventTarget | null): boolean {
  return (
    target instanceof HTMLInputElement ||
    target instanceof HTMLTextAreaElement ||
    target instanceof HTMLSelectElement ||
    (target instanceof HTMLElement && target.isContentEditable)
  )
}

function leaveExpandedCluster(options: KeyboardNavOptions): void {
  if (options.expandedKey !== null) {
    options.onLeaveExpandedCluster?.()
  }
}

/**
 * Global Google Reader-style keyboard bindings. One document listener reads the
 * latest options through a ref, so changing callbacks never re-binds it.
 */
export function useKeyboardNav(options: KeyboardNavOptions): void {
  const optionsRef = useRef(options)

  useEffect(() => {
    optionsRef.current = options
  })

  useEffect(() => {
    let pendingG = false

    const handleKeyDown = (event: KeyboardEvent) => {
      const opts = optionsRef.current
      if (opts.enabled === false) {
        pendingG = false
        return
      }
      if (event.ctrlKey || event.metaKey || event.altKey) {
        return
      }

      // Escape is the one shortcut that still works inside an editable control.
      if (event.key === 'Escape') {
        pendingG = false
        opts.onEscape()
        return
      }
      if (isEditableTarget(event.target)) {
        return
      }

      if (pendingG) {
        pendingG = false
        if (event.key === 'a') {
          opts.onJumpAllUnread()
          return
        }
        if (event.key === 's') {
          opts.onJumpSaved()
          return
        }
        if (event.key === 't') {
          opts.onOpenQuickSwitcher()
          return
        }
        // Any other key cancels the chord and falls through to normal bindings.
      }

      if (event.key === 'A' || (event.key === 'a' && event.shiftKey)) {
        opts.onMarkAllRead()
        return
      }

      switch (event.key) {
        case 'j':
          leaveExpandedCluster(opts)
          opts.onNavigate(1)
          break
        case 'k':
          leaveExpandedCluster(opts)
          opts.onNavigate(-1)
          break
        case 'n':
          if (opts.itemCount > 0) {
            opts.onMoveSelection(Math.min(opts.selectedIndex + 1, opts.itemCount - 1))
          }
          break
        case 'p':
          if (opts.itemCount > 0) {
            opts.onMoveSelection(Math.max(opts.selectedIndex - 1, 0))
          }
          break
        case 'o':
        case 'Enter':
          opts.onToggleExpand()
          break
        case '[':
          opts.onTabChange(-1)
          break
        case ']':
          opts.onTabChange(1)
          break
        case 'm':
          opts.onToggleRead()
          break
        case 's':
          opts.onToggleSave()
          break
        case '+':
        case '=':
          opts.onToggleInto()
          break
        case '-':
          opts.onToggleNotInto()
          break
        case 'v':
          opts.onOpenOriginal()
          break
        case 'r':
          opts.onToggleSort()
          break
        case 'g':
          pendingG = true
          break
        case '/':
          event.preventDefault()
          opts.onFocusSearch()
          break
        case '?':
          opts.onToggleShortcuts()
          break
        default:
          break
      }
    }

    document.addEventListener('keydown', handleKeyDown)
    return () => {
      document.removeEventListener('keydown', handleKeyDown)
    }
  }, [])
}
