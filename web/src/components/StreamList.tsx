import { Fragment } from 'react'
import type { JSX, PointerEventHandler } from 'react'
import type { Article, StreamItem, StreamSort } from '../api/types'
import type { FocusTarget } from '../hooks/useKeyboardNav'
import { StoryCard } from './StoryCard'

export interface SwipeRowHandlers {
  onPointerDown: PointerEventHandler<HTMLElement>
  onPointerMove: PointerEventHandler<HTMLElement>
  onPointerUp: PointerEventHandler<HTMLElement>
  onPointerCancel: PointerEventHandler<HTMLElement>
}

export interface StreamSwipe {
  activeIndex: number | null
  offsetX: number
  getRowHandlers: (index: number) => SwipeRowHandlers
}

export interface StreamListProps {
  items: StreamItem[]
  sort: StreamSort
  focus: FocusTarget
  openSubArticles: ReadonlySet<number>
  openArticles: ReadonlySet<number>
  foldedClusters: ReadonlySet<number>
  peekUnfolded: ReadonlySet<number>
  articlesById: Record<number, Article>
  loadingArticleIds?: ReadonlySet<number>
  loading?: boolean
  emptyMessage?: string
  swipe?: StreamSwipe | null
  onSelect: (target: FocusTarget) => void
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

export function itemKey(item: StreamItem): string {
  return `${item.kind}:${item.id}`
}

export function StreamList({
  items,
  sort,
  focus,
  openSubArticles,
  openArticles,
  foldedClusters,
  peekUnfolded,
  articlesById,
  loadingArticleIds = new Set<number>(),
  loading = false,
  emptyMessage,
  swipe,
  onSelect,
  onToggleSubArticles,
  onToggleSubArticle,
  onToggleStandalone,
  onPeek,
  onArticleRead,
  onClusterRead,
  onSave,
  onFeedback,
}: StreamListProps): JSX.Element {
  if (loading && items.length === 0) {
    return (
      <div role="status" className="px-6 py-10 text-sm text-slate-500">
        Loading...
      </div>
    )
  }

  if (!loading && items.length === 0) {
    return (
      <div className="px-6 py-10 text-sm text-slate-500">
        {emptyMessage ?? "You're all caught up."}
      </div>
    )
  }

  const firstDimmedIndex =
    sort === 'ranked' ? items.findIndex((item) => item.is_dimmed) : -1

  return (
    <ul
      role="list"
      className="min-h-full space-y-3 bg-stone-50/70 px-4 py-6"
    >
      {items.map((item, index) => (
        <Fragment key={itemKey(item)}>
          {index === firstDimmedIndex && (
            <li
              role="presentation"
              className="mx-auto max-w-[760px] px-1 py-1 text-[11px] font-medium uppercase tracking-wide text-stone-400"
            >
              Dimmed
            </li>
          )}
          <StoryCard
            item={item}
            index={index}
            focus={focus}
            openSubArticles={openSubArticles}
            openArticles={openArticles}
            foldedClusters={foldedClusters}
            peekUnfolded={peekUnfolded}
            articlesById={articlesById}
            loadingArticleIds={loadingArticleIds}
            swipeHandlers={swipe ? swipe.getRowHandlers(index) : undefined}
            swipeOffsetX={
              swipe && swipe.activeIndex === index ? swipe.offsetX : undefined
            }
            onFocus={onSelect}
            onToggleSubArticles={onToggleSubArticles}
            onToggleSubArticle={onToggleSubArticle}
            onToggleStandalone={onToggleStandalone}
            onPeek={onPeek}
            onArticleRead={onArticleRead}
            onClusterRead={onClusterRead}
            onSave={onSave}
            onFeedback={onFeedback}
          />
        </Fragment>
      ))}
    </ul>
  )
}

export default StreamList
