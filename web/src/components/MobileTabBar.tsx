import type { JSX } from 'react'
import type { StreamScope } from '../api/types'
import {
  IconBookmark,
  IconInbox,
  IconLibrary,
  IconNewspaper,
  IconSearch,
} from './Icons'

export interface MobileTabBarProps {
  activeScope: StreamScope
  libraryOpen: boolean
  unreadCount: number
  savedCount: number
  placement?: 'bottom' | 'gutter-right' | 'gutter-left'
  searchOpen?: boolean
  onSelectFrontPage: () => void
  onSelectStream: () => void
  onSelectSaved: () => void
  onOpenLibrary: () => void
  onToggleSearch?: () => void
}

function tabClass(active: boolean): string {
  return `edition-mobile-tab flex min-h-[48px] flex-1 flex-col items-center justify-center gap-0.5 rounded-lg py-1 transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-cobalt ${
    active ? 'edition-mobile-tab-active' : 'text-muted hover:text-ink'
  }`
}

function gutterTabClass(): string {
  return 'edition-duo-dock-btn flex flex-col items-center justify-center gap-0.5 py-1 transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-cobalt'
}

export function MobileTabBar({
  activeScope,
  libraryOpen,
  unreadCount,
  savedCount,
  placement = 'bottom',
  searchOpen = false,
  onSelectFrontPage,
  onSelectStream,
  onSelectSaved,
  onOpenLibrary,
  onToggleSearch,
}: MobileTabBarProps): JSX.Element {
  const editionActive = !libraryOpen && activeScope === 'frontpage'
  const streamActive = !libraryOpen && activeScope === 'all'
  const savedActive = !libraryOpen && activeScope === 'saved'

  if (placement === 'gutter-right' || placement === 'gutter-left') {
    return (
      <nav
        aria-label="Mobile navigation"
        data-testid="mobile-tab-bar"
        data-duo-gutter={placement === 'gutter-right' ? 'right' : 'left'}
        className="edition-duo-gutter-rail"
      >
        <div className="edition-duo-dock flex flex-col items-center gap-1">
          <button
            type="button"
            aria-current={editionActive ? 'page' : undefined}
            data-active={editionActive ? 'true' : undefined}
            onClick={onSelectFrontPage}
            className={gutterTabClass()}
          >
            <IconNewspaper className="h-5 w-5" />
            <span className="text-[10px] font-medium leading-tight">
              Edition
            </span>
          </button>

          <button
            type="button"
            aria-current={streamActive ? 'page' : undefined}
            data-active={streamActive ? 'true' : undefined}
            onClick={onSelectStream}
            className={gutterTabClass()}
          >
            <span className="relative">
              <IconInbox className="h-5 w-5" />
              {unreadCount > 0 ? (
                <span
                  data-testid="mobile-unread-dot"
                  aria-hidden="true"
                  className="mobile-unread-dot absolute -right-1 -top-0.5 h-2 w-2 rounded-full bg-cobalt ring-2 ring-canvas"
                />
              ) : null}
            </span>
            <span className="text-[10px] font-medium leading-tight">Unread</span>
          </button>

          <button
            type="button"
            aria-current={savedActive ? 'page' : undefined}
            data-active={savedActive ? 'true' : undefined}
            onClick={onSelectSaved}
            className={gutterTabClass()}
          >
            <IconBookmark filled={savedActive} className="h-5 w-5" />
            <span className="text-[10px] font-medium leading-tight">Saved</span>
          </button>

          {onToggleSearch ? (
            <button
              type="button"
              aria-pressed={searchOpen}
              data-active={searchOpen ? 'true' : undefined}
              onClick={onToggleSearch}
              className={gutterTabClass()}
            >
              <IconSearch className="h-5 w-5" />
              <span className="text-[10px] font-medium leading-tight">
                Search
              </span>
            </button>
          ) : null}

          <button
            type="button"
            aria-expanded={libraryOpen}
            data-active={libraryOpen ? 'true' : undefined}
            onClick={onOpenLibrary}
            className={gutterTabClass()}
          >
            <IconLibrary className="h-5 w-5" />
            <span className="text-[10px] font-medium leading-tight">Library</span>
          </button>
        </div>
      </nav>
    )
  }

  return (
    <nav
      aria-label="Mobile navigation"
      data-testid="mobile-tab-bar"
      className="edition-glass-bar fixed inset-x-0 bottom-0 z-30 border-t border-border safe-px-2 pt-1 pb-[max(0.25rem,var(--safe-bottom))] md:hidden"
    >
      <div className="mx-auto flex max-w-md items-center justify-around gap-1">
        <button
          type="button"
          aria-current={editionActive ? 'page' : undefined}
          onClick={onSelectFrontPage}
          className={tabClass(editionActive)}
        >
          <IconNewspaper className="h-[21px] w-[21px]" />
          <span className="text-[11px] font-medium leading-tight">Edition</span>
        </button>

        <button
          type="button"
          aria-current={streamActive ? 'page' : undefined}
          onClick={onSelectStream}
          className={tabClass(streamActive)}
        >
          <span className="relative">
            <IconInbox className="h-[21px] w-[21px]" />
            {unreadCount > 0 ? (
              <span
                data-testid="mobile-unread-dot"
                aria-hidden="true"
                className="absolute -right-1 -top-0.5 h-2 w-2 rounded-full bg-cobalt ring-2 ring-canvas"
              />
            ) : null}
          </span>
          <span className="text-[11px] font-medium leading-tight">Unread</span>
        </button>

        <button
          type="button"
          aria-current={savedActive ? 'page' : undefined}
          onClick={onSelectSaved}
          className={tabClass(savedActive)}
        >
          <span className="relative">
            <IconBookmark filled={savedActive} className="h-[21px] w-[21px]" />
            {savedCount > 0 ? (
              <span className="sr-only">{savedCount} saved</span>
            ) : null}
          </span>
          <span className="text-[11px] font-medium leading-tight">Saved</span>
        </button>

        <button
          type="button"
          aria-expanded={libraryOpen}
          onClick={onOpenLibrary}
          className={tabClass(libraryOpen)}
        >
          <IconLibrary className="h-[21px] w-[21px]" />
          <span className="text-[11px] font-medium leading-tight">Library</span>
        </button>
      </div>
    </nav>
  )
}
