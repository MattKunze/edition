import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Article, StreamItem } from '../api/types'
import { useScrollAutoRead } from './useScrollAutoRead'
import type { ScrollAutoReadOptions } from './useScrollAutoRead'

function articleFixture(id: number): Article {
  return {
    id,
    feed_id: 1,
    feed_title: 'Feed 1',
    guid: `guid-${id}`,
    url: `https://example.com/${id}`,
    title: `Article ${id}`,
    published_at: '2026-11-27T10:00:00Z',
    fetched_at: '2026-11-27T10:05:00Z',
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0,
    feedback_value: 0,
    topics: [],
  }
}

function streamItem(
  kind: StreamItem['kind'],
  id: number,
  overrides: Partial<StreamItem> = {},
): StreamItem {
  return {
    kind,
    id,
    headline: `${kind} ${id}`,
    published_at: '2026-11-27T10:00:00Z',
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0,
    rank_score: 0,
    feedback_value: 0,
    distinct_feed_count: 1,
    article_count: 1,
    topics: [],
    articles: kind === 'article' ? [articleFixture(id)] : [articleFixture(id * 10)],
    ...overrides,
  }
}

const attachedNodes: HTMLElement[] = []

function setRect(
  node: HTMLElement,
  rect: { top: number; bottom: number },
): void {
  node.getBoundingClientRect = () =>
    ({
      top: rect.top,
      bottom: rect.bottom,
      height: rect.bottom - rect.top,
      left: 0,
      right: 0,
      width: 0,
      x: 0,
      y: rect.top,
      toJSON: () => ({}),
    }) as DOMRect
}

function mountCard(
  index: number,
  rect: { top: number; bottom: number },
): HTMLElement {
  const node = document.createElement('div')
  node.setAttribute('data-focus-key', `item-${index}`)
  node.setAttribute('data-focus-index', String(index))
  setRect(node, rect)
  document.body.appendChild(node)
  attachedNodes.push(node)
  return node
}

function mountExtra(node: HTMLElement): HTMLElement {
  document.body.appendChild(node)
  attachedNodes.push(node)
  return node
}

let frames: FrameRequestCallback[]
let nextFrameId: number
let raf: ReturnType<typeof vi.fn>
let cancelRaf: ReturnType<typeof vi.fn>

function setScrollY(value: number): void {
  Object.defineProperty(window, 'scrollY', {
    configurable: true,
    writable: true,
    value,
  })
}

function flushFrames(): void {
  const pending = frames
  frames = []
  act(() => {
    for (const callback of pending) {
      callback(0)
    }
  })
}

function scrollTo(value: number): void {
  setScrollY(value)
  act(() => {
    window.dispatchEvent(new Event('scroll'))
  })
  flushFrames()
}

function setup(overrides: Partial<ScrollAutoReadOptions> = {}) {
  const onMarkRead = vi.fn<(index: number) => void>()
  const base: ScrollAutoReadOptions = {
    enabled: true,
    items: [],
    peekUnfolded: new Set<number>(),
    resetKey: 'all:ranked:unread',
    onMarkRead,
    getCutoffY: () => 64,
    ...overrides,
  }
  const hook = renderHook(
    (props: ScrollAutoReadOptions) => useScrollAutoRead(props),
    { initialProps: base },
  )
  const rerenderWith = (next: Partial<ScrollAutoReadOptions>): void => {
    hook.rerender({ ...base, ...next })
  }
  return { ...hook, onMarkRead, rerenderWith }
}

