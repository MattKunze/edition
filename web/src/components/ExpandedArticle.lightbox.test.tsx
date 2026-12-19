import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Article } from '../api/types'
import { ExpandedArticle } from './ExpandedArticle'

const article = {
  id: 1,
  title: 'Article',
  feed_title: 'Feed',
  published_at: '2026-01-01',
  content_html: [
    '<a href="https://example.com/full.jpg"><img src="https://example.com/p.jpg" alt="Photo"></a>',
    '<a href="https://example.com/article"><img src="https://example.com/banner.jpg" alt="Banner"></a>',
    '<a href="https://example.com/raw"><img src="https://example.com/raw" alt="Matched link"></a>',
    '<a href="https://example.com/text">Text link</a>',
  ].join(''),
  extracted_html: '<img src="https://example.com/reader.jpg" alt="Reader photo">',
  extraction_status: 'ok',
  topics: [],
} as unknown as Article

const filterArticle = {
  ...article,
  id: 2,
  content_html: [
    '<img src="https://example.com/icon.png" alt="Tiny icon">',
    '<img src="https://example.com/broken.jpg" alt="Broken image">',
    '<img alt="Missing source">',
    '<img src="https://example.com/large.jpg" alt="Large image">',
  ].join(''),
  extracted_html: '',
} as unknown as Article

const asyncArticle = {
  ...article,
  id: 3,
  content_html: [
    '<img src="https://example.com/slow-icon.png" alt="Slow icon">',
    '<img src="https://example.com/slow-large.jpg" alt="Slow large">',
    '<img src="https://example.com/failing.jpg" alt="Failing image">',
    '<img src="https://example.com/unannounced-icon.png" alt="Unannounced icon">',
    '<img src="https://example.com/unannounced-broken.jpg" alt="Unannounced broken">',
  ].join(''),
  extracted_html: '',
} as unknown as Article

function articleElement(target: Article) {
  return (
    <>
      <img src="/thumbnail.jpg" alt="Thumbnail" />
      <ExpandedArticle
        article={target}
        onToggleRead={vi.fn()}
        onToggleSave={vi.fn()}
        onFeedback={vi.fn()}
      />
    </>
  )
}

function sizeImage(img: HTMLImageElement, width = 800, height = 600) {
  Object.defineProperties(img, {
    naturalWidth: { configurable: true, value: width },
    naturalHeight: { configurable: true, value: height },
  })
  fireEvent.load(img)
}

function loadArticleImages() {
  document.querySelectorAll<HTMLImageElement>('.edition-article-prose img').forEach((img) => {
    if (img.naturalWidth === 0 && img.naturalHeight === 0) sizeImage(img)
  })
}

function setup(target: Article = article, loadImages = true) {
  const result = render(articleElement(target))
  if (loadImages) loadArticleImages()
  return result
}

function finishClose() {
  act(() => {
    vi.advanceTimersByTime(260)
  })
}

function configureStage(stage: HTMLDivElement, width: number, height: number) {
  Object.defineProperties(stage, {
    clientWidth: { configurable: true, value: width },
    clientHeight: { configurable: true, value: height },
  })
  vi.spyOn(stage, 'getBoundingClientRect').mockReturnValue({
    left: 0,
    top: 0,
    width,
    height,
    right: width,
    bottom: height,
    x: 0,
    y: 0,
    toJSON: () => ({}),
  })
}

