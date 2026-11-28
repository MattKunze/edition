import { useState } from 'react'
import type { JSX, ReactNode } from 'react'
import type { Article, StreamItem } from '../api/types'
import type { FocusTarget } from '../hooks/useKeyboardNav'
import { DEFAULT_SWIPE_THRESHOLD } from '../hooks/useSwipeTriage'
import { articleExcerpt, formatAge } from '../lib/format'
import { sanitizeHtml } from '../lib/sanitizeHtml'
import { safeExternalUrl } from '../lib/url'
import { ExpandedArticle } from './ExpandedArticle'
import {
  IconCheck,
  IconChevron,
  IconMinus,
  IconPlus,
  IconStar,
} from './Icons'
import { SubArticleRow } from './SubArticleRow'
import type { SwipeRowHandlers } from './StreamList'

export interface StoryCardProps {
  item: StreamItem
  index: number
  focus: FocusTarget
  openSubArticles: ReadonlySet<number>
  openArticles: ReadonlySet<number>
  foldedClusters: ReadonlySet<number>
  peekUnfolded: ReadonlySet<number>
  articlesById: Record<number, Article>
  loadingArticleIds: ReadonlySet<number>
  swipeHandlers?: SwipeRowHandlers
  swipeOffsetX?: number
  swipeThreshold?: number
  onFocus: (target: FocusTarget) => void
  onToggleSubArticles: (clusterId: number) => void
  onToggleSubArticle: (articleId: number) => void
  onToggleStandalone: (articleId: number) => void
  onPeek: (itemId: number) => void
  onArticleRead: (articleId: number, isRead: boolean) => void
  onClusterRead: (item: StreamItem, isRead: boolean) => void
  onSave: (articleId: number, isSaved: boolean) => void
  onFeedback: (
    targetType: 'article' | 'cluster',
    targetId: number,
    value: -1 | 0 | 1,
  ) => void
}

const actionButtonClass =
  'inline-flex h-9 w-9 items-center justify-center rounded-lg text-subtle transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:h-7 sm:w-7 sm:rounded-md'

const entryBaseClass =
  'border-l-2 py-5 pl-4 pr-3 transition-colors duration-150 sm:py-7 sm:pl-5 sm:pr-4'

function unreadDotClass(isRead: boolean): string {
  return isRead
    ? 'h-2 w-2 shrink-0 rounded-full border border-subtle/60'
    : 'h-2 w-2 shrink-0 rounded-full bg-cobalt'
}

function clusterSourceLabel(item: StreamItem): string {
  if (item.distinct_feed_count >= 2) return `${item.distinct_feed_count} sources`
  return `${item.article_count} ${item.article_count === 1 ? 'post' : 'posts'}`
}

function mutedBadge(item: StreamItem): string {
  if (item.kind === 'cluster') {
    const count =
      item.distinct_feed_count >= 2
        ? item.distinct_feed_count
        : item.article_count
    return `Muted · ${count} ${count === 1 ? 'source' : 'sources'}`
  }
  return `Muted · ${item.feed_title ?? 'Source'}`
}

function SwipeRowFrame({
  offsetX = 0,
  threshold = DEFAULT_SWIPE_THRESHOLD,
  isRead,
  isMuted,
  surfaceClassName,
  children,
}: {
  offsetX?: number
  threshold?: number
  isRead: boolean
  isMuted: boolean
  surfaceClassName: string
  children: ReactNode
}): JSX.Element {
  const swipingRight = offsetX > 0
  const swipingLeft = offsetX < 0
  const armed = Math.abs(offsetX) >= threshold

  return (
    <div className="relative overflow-hidden">
      {swipingRight ? (
        <div
          aria-hidden="true"
          data-swipe-tray="right"
          className={`pointer-events-none absolute inset-0 flex items-center justify-start px-5 transition-colors duration-150 ${
            armed
              ? 'bg-cobalt text-white'
              : 'bg-cobalt-soft text-cobalt'
          }`}
        >
          <span className="inline-flex items-center gap-2 text-[13px] font-semibold tracking-[-0.01em]">
            <IconCheck className="h-4 w-4" />
            <span>{isRead ? 'Mark unread' : 'Mark read'}</span>
          </span>
        </div>
      ) : null}
      {swipingLeft ? (
        <div
          aria-hidden="true"
          data-swipe-tray="left"
          className={`pointer-events-none absolute inset-0 flex items-center justify-end px-5 transition-colors duration-150 ${
            armed
              ? 'bg-muted text-white'
              : 'bg-surface-hover text-prose'
          }`}
        >
          <span className="inline-flex items-center gap-2 text-[13px] font-semibold tracking-[-0.01em]">
            <span>{isMuted ? 'Unmute' : 'Less like this'}</span>
            <IconMinus className="h-4 w-4" />
          </span>
        </div>
      ) : null}
      <div
        data-swipe-surface="true"
        style={{
          transform: offsetX ? `translateX(${offsetX}px)` : undefined,
        }}
        className={`${surfaceClassName} relative ${
          offsetX ? '' : 'transition-transform duration-200 ease-out'
        }`}
      >
        {children}
      </div>
    </div>
  )
}

