import { act, renderHook } from '@testing-library/react'
import type * as React from 'react'
import { describe, expect, it, vi } from 'vitest'
import { usePullToRefresh } from './usePullToRefresh'

function touchEvent(x: number, y: number): React.TouchEvent<HTMLElement> {
  return {
    touches: [{ clientX: x, clientY: y }],
  } as unknown as React.TouchEvent<HTMLElement>
}

describe('usePullToRefresh', () => {
  it('triggers onRefresh when pulled down past threshold at scroll top', async () => {
    Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 })
    let finishRefresh: () => void = () => {}
    const onRefresh = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          finishRefresh = resolve
        }),
    )

    const { result } = renderHook(() => usePullToRefresh({ onRefresh }))

    act(() => {
      result.current.handlers.onTouchStart(touchEvent(100, 100))
      result.current.handlers.onTouchMove(touchEvent(100, 260))
    })
    expect(result.current.armed).toBe(true)
    expect(result.current.pullDistance).toBeGreaterThanOrEqual(56)

    act(() => {
      result.current.handlers.onTouchEnd(touchEvent(100, 260))
    })
    expect(onRefresh).toHaveBeenCalledTimes(1)
    expect(result.current.refreshing).toBe(true)

    await act(async () => {
      finishRefresh()
    })
    expect(result.current.refreshing).toBe(false)
    expect(result.current.pullDistance).toBe(0)
  })

  it('cancels on horizontal swipe so it does not fight swipe triage', () => {
    Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 })
    const onRefresh = vi.fn()
    const { result } = renderHook(() => usePullToRefresh({ onRefresh }))

    act(() => {
      result.current.handlers.onTouchStart(touchEvent(100, 100))
      result.current.handlers.onTouchMove(touchEvent(220, 130))
      result.current.handlers.onTouchEnd(touchEvent(220, 130))
    })

    expect(onRefresh).not.toHaveBeenCalled()
    expect(result.current.pullDistance).toBe(0)
  })

  it('ignores pulls when page is scrolled down', () => {
    Object.defineProperty(window, 'scrollY', { configurable: true, value: 240 })
    const onRefresh = vi.fn()
    const { result } = renderHook(() => usePullToRefresh({ onRefresh }))

    act(() => {
      result.current.handlers.onTouchStart(touchEvent(100, 100))
      result.current.handlers.onTouchMove(touchEvent(100, 260))
      result.current.handlers.onTouchEnd(touchEvent(100, 260))
    })

    expect(onRefresh).not.toHaveBeenCalled()
    expect(result.current.pullDistance).toBe(0)
  })
})
