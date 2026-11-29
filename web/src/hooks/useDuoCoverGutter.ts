import { useEffect, useState } from 'react'

export type DuoGutterSide = 'right' | 'left' | null

export const DUO_GUTTER_MIN_INSET_PX = 44
export const DUO_GUTTER_MAX_OPPOSITE_PX = 24
export const DUO_GUTTER_MAX_VIEWPORT_WIDTH = 768

const PROBE_ATTRIBUTE = 'data-duo-gutter-probe'

export function detectDuoGutterSide(metrics: {
  width: number
  height: number
  safeRight: number
  safeLeft: number
}): DuoGutterSide {
  const { width, height, safeRight, safeLeft } = metrics
  if (width <= 0 || width >= DUO_GUTTER_MAX_VIEWPORT_WIDTH || height <= width) {
    return null
  }
  if (
    safeRight >= DUO_GUTTER_MIN_INSET_PX &&
    safeLeft < DUO_GUTTER_MAX_OPPOSITE_PX
  ) {
    return 'right'
  }
  if (
    safeLeft >= DUO_GUTTER_MIN_INSET_PX &&
    safeRight < DUO_GUTTER_MAX_OPPOSITE_PX
  ) {
    return 'left'
  }
  return null
}

export function useDuoCoverGutter(): DuoGutterSide {
  const [side, setSide] = useState<DuoGutterSide>(null)

  useEffect(() => {
    if (typeof document === 'undefined' || typeof window === 'undefined') return

    const probe = document.createElement('div')
    probe.setAttribute(PROBE_ATTRIBUTE, '')
    probe.setAttribute('aria-hidden', 'true')
    Object.assign(probe.style, {
      position: 'fixed',
      top: '0px',
      left: '0px',
      width: 'var(--safe-right, 0px)',
      height: 'var(--safe-left, 0px)',
      visibility: 'hidden',
      pointerEvents: 'none',
      zIndex: '-1',
      contain: 'strict',
    })
    document.body.appendChild(probe)

    let frame: number | null = null
    const measure = (): void => {
      const computed = window.getComputedStyle(probe)
      setSide(
        detectDuoGutterSide({
          width: window.innerWidth,
          height: window.innerHeight,
          safeRight: Number.parseFloat(computed.width) || 0,
          safeLeft: Number.parseFloat(computed.height) || 0,
        }),
      )
    }
    const queueMeasure = (): void => {
      if (frame !== null) return
      if (typeof window.requestAnimationFrame !== 'function') {
        measure()
        return
      }
      frame = window.requestAnimationFrame(() => {
        frame = null
        measure()
      })
    }
    const viewport = window.visualViewport

    measure()
    queueMeasure()
    window.addEventListener('resize', queueMeasure)
    window.addEventListener('orientationchange', queueMeasure)
    viewport?.addEventListener('resize', queueMeasure)
    const observer =
      typeof ResizeObserver === 'function'
        ? new ResizeObserver(() => queueMeasure())
        : null
    observer?.observe(probe)

    return () => {
      if (frame !== null && typeof window.cancelAnimationFrame === 'function') {
        window.cancelAnimationFrame(frame)
        frame = null
      }
      observer?.disconnect()
      window.removeEventListener('resize', queueMeasure)
      window.removeEventListener('orientationchange', queueMeasure)
      viewport?.removeEventListener('resize', queueMeasure)
      probe.remove()
    }
  }, [])

  return side
}