export function SummaryThumbnail({
  src,
  muted = false,
}: {
  src?: string
  muted?: boolean
}): JSX.Element | null {
  const [failed, setFailed] = useState(false)
  const safe = safeExternalUrl(src)
  if (!safe || failed) return null
  return (
    <img
      data-summary-thumbnail="true"
      src={safe}
      alt=""
      loading="lazy"
      decoding="async"
      referrerPolicy="no-referrer"
      onError={() => setFailed(true)}
      className={`float-right mb-2.5 ml-4 h-[84px] w-[120px] rounded-md bg-surface object-cover ring-1 ring-inset ring-ink/8 transition-[filter,opacity] duration-200 sm:ml-5 sm:h-[96px] sm:w-[144px] ${
        muted ? 'grayscale opacity-65' : ''
      }`}
    />
  )
}

interface MutedStripProps {
  item: StreamItem
  index: number
  focused: boolean
  swipeHandlers?: SwipeRowHandlers
  swipeOffsetX?: number
  swipeThreshold?: number
  onFocus: () => void
  onPeek: (itemId: number) => void
  onFeedback: (
    targetType: 'article' | 'cluster',
    targetId: number,
    value: -1 | 0 | 1,
  ) => void
}

function MutedStrip({
  item,
  index,
  focused,
  swipeHandlers,
  swipeOffsetX,
  swipeThreshold,
  onFocus,
  onPeek,
  onFeedback,
}: MutedStripProps): JSX.Element {
  return (
    <li
      data-focus-key={`item-${index}`}
      data-focus-index={index}
      data-dimmed="true"
      data-read={item.is_read ? 'true' : undefined}
      aria-selected={focused}
      style={{ scrollMarginTop: 68, touchAction: 'pan-y' }}
      {...swipeHandlers}
      className={`border-l-2 transition-colors duration-150 ${
        item.is_read ? 'bg-surface-read' : 'bg-canvas'
      } ${focused ? 'border-l-cobalt' : 'border-l-transparent'}`}
    >
      <SwipeRowFrame
        offsetX={swipeOffsetX}
        threshold={swipeThreshold}
        isRead={item.is_read}
        isMuted={true}
        surfaceClassName={`py-3 pl-4 pr-3 sm:pl-5 sm:pr-4 ${
          item.is_read ? 'bg-surface-read' : 'bg-canvas'
        }`}
      >
        <div
          onClick={() => {
            onFocus()
            onPeek(item.id)
          }}
          className="flex cursor-pointer items-center gap-2.5 text-[13px]"
        >
          <span aria-hidden="true" className={unreadDotClass(item.is_read)} />
          <span className="min-w-0 flex-1 truncate text-muted">
            {item.headline}
          </span>
          <span className="hidden shrink-0 text-[13px] text-subtle sm:inline">
            {mutedBadge(item)}
          </span>
          <button
            type="button"
            onClick={(event) => {
              event.stopPropagation()
              onPeek(item.id)
            }}
            className="shrink-0 rounded-md px-2 py-1 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink"
          >
            Show
          </button>
          <button
            type="button"
            aria-label="Unmute"
            onClick={(event) => {
              event.stopPropagation()
              onFeedback(item.kind, item.id, 0)
            }}
            className="shrink-0 rounded-md px-2 py-1 text-[13px] font-medium text-subtle transition-colors duration-150 hover:bg-surface-hover hover:text-ink"
          >
            Undo
          </button>
        </div>
      </SwipeRowFrame>
    </li>
  )
}

