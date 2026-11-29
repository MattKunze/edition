import { act, renderHook } from '@testing-library/react'
import type { PointerEvent as ReactPointerEvent } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { useSwipeTriage, type SwipeTriageOptions } from './useSwipeTriage'

function pointer(x: number, y: number): ReactPointerEvent<HTMLElement> {
  return { clientX: x, clientY: y } as ReactPointerEvent<HTMLElement>
}

function setup(
  threshold?: number,
  overrides: Partial<Pick<SwipeTriageOptions, 'rightEnabled' | 'leftEnabled'>> = {},
) {
  const onSwipeRight = vi.fn<(index: number) => void>()
  const onSwipeLeft = vi.fn<(index: number) => void>()
  const hook = renderHook(() =>
    useSwipeTriage({ onSwipeRight, onSwipeLeft, threshold, ...overrides }),
  )

  const down = (index: number, x: number, y: number) => {
    act(() => {
      hook.result.current.getRowHandlers(index).onPointerDown(pointer(x, y))
    })
  }
  const move = (index: number, x: number, y: number) => {
    act(() => {
      hook.result.current.getRowHandlers(index).onPointerMove(pointer(x, y))
    })
  }
  const up = (index: number, x: number, y: number) => {
    act(() => {
      hook.result.current.getRowHandlers(index).onPointerUp(pointer(x, y))
    })
  }
  const cancel = (index: number, x: number, y: number) => {
    act(() => {
      hook.result.current.getRowHandlers(index).onPointerCancel(pointer(x, y))
    })
  }

  return { onSwipeRight, onSwipeLeft, result: hook.result, down, move, up, cancel }
}

describe('useSwipeTriage', () => {
  it('tracks the active row and offset while swiping', () => {
    const { result, down, move } = setup()

    down(2, 100, 100)
    expect(result.current.activeIndex).toBe(2)
    expect(result.current.isSwiping).toBe(true)

    move(2, 160, 100)
    expect(result.current.offsetX).toBe(60)
  })

  it('triggers onSwipeRight for a right swipe past the threshold', () => {
    const { onSwipeRight, onSwipeLeft, result, down, move, up } = setup()

    down(3, 100, 100)
    move(3, 180, 100)
    expect(result.current.offsetX).toBe(80)
    up(3, 180, 100)

    expect(onSwipeRight).toHaveBeenCalledTimes(1)
    expect(onSwipeRight).toHaveBeenCalledWith(3)
    expect(onSwipeLeft).not.toHaveBeenCalled()
    expect(result.current.activeIndex).toBeNull()
    expect(result.current.offsetX).toBe(0)
    expect(result.current.isSwiping).toBe(false)
  })

  it('triggers onSwipeLeft for a left swipe past the threshold', () => {
    const { onSwipeRight, onSwipeLeft, down, move, up } = setup()

    down(1, 100, 100)
    move(1, 20, 100)
    up(1, 20, 100)

    expect(onSwipeLeft).toHaveBeenCalledTimes(1)
    expect(onSwipeLeft).toHaveBeenCalledWith(1)
    expect(onSwipeRight).not.toHaveBeenCalled()
  })

  it('does not trigger for a swipe under the default threshold', () => {
    const { onSwipeRight, onSwipeLeft, result, down, move, up } = setup()

    down(0, 100, 100)
    move(0, 140, 100)
    expect(result.current.offsetX).toBe(40)
    up(0, 140, 100)

    expect(onSwipeRight).not.toHaveBeenCalled()
    expect(onSwipeLeft).not.toHaveBeenCalled()
    expect(result.current.offsetX).toBe(0)
    expect(result.current.isSwiping).toBe(false)
  })

  it('respects a custom threshold', () => {
    const { onSwipeRight, down, move, up } = setup(30)

    down(0, 100, 100)
    move(0, 140, 100)
    up(0, 140, 100)

    expect(onSwipeRight).toHaveBeenCalledWith(0)
  })

  it('clamps the offset to 120 pixels', () => {
    const { result, down, move } = setup()

    down(0, 100, 100)
    move(0, 500, 100)
    expect(result.current.offsetX).toBe(120)

    move(0, -500, 100)
    expect(result.current.offsetX).toBe(-120)
  })

  it('cancels the gesture on vertical movement and resets the offset', () => {
    const { onSwipeRight, onSwipeLeft, result, down, move, up } = setup()

    down(0, 100, 100)
    move(0, 110, 160)
    expect(result.current.offsetX).toBe(0)
    expect(result.current.isSwiping).toBe(false)

    up(0, 110, 160)
    expect(onSwipeRight).not.toHaveBeenCalled()
    expect(onSwipeLeft).not.toHaveBeenCalled()
  })

  it('resets silently on pointercancel', () => {
    const { onSwipeRight, onSwipeLeft, result, down, move, cancel } = setup()

    down(4, 100, 100)
    move(4, 180, 100)
    cancel(4, 180, 100)

    expect(onSwipeRight).not.toHaveBeenCalled()
    expect(onSwipeLeft).not.toHaveBeenCalled()
    expect(result.current.activeIndex).toBeNull()
    expect(result.current.offsetX).toBe(0)
    expect(result.current.isSwiping).toBe(false)
  })

  it('ignores mouse pointer drags so desktop text selection never triggers swipes', () => {
    const onSwipeRight = vi.fn<(index: number) => void>()
    const onSwipeLeft = vi.fn<(index: number) => void>()
    const { result } = renderHook(() =>
      useSwipeTriage({ onSwipeRight, onSwipeLeft }),
    )

    act(() => {
      result.current.getRowHandlers(0).onPointerDown({
        clientX: 100,
        clientY: 100,
        pointerType: 'mouse',
      } as ReactPointerEvent<HTMLElement>)
      result.current.getRowHandlers(0).onPointerMove({
        clientX: 220,
        clientY: 100,
        pointerType: 'mouse',
      } as ReactPointerEvent<HTMLElement>)
      result.current.getRowHandlers(0).onPointerUp({
        clientX: 220,
        clientY: 100,
        pointerType: 'mouse',
      } as ReactPointerEvent<HTMLElement>)
    })

    expect(onSwipeRight).not.toHaveBeenCalled()
    expect(onSwipeLeft).not.toHaveBeenCalled()
    expect(result.current.offsetX).toBe(0)
  })

  it('pins the offset to zero and never fires callbacks for disabled directions', () => {
    const { onSwipeRight, onSwipeLeft, result, down, move, up } = setup(
      undefined,
      { rightEnabled: false, leftEnabled: false },
    )

    down(0, 100, 100)
    move(0, 220, 100)
    expect(result.current.offsetX).toBe(0)
    up(0, 220, 100)

    down(0, 100, 100)
    move(0, -80, 100)
    expect(result.current.offsetX).toBe(0)
    up(0, -80, 100)

    expect(onSwipeRight).not.toHaveBeenCalled()
    expect(onSwipeLeft).not.toHaveBeenCalled()
  })

  it('keeps the enabled direction live when the other one is disabled', () => {
    const { onSwipeRight, onSwipeLeft, result, down, move, up } = setup(
      undefined,
      { leftEnabled: false },
    )

    down(1, 100, 100)
    move(1, 40, 100)
    expect(result.current.offsetX).toBe(0)
    up(1, 40, 100)
    expect(onSwipeLeft).not.toHaveBeenCalled()

    down(1, 100, 100)
    move(1, 180, 100)
    expect(result.current.offsetX).toBe(80)
    up(1, 180, 100)
    expect(onSwipeRight).toHaveBeenCalledWith(1)
  })
})
