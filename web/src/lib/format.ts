import { safeExternalUrl } from './url'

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

const READ_MORE_TOKEN =
  /\[\s*(?:read\s*more|continue\s*reading|\.{3}|…)\s*\]/gi
/* WordPress trailers must follow a sentence boundary (so standalone prose
   starting with "The post..." or containing "first appeared on" is untouched). */
const SYNDICATION_TRAILER =
  /([.!?…🙂])\s+The post\s+[^.!?]{1,180}\s+(?:appeared\s+first\s+on|first\s+appeared\s+on)\s+[^.!?,]{1,100}\.?\s*$/i
const RELATED_POSTS_TRAILER =
  /([.!?…])\s+Related posts?:\s*(?!none\b)[^.!?]{1,200}\.?\s*$/i
const READ_MORE_TRAILER =
  /(?:([.!?…])\s+(?:Read more|Continue reading|Read the full article)(?:\s*(?:\.{2,}|…|→|»))?|(?:^|\s)(?:Read more|Continue reading|Read the full article)\s*(?:\.{2,}|…|→|»))\s*$/i

/**
 * Feed excerpts often smuggle in truncation buttons and syndication credits
 * that read as noise once the card supplies its own "read full post" action.
 */
export function cleanExcerptText(raw: string): string {
  return raw
    .replace(READ_MORE_TOKEN, ' ')
    .replace(SYNDICATION_TRAILER, '$1')
    .replace(RELATED_POSTS_TRAILER, '$1')
    .replace(READ_MORE_TRAILER, '$1')
    .replace(/\s+/g, ' ')
    .trim()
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
  return cleanExcerptText(text)
}

const IMG_TAG = /<img\b[^>]*>/gi
const IMG_SRC = /(?<![\w:-])src\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))/i
const TINY_DIMENSION =
  /(?<![\w:-])(?:width|height)\s*=\s*["']?1(?:px)?["']?(?=[\s/>]|$)/i
const TRACKER_URL = /(?:addtoany|gravatar|pixel|tracker|feedburner|doubleclick)/i

/**
 * The first usable image in a preview payload. Tiny beacons and known tracker
 * hosts are skipped so a 1x1 pixel never becomes the card's thumbnail.
 */
export function extractPreviewImageUrl(html?: string): string | undefined {
  if (!html) return undefined
  for (const tag of html.matchAll(IMG_TAG)) {
    const markup = tag[0]
    if (TINY_DIMENSION.test(markup)) continue
    const src = IMG_SRC.exec(markup)
    const raw = src?.[1] ?? src?.[2] ?? src?.[3]
    if (!raw) continue
    const url = raw.replace(/&amp;/gi, '&')
    const safe = safeExternalUrl(url)
    if (!safe || TRACKER_URL.test(safe)) continue
    return safe
  }
  return undefined
}
