import { useEffect, useRef } from 'react'
import type { RefObject } from 'react'

export interface InfiniteScrollOptions {
  enabled: boolean
  hasMore: boolean
  loading: boolean
  loadingMore: boolean
  blocked?: boolean
  onLoadMore: () => void
  rootMargin?: string
}

/** Observes a bottom-of-stream sentinel and prefetches the next page. */
export function useInfiniteScroll(
  options: InfiniteScrollOptions,
): RefObject<HTMLDivElement | null> {
  const sentinelRef = useRef<HTMLDivElement | null>(null)
  const onLoadMoreRef = useRef(options.onLoadMore)
  onLoadMoreRef.current = options.onLoadMore

  const { enabled, hasMore, loading, loadingMore, blocked = false } = options
  const rootMargin = options.rootMargin ?? '600px 0px'

  useEffect(() => {
    if (
      !enabled ||
      !hasMore ||
      loading ||
      loadingMore ||
      blocked ||
      typeof IntersectionObserver === 'undefined'
    ) {
      return
    }
    const sentinel = sentinelRef.current
    if (!sentinel) {
      return
    }
    let fired = false
    const observer = new IntersectionObserver(
      (entries) => {
        if (!entries[entries.length - 1]?.isIntersecting || fired) {
          return
        }
        fired = true
        onLoadMoreRef.current()
      },
      { rootMargin },
    )
    observer.observe(sentinel)
    return () => observer.disconnect()
  }, [enabled, hasMore, loading, loadingMore, blocked, rootMargin])

  return sentinelRef
}
