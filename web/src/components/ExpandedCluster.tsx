import type { JSX } from 'react'
import type { StreamItem } from '../api/types'
import { ExpandedArticle } from './ExpandedArticle'
import { formatAge } from './StreamRow'

export interface ExpandedClusterProps {
  item: StreamItem
  activeTabIndex: number
  onTabChange: (index: number) => void
  onClusterRead: (isRead: boolean) => void
  onArticleRead: (articleId: number, isRead: boolean) => void
  onArticleSave: (articleId: number, isSaved: boolean) => void
  /**
   * 0 clears an existing vote. The cluster action bar toggles a +1 or -1
   * vote back to 0, so this accepts one value wider than the row controls.
   */
  onFeedback: (value: -1 | 0 | 1) => void
}

const actionButtonClass =
  'rounded-md border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-blue-700'

const tabClass =
  'rounded-md px-2.5 py-1 text-xs font-medium text-slate-500 hover:bg-slate-100 hover:text-slate-700 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-blue-700'

const selectedTabClass = 'bg-blue-50 text-blue-700'

export function ExpandedCluster({
  item,
  activeTabIndex,
  onTabChange,
  onClusterRead,
  onArticleRead,
  onArticleSave,
  onFeedback,
}: ExpandedClusterProps): JSX.Element {
  const overviewHtml = item.overview_html?.trim() ? item.overview_html : undefined
  const hasOverviewTab = Boolean(overviewHtml)
  const tabCount = item.articles.length + (hasOverviewTab ? 1 : 0)
  const activeTab =
    activeTabIndex >= 0 && activeTabIndex < tabCount ? activeTabIndex : 0
  const showingOverview = hasOverviewTab && activeTab === 0
  const activeArticleIndex = hasOverviewTab ? activeTab - 1 : activeTab
  const activeArticle = showingOverview
    ? undefined
    : item.articles[activeArticleIndex]

  return (
    <section className="bg-white">
      <div className="border-b border-slate-100 px-6 pb-4 pt-5">
        <h2 className="text-lg font-semibold tracking-tight text-slate-900">
          {item.headline}
        </h2>
        <div
          role="group"
          aria-label="Cluster actions"
          className="mt-3 flex flex-wrap items-center gap-2"
        >
          <button
            type="button"
            aria-pressed={item.feedback_value === 1}
            onClick={() => onFeedback(item.feedback_value === 1 ? 0 : 1)}
            className={actionButtonClass}
          >
            Into
          </button>
          <button
            type="button"
            aria-pressed={item.feedback_value === -1}
            onClick={() => onFeedback(item.feedback_value === -1 ? 0 : -1)}
            className={actionButtonClass}
          >
            Not into
          </button>
          <button
            type="button"
            onClick={() => onClusterRead(!item.is_read)}
            className={actionButtonClass}
          >
            {item.is_read ? 'Mark cluster unread' : 'Mark cluster read'}
          </button>
        </div>
      </div>

      <div
        role="tablist"
        aria-label="Story sources"
        className="flex flex-wrap items-center gap-1 border-b border-slate-200 px-6 py-2"
      >
        {hasOverviewTab && (
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === 0}
            onClick={() => onTabChange(0)}
            className={`${tabClass} ${activeTab === 0 ? selectedTabClass : ''}`}
          >
            Overview
          </button>
        )}
        {item.articles.map((article, index) => {
          const tabIndex = index + (hasOverviewTab ? 1 : 0)
          return (
            <button
              key={article.id}
              type="button"
              role="tab"
              aria-selected={activeTab === tabIndex}
              onClick={() => onTabChange(tabIndex)}
              className={`${tabClass} ${
                activeTab === tabIndex ? selectedTabClass : ''
              }`}
            >
              {`${article.feed_title || 'Source'} (${formatAge(
                article.published_at,
              )})`}
            </button>
          )
        })}
      </div>

      {!hasOverviewTab && (
        <div className="px-6 pt-3">
          <p className="rounded bg-slate-50 px-3 py-2 text-xs text-slate-500">
            Generating overview...
          </p>
        </div>
      )}

      {showingOverview ? (
        <div className="px-6 py-5">
          <div
            className="edition-prose max-w-[68ch] text-slate-800"
            dangerouslySetInnerHTML={{ __html: overviewHtml ?? '' }}
          />
        </div>
      ) : activeArticle ? (
        <ExpandedArticle
          key={activeArticle.id}
          article={activeArticle}
          onToggleRead={(isRead) => onArticleRead(activeArticle.id, isRead)}
          onToggleSave={(isSaved) =>
            onArticleSave(activeArticle.id, isSaved)
          }
          onFeedback={onFeedback}
          showFeedback={false}
        />
      ) : null}
    </section>
  )
}
