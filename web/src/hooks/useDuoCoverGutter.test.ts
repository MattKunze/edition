import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  DUO_GUTTER_MAX_OPPOSITE_PX,
  DUO_GUTTER_MAX_VIEWPORT_WIDTH,
  DUO_GUTTER_MIN_INSET_PX,
  detectDuoGutterSide,
  useDuoCoverGutter,
} from './useDuoCoverGutter'

describe('detectDuoGutterSide', () => {
  it('detects the Duo cover screen PWA gutter on the right', () => {
    expect(
      detectDuoGutterSide({ width: 466, height: 678, safeRight: 76, safeLeft: 0 }),
    ).toBe('right')
  })

  it('detects the Duo cover screen gutter on the left when rotated 180 degrees', () => {
    expect(
      detectDuoGutterSide({ width: 466, height: 678, safeRight: 0, safeLeft: 76 }),
    ).toBe('left')
  })

  it('ignores Duo Safari in the browser, which has no side safe-area inset', () => {
    expect(
      detectDuoGutterSide({ width: 382, height: 580, safeRight: 0, safeLeft: 0 }),
    ).toBeNull()
  })

  it('ignores a standard iPhone portrait with no side insets', () => {
    expect(
      detectDuoGutterSide({ width: 390, height: 844, safeRight: 0, safeLeft: 0 }),
    ).toBeNull()
  })

  it('ignores a slab iPhone in landscape even with symmetric insets', () => {
    expect(
      detectDuoGutterSide({ width: 844, height: 390, safeRight: 59, safeLeft: 59 }),
    ).toBeNull()
  })

  it('ignores the Duo outer landscape, where the Dynamic Island sits on a long edge', () => {
    expect(
      detectDuoGutterSide({ width: 594, height: 368, safeRight: 76, safeLeft: 0 }),
    ).toBeNull()
  })

  it('ignores the Duo inner portrait display, which has no side inset', () => {
    expect(
      detectDuoGutterSide({ width: 669, height: 867, safeRight: 0, safeLeft: 0 }),
    ).toBeNull()
  })

  it('ignores an iPad in portrait', () => {
    expect(
      detectDuoGutterSide({ width: 820, height: 1180, safeRight: 0, safeLeft: 0 }),
    ).toBeNull()
  })

  it('ignores desktop viewports', () => {
    expect(
      detectDuoGutterSide({ width: 1280, height: 900, safeRight: 0, safeLeft: 0 }),
    ).toBeNull()
  })

  it('ignores unusable metrics and equal insets on both sides', () => {
    expect(
      detectDuoGutterSide({ width: 0, height: 678, safeRight: 76, safeLeft: 0 }),
    ).toBeNull()
    expect(
      detectDuoGutterSide({ width: 466, height: 678, safeRight: 76, safeLeft: 76 }),
    ).toBeNull()
  })

  it('keeps the exported threshold constants in sync with the rule', () => {
    expect(DUO_GUTTER_MIN_INSET_PX).toBe(44)
    expect(DUO_GUTTER_MAX_OPPOSITE_PX).toBe(24)
    expect(DUO_GUTTER_MAX_VIEWPORT_WIDTH).toBe(768)
  })
})

let styleState: { safeRight: string; safeLeft: string }
let frames: FrameRequestCallback[]
let nextFrameId: number
let raf: ReturnType<typeof vi.fn>
let cancelRaf: ReturnType<typeof vi.fn>
let observers: FakeResizeObserver[]

class FakeResizeObserver {
  readonly observe = vi.fn()
  readonly unobserve = vi.fn()
  readonly disconnect = vi.fn()

  constructor(private readonly callback: ResizeObserverCallback) {
    observers.push(this)
  }

  trigger(): void {
    this.callback([], this as unknown as ResizeObserver)
  }
}

