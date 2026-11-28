const BLOCKED_ELEMENTS = 'script,style,iframe,object,embed,form,link,meta,base'
const SAFE_HREF = /^(https?:|mailto:|tel:|[#/?])/i
const SAFE_SRC = /^(https?:|data:image\/|[#/?])/i

function isDangerousUrl(value: string): boolean {
  const normalized = value.trim().toLowerCase()
  return (
    normalized.startsWith('javascript:') ||
    normalized.startsWith('vbscript:') ||
    normalized.startsWith('data:text/html')
  )
}

/**
 * Defence-in-depth for feed HTML rendered with dangerouslySetInnerHTML.
 * The server sanitizes too; this keeps a stored javascript: link from ever
 * becoming a clickable anchor if a payload slips through.
 */
export function sanitizeHtml(html: string): string {
  if (!html) return ''
  const parsed = new DOMParser().parseFromString(html, 'text/html')
  for (const element of Array.from(parsed.querySelectorAll(BLOCKED_ELEMENTS))) {
    element.remove()
  }
  for (const element of Array.from(parsed.body.querySelectorAll('*'))) {
    for (const attribute of Array.from(element.attributes)) {
      const name = attribute.name.toLowerCase()
      if (name.startsWith('on')) {
        element.removeAttribute(attribute.name)
        continue
      }
      if (name === 'href' && !SAFE_HREF.test(attribute.value.trim())) {
        element.removeAttribute(attribute.name)
      }
      if (name === 'src' && !SAFE_SRC.test(attribute.value.trim())) {
        element.removeAttribute(attribute.name)
      }
      if (isDangerousUrl(attribute.value)) {
        element.removeAttribute(attribute.name)
      }
    }
  }
  return parsed.body.innerHTML
}
