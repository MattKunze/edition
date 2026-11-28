import type { JSX } from 'react'
import type { StreamItem } from '../api/types'
import type { SwipeRowHandlers } from './StreamList'

export interface StreamRowProps {
  item: StreamItem
  index: number
  selected: boolean
  dimmed: boolean
  swipeHandlers?: SwipeRowHandlers
  swipeOffsetX?: number
  /** StreamList supplies the sort-specific opacity class for dimmed rows. */
  className?: string
  onActivate: () => void
  onToggleRead: (isRead: boolean) => void
  onToggleSave: (isSaved: boolean) => void
  onFeedback: (value: 1 | -1) => void
}

const actionButtonClass =
  'inline-flex h-7 w-7 items-center justify-center rounded text-sm text-slate-400 hover:bg-slate-100 hover:text-slate-700 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-blue-700'

const pillClass =
  'inline-flex max-w-[14rem] truncate items-center rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-600'

/**
 * Compact relative age used in dense rows and cluster source tabs.
 * Buckets: now, Nm, Nh, Nd, Nw, Nmo, Ny.
 */
export function formatAge(publishedAt: string): string {
  const timestamp = new Date(publishedAt).getTime()
  if (Number.isNaN(timestamp)) return ''

  const elapsedSeconds = Math.floor(Math.max(0, Date.now() - timestamp) / 1000)
  if (elapsedSeconds < 60) return 'now'

  const elapsedMinutes = Math.floor(elapsedSeconds / 60)
  if (elapsedMinutes < 60) return `${elapsedMinutes}m`

  const elapsedHours = Math.floor(elapsedMinutes / 60)
  if (elapsedHours < 24) return `${elapsedHours}h`

  const elapsedDays = Math.floor(elapsedHours / 24)
  if (elapsedDays < 7) return `${elapsedDays}d`
  if (elapsedDays < 30) return `${Math.floor(elapsedDays / 7)}w`
  if (elapsedDays < 365) return `${Math.floor(elapsedDays / 30)}mo`
  return `${Math.floor(elapsedDays / 365)}y`
}

export function StreamRow({
  item,
  index,
  selected,
  dimmed,
  swipeHandlers,
  swipeOffsetX,
  className,
  onActivate,
  onToggleRead,
  onToggleSave,
  onFeedback,
}: StreamRowProps): JSX.Element {
  const isCluster = item.kind === 'cluster'
  const clusterBadge =
    item.distinct_feed_count >= 2
      ? `${item.distinct_feed_count} sources`
      : item.article_count >= 2
        ? `${item.article_count} posts`
        : '1 source'
  const topics = item.topics.slice(0, 2)

  return (
    <li
      aria-selected={selected}
      data-index={index}
      data-dimmed={dimmed ? 'true' : undefined}
      className={[
        'group border-l-2',
        selected ? 'border-blue-700 bg-blue-50/40' : 'border-transparent',
        className ?? '',
      ]
        .filter(Boolean)
        .join(' ')}
    >
      <div
        className={`relative flex items-stretch overflow-hidden ${
          swipeOffsetX ? '' : 'transition-transform duration-150'
        }`}
        style={{
          transform: swipeOffsetX
            ? `translateX(${swipeOffsetX}px)`
            : undefined,
        }}
        {...swipeHandlers}
      >
        <button
          type="button"
          onClick={onActivate}
          className="flex min-w-0 flex-1 flex-col gap-1 px-4 py-2.5 text-left focus:outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-blue-600 md:px-3 md:py-2"
        >
          <span className="flex min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap text-xs text-slate-500">
            {isCluster ? (
              <span className="inline-flex shrink-0 items-center rounded-full bg-blue-50 px-2 py-0.5 text-[11px] font-medium text-blue-700">
                {clusterBadge}
              </span>
            ) : (
              <span className="max-w-[12rem] truncate font-medium text-slate-600">
                {item.feed_title ?? 'Source'}
              </span>
            )}
            <span aria-hidden="true">·</span>
            <time dateTime={item.published_at} className="shrink-0">
              {formatAge(item.published_at)}
            </time>
            {topics.map((topic) => (
              <span key={topic.id} className={pillClass}>
                {topic.name}
              </span>
            ))}
          </span>
          <span className="line-clamp-2 text-[14px] font-medium leading-5 text-slate-900 md:line-clamp-1">
            {item.headline}
          </span>
        </button>
        <div className="hidden shrink-0 items-center gap-0.5 pr-2 md:flex">
          <button
            type="button"
            aria-label="Into this"
            title="Into this"
            aria-pressed={item.feedback_value === 1}
            onClick={(event) => {
              event.stopPropagation()
              onFeedback(1)
            }}
            className={actionButtonClass}
          >
            +
          </button>
          <button
            type="button"
            aria-label="Not into this"
            title="Not into this"
            aria-pressed={item.feedback_value === -1}
            onClick={(event) => {
              event.stopPropagation()
              onFeedback(-1)
            }}
            className={actionButtonClass}
          >
            −
          </button>
          <button
            type="button"
            aria-label={item.is_saved ? 'Unsave' : 'Save'}
            title={item.is_saved ? 'Unsave' : 'Save'}
            onClick={(event) => {
              event.stopPropagation()
              onToggleSave(!item.is_saved)
            }}
            className={`${actionButtonClass} ${
              item.is_saved ? 'text-amber-500' : ''
            }`}
          >
            {item.is_saved ? '★' : '☆'}
          </button>
          <button
            type="button"
            aria-label={item.is_read ? 'Mark unread' : 'Mark read'}
            title={item.is_read ? 'Mark unread' : 'Mark read'}
            onClick={(event) => {
              event.stopPropagation()
              onToggleRead(!item.is_read)
            }}
            className={`${actionButtonClass} ${
              item.is_read ? 'text-blue-700' : ''
            }`}
          >
            ✓
          </button>
        </div>
      </div>
    </li>
  )
}