function setViewport(width: number, height: number): void {
  Object.defineProperty(window, 'innerWidth', {
    configurable: true,
    writable: true,
    value: width,
  })
  Object.defineProperty(window, 'innerHeight', {
    configurable: true,
    writable: true,
    value: height,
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

function probeElement(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-duo-gutter-probe]')
}

describe('useDuoCoverGutter', () => {
  beforeEach(() => {
    styleState = { safeRight: '0px', safeLeft: '0px' }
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
    observers = []
    vi.stubGlobal('ResizeObserver', FakeResizeObserver)
    const realGetComputedStyle = window.getComputedStyle.bind(window)
    vi.spyOn(window, 'getComputedStyle').mockImplementation((element) => {
      if (element instanceof HTMLElement && element.hasAttribute('data-duo-gutter-probe')) {
        return {
          width: styleState.safeRight,
          height: styleState.safeLeft,
        } as CSSStyleDeclaration
      }
      return realGetComputedStyle(element)
    })
    setViewport(0, 0)
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    for (const node of Array.from(document.querySelectorAll('[data-duo-gutter-probe]'))) {
      node.remove()
    }
    Reflect.deleteProperty(window, 'visualViewport')
    Reflect.deleteProperty(window, 'requestAnimationFrame')
    Reflect.deleteProperty(window, 'cancelAnimationFrame')
    Reflect.deleteProperty(window, 'innerWidth')
    Reflect.deleteProperty(window, 'innerHeight')
  })

  it('mounts a zero-impact probe and detects the right cover gutter immediately', () => {
    styleState.safeRight = '76px'
    setViewport(466, 678)

    const { result } = renderHook(() => useDuoCoverGutter())

    expect(result.current).toBe('right')
    const probe = probeElement()
    expect(probe).not.toBeNull()
    expect(probe?.style.position).toBe('fixed')
    expect(probe?.style.top).toBe('0px')
    expect(probe?.style.left).toBe('0px')
    expect(probe?.style.width).toBe('var(--safe-right, 0px)')
    expect(probe?.style.height).toBe('var(--safe-left, 0px)')
    expect(probe?.style.visibility).toBe('hidden')
    expect(probe?.style.pointerEvents).toBe('none')
    expect(probe?.style.zIndex).toBe('-1')
    expect(probe?.getAttribute('aria-hidden')).toBe('true')
    expect(raf).toHaveBeenCalledTimes(1)
    expect(observers).toHaveLength(1)

    flushFrames()
    expect(result.current).toBe('right')
  })

  it('reacts to resize, orientation change, visualViewport resize, and ResizeObserver', () => {
    const viewport = new EventTarget()
    Object.defineProperty(window, 'visualViewport', {
      configurable: true,
      value: viewport,
    })
    setViewport(466, 678)

    const { result } = renderHook(() => useDuoCoverGutter())
    expect(result.current).toBeNull()
    flushFrames()

    styleState.safeRight = '76px'
    window.dispatchEvent(new Event('resize'))
    window.dispatchEvent(new Event('resize'))
    window.dispatchEvent(new Event('resize'))
    expect(raf).toHaveBeenCalledTimes(2)
    flushFrames()
    expect(result.current).toBe('right')

    styleState.safeRight = '0px'
    observers[0].trigger()
    flushFrames()
    expect(result.current).toBeNull()

    styleState.safeLeft = '76px'
    window.dispatchEvent(new Event('orientationchange'))
    flushFrames()
    expect(result.current).toBe('left')

    styleState.safeLeft = '0px'
    viewport.dispatchEvent(new Event('resize'))
    flushFrames()
    expect(result.current).toBeNull()
  })

  it('cancels the pending frame, disconnects the observer, removes listeners, and removes the probe', () => {
    const viewport = new EventTarget()
    Object.defineProperty(window, 'visualViewport', {
      configurable: true,
      value: viewport,
    })
    setViewport(466, 678)
    const removeListener = vi.spyOn(window, 'removeEventListener')

    const { unmount } = renderHook(() => useDuoCoverGutter())
    const probe = probeElement()
    const framesBeforeUnmount = raf.mock.calls.length

    unmount()

    expect(cancelRaf).toHaveBeenCalledTimes(1)
    expect(cancelRaf).toHaveBeenCalledWith(1)
    expect(observers[0].disconnect).toHaveBeenCalledTimes(1)
    expect(probe?.isConnected).toBe(false)
    expect(probeElement()).toBeNull()
    expect(removeListener).toHaveBeenCalledWith('resize', expect.any(Function))
    expect(removeListener).toHaveBeenCalledWith(
      'orientationchange',
      expect.any(Function),
    )

    viewport.dispatchEvent(new Event('resize'))
    window.dispatchEvent(new Event('resize'))
    expect(raf.mock.calls.length).toBe(framesBeforeUnmount)
  })

  it('measures directly when requestAnimationFrame is unavailable', () => {
    Object.defineProperty(window, 'requestAnimationFrame', {
      configurable: true,
      writable: true,
      value: undefined,
    })
    styleState.safeRight = '76px'
    setViewport(466, 678)

    const { result } = renderHook(() => useDuoCoverGutter())
    expect(result.current).toBe('right')

    styleState.safeRight = '0px'
    act(() => {
      window.dispatchEvent(new Event('resize'))
    })
    expect(result.current).toBeNull()
  })
})
