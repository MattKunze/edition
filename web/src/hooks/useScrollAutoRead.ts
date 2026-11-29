import { useEffect, useRef } from 'react'
import type { MutableRefObject } from 'react'
import type { StreamItem } from '../api/types'

export interface ScrollAutoReadOptions {
  enabled: boolean
  items: readonly StreamItem[]
  peekUnfolded: ReadonlySet<number>
  resetKey: string
  navLock?: MutableRefObject<boolean>
  manuallyUnreadKeys?: ReadonlySet<string>
  onMarkRead: (index: number) => void
  /** Optional override for measuring sticky header bottom in tests. */
  getCutoffY?: () => number
}

const CUTOFF_SLACK_PX = 8
const MIN_STICKY_CUTOFF_PX = 48
const FALLBACK_CUTOFF_PX = 64

function visibleStickyCutoff(): number {
  const headers = document.querySelectorAll<HTMLElement>(
    '.edition-mobile-chrome, .edition-desktop-header',
  )
  let bottom = 0
  for (const header of headers) {
    const rect = header.getBoundingClientRect()
    if (rect.height > 0 && rect.bottom > bottom) bottom = rect.bottom
  }
  return bottom > 0 ? Math.max(bottom, MIN_STICKY_CUTOFF_PX) : FALLBACK_CUTOFF_PX
}

/**
 * Marks cards read once a downward scroll carries their bottom edge above the
 * sticky header. Programmatic scrolls must hold `navLock`; dimmed and manually
 * unread cards stay unread until the reader acts on them.
 */
export function useScrollAutoRead(options: ScrollAutoReadOptions): void {
  const optionsRef = useRef(options)
  optionsRef.current = options
  const lastScrollYRef = useRef(0)
  const markedKeysRef = useRef<Set<string>>(new Set())
  const activeResetKeyRef = useRef<string | null>(null)

  useEffect(() => {
    if (!options.enabled) return
    if (activeResetKeyRef.current !== options.resetKey) {
      activeResetKeyRef.current = options.resetKey
      markedKeysRef.current = new Set()
    }
    lastScrollYRef.current = window.scrollY
    let frame: number | null = null

    const processScroll = (): void => {
      frame = null
      const opts = optionsRef.current
      const currentScrollY = window.scrollY
      const previousScrollY = lastScrollYRef.current
      lastScrollYRef.current = currentScrollY
      if (!opts.enabled || opts.navLock?.current) return
      if (currentScrollY <= 0 || currentScrollY <= previousScrollY) return

      const cutoffY = opts.getCutoffY ? opts.getCutoffY() : visibleStickyCutoff()
      const threshold = cutoffY + CUTOFF_SLACK_PX
      const nodes = document.querySelectorAll<HTMLElement>(
        '[data-focus-key^="item-"]',
      )
      for (const node of nodes) {
        const rawIndex = node.dataset.focusIndex
        if (rawIndex === undefined) continue
        const index = Number(rawIndex)
        if (!Number.isInteger(index) || index < 0) continue
        const item = opts.items[index]
        if (!item) continue
        const key = `${item.kind}:${item.id}`
        if (item.is_read || markedKeysRef.current.has(key)) continue
        if (item.is_dimmed && !opts.peekUnfolded.has(item.id)) continue
        if (opts.manuallyUnreadKeys?.has(key)) continue
        if (
          item.kind === 'cluster' &&
          opts.manuallyUnreadKeys &&
          item.articles.some((article) =>
            opts.manuallyUnreadKeys?.has(`article:${article.id}`),
          )
        ) {
          continue
        }
        const rect = node.getBoundingClientRect()
        if (rect.height === 0 || rect.bottom > threshold) continue
        markedKeysRef.current.add(key)
        opts.onMarkRead(index)
      }
    }

    const handleScroll = (): void => {
      if (frame !== null) return
      if (typeof window.requestAnimationFrame !== 'function') {
        processScroll()
        return
      }
      frame = window.requestAnimationFrame(processScroll)
    }

    window.addEventListener('scroll', handleScroll, { passive: true })

    return () => {
      window.removeEventListener('scroll', handleScroll)
      if (frame !== null && typeof window.cancelAnimationFrame === 'function') {
        window.cancelAnimationFrame(frame)
        frame = null
      }
    }
  }, [options.enabled, options.resetKey])
}
