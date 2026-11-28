import { Fragment } from 'react'
import type { JSX, PointerEventHandler } from 'react'
import type { Article, StreamItem, StreamSort } from '../api/types'
import { ExpandedArticle } from './ExpandedArticle'
import { ExpandedCluster } from './ExpandedCluster'
import { StreamRow } from './StreamRow'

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
  selectedIndex: number
  expandedKey: string | null
  activeTabIndex: number
  articlesById: Record<number, Article>
  loading?: boolean
  emptyMessage?: string
  swipe?: StreamSwipe | null
  onSelect: (index: number) => void
  onToggleExpand: (index: number) => void
  onTabChange: (index: number) => void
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
  selectedIndex,
  expandedKey,
  activeTabIndex,
  articlesById,
  loading = false,
  emptyMessage,
  swipe,
  onSelect,
  onToggleExpand,
  onTabChange,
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
    <ul role="list" className="divide-y divide-slate-100 bg-white">
      {items.map((item, index) => {
        const key = itemKey(item)
        const isExpanded = expandedKey === key
        const dimmedClassName = item.is_dimmed
          ? sort === 'ranked'
            ? 'opacity-60'
            : 'opacity-50'
          : undefined
        const article = articlesById[item.id] ?? item.articles[0]

        return (
          <Fragment key={key}>
            {index === firstDimmedIndex && (
              <li className="bg-slate-50/80 px-3 py-1 text-[11px] font-medium uppercase tracking-wide text-slate-400">
                Dimmed
              </li>
            )}

            <StreamRow
              item={item}
              index={index}
              selected={index === selectedIndex}
              dimmed={item.is_dimmed}
              className={dimmedClassName}
              swipeHandlers={swipe ? swipe.getRowHandlers(index) : undefined}
              swipeOffsetX={
                swipe && swipe.activeIndex === index ? swipe.offsetX : undefined
              }
              onActivate={() => {
                onSelect(index)
                onToggleExpand(index)
              }}
              onToggleRead={(isRead) => {
                if (item.kind === 'cluster') {
                  onClusterRead(item, isRead)
                } else {
                  onArticleRead(item.id, isRead)
                }
              }}
              onToggleSave={(isSaved) => onSave(item.id, isSaved)}
              onFeedback={(value) => onFeedback(item.kind, item.id, value)}
            />

            {isExpanded && (
              <li className="bg-white">
                {item.kind === 'cluster' ? (
                  <ExpandedCluster
                    item={item}
                    activeTabIndex={activeTabIndex}
                    onTabChange={onTabChange}
                    onClusterRead={(isRead) => onClusterRead(item, isRead)}
                    onArticleRead={onArticleRead}
                    onArticleSave={onSave}
                    onFeedback={(value) => onFeedback('cluster', item.id, value)}
                  />
                ) : article ? (
                  <ExpandedArticle
                    article={article}
                    onToggleRead={(isRead) =>
                      onArticleRead(article.id, isRead)
                    }
                    onToggleSave={(isSaved) => onSave(article.id, isSaved)}
                    onFeedback={(value) =>
                      onFeedback('article', article.id, value)
                    }
                  />
                ) : null}
              </li>
            )}
          </Fragment>
        )
      })}
    </ul>
  )
}

export default StreamList
