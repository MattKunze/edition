import { useCallback, useEffect, useRef, useState } from 'react'
import type * as React from 'react'

export interface SwipeTriageOptions {
  onSwipeRight: (index: number) => void
  onSwipeLeft: (index: number) => void
  threshold?: number
  rightEnabled?: boolean
  leftEnabled?: boolean
}

export interface SwipeRowHandlers {
  onPointerDown: React.PointerEventHandler<HTMLElement>
  onPointerMove: React.PointerEventHandler<HTMLElement>
  onPointerUp: React.PointerEventHandler<HTMLElement>
  onPointerCancel: React.PointerEventHandler<HTMLElement>
}

export interface SwipeTriageState {
  activeIndex: number | null
  offsetX: number
  isSwiping: boolean
  threshold: number
  getRowHandlers: (index: number) => SwipeRowHandlers
}

const MAX_OFFSET_X = 120
const VERTICAL_CANCEL_DISTANCE = 10
export const DEFAULT_SWIPE_THRESHOLD = 72

interface Gesture {
  index: number
  startX: number
  startY: number
  buzzed: boolean
}

/**
 * Pointer-driven swipe triage for a vertical stream. Only one row is tracked at
 * a time; a mostly-vertical drag is treated as scrolling and cancels silently.
 */
export function useSwipeTriage(options: SwipeTriageOptions): SwipeTriageState {
  const threshold = options.threshold ?? DEFAULT_SWIPE_THRESHOLD
  const optionsRef = useRef(options)
  const thresholdRef = useRef(threshold)
  const gestureRef = useRef<Gesture | null>(null)
  const offsetRef = useRef(0)
  const [activeIndex, setActiveIndex] = useState<number | null>(null)
  const [offsetX, setOffsetX] = useState(0)
  const [isSwiping, setIsSwiping] = useState(false)

  useEffect(() => {
    optionsRef.current = options
    thresholdRef.current = options.threshold ?? DEFAULT_SWIPE_THRESHOLD
  })

  const reset = useCallback(() => {
    gestureRef.current = null
    offsetRef.current = 0
    setActiveIndex(null)
    setOffsetX(0)
    setIsSwiping(false)
  }, [])

  const updateOffset = useCallback((nextOffset: number) => {
    offsetRef.current = nextOffset
    setOffsetX(nextOffset)
  }, [])

  const getRowHandlers = useCallback(
    (index: number): SwipeRowHandlers => ({
      onPointerDown: (event) => {
        if (event.pointerType === 'mouse') {
          return
        }
        if (typeof event.button === 'number' && event.button > 0) {
          return
        }
        gestureRef.current = {
          index,
          startX: event.clientX,
          startY: event.clientY,
          buzzed: false,
        }
        offsetRef.current = 0
        setActiveIndex(index)
        setOffsetX(0)
        setIsSwiping(true)
      },
      onPointerMove: (event) => {
        const gesture = gestureRef.current
        if (gesture === null) {
          return
        }
        const dx = event.clientX - gesture.startX
        const dy = event.clientY - gesture.startY
        if (Math.abs(dy) > Math.abs(dx) && Math.abs(dy) > VERTICAL_CANCEL_DISTANCE) {
          reset()
          return
        }
        const rightEnabled = optionsRef.current.rightEnabled ?? true
        const leftEnabled = optionsRef.current.leftEnabled ?? true
        const clamped =
          (dx > 0 && !rightEnabled) || (dx < 0 && !leftEnabled)
            ? 0
            : Math.max(-MAX_OFFSET_X, Math.min(MAX_OFFSET_X, dx))
        if (
          !gesture.buzzed &&
          Math.abs(clamped) >= thresholdRef.current &&
          typeof navigator !== 'undefined' &&
          typeof navigator.vibrate === 'function'
        ) {
          gesture.buzzed = true
          navigator.vibrate(10)
        }
        updateOffset(clamped)
      },
      onPointerUp: () => {
        const gesture = gestureRef.current
        if (gesture === null) {
          return
        }
        if (offsetRef.current >= thresholdRef.current) {
          optionsRef.current.onSwipeRight(gesture.index)
        } else if (offsetRef.current <= -thresholdRef.current) {
          optionsRef.current.onSwipeLeft(gesture.index)
        }
        reset()
      },
      onPointerCancel: () => {
        reset()
      },
    }),
    [reset, updateOffset],
  )

  return { activeIndex, offsetX, isSwiping, threshold, getRowHandlers }
}
