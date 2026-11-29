import type { JSX } from 'react'
import type { StreamScope } from '../api/types'
import {
  IconBookmark,
  IconInbox,
  IconLibrary,
  IconNewspaper,
} from './Icons'

export interface MobileTabBarProps {
  activeScope: StreamScope
  libraryOpen: boolean
  unreadCount: number
  savedCount: number
  onSelectFrontPage: () => void
  onSelectStream: () => void
  onSelectSaved: () => void
  onOpenLibrary: () => void
}

function tabClass(active: boolean): string {
  return `edition-mobile-tab flex min-h-[48px] flex-1 flex-col items-center justify-center gap-0.5 rounded-lg py-1 transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-cobalt ${
    active ? 'text-cobalt' : 'text-muted hover:text-ink'
  }`
}

export function MobileTabBar({
  activeScope,
  libraryOpen,
  unreadCount,
  savedCount,
  onSelectFrontPage,
  onSelectStream,
  onSelectSaved,
  onOpenLibrary,
}: MobileTabBarProps): JSX.Element {
  const editionActive = !libraryOpen && activeScope === 'frontpage'
  const streamActive = !libraryOpen && activeScope === 'all'
  const savedActive = !libraryOpen && activeScope === 'saved'

  return (
    <nav
      aria-label="Mobile navigation"
      data-testid="mobile-tab-bar"
      className="fixed inset-x-0 bottom-0 z-30 border-t border-border bg-canvas/92 safe-px-2 pt-1 pb-[max(0.25rem,var(--safe-bottom))] backdrop-blur-xl md:hidden"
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
