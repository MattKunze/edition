import { useCallback, useRef, useState } from 'react'
import type * as React from 'react'

export interface PullToRefreshOptions {
  onRefresh: () => Promise<void> | void
  disabled?: boolean
  threshold?: number
}

export interface PullToRefreshState {
  pullDistance: number
  armed: boolean
  refreshing: boolean
  handlers: {
    onTouchStart: React.TouchEventHandler<HTMLElement>
    onTouchMove: React.TouchEventHandler<HTMLElement>
    onTouchEnd: React.TouchEventHandler<HTMLElement>
    onTouchCancel: React.TouchEventHandler<HTMLElement>
  }
}

const DEFAULT_PULL_THRESHOLD = 56
const MAX_PULL_DISTANCE = 84
const DAMPING = 0.45

/**
 * Native-feeling touch pull-to-refresh when scrolled to the top of the window.
 * Cancels silently on horizontal drags so it never fights horizontal swipe triage.
 */
export function usePullToRefresh({
  onRefresh,
  disabled = false,
  threshold = DEFAULT_PULL_THRESHOLD,
}: PullToRefreshOptions): PullToRefreshState {
  const [pullDistance, setPullDistance] = useState(0)
  const [refreshing, setRefreshing] = useState(false)

  const startRef = useRef<{ x: number; y: number; buzzed: boolean } | null>(null)
  const pullRef = useRef(0)
  const refreshingRef = useRef(false)
  const onRefreshRef = useRef(onRefresh)
  onRefreshRef.current = onRefresh

  const reset = useCallback(() => {
    startRef.current = null
    pullRef.current = 0
    setPullDistance(0)
  }, [])

  const onTouchStart = useCallback<React.TouchEventHandler<HTMLElement>>(
    (event) => {
      if (disabled || refreshingRef.current || event.touches.length !== 1) {
        return
      }
      if (typeof window !== 'undefined' && window.scrollY > 0) {
        return
      }
      const touch = event.touches[0]
      startRef.current = { x: touch.clientX, y: touch.clientY, buzzed: false }
      pullRef.current = 0
    },
    [disabled],
  )

  const onTouchMove = useCallback<React.TouchEventHandler<HTMLElement>>(
    (event) => {
      const start = startRef.current
      if (!start || disabled || refreshingRef.current || event.touches.length !== 1) {
        return
      }
      if (typeof window !== 'undefined' && window.scrollY > 0) {
        reset()
        return
      }
      const touch = event.touches[0]
      const dx = touch.clientX - start.x
      const dy = touch.clientY - start.y
      if (dy <= 0) {
        if (pullRef.current > 0) {
          pullRef.current = 0
          setPullDistance(0)
        }
        return
      }
      // Yield to horizontal swipe triage if moving mostly horizontally.
      if (Math.abs(dx) > dy) {
        reset()
        return
      }
      const damped = Math.min(MAX_PULL_DISTANCE, Math.round(dy * DAMPING))
      if (
        !start.buzzed &&
        damped >= threshold &&
        typeof navigator !== 'undefined' &&
        typeof navigator.vibrate === 'function'
      ) {
        start.buzzed = true
        navigator.vibrate(10)
      }
      pullRef.current = damped
      setPullDistance(damped)
    },
    [disabled, reset, threshold],
  )

  const onTouchEnd = useCallback<React.TouchEventHandler<HTMLElement>>(() => {
    const start = startRef.current
    const distance = pullRef.current
    reset()
    if (!start || disabled || refreshingRef.current) {
      return
    }
    if (distance >= threshold) {
      refreshingRef.current = true
      setRefreshing(true)
      Promise.resolve(onRefreshRef.current()).finally(() => {
        refreshingRef.current = false
        setRefreshing(false)
      })
    }
  }, [disabled, reset, threshold])

  const onTouchCancel = useCallback<React.TouchEventHandler<HTMLElement>>(() => {
    reset()
  }, [reset])

  return {
    pullDistance,
    armed: pullDistance >= threshold,
    refreshing,
    handlers: {
      onTouchStart,
      onTouchMove,
      onTouchEnd,
      onTouchCancel,
    },
  }
}
