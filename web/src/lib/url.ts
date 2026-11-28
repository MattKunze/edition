// safeExternalUrl returns url only when it is an absolute http(s) link, so a
// stored javascript: or data: URL never reaches an href or window.open.
export function safeExternalUrl(url?: string): string | null {
  if (!url) return null
  const trimmed = url.trim()
  return /^https?:\/\//i.test(trimmed) ? trimmed : null
}
