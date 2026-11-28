import { useState } from 'react'
import type { JSX } from 'react'
import type { Article, StreamItem } from '../api/types'
import type { FocusTarget } from '../hooks/useKeyboardNav'
import { articleExcerpt, formatAge } from '../lib/format'
import { sanitizeHtml } from '../lib/sanitizeHtml'
import { safeExternalUrl } from '../lib/url'
import { ExpandedArticle } from './ExpandedArticle'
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
  'inline-flex h-7 w-7 items-center justify-center rounded text-sm text-stone-400 hover:bg-stone-100 hover:text-stone-700 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-blue-700'

const pillClass =
  'inline-flex max-w-[14rem] truncate items-center rounded-full bg-stone-100 px-2 py-0.5 text-[11px] font-medium text-stone-600'

const pillReadClass =
  'inline-flex max-w-[14rem] truncate items-center rounded-full bg-stone-200/60 px-2 py-0.5 text-[11px] font-medium text-stone-400'

const cardClass =
  'mx-auto max-w-[760px] rounded-lg border-l-[3px] px-5 py-4 transition-colors transition-shadow'

function unreadDotClass(isRead: boolean): string {
  return isRead
    ? 'h-2 w-2 shrink-0 rounded-full border border-stone-300'
    : 'h-2 w-2 shrink-0 rounded-full bg-blue-700'
}

function clusterBadge(item: StreamItem): string {
  if (item.distinct_feed_count >= 2) return `${item.distinct_feed_count} sources`
  return `${item.article_count} ${item.article_count === 1 ? 'post' : 'posts'}`
}

function dimmedBadge(item: StreamItem): string {
  if (item.kind === 'cluster') {
    const count =
      item.distinct_feed_count >= 2
        ? item.distinct_feed_count
        : item.article_count
    return `Dimmed · ${count} ${count === 1 ? 'source' : 'sources'}`
  }
  return `Dimmed · ${item.feed_title ?? 'Source'}`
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
      className={`float-right mb-2 ml-4 h-20 w-28 rounded-lg border border-stone-200/80 bg-stone-100 object-cover transition-all sm:h-24 sm:w-36 ${
        muted ? 'grayscale opacity-65' : ''
      }`}
    />
  )
}

interface DimmedStripProps {
  item: StreamItem
  index: number
  focused: boolean
  swipeHandlers?: SwipeRowHandlers
  swipeOffsetX?: number
  onFocus: () => void
  onPeek: (itemId: number) => void
  onFeedback: (
    targetType: 'article' | 'cluster',
    targetId: number,
    value: -1 | 0 | 1,
  ) => void
}

