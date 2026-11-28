import { useCallback, useEffect, useRef, useState } from 'react'
import type * as React from 'react'

export interface SwipeTriageOptions {
  onSwipeRight: (index: number) => void
  onSwipeLeft: (index: number) => void
  threshold?: number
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
  getRowHandlers: (index: number) => SwipeRowHandlers
}

const MAX_OFFSET_X = 120
const VERTICAL_CANCEL_DISTANCE = 10
const DEFAULT_THRESHOLD = 72

interface Gesture {
  index: number
  startX: number
  startY: number
}

/**
 * Pointer-driven swipe triage for a vertical stream. Only one row is tracked at
 * a time; a mostly-vertical drag is treated as scrolling and cancels silently.
 */
export function useSwipeTriage(options: SwipeTriageOptions): SwipeTriageState {
  const optionsRef = useRef(options)
  const thresholdRef = useRef(options.threshold ?? DEFAULT_THRESHOLD)
  const gestureRef = useRef<Gesture | null>(null)
  const offsetRef = useRef(0)
  const [activeIndex, setActiveIndex] = useState<number | null>(null)
  const [offsetX, setOffsetX] = useState(0)
  const [isSwiping, setIsSwiping] = useState(false)

  useEffect(() => {
    optionsRef.current = options
    thresholdRef.current = options.threshold ?? DEFAULT_THRESHOLD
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
        gestureRef.current = { index, startX: event.clientX, startY: event.clientY }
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
        updateOffset(Math.max(-MAX_OFFSET_X, Math.min(MAX_OFFSET_X, dx)))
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

  return { activeIndex, offsetX, isSwiping, getRowHandlers }
}