describe('useScrollAutoRead', () => {
  beforeEach(() => {
    frames = []
    nextFrameId = 0
    raf = vi.fn((callback: FrameRequestCallback) => {
      frames.push(callback)
      nextFrameId += 1
      return nextFrameId
    })
    cancelRaf = vi.fn()
    Object.defineProperty(window, 'requestAnimationFrame', {
      configurable: true,
      writable: true,
      value: raf,
    })
    Object.defineProperty(window, 'cancelAnimationFrame', {
      configurable: true,
      writable: true,
      value: cancelRaf,
    })
    setScrollY(0)
  })

  afterEach(() => {
    for (const node of attachedNodes.splice(0)) {
      node.remove()
    }
    vi.restoreAllMocks()
    Reflect.deleteProperty(window, 'requestAnimationFrame')
    Reflect.deleteProperty(window, 'cancelAnimationFrame')
    Reflect.deleteProperty(window, 'scrollY')
  })

  it('does not mark cards read before the user scrolls, even when they sit above the cutoff', () => {
    mountCard(0, { top: -100, bottom: 50 })
    const { onMarkRead } = setup({ items: [streamItem('article', 1)] })

    expect(onMarkRead).not.toHaveBeenCalled()

    act(() => {
      window.dispatchEvent(new Event('scroll'))
    })
    flushFrames()

    expect(onMarkRead).not.toHaveBeenCalled()
  })

  it('marks unread article and cluster cards once a downward scroll pushes their bottom past the cutoff', () => {
    const articleCard = mountCard(0, { top: 100, bottom: 500 })
    const clusterCard = mountCard(1, { top: 600, bottom: 1000 })
    const { onMarkRead } = setup({
      items: [streamItem('article', 1), streamItem('cluster', 2)],
    })

    setRect(articleCard, { top: -50, bottom: 72 })
    setRect(clusterCard, { top: 0, bottom: 72 })
    scrollTo(200)

    expect(onMarkRead).toHaveBeenCalledTimes(2)
    expect(onMarkRead).toHaveBeenNthCalledWith(1, 0)
    expect(onMarkRead).toHaveBeenNthCalledWith(2, 1)
  })

  it('marks multiple skipped cards during one fast downward flick', () => {
    const items = Array.from({ length: 5 }, (_, index) =>
      streamItem('article', index + 1),
    )
    for (let index = 0; index < items.length; index += 1) {
      mountCard(index, { top: 0, bottom: 40 })
    }
    const { onMarkRead } = setup({ items })

    setScrollY(300)
    act(() => {
      window.dispatchEvent(new Event('scroll'))
    })
    setScrollY(600)
    act(() => {
      window.dispatchEvent(new Event('scroll'))
    })
    setScrollY(900)
    act(() => {
      window.dispatchEvent(new Event('scroll'))
    })
    expect(raf).toHaveBeenCalledTimes(1)
    flushFrames()

    expect(onMarkRead).toHaveBeenCalledTimes(5)
    expect(onMarkRead.mock.calls.map(([index]) => index)).toEqual([0, 1, 2, 3, 4])
  })

  it('processes scroll directly when requestAnimationFrame is unavailable', () => {
    Object.defineProperty(window, 'requestAnimationFrame', {
      configurable: true,
      writable: true,
      value: undefined,
    })
    mountCard(0, { top: 0, bottom: 40 })
    const { onMarkRead } = setup({ items: [streamItem('article', 1)] })

    act(() => {
      setScrollY(200)
      window.dispatchEvent(new Event('scroll'))
    })

    expect(onMarkRead).toHaveBeenCalledTimes(1)
    expect(onMarkRead).toHaveBeenCalledWith(0)
  })

  it('does not mark cards while scrolling up', () => {
    const card = mountCard(0, { top: 500, bottom: 900 })
    const { onMarkRead } = setup({ items: [streamItem('article', 1)] })

    scrollTo(300)
    expect(onMarkRead).not.toHaveBeenCalled()

    setRect(card, { top: -400, bottom: 0 })
    scrollTo(100)

    expect(onMarkRead).not.toHaveBeenCalled()
  })

  it('does not mark cards while navLock is held', () => {
    mountCard(0, { top: 0, bottom: 50 })
    const navLock = { current: true }
    const { onMarkRead } = setup({
      items: [streamItem('article', 1)],
      navLock,
    })

    scrollTo(200)
    expect(onMarkRead).not.toHaveBeenCalled()

    navLock.current = false
    scrollTo(400)
    expect(onMarkRead).toHaveBeenCalledTimes(1)
  })

  it('does not mark cards while disabled, and resets the baseline when enabled', () => {
    mountCard(0, { top: 0, bottom: 50 })
    const items = [streamItem('article', 1)]
    const { onMarkRead, rerenderWith } = setup({ enabled: false, items })

    scrollTo(200)
    expect(onMarkRead).not.toHaveBeenCalled()

    rerenderWith({ enabled: true })
    scrollTo(400)

    expect(onMarkRead).toHaveBeenCalledTimes(1)
  })

  it('skips dimmed items unless they are explicitly peeked', () => {
    mountCard(0, { top: 0, bottom: 40 })
    mountCard(1, { top: 0, bottom: 40 })
    const items = [
      streamItem('article', 1, { is_dimmed: true }),
      streamItem('cluster', 2, { is_dimmed: true }),
    ]
    const { onMarkRead } = setup({ items, peekUnfolded: new Set([2]) })

    scrollTo(200)

    expect(onMarkRead).toHaveBeenCalledTimes(1)
    expect(onMarkRead).toHaveBeenCalledWith(1)
  })

  it('skips manually unread cards and never re-marks a card in the same reset session', () => {
    mountCard(0, { top: 0, bottom: 40 })
    mountCard(1, { top: 0, bottom: 40 })
    mountCard(2, { top: 0, bottom: 40 })
    const items = [
      streamItem('article', 1),
      streamItem('article', 2),
      streamItem('cluster', 3),
    ]
    const { onMarkRead, rerenderWith } = setup({
      items,
      manuallyUnreadKeys: new Set(['cluster:3']),
    })

    scrollTo(200)
    expect(onMarkRead.mock.calls.map(([index]) => index)).toEqual([0, 1])

    scrollTo(100)
    scrollTo(400)
    expect(onMarkRead.mock.calls.map(([index]) => index)).toEqual([0, 1])

    rerenderWith({ resetKey: 'saved:chrono:all' })
    scrollTo(600)
    expect(onMarkRead.mock.calls.map(([index]) => index)).toEqual([0, 1, 0, 1])
  })

  it('skips invalid focus indices, missing items, unlaid-out cards, and already-read cards', () => {
    mountCard(0, { top: 0, bottom: 40 })
    mountCard(1, { top: 0, bottom: 0 })
    mountCard(2, { top: 0, bottom: 40 })

    const invalidIndexCard = document.createElement('div')
    invalidIndexCard.setAttribute('data-focus-key', 'item-3')
    invalidIndexCard.setAttribute('data-focus-index', 'nope')
    setRect(invalidIndexCard, { top: 0, bottom: 40 })
    mountExtra(invalidIndexCard)

    const missingIndexCard = document.createElement('div')
    missingIndexCard.setAttribute('data-focus-key', 'item-4')
    setRect(missingIndexCard, { top: 0, bottom: 40 })
    mountExtra(missingIndexCard)

    const items = [
      streamItem('article', 1, { is_read: true }),
      streamItem('article', 2),
      // index 2 is missing from items
    ]
    const { onMarkRead } = setup({ items })

    scrollTo(200)

    expect(onMarkRead).not.toHaveBeenCalled()
  })

  it('uses the visible sticky header bottom unless getCutoffY overrides it', () => {
    const header = document.createElement('header')
    header.className = 'edition-mobile-chrome'
    header.getBoundingClientRect = () =>
      ({
        top: 0,
        bottom: 90,
        height: 90,
        left: 0,
        right: 0,
        width: 390,
        x: 0,
        y: 0,
        toJSON: () => ({}),
      }) as DOMRect
    mountExtra(header)

    mountCard(0, { top: 0, bottom: 98 })
    mountCard(1, { top: 0, bottom: 99 })
    const { onMarkRead } = setup({
      items: [streamItem('article', 1), streamItem('article', 2)],
      getCutoffY: undefined,
    })

    scrollTo(200)

    expect(onMarkRead).toHaveBeenCalledTimes(1)
    expect(onMarkRead).toHaveBeenCalledWith(0)
  })

  it('falls back to a 64px cutoff when no sticky header is visible', () => {
    mountCard(0, { top: 0, bottom: 70 })
    mountCard(1, { top: 0, bottom: 73 })
    const { onMarkRead } = setup({
      items: [streamItem('article', 1), streamItem('article', 2)],
      getCutoffY: undefined,
    })

    scrollTo(200)

    expect(onMarkRead).toHaveBeenCalledTimes(1)
    expect(onMarkRead).toHaveBeenCalledWith(0)
  })

  it('attaches a passive listener and cancels pending work on unmount', () => {
    mountCard(0, { top: 0, bottom: 40 })
    const addListener = vi.spyOn(window, 'addEventListener')
    const { onMarkRead, unmount } = setup({
      items: [streamItem('article', 1)],
    })

    expect(addListener).toHaveBeenCalledWith('scroll', expect.any(Function), {
      passive: true,
    })

    act(() => {
      window.dispatchEvent(new Event('scroll'))
    })
    expect(raf).toHaveBeenCalledTimes(1)

    unmount()

    expect(cancelRaf).toHaveBeenCalledTimes(1)
    expect(cancelRaf).toHaveBeenCalledWith(1)

    act(() => {
      window.dispatchEvent(new Event('scroll'))
    })
    expect(raf).toHaveBeenCalledTimes(1)
    expect(onMarkRead).not.toHaveBeenCalled()
  })

  it('skips a cluster when any member article was manually marked unread', () => {
    const cluster = {
      ...streamItem('cluster', 10),
      articles: [
        {
          id: 101,
          feed_id: 1,
          feed_title: 'Feed A',
          guid: 'guid-101',
          url: 'https://example.com/101',
          title: 'Lead',
          extraction_status: 'ok' as const,
          published_at: '2026-11-29T00:00:00Z',
          fetched_at: '2026-11-29T00:00:00Z',
          is_read: false,
          is_saved: false,
          is_dimmed: false,
          feedback_value: 0 as const,
          affinity_score: 0,
          topics: [],
        },
        {
          id: 102,
          feed_id: 2,
          feed_title: 'Feed B',
          guid: 'guid-102',
          url: 'https://example.com/102',
          title: 'Second',
          extraction_status: 'ok' as const,
          published_at: '2026-11-29T00:00:00Z',
          fetched_at: '2026-11-29T00:00:00Z',
          is_read: false,
          is_saved: false,
          is_dimmed: false,
          feedback_value: 0 as const,
          affinity_score: 0,
          topics: [],
        },
      ],
    }
    mountCard(0, { top: -200, bottom: 30 })
    const { onMarkRead } = setup({
      items: [cluster],
      manuallyUnreadKeys: new Set(['article:102']),
    })

    scrollTo(300)

    expect(onMarkRead).not.toHaveBeenCalled()
  })
})
