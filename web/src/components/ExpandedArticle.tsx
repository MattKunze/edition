import { useState, type JSX } from 'react'
import type { Article } from '../api/types'
import { sanitizeHtml } from '../lib/sanitizeHtml'
import { safeExternalUrl } from '../lib/url'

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
  /**
   * Embedded inside StoryCard or SubArticleRow, which already render the
   * article title and feed name; omits duplicate heading/feed chrome and
   * nested card padding so the prose sits flush inside its parent.
   */
  embedded?: boolean
}

const actionButtonClass =
  'rounded-md border border-border bg-canvas px-2.5 py-1 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt'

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

export function ExpandedArticle({
  article,
  onToggleRead,
  onToggleSave,
  onFeedback,
  showFeedback = true,
  embedded = false,
}: ExpandedArticleProps): JSX.Element {
  const [showExtracted, setShowExtracted] = useState(true)
  const canShowExtracted =
    article.extraction_status === 'ok' &&
    Boolean(article.extracted_html?.trim())
  const showingExtracted = showExtracted && canShowExtracted
  const html = sanitizeHtml(
    showingExtracted
      ? (article.extracted_html ?? '')
      : (article.content_html ?? ''),
  )
  const hasContent = html.trim().length > 0
  const externalUrl = safeExternalUrl(article.url)
  const cleanAuthor = article.author
    ? article.author
        .replace(/^;+|;+$/g, '')
        .replace(/;+/g, ', ')
        .trim()
    : ''

  return (
    <div
      role="region"
      aria-label={article.title}
      className={embedded ? 'mt-3' : 'bg-canvas px-6 py-5'}
    >
      <article className="max-w-[65ch]">
        {!embedded && (
          <h2 className="font-serif text-xl font-medium tracking-[-0.02em] text-ink">
            {article.title}
          </h2>
        )}
        <div
          className={`${
            embedded ? '' : 'mt-1.5'
          } flex flex-wrap items-center gap-x-2 gap-y-1 text-[13px] text-subtle`}
        >
          {!embedded && (
            <>
              <span className="font-medium text-muted">
                {article.feed_title}
              </span>
              <span aria-hidden="true">·</span>
            </>
          )}
          {cleanAuthor && (
            <>
              <span>{cleanAuthor}</span>
              <span aria-hidden="true">·</span>
            </>
          )}
          <time dateTime={article.published_at} className="tabular-nums">
            {formatAbsoluteTimestamp(article.published_at)}
          </time>
          {externalUrl && (
            <>
              <span aria-hidden="true">·</span>
              <a
                href={externalUrl}
                target="_blank"
                rel="noopener noreferrer"
                className="underline decoration-border underline-offset-2 transition-colors duration-150 hover:text-ink"
              >
                Open original
              </a>
            </>
          )}
          {canShowExtracted && (
            <>
              <span aria-hidden="true">·</span>
              <button
                type="button"
                aria-pressed={showingExtracted}
                onClick={() => setShowExtracted((current) => !current)}
                className="font-medium text-cobalt underline decoration-cobalt/35 underline-offset-2 transition-colors duration-150 hover:text-cobalt-hover focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt"
              >
                {showingExtracted ? 'Feed view' : 'Reader view'}
              </button>
            </>
          )}
        </div>

        {hasContent ? (
          <div
            className="edition-prose mt-4 max-w-[65ch]"
            dangerouslySetInnerHTML={{ __html: html }}
          />
        ) : (
          <p className="mt-4 text-sm text-muted">No content available.</p>
        )}

        <div
          role="group"
          aria-label="Article actions"
          className="mt-5 flex flex-wrap items-center gap-2 border-t border-border-subtle pt-3.5"
        >
          {showFeedback && (
            <>
              <button
                type="button"
                aria-pressed={article.feedback_value === 1}
                onClick={() => onFeedback(1)}
                className={actionButtonClass}
              >
                More like this
              </button>
              <button
                type="button"
                aria-pressed={article.feedback_value === -1}
                onClick={() => onFeedback(-1)}
                className={actionButtonClass}
              >
                Less like this
              </button>
            </>
          )}
          <button
            type="button"
            aria-pressed={article.is_saved}
            onClick={() => onToggleSave(!article.is_saved)}
            className={actionButtonClass}
          >
            {article.is_saved ? 'Saved' : 'Save'}
          </button>
          <button
            type="button"
            onClick={() => onToggleRead(!article.is_read)}
            className={actionButtonClass}
          >
            {article.is_read ? 'Mark unread' : 'Mark read'}
          </button>
        </div>
      </article>
    </div>
  )
}
