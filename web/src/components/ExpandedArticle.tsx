import { useState, type JSX } from 'react'
import type { Article } from '../api/types'

export interface ExpandedArticleProps {
  article: Article
  onToggleRead: (isRead: boolean) => void
  onToggleSave: (isSaved: boolean) => void
  onFeedback: (value: 1 | -1) => void
  /**
   * Cluster source tabs disable this: the cluster card above the tabs owns
   * Into/Not-into, so voting here would target the wrong reader unit.
   */
  showFeedback?: boolean
}

const actionButtonClass =
  'rounded-md border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-blue-700'

function formatAbsoluteTimestamp(publishedAt: string): string {
  const date = new Date(publishedAt)
  if (Number.isNaN(date.getTime())) return publishedAt

  return date.toLocaleString('en-US', {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
  })
}

// safeExternalUrl returns url only when it is an absolute http(s) link, so a
// stored javascript: or data: URL never reaches an href.
function safeExternalUrl(url?: string): string | null {
  if (!url) return null
  return /^https?:\/\//i.test(url.trim()) ? url : null
}

export function ExpandedArticle({
  article,
  onToggleRead,
  onToggleSave,
  onFeedback,
  showFeedback = true,
}: ExpandedArticleProps): JSX.Element {
  const [showExtracted, setShowExtracted] = useState(false)
  const canShowExtracted =
    article.extraction_status === 'ok' &&
    Boolean(article.extracted_html?.trim())
  const showingExtracted = showExtracted && canShowExtracted
  const html = showingExtracted
    ? (article.extracted_html ?? '')
    : (article.content_html ?? '')
  const hasContent = html.trim().length > 0
  const externalUrl = safeExternalUrl(article.url)

  return (
    <div
      role="region"
      aria-label={article.title}
      className="bg-white px-6 py-5"
    >
      <article className="max-w-[68ch]">
        <h2 className="text-lg font-semibold tracking-tight text-slate-900">
          {article.title}
        </h2>
        <p className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-500">
          <span className="font-medium text-slate-600">
            {article.feed_title}
          </span>
          {article.author && (() => {
            const cleanAuthor = article.author
              .replace(/^;+|;+$/g, '')
              .replace(/;+/g, ', ')
              .trim()
            if (!cleanAuthor) return null
            return (
              <>
                <span aria-hidden="true">·</span>
                <span>{cleanAuthor}</span>
              </>
            )
          })()}
          <span aria-hidden="true">·</span>
          <time dateTime={article.published_at}>
            {formatAbsoluteTimestamp(article.published_at)}
          </time>
          {externalUrl && (
            <>
              <span aria-hidden="true">·</span>
              <a
                href={externalUrl}
                target="_blank"
                rel="noopener noreferrer"
                className="underline decoration-slate-300 underline-offset-2 hover:text-slate-700"
              >
                Open original
              </a>
            </>
          )}
        </p>

        {canShowExtracted && (
          <button
            type="button"
            aria-pressed={showingExtracted}
            onClick={() => setShowExtracted((current) => !current)}
            className="mt-3 rounded-md border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-blue-700"
          >
            {showingExtracted ? 'Show feed text' : 'Show readable text'}
          </button>
        )}

        {hasContent ? (
          <div
            className="edition-prose mt-4 max-w-[68ch] text-slate-800"
            dangerouslySetInnerHTML={{ __html: html }}
          />
        ) : (
          <p className="mt-4 text-sm text-slate-500">No content available.</p>
        )}

        <div
          role="group"
          aria-label="Article actions"
          className="mt-5 flex flex-wrap items-center gap-2 border-t border-slate-200 pt-3"
        >
          {showFeedback && (
            <>
              <button
                type="button"
                aria-pressed={article.feedback_value === 1}
                onClick={() => onFeedback(1)}
                className={actionButtonClass}
              >
                Into
              </button>
              <button
                type="button"
                aria-pressed={article.feedback_value === -1}
                onClick={() => onFeedback(-1)}
                className={actionButtonClass}
              >
                Not into
              </button>
            </>
          )}
          <button
            type="button"
            onClick={() => onToggleSave(!article.is_saved)}
            className={actionButtonClass}
          >
            {article.is_saved ? 'Unsave' : 'Save'}
          </button>
          <button
            type="button"
            onClick={() => onToggleRead(!article.is_read)}
            className={actionButtonClass}
          >
            {article.is_read ? 'Mark unread' : 'Mark read'}
          </button>
          {externalUrl && (
            <a
              href={externalUrl}
              target="_blank"
              rel="noopener noreferrer"
              className={actionButtonClass}
            >
              Open original
            </a>
          )}
        </div>
      </article>
    </div>
  )
}
