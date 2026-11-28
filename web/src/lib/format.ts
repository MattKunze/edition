export interface ExcerptSource {
  snippet?: string
  content_text?: string
  extracted_text?: string
  content_html?: string
}

/**
 * Compact relative age used in cards and source rows.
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

function stripTags(html: string): string {
  return html
    .replace(/<script[\s\S]*?<\/script>/gi, ' ')
    .replace(/<style[\s\S]*?<\/style>/gi, ' ')
    .replace(/<[^>]+>/g, ' ')
    .replace(/&nbsp;/gi, ' ')
    .replace(/&amp;/gi, '&')
    .replace(/&lt;/gi, '<')
    .replace(/&gt;/gi, '>')
    .replace(/&quot;/gi, '"')
    .replace(/&#39;/gi, "'")
}

/**
 * The short brief shown under a headline. Prefers an editor-supplied snippet,
 * then plain-text fields, then a tag-stripped excerpt of the feed HTML.
 */
export function articleExcerpt(source: ExcerptSource): string {
  const preferred =
    source.snippet?.trim() ||
    source.content_text?.trim() ||
    source.extracted_text?.trim()
  const text = preferred || stripTags(source.content_html ?? '')
  return text.replace(/\s+/g, ' ').trim()
}
