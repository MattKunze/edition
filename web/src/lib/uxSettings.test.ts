import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  DEFAULT_UX_SETTINGS,
  STORAGE_KEY,
  loadUxSettings,
  saveUxSettings,
  useUxSettings,
  type UxSettings,
} from './uxSettings'

const CUSTOM: UxSettings = {
  autoMarkReadOnScroll: false,
  collapseSourcesOnMobile: false,
  swipeRightAction: 'mute',
  swipeLeftAction: 'off',
  duoGutterMode: 'bottom',
  textSize: 'large',
}

describe('uxSettings storage', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('returns defaults when nothing is stored', () => {
    expect(loadUxSettings()).toEqual(DEFAULT_UX_SETTINGS)
  })

  it('round-trips every field through localStorage', () => {
    saveUxSettings(CUSTOM)

    expect(JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? 'null')).toEqual(
      CUSTOM,
    )
    expect(loadUxSettings()).toEqual(CUSTOM)
  })

  it('falls back to defaults for corrupt JSON', () => {
    window.localStorage.setItem(STORAGE_KEY, '{"oops"')
    expect(loadUxSettings()).toEqual(DEFAULT_UX_SETTINGS)

    window.localStorage.setItem(STORAGE_KEY, '"not an object"')
    expect(loadUxSettings()).toEqual(DEFAULT_UX_SETTINGS)

    window.localStorage.setItem(STORAGE_KEY, 'null')
    expect(loadUxSettings()).toEqual(DEFAULT_UX_SETTINGS)
  })

  it('validates each field independently and keeps the good ones', () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        autoMarkReadOnScroll: 'yes',
        collapseSourcesOnMobile: false,
        swipeRightAction: 'mute',
        swipeLeftAction: 'delete',
        duoGutterMode: 'diagonal',
        textSize: 'large',
        extra: 1,
      }),
    )

    expect(loadUxSettings()).toEqual({
      ...DEFAULT_UX_SETTINGS,
      collapseSourcesOnMobile: false,
      swipeRightAction: 'mute',
      textSize: 'large',
    })
  })

  it('survives a throwing localStorage when reading and writing', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new DOMException('blocked', 'SecurityError')
    })
    expect(loadUxSettings()).toEqual(DEFAULT_UX_SETTINGS)

    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('full', 'QuotaExceededError')
    })
    expect(() => saveUxSettings(CUSTOM)).not.toThrow()
  })
})

describe('useUxSettings', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('loads stored settings and persists partial updates', () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(CUSTOM))
    const { result } = renderHook(() => useUxSettings())

    expect(result.current.settings).toEqual(CUSTOM)

    act(() => result.current.updateSettings({ textSize: 'standard' }))

    expect(result.current.settings).toEqual({ ...CUSTOM, textSize: 'standard' })
    expect(loadUxSettings()).toEqual({ ...CUSTOM, textSize: 'standard' })
  })

  it('resets state and storage to defaults', () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(CUSTOM))
    const { result } = renderHook(() => useUxSettings())

    act(() => result.current.resetSettings())

    expect(result.current.settings).toEqual(DEFAULT_UX_SETTINGS)
    expect(loadUxSettings()).toEqual(DEFAULT_UX_SETTINGS)
  })

  it('picks up settings written by another tab and ignores unrelated keys', () => {
    const { result } = renderHook(() => useUxSettings())

    act(() => {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(CUSTOM))
      window.dispatchEvent(new StorageEvent('storage', { key: STORAGE_KEY }))
    })
    expect(result.current.settings).toEqual(CUSTOM)

    act(() => {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(DEFAULT_UX_SETTINGS))
      window.dispatchEvent(new StorageEvent('storage', { key: 'edition.other' }))
    })
    expect(result.current.settings).toEqual(CUSTOM)

    act(() => {
      window.dispatchEvent(new StorageEvent('storage', { key: null }))
    })
    expect(result.current.settings).toEqual(DEFAULT_UX_SETTINGS)
  })
})