describe('article image viewer', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => {
    vi.restoreAllMocks()
    vi.useRealTimers()
  })

  it('opens reader and feed images, including linked images without navigating', () => {
    setup()
    fireEvent.click(screen.getByAltText('Thumbnail'))
    expect(screen.queryByRole('dialog')).toBeNull()
    const reader = screen.getByAltText('Reader photo')
    expect(reader.getAttribute('role')).toBe('button')
    expect(reader.tabIndex).toBe(0)
    expect(reader.classList.contains('edition-zoomable-img')).toBe(true)
    fireEvent.click(reader)
    expect(within(screen.getByRole('dialog')).getByAltText('Reader photo').getAttribute('src'))
      .toBe('https://example.com/reader.jpg')
    fireEvent.click(screen.getByRole('button', { name: 'Close image' }))
    finishClose()
    fireEvent.click(screen.getByRole('button', { name: 'Feed view' }))
    loadArticleImages()
    const image = screen.getByAltText('Photo')
    expect(image.getAttribute('role')).toBeNull()
    expect(image.getAttribute('tabindex')).toBeNull()
    const click = new MouseEvent('click', { bubbles: true, cancelable: true })
    act(() => {
      expect(image.dispatchEvent(click)).toBe(false)
    })
    expect(within(screen.getByRole('dialog')).getByAltText('Photo').getAttribute('src'))
      .toBe('https://example.com/p.jpg')
    expect(screen.getByText('Text link').closest('a')?.getAttribute('href'))
      .toBe('https://example.com/text')
  })

  it('opens linked images whose link matches the image source', () => {
    setup()
    fireEvent.click(screen.getByRole('button', { name: 'Feed view' }))
    loadArticleImages()
    const image = screen.getByAltText('Matched link')
    expect(image.getAttribute('role')).toBeNull()
    expect(image.getAttribute('tabindex')).toBeNull()
    const click = new MouseEvent('click', { bubbles: true, cancelable: true })
    act(() => {
      expect(image.dispatchEvent(click)).toBe(false)
    })
    expect(within(screen.getByRole('dialog')).getByAltText('Matched link').getAttribute('src'))
      .toBe('https://example.com/raw')
  })

  it('lets non-image linked images navigate without opening the viewer', () => {
    setup()
    fireEvent.click(screen.getByRole('button', { name: 'Feed view' }))
    loadArticleImages()
    const banner = screen.getByAltText('Banner')
    expect(banner.classList.contains('edition-zoomable-img')).toBe(false)
    expect(banner.getAttribute('role')).toBeNull()
    expect(banner.getAttribute('tabindex')).toBeNull()
    let appPreventedDefault: boolean | null = null
    const suppressNavigation = (event: Event) => {
      appPreventedDefault = event.defaultPrevented
      event.preventDefault()
    }
    window.addEventListener('click', suppressNavigation)
    try {
      const click = new MouseEvent('click', { bubbles: true, cancelable: true })
      act(() => {
        banner.dispatchEvent(click)
      })
    } finally {
      window.removeEventListener('click', suppressNavigation)
    }
    expect(appPreventedDefault).toBe(false)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('filters tiny icons, broken images, and images without a source', () => {
    vi.spyOn(HTMLImageElement.prototype, 'complete', 'get').mockReturnValue(true)
    setup(filterArticle, false)
    const tiny = screen.getByAltText('Tiny icon') as HTMLImageElement
    sizeImage(tiny, 16, 16)
    const broken = screen.getByAltText('Broken image')
    const missing = screen.getByAltText('Missing source')
    for (const image of [tiny, broken, missing]) {
      expect(image.classList.contains('edition-zoomable-img')).toBe(false)
      expect(image.getAttribute('role')).toBeNull()
      expect(image.getAttribute('tabindex')).toBeNull()
      fireEvent.click(image)
      expect(screen.queryByRole('dialog')).toBeNull()
    }
    const large = screen.getByAltText('Large image') as HTMLImageElement
    sizeImage(large, 800, 600)
    expect(large.classList.contains('edition-zoomable-img')).toBe(true)
    expect(large.getAttribute('role')).toBe('button')
    expect(large.tabIndex).toBe(0)
    fireEvent.click(large)
    expect(within(screen.getByRole('dialog')).getByAltText('Large image').getAttribute('src'))
      .toBe('https://example.com/large.jpg')
  })

  it('updates zoom affordances when images finish loading or fail', () => {
    vi.spyOn(HTMLImageElement.prototype, 'complete', 'get').mockReturnValue(false)
    setup(asyncArticle, false)
    const slowIcon = screen.getByAltText('Slow icon')
    const slowLarge = screen.getByAltText('Slow large')
    const failing = screen.getByAltText('Failing image')
    for (const image of [slowIcon, slowLarge, failing]) {
      expect(image.classList.contains('edition-zoomable-img')).toBe(true)
      expect(image.getAttribute('role')).toBe('button')
      expect(image.tabIndex).toBe(0)
    }
    Object.defineProperties(slowIcon, {
      complete: { configurable: true, value: true },
      naturalWidth: { configurable: true, value: 16 },
      naturalHeight: { configurable: true, value: 16 },
    })
    fireEvent.load(slowIcon)
    expect(slowIcon.classList.contains('edition-zoomable-img')).toBe(false)
    expect(slowIcon.getAttribute('role')).toBeNull()
    expect(slowIcon.getAttribute('tabindex')).toBeNull()

    Object.defineProperties(slowLarge, {
      complete: { configurable: true, value: true },
      naturalWidth: { configurable: true, value: 800 },
      naturalHeight: { configurable: true, value: 600 },
    })
    fireEvent.load(slowLarge)
    expect(slowLarge.classList.contains('edition-zoomable-img')).toBe(true)
    expect(slowLarge.getAttribute('role')).toBe('button')

    Object.defineProperty(failing, 'complete', { configurable: true, value: true })
    fireEvent.error(failing)
    expect(failing.classList.contains('edition-zoomable-img')).toBe(false)
    expect(failing.getAttribute('role')).toBeNull()
    expect(failing.getAttribute('tabindex')).toBeNull()
  })

  it('blocks clicks and keys when an image becomes tiny or broken without a load event', () => {
    vi.spyOn(HTMLImageElement.prototype, 'complete', 'get').mockReturnValue(false)
    setup(asyncArticle, false)
    const unannouncedIcon = screen.getByAltText('Unannounced icon')
    Object.defineProperties(unannouncedIcon, {
      complete: { configurable: true, value: true },
      naturalWidth: { configurable: true, value: 16 },
      naturalHeight: { configurable: true, value: 16 },
    })
    fireEvent.click(unannouncedIcon)
    expect(screen.queryByRole('dialog')).toBeNull()
    fireEvent.keyDown(unannouncedIcon, { key: 'Enter' })
    expect(screen.queryByRole('dialog')).toBeNull()

    const unannouncedBroken = screen.getByAltText('Unannounced broken')
    Object.defineProperties(unannouncedBroken, {
      complete: { configurable: true, value: true },
      naturalWidth: { configurable: true, value: 0 },
    })
    fireEvent.click(unannouncedBroken)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('keeps portal touch pointer events out of ancestor swipe handlers', () => {
    const handlers = {
      onPointerDown: vi.fn(),
      onPointerMove: vi.fn(),
      onPointerUp: vi.fn(),
      onPointerCancel: vi.fn(),
    }
    render(
      <div {...handlers}>
        <ExpandedArticle article={article} onToggleRead={vi.fn()} onToggleSave={vi.fn()} onFeedback={vi.fn()} />
      </div>,
    )
    loadArticleImages()
    fireEvent.click(screen.getByAltText('Reader photo'))
    const image = within(screen.getByRole('dialog')).getByAltText('Reader photo')
    for (const type of ['pointerdown', 'pointermove', 'pointerup', 'pointercancel']) {
      const event = new MouseEvent(type, { bubbles: true, clientX: 10, clientY: 10 })
      Object.defineProperties(event, {
        pointerType: { value: 'touch' },
        pointerId: { value: 1 },
      })
      fireEvent(image, event)
    }
    expect(Object.values(handlers).map((handler) => handler.mock.calls.length)).toEqual([0, 0, 0, 0])
  })

  it.each(['button', 'escape', 'backdrop'])('closes with %s', (method) => {
    document.body.style.overflow = 'auto'
    setup()
    const source = screen.getByAltText('Reader photo')
    source.focus()
    fireEvent.keyDown(source, { key: 'Enter' })
    const dialog = screen.getByRole('dialog')
    const globalHandler = vi.fn()
    window.addEventListener('keydown', globalHandler)
    if (method === 'button') {
      expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Close image' }))
      expect(document.body.style.overflow).toBe('hidden')
      fireEvent.keyDown(document.activeElement!, { key: 'j' })
      expect(globalHandler).not.toHaveBeenCalled()
    }
    if (method === 'button') fireEvent.click(screen.getByRole('button', { name: 'Close image' }))
    if (method === 'escape') fireEvent.keyDown(document.activeElement!, { key: 'Escape' })
    if (method === 'backdrop') fireEvent.click(dialog.querySelector('.image-viewer-stage')!)
    if (method === 'escape') expect(globalHandler).not.toHaveBeenCalled()
    finishClose()
    expect(screen.queryByRole('dialog')).toBeNull()
    if (method === 'button') {
      expect(document.activeElement).toBe(source)
      expect(document.body.style.overflow).toBe('auto')
    }
    window.removeEventListener('keydown', globalHandler)
    document.body.style.overflow = ''
  })

  it('fits the loaded image within stage padding and recalculates on resize', () => {
    setup()
    fireEvent.click(screen.getByAltText('Reader photo'))
    const dialog = screen.getByRole('dialog')
    const stage = dialog.querySelector('.image-viewer-stage') as HTMLDivElement
    const image = within(dialog).getByAltText('Reader photo') as HTMLImageElement
    configureStage(stage, 624, 424)
    stage.style.padding = '12px'
    Object.defineProperties(image, {
      naturalWidth: { value: 1200 },
      naturalHeight: { value: 800 },
    })
    fireEvent.load(image)
    expect(image.style.width).toBe('600px')
    expect(image.style.height).toBe('400px')
    Object.defineProperty(stage, 'clientWidth', { configurable: true, value: 324 })
    fireEvent.resize(window)
    expect(image.style.width).toBe('300px')
    expect(image.style.height).toBe('200px')
  })

  it('fits an already complete cached image on mount without over-upscaling', () => {
    vi.spyOn(HTMLImageElement.prototype, 'complete', 'get').mockReturnValue(true)
    vi.spyOn(HTMLImageElement.prototype, 'naturalWidth', 'get').mockReturnValue(150)
    vi.spyOn(HTMLImageElement.prototype, 'naturalHeight', 'get').mockReturnValue(100)
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(600)
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(400)
    setup()
    fireEvent.click(screen.getByAltText('Reader photo'))
    const image = within(screen.getByRole('dialog')).getByAltText('Reader photo') as HTMLImageElement
    expect(image.style.width).toBe('300px')
    expect(image.style.height).toBe('200px')
  })

  it('supports keyboard, wheel, and double-click zoom', () => {
    setup()
    fireEvent.click(screen.getByAltText('Reader photo'))
    const dialog = screen.getByRole('dialog')
    const stage = dialog.querySelector('.image-viewer-stage') as HTMLDivElement
    const image = within(dialog).getByAltText('Reader photo') as HTMLImageElement
    configureStage(stage, 200, 200)
    Object.defineProperties(image, {
      naturalWidth: { value: 200 },
      naturalHeight: { value: 200 },
    })
    fireEvent.load(image)
    fireEvent.keyDown(document.activeElement!, { key: '+' })
    expect(image.style.transform).toContain('scale(1.25)')
    fireEvent.keyDown(document.activeElement!, { key: '0' })
    fireEvent.wheel(stage, { deltaY: -100, clientX: 100, clientY: 100 })
    expect(image.style.transform).not.toContain('scale(1)')
    fireEvent.keyDown(document.activeElement!, { key: '0' })
    fireEvent.doubleClick(image, { clientX: 100, clientY: 100 })
    expect(image.style.transform).toContain('scale(2.5)')
  })

  it('preserves browser shortcuts pressed with modifier keys', () => {
    setup()
    fireEvent.click(screen.getByAltText('Reader photo'))
    const image = within(screen.getByRole('dialog')).getByAltText('Reader photo') as HTMLImageElement
    const globalHandler = vi.fn()
    window.addEventListener('keydown', globalHandler)
    fireEvent.keyDown(document.activeElement!, { key: '+' })
    expect(image.style.transform).toContain('scale(1.25)')
    const shortcuts = [
      new KeyboardEvent('keydown', { key: '0', metaKey: true, bubbles: true, cancelable: true }),
      new KeyboardEvent('keydown', { key: '+', ctrlKey: true, bubbles: true, cancelable: true }),
      new KeyboardEvent('keydown', { key: '-', altKey: true, bubbles: true, cancelable: true }),
    ]
    for (const shortcut of shortcuts) {
      globalHandler.mockClear()
      act(() => {
        document.activeElement!.dispatchEvent(shortcut)
      })
      expect(shortcut.defaultPrevented).toBe(false)
      expect(image.style.transform).toContain('scale(1.25)')
      expect(globalHandler).toHaveBeenCalled()
    }
    window.removeEventListener('keydown', globalHandler)
  })

  it('shows grabbing cursor only while dragging a zoomed image', () => {
    setup()
    fireEvent.click(screen.getByAltText('Reader photo'))
    const dialog = screen.getByRole('dialog')
    const stage = dialog.querySelector('.image-viewer-stage') as HTMLDivElement
    expect(stage.style.cursor).toBe('zoom-in')
    fireEvent.keyDown(document.activeElement!, { key: '+' })
    expect(stage.style.cursor).toBe('grab')
    const pointer = (type: string) => {
      const event = new MouseEvent(type, { bubbles: true, clientX: 10, clientY: 10 })
      Object.defineProperties(event, {
        pointerType: { value: 'mouse' },
        pointerId: { value: 1 },
      })
      fireEvent(stage, event)
    }
    pointer('pointerdown')
    expect(stage.style.cursor).toBe('grabbing')
    pointer('pointercancel')
    expect(stage.style.cursor).toBe('grab')
    pointer('pointerdown')
    expect(stage.style.cursor).toBe('grabbing')
    pointer('pointerup')
    expect(stage.style.cursor).toBe('grab')
  })

  it('closes the viewer when the article changes', () => {
    const { rerender } = setup()
    fireEvent.click(screen.getByAltText('Reader photo'))
    expect(screen.getByRole('dialog')).toBeTruthy()
    rerender(articleElement({ ...article, id: 2 }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('waits for the overlay opacity transition rather than a child transition', () => {
    setup()
    fireEvent.click(screen.getByAltText('Reader photo'))
    const dialog = screen.getByRole('dialog')
    fireEvent.click(screen.getByRole('button', { name: 'Close image' }))
    act(() => {
      vi.advanceTimersByTime(160)
    })
    expect(screen.getByRole('dialog')).toBeTruthy()
    const childTransition = new Event('transitionend', { bubbles: true })
    Object.defineProperty(childTransition, 'propertyName', { value: 'opacity' })
    fireEvent(dialog.querySelector('.image-viewer-stage')!, childTransition)
    expect(screen.getByRole('dialog')).toBeTruthy()
    const overlayTransition = new Event('transitionend', { bubbles: true })
    Object.defineProperty(overlayTransition, 'propertyName', { value: 'opacity' })
    fireEvent(dialog, overlayTransition)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('does not toggle twice when a touch double tap produces a double click', () => {
    setup()
    fireEvent.click(screen.getByAltText('Reader photo'))
    const dialog = screen.getByRole('dialog')
    const image = within(dialog).getByAltText('Reader photo') as HTMLImageElement
    const pointer = (type: string) => {
      const event = new MouseEvent(type, { bubbles: true, clientX: 10, clientY: 10 })
      Object.defineProperties(event, {
        pointerType: { value: 'touch' },
        pointerId: { value: 1 },
      })
      fireEvent(image, event)
    }
    fireEvent.keyDown(document.activeElement!, { key: '+' })
    pointer('pointerdown')
    pointer('pointerup')
    pointer('pointerdown')
    pointer('pointerup')
    expect(image.style.transform).toContain('scale(1)')
    fireEvent.doubleClick(image, { clientX: 10, clientY: 10 })
    expect(image.style.transform).toContain('scale(1)')
  })

  it('traps tab and opens with space', () => {
    setup()
    const source = screen.getByAltText('Reader photo')
    fireEvent.keyDown(source, { key: ' ' })
    fireEvent.keyDown(document.activeElement!, { key: 'Tab', shiftKey: true })
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Close image' }))
  })
})