export function StoryCard({
  item,
  index,
  focus,
  openSubArticles,
  openArticles,
  foldedClusters,
  peekUnfolded,
  articlesById,
  loadingArticleIds,
  swipeHandlers,
  swipeOffsetX,
  swipeThreshold,
  onFocus,
  onToggleSubArticles,
  onToggleSubArticle,
  onToggleStandalone,
  onPeek,
  onArticleRead,
  onClusterRead,
  onSave,
  onFeedback,
}: StoryCardProps): JSX.Element {
  const [overviewExpanded, setOverviewExpanded] = useState(false)
  const topFocused = focus.itemIndex === index && focus.subIndex === null
  const focusCard = (): void => onFocus({ itemIndex: index, subIndex: null })

  if (item.is_dimmed && !peekUnfolded.has(item.id)) {
    return (
      <MutedStrip
        item={item}
        index={index}
        focused={topFocused}
        swipeHandlers={swipeHandlers}
        swipeOffsetX={swipeOffsetX}
        swipeThreshold={swipeThreshold}
        onFocus={focusCard}
        onPeek={onPeek}
        onFeedback={onFeedback}
      />
    )
  }

  const topics = item.topics.slice(0, 2)
  const overviewHtml = item.overview_html?.trim() ?? ''
  const previewHtml = item.preview_html?.trim() ?? ''
  const sourcesFolded = foldedClusters.has(item.id)
  const sourceCount = item.articles.length
  const standaloneOpen = openArticles.has(item.id)
  const standaloneArticle = articlesById[item.id] ?? item.articles[0]
  const standaloneBrief =
    item.snippet?.trim() || articleExcerpt(standaloneArticle ?? item)
  const previewHasImage = /<img\b/i.test(previewHtml)
  const surfaceBg = item.is_read ? 'bg-surface-read' : 'bg-canvas'

  return (
    <li
      data-focus-key={`item-${index}`}
      data-focus-index={index}
      data-dimmed={item.is_dimmed ? 'true' : undefined}
      data-read={item.is_read ? 'true' : undefined}
      aria-selected={topFocused}
      style={{ scrollMarginTop: 68, touchAction: 'pan-y' }}
      {...swipeHandlers}
      className={`border-l-2 transition-colors duration-150 ${surfaceBg} ${
        topFocused ? 'border-l-cobalt' : 'border-l-transparent'
      }`}
    >
      <SwipeRowFrame
        offsetX={swipeOffsetX}
        threshold={swipeThreshold}
        isRead={item.is_read}
        isMuted={item.is_dimmed}
        surfaceClassName={`${entryBaseClass} border-l-0 ${surfaceBg}`}
      >
        {/* Calm single-line typographic metadata bar */}
        <div className="flex min-w-0 items-center gap-x-2 text-[13px] text-muted">
          <div className="flex min-w-0 flex-1 items-center gap-x-2 overflow-hidden">
            <span aria-hidden="true" className={unreadDotClass(item.is_read)} />
            {item.kind === 'cluster' ? (
              <span
                className={`shrink-0 font-medium ${
                  item.is_read ? 'text-subtle' : 'text-cobalt'
                }`}
              >
                {clusterSourceLabel(item)}
              </span>
            ) : (
              <span
                className={`min-w-0 truncate font-medium ${
                  item.is_read ? 'text-subtle' : 'text-prose'
                }`}
              >
                {item.feed_title ?? 'Source'}
              </span>
            )}
            <span aria-hidden="true" className="shrink-0 text-subtle">
              ·
            </span>
            <time
              dateTime={item.published_at}
              className="shrink-0 tabular-nums text-subtle"
            >
              {formatAge(item.published_at)}
            </time>
            {topics.map((topic, topicIndex) => (
              <span
                key={topic.id}
                className={`${
                  topicIndex === 0
                    ? 'hidden sm:inline-flex'
                    : 'hidden xl:inline-flex'
                } min-w-0 items-center gap-2 overflow-hidden text-subtle`}
              >
                <span aria-hidden="true" className="shrink-0">
                  ·
                </span>
                <span className="truncate">{topic.name}</span>
              </span>
            ))}
          </div>
          <div
            role="group"
            aria-label={item.kind === 'cluster' ? 'Cluster actions' : 'Article actions'}
            className="flex shrink-0 items-center gap-0.5"
          >
            <button
              type="button"
              aria-label="More like this"
              title="More like this"
              aria-pressed={item.feedback_value === 1}
              onClick={() =>
                onFeedback(
                  item.kind,
                  item.id,
                  item.feedback_value === 1 ? 0 : 1,
                )
              }
              className={`${actionButtonClass} ${
                item.feedback_value === 1 ? 'bg-cobalt-soft text-cobalt' : ''
              }`}
            >
              <IconPlus />
            </button>
            <button
              type="button"
              aria-label="Less like this"
              title="Less like this"
              aria-pressed={item.feedback_value === -1}
              onClick={() =>
                onFeedback(
                  item.kind,
                  item.id,
                  item.feedback_value === -1 ? 0 : -1,
                )
              }
              className={`${actionButtonClass} ${
                item.feedback_value === -1 ? 'bg-red-50 text-crimson' : ''
              }`}
            >
              <IconMinus />
            </button>
            {item.kind === 'article' ? (
              <button
                type="button"
                aria-label={item.is_saved ? 'Unsave' : 'Save'}
                title={item.is_saved ? 'Unsave' : 'Save'}
                onClick={() => onSave(item.id, !item.is_saved)}
                className={`${actionButtonClass} ${
                  item.is_saved ? 'text-amber-save' : ''
                }`}
              >
                <IconStar filled={item.is_saved} />
              </button>
            ) : null}
            <button
              type="button"
              aria-label={
                item.kind === 'cluster'
                  ? item.is_read
                    ? 'Mark cluster unread'
                    : 'Mark cluster read'
                  : item.is_read
                    ? 'Mark unread'
                    : 'Mark read'
              }
              title={
                item.kind === 'cluster'
                  ? item.is_read
                    ? 'Mark cluster unread'
                    : 'Mark cluster read'
                  : item.is_read
                    ? 'Mark unread'
                    : 'Mark read'
              }
              onClick={() =>
                item.kind === 'cluster'
                  ? onClusterRead(item, !item.is_read)
                  : onArticleRead(item.id, !item.is_read)
              }
              className={`${actionButtonClass} ${
                item.is_read ? 'text-cobalt' : ''
              }`}
            >
              <IconCheck />
            </button>
          </div>
        </div>

        {/* Editorial serif headline */}
        <h2
          className={`mt-2 font-serif leading-[1.24] tracking-[-0.02em] ${
            item.kind === 'cluster'
              ? 'text-[22px] sm:text-[23px]'
              : 'text-[20px] sm:text-[21px]'
          } ${item.is_read ? 'font-normal text-muted' : 'font-medium text-ink'}`}
        >
          <button
            type="button"
            onClick={focusCard}
            className="max-w-full text-left focus:outline-none focus-visible:underline focus-visible:decoration-cobalt focus-visible:underline-offset-4"
          >
            {item.headline}
          </button>
        </h2>

        {item.kind === 'cluster' ? (
          <>
            <div className="mt-3.5 flow-root">
              <SummaryThumbnail src={item.image_url} muted={item.is_read} />
              {overviewHtml ? (
                <>
                  <div
                    className={`edition-prose edition-summary ${
                      overviewExpanded ? '' : 'line-clamp-5 md:line-clamp-none'
                    }`}
                    dangerouslySetInnerHTML={{ __html: sanitizeHtml(overviewHtml) }}
                  />
                  {!overviewExpanded ? (
                    <button
                      type="button"
                      onClick={() => setOverviewExpanded(true)}
                      className="mt-2 text-[13px] font-medium text-cobalt hover:text-cobalt-hover md:hidden"
                    >
                      Show full overview
                    </button>
                  ) : null}
                </>
              ) : (
                <p className="text-sm italic text-subtle">
                  Generating overview...
                </p>
              )}
            </div>

            {sourceCount > 0 ? (
              sourcesFolded ? (
                <button
                  type="button"
                  aria-expanded={false}
                  onClick={() => onToggleSubArticles(item.id)}
                  className="mt-4 inline-flex items-center gap-1.5 rounded-md border border-border bg-canvas px-3 py-1.5 text-[13px] font-medium text-muted transition-colors duration-150 hover:bg-surface hover:text-ink"
                >
                  <IconChevron open={false} className="h-3.5 w-3.5 text-subtle" />
                  {`${sourceCount} ${sourceCount === 1 ? 'source' : 'sources'}`}
                </button>
              ) : (
                <section
                  aria-label={`Sources for ${item.headline}`}
                  className="mt-5 border-t border-border-subtle pt-3.5"
                >
                  <div className="mb-2 flex items-center justify-between">
                    <button
                      type="button"
                      aria-expanded={true}
                      onClick={() => onToggleSubArticles(item.id)}
                      className="inline-flex items-center gap-1.5 text-[13px] font-medium text-muted transition-colors duration-150 hover:text-ink"
                    >
                      <IconChevron open={true} className="h-3.5 w-3.5 text-subtle" />
                      <span>{`Sources (${sourceCount})`}</span>
                    </button>
                    <button
                      type="button"
                      aria-label="Collapse sources"
                      title="Collapse sources (←)"
                      onClick={() => onToggleSubArticles(item.id)}
                      className="rounded px-2 py-1 text-[13px] text-subtle transition-colors duration-150 hover:bg-surface-hover hover:text-ink"
                    >
                      Hide
                    </button>
                  </div>
                  <ol className="space-y-1 border-l border-border pl-4">
                    {item.articles.map((article, subIndex) => (
                      <SubArticleRow
                        key={article.id}
                        article={article}
                        itemIndex={index}
                        subIndex={subIndex}
                        focused={
                          focus.itemIndex === index && focus.subIndex === subIndex
                        }
                        open={openSubArticles.has(article.id)}
                        loading={loadingArticleIds.has(article.id)}
                        cached={articlesById[article.id]}
                        onFocus={() =>
                          onFocus({ itemIndex: index, subIndex })
                        }
                        onToggleOpen={() => onToggleSubArticle(article.id)}
                        onToggleRead={(isRead) =>
                          onArticleRead(article.id, isRead)
                        }
                        onToggleSave={(isSaved) =>
                          onSave(article.id, isSaved)
                        }
                      />
                    ))}
                  </ol>
                </section>
              )
            ) : null}
          </>
        ) : standaloneOpen ? (
          standaloneArticle ? (
            <ExpandedArticle
              article={standaloneArticle}
              onToggleRead={(isRead) => onArticleRead(standaloneArticle.id, isRead)}
              onToggleSave={(isSaved) => onSave(standaloneArticle.id, isSaved)}
              onFeedback={(value) =>
                onFeedback('article', standaloneArticle.id, value)
              }
              showFeedback={false}
              embedded
            />
          ) : (
            <p className="mt-3 text-sm text-subtle">Loading article...</p>
          )
        ) : previewHtml ? (
          <div className="mt-3 flow-root">
            {previewHasImage ? null : (
              <SummaryThumbnail src={item.image_url} muted={item.is_read} />
            )}
            <div
              className="edition-prose edition-summary"
              dangerouslySetInnerHTML={{ __html: sanitizeHtml(previewHtml) }}
            />
            <button
              type="button"
              onClick={() => onToggleStandalone(item.id)}
              className={`mt-2.5 text-[13px] font-medium transition-colors duration-150 ${
                item.is_read
                  ? 'text-muted hover:text-ink'
                  : 'text-cobalt hover:text-cobalt-hover'
              }`}
            >
              Full article →
            </button>
          </div>
        ) : (
          <div className="mt-2.5 flow-root">
            <SummaryThumbnail src={item.image_url} muted={item.is_read} />
            {standaloneBrief ? (
              <p
                className={`line-clamp-3 max-w-[65ch] text-[15px] leading-[1.64] sm:text-[14.5px] ${
                  item.is_read ? 'text-subtle' : 'text-muted'
                }`}
              >
                {standaloneBrief}
              </p>
            ) : null}
            <button
              type="button"
              onClick={() => onToggleStandalone(item.id)}
              className={`mt-2.5 text-[13px] font-medium transition-colors duration-150 ${
                item.is_read
                  ? 'text-muted hover:text-ink'
                  : 'text-cobalt hover:text-cobalt-hover'
              }`}
            >
              Read full post →
            </button>
          </div>
        )}
      </SwipeRowFrame>
    </li>
  )
}
