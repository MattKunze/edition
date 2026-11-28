import type { JSX } from 'react'
import type { Article } from '../api/types'
import { articleExcerpt, formatAge } from '../lib/format'
import { safeExternalUrl } from '../lib/url'
import { ExpandedArticle } from './ExpandedArticle'

export interface SubArticleRowProps {
  article: Article
  itemIndex: number
  subIndex: number
  focused: boolean
  open: boolean
  loading: boolean
  cached?: Article
  onFocus: () => void
  onToggleOpen: () => void
  onToggleRead: (isRead: boolean) => void
  onToggleSave: (isSaved: boolean) => void
}

const iconButtonClass =
  'inline-flex h-6 w-6 items-center justify-center rounded text-xs text-stone-400 hover:bg-stone-100 hover:text-stone-700 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-blue-700'

export function SubArticleRow({
  article,
  itemIndex,
  subIndex,
  focused,
  open,
  loading,
  cached,
  onFocus,
  onToggleOpen,
  onToggleRead,
  onToggleSave,
}: SubArticleRowProps): JSX.Element {
  const display = cached ?? article
  const brief = articleExcerpt(display)
  const externalUrl = safeExternalUrl(display.url)

  return (
    <li
      data-focus-key={`sub-${itemIndex}-${subIndex}`}
      data-read={display.is_read ? 'true' : undefined}
      aria-selected={focused}
      style={{ scrollMarginTop: 68 }}
      className={`border-l-2 ${
        focused
          ? 'rounded-r-md border-l-blue-700 bg-blue-50/40'
          : 'border-l-transparent'
      }`}
    >
      <div className="py-1.5 pl-1.5 pr-1">
        <div className="flex items-start gap-1.5">
          <button
            type="button"
            aria-expanded={open}
            onClick={() => {
              onFocus()
              onToggleOpen()
            }}
            className="flex min-w-0 flex-1 flex-col items-start text-left focus:outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-blue-600"
          >
            <span className="flex w-full min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap text-xs text-stone-500">
              <span aria-hidden="true" className="shrink-0">
                {open ? '▾' : '▸'}
              </span>
              <span className="min-w-0 truncate font-medium text-stone-600">
                {display.feed_title || 'Source'}
              </span>
              <span aria-hidden="true" className="shrink-0">
                ·
              </span>
              <time dateTime={display.published_at} className="shrink-0">
                {formatAge(display.published_at)}
              </time>
            </span>
            <span
              className={`mt-0.5 text-[14px] font-medium leading-snug ${
                display.is_read ? 'text-stone-500' : 'text-zinc-900'
              }`}
            >
              {display.title}
            </span>
            {!open && brief ? (
              <span
                className={`mt-0.5 line-clamp-3 text-[13.5px] leading-relaxed ${
                  display.is_read ? 'text-stone-400' : 'text-zinc-600'
                }`}
              >
                {brief}
              </span>
            ) : null}
          </button>
          <div className="flex shrink-0 items-center gap-0.5">
            <button
              type="button"
              aria-label={display.is_saved ? 'Unsave' : 'Save'}
              title={display.is_saved ? 'Unsave' : 'Save'}
              onClick={(event) => {
                event.stopPropagation()
                onToggleSave(!display.is_saved)
              }}
              className={`${iconButtonClass} ${
                display.is_saved ? 'text-amber-500' : ''
              }`}
            >
              {display.is_saved ? '★' : '☆'}
            </button>
            {externalUrl ? (
              <a
                aria-label="Open original"
                title="Open original"
                href={externalUrl}
                target="_blank"
                rel="noopener noreferrer"
                onClick={(event) => event.stopPropagation()}
                className={iconButtonClass}
              >
                ↗
              </a>
            ) : null}
          </div>
        </div>

        {open ? (
          loading && !cached ? (
            <p className="px-2 py-3 text-xs text-stone-400">Loading article...</p>
          ) : (
            <ExpandedArticle
              article={display}
              onToggleRead={onToggleRead}
              onToggleSave={onToggleSave}
              onFeedback={() => undefined}
              showFeedback={false}
              embedded
            />
          )
        ) : null}
      </div>
    </li>
  )
}
