import { createElement } from 'react'
import { act, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useInfiniteScroll } from './useInfiniteScroll'
import type { InfiniteScrollOptions } from './useInfiniteScroll'

class MockIntersectionObserver {
  static instances: MockIntersectionObserver[] = []

  readonly callback: IntersectionObserverCallback
  readonly options?: IntersectionObserverInit
  readonly targets: Element[] = []
  readonly disconnect = vi.fn()
  readonly observe = vi.fn((target: Element) => {
    this.targets.push(target)
  })
  readonly unobserve = vi.fn()
  readonly takeRecords = vi.fn(() => [])

  constructor(callback: IntersectionObserverCallback, options?: IntersectionObserverInit) {
    this.callback = callback
    this.options = options
    MockIntersectionObserver.instances.push(this)
  }

  trigger(isIntersecting = true): void {
    const target = this.targets[0]
    if (!target) {
      return
    }
    act(() => {
      this.callback(
        [{ isIntersecting, target } as IntersectionObserverEntry],
        this as unknown as IntersectionObserver,
      )
    })
  }
}

function Harness(props: InfiniteScrollOptions) {
  const ref = useInfiniteScroll(props)
  return createElement('div', { ref, 'data-testid': 'sentinel' })
}

function setup(overrides: Partial<InfiniteScrollOptions> = {}) {
  const onLoadMore = vi.fn()
  const base: InfiniteScrollOptions = {
    enabled: true,
    hasMore: true,
    loading: false,
    loadingMore: false,
    onLoadMore,
    ...overrides,
  }
  const utils = render(createElement(Harness, base))
  const rerender = (next: Partial<InfiniteScrollOptions>): void => {
    utils.rerender(createElement(Harness, { ...base, ...next }))
  }
  return { ...utils, onLoadMore, rerender }
}

function activeSentinelObserver(): MockIntersectionObserver | undefined {
  const sentinel = screen.getByTestId('sentinel')
  return MockIntersectionObserver.instances.find(
    (observer) =>
      observer.targets.includes(sentinel) && observer.disconnect.mock.calls.length === 0,
  )
}

describe('useInfiniteScroll', () => {
  beforeEach(() => {
    MockIntersectionObserver.instances = []
    vi.stubGlobal('IntersectionObserver', MockIntersectionObserver)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('observes the sentinel with the default prefetch margin and loads once when it intersects', () => {
    const { onLoadMore } = setup()

    const observer = activeSentinelObserver()
    expect(observer).toBeDefined()
    expect(observer?.options).toEqual({ rootMargin: '600px 0px' })
    expect(observer?.observe).toHaveBeenCalledWith(screen.getByTestId('sentinel'))

    observer?.trigger(true)
    observer?.trigger(true)
    expect(onLoadMore).toHaveBeenCalledTimes(1)

    observer?.trigger(false)
    expect(onLoadMore).toHaveBeenCalledTimes(1)
  })

  it('honors a custom rootMargin', () => {
    setup({ rootMargin: '200px 0px' })

    expect(activeSentinelObserver()?.options).toEqual({ rootMargin: '200px 0px' })
  })

  it('does not observe when disabled, exhausted, loading, loading more, or blocked', () => {
    const { onLoadMore, rerender } = setup({ enabled: false })
    expect(activeSentinelObserver()).toBeUndefined()

    for (const blockedState of [
      { enabled: false },
      { hasMore: false },
      { loading: true },
      { loadingMore: true },
      { blocked: true },
    ]) {
      rerender({ enabled: true, ...blockedState })
      expect(activeSentinelObserver()).toBeUndefined()
    }

    expect(onLoadMore).not.toHaveBeenCalled()
  })

  it('re-arms after a loading cycle completes', () => {
    const { onLoadMore, rerender } = setup({ loadingMore: true })
    expect(activeSentinelObserver()).toBeUndefined()

    rerender({ loadingMore: false })
    const observer = activeSentinelObserver()
    expect(observer).toBeDefined()
    observer?.trigger(true)
    expect(onLoadMore).toHaveBeenCalledTimes(1)
  })

  it('calls the latest onLoadMore without reattaching the observer', () => {
    const { rerender } = setup()
    const observer = activeSentinelObserver()
    const nextOnLoadMore = vi.fn()

    rerender({ onLoadMore: nextOnLoadMore })

    expect(activeSentinelObserver()).toBe(observer)
    observer?.trigger(true)
    expect(nextOnLoadMore).toHaveBeenCalledTimes(1)
  })

  it('disconnects cleanly on unmount', () => {
    const { unmount } = setup()
    const observer = activeSentinelObserver()
    expect(observer).toBeDefined()

    unmount()

    expect(observer?.disconnect).toHaveBeenCalledTimes(1)
  })
})