function DimmedStrip({
  item,
  index,
  focused,
  swipeHandlers,
  swipeOffsetX,
  onFocus,
  onPeek,
  onFeedback,
}: DimmedStripProps): JSX.Element {
  return (
    <li
      data-focus-key={`item-${index}`}
      data-focus-index={index}
      data-dimmed="true"
      data-read={item.is_read ? 'true' : undefined}
      aria-selected={focused}
      style={{
        scrollMarginTop: 68,
        transform: swipeOffsetX ? `translateX(${swipeOffsetX}px)` : undefined,
      }}
      {...swipeHandlers}
      className={`${cardClass} ${
        item.is_read ? 'bg-stone-50/90' : 'bg-white'
      } ${focused ? 'border-l-blue-700 shadow-sm' : 'border-l-transparent'}`}
    >
      <div
        onClick={() => {
          onFocus()
          onPeek(item.id)
        }}
        className="flex cursor-pointer items-center gap-2 text-[13px]"
      >
        <span aria-hidden="true" className={unreadDotClass(item.is_read)} />
        <span className="min-w-0 flex-1 truncate text-stone-500">
          {item.headline}
        </span>
        <span className="shrink-0 text-[11px] text-stone-400">
          {dimmedBadge(item)}
        </span>
        <button
          type="button"
          onClick={(event) => {
            event.stopPropagation()
            onPeek(item.id)
          }}
          className="shrink-0 rounded px-1.5 py-0.5 text-[11px] font-medium text-stone-500 hover:bg-stone-100 hover:text-stone-700"
        >
          Unfold
        </button>
        <button
          type="button"
          aria-label="Undo dim"
          onClick={(event) => {
            event.stopPropagation()
            onFeedback(item.kind, item.id, 0)
          }}
          className="shrink-0 rounded px-1.5 py-0.5 text-[11px] font-medium text-stone-400 hover:bg-stone-100 hover:text-stone-700"
        >
          Undo
        </button>
      </div>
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
      <DimmedStrip
        item={item}
        index={index}
        focused={topFocused}
        swipeHandlers={swipeHandlers}
        swipeOffsetX={swipeOffsetX}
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

  return (
    <li
      data-focus-key={`item-${index}`}
      data-focus-index={index}
      data-dimmed={item.is_dimmed ? 'true' : undefined}
      data-read={item.is_read ? 'true' : undefined}
      aria-selected={topFocused}
      style={{
        scrollMarginTop: 68,
        transform: swipeOffsetX ? `translateX(${swipeOffsetX}px)` : undefined,
      }}
      {...swipeHandlers}
      className={`${cardClass} ${
        item.is_read ? 'bg-stone-50/90' : 'bg-white'
      } ${topFocused ? 'border-l-blue-700 shadow-sm' : 'border-l-transparent'}`}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs text-stone-500">
        <span aria-hidden="true" className={unreadDotClass(item.is_read)} />
        {item.kind === 'cluster' ? (
          <span
            className={`inline-flex shrink-0 items-center rounded-full px-2 py-0.5 text-[11px] font-medium ${
              item.is_read
                ? 'bg-stone-200/70 text-stone-500'
                : 'bg-blue-50 text-blue-700'
            }`}
          >
            {clusterBadge(item)}
          </span>
        ) : (
          <span
            className={`max-w-[14rem] truncate font-medium ${
              item.is_read ? 'text-stone-400' : 'text-stone-600'
            }`}
          >
            {item.feed_title ?? 'Source'}
          </span>
        )}
        <span aria-hidden="true">·</span>
        <time dateTime={item.published_at} className="shrink-0">
          {formatAge(item.published_at)}
        </time>
        {topics.map((topic) => (
          <span
            key={topic.id}
            className={item.is_read ? pillReadClass : pillClass}
          >
            {topic.name}
          </span>
        ))}
        <div
          role="group"
          aria-label={item.kind === 'cluster' ? 'Cluster actions' : 'Article actions'}
          className="ml-auto flex shrink-0 items-center gap-0.5"
        >
          <button
            type="button"
            aria-label="Into this"
            title="Into this"
            aria-pressed={item.feedback_value === 1}
            onClick={() =>
              onFeedback(
                item.kind,
                item.id,
                item.feedback_value === 1 ? 0 : 1,
              )
            }
            className={actionButtonClass}
          >
            +
          </button>
          <button
            type="button"
            aria-label="Not into this"
            title="Not into this"
            aria-pressed={item.feedback_value === -1}
            onClick={() =>
              onFeedback(
                item.kind,
                item.id,
                item.feedback_value === -1 ? 0 : -1,
              )
            }
            className={actionButtonClass}
          >
            −
          </button>
          {item.kind === 'article' ? (
            <button
              type="button"
              aria-label={item.is_saved ? 'Unsave' : 'Save'}
              title={item.is_saved ? 'Unsave' : 'Save'}
              onClick={() => onSave(item.id, !item.is_saved)}
              className={`${actionButtonClass} ${
                item.is_saved ? 'text-amber-500' : ''
              }`}
            >
              {item.is_saved ? '★' : '☆'}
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
              item.is_read ? 'text-blue-700' : ''
            }`}
          >
            ✓
          </button>
        </div>
      </div>

      <h2
        className={`mt-2 text-[18px] leading-snug ${
          item.is_read
            ? 'font-medium text-stone-500'
            : 'font-semibold text-zinc-900'
        }`}
      >
        <button
          type="button"
          onClick={focusCard}
          className="max-w-full text-left focus:outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-blue-600"
        >
          {item.headline}
        </button>
      </h2>

      {item.kind === 'cluster' ? (
        <>
          <div className="mt-3 flow-root">
            <SummaryThumbnail src={item.image_url} muted={item.is_read} />
            {overviewHtml ? (
              <>
                <div
                  className={`edition-prose edition-summary ${
                    item.is_read ? 'text-stone-500 opacity-80' : 'text-zinc-800'
                  } ${
                    overviewExpanded ? '' : 'line-clamp-5 md:line-clamp-none'
                  }`}
                  dangerouslySetInnerHTML={{ __html: sanitizeHtml(overviewHtml) }}
                />
                <button
                  type="button"
                  onClick={() => setOverviewExpanded(true)}
                  className="mt-1 text-xs font-medium text-blue-700 hover:text-blue-900 md:hidden"
                >
                  Show full overview
                </button>
              </>
            ) : (
              <p className="text-sm italic text-stone-400">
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
                className="mt-4 inline-flex items-center gap-1.5 rounded-md border border-stone-200 bg-white px-2.5 py-1 text-xs font-medium text-stone-500 hover:bg-stone-50 hover:text-stone-700"
              >
                <span aria-hidden="true">▸</span>
                {`${sourceCount} ${sourceCount === 1 ? 'source' : 'sources'}`}
              </button>
            ) : (
              <section
                aria-label={`Sources for ${item.headline}`}
                className="mt-4 border-t border-stone-200 pt-3"
              >
                <div className="flex items-center justify-between">
                  <button
                    type="button"
                    aria-expanded={true}
                    onClick={() => onToggleSubArticles(item.id)}
                    className="text-[11px] font-semibold uppercase tracking-wide text-stone-400 hover:text-stone-600"
                  >
                    {`SOURCES (${sourceCount})`}
                  </button>
                  <button
                    type="button"
                    aria-label="Collapse sources"
                    onClick={() => onToggleSubArticles(item.id)}
                    className="rounded px-1 text-xs text-stone-400 hover:bg-stone-100 hover:text-stone-700"
                  >
                    ←
                  </button>
                </div>
                <ol className="ml-2 border-l-2 border-stone-200 pl-3.5">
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
          <p className="mt-3 text-sm text-stone-400">Loading article...</p>
        )
      ) : previewHtml ? (
        <div className="mt-3 flow-root">
          {previewHasImage ? null : (
            <SummaryThumbnail src={item.image_url} muted={item.is_read} />
          )}
          <div
            className={`edition-prose edition-summary ${
              item.is_read ? 'text-stone-500 opacity-80' : 'text-zinc-800'
            }`}
            dangerouslySetInnerHTML={{ __html: sanitizeHtml(previewHtml) }}
          />
          <button
            type="button"
            onClick={() => onToggleStandalone(item.id)}
            className={`mt-2 text-xs font-medium ${
              item.is_read
                ? 'text-stone-500 hover:text-stone-700'
                : 'text-blue-700 hover:text-blue-900'
            }`}
          >
            Hydrated view →
          </button>
        </div>
      ) : (
        <div className="mt-2 flow-root">
          <SummaryThumbnail src={item.image_url} muted={item.is_read} />
          {standaloneBrief ? (
            <p
              className={`line-clamp-3 text-[13.5px] leading-relaxed ${
                item.is_read ? 'text-stone-400' : 'text-zinc-600'
              }`}
            >
              {standaloneBrief}
            </p>
          ) : null}
          <button
            type="button"
            onClick={() => onToggleStandalone(item.id)}
            className={`mt-1 text-xs font-medium ${
              item.is_read
                ? 'text-stone-500 hover:text-stone-700'
                : 'text-blue-700 hover:text-blue-900'
            }`}
          >
            ▸ Read full post (→)
          </button>
        </div>
      )}
    </li>
  )
}
