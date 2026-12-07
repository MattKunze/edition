import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  DEFAULT_UX_SETTINGS,
  STORAGE_KEY,
  areSourcesCollapsedByDefault,
  areVoicesCollapsedByDefault,
  isCompactCardView,
  loadUxSettings,
  saveUxSettings,
  useUxSettings,
  type CardViewPreference,
  type CollapseSourcesPreference,
  type CollapseVoicesPreference,
  type UxSettings,
} from './uxSettings'

const CUSTOM: UxSettings = {
  autoMarkReadOnScroll: false,
  cardView: 'full',
  collapseSources: 'never',
  collapseVoices: 'never',
  swipeRightAction: 'mute',
  swipeLeftAction: 'off',
  duoGutterMode: 'bottom',
  textSize: 'large',
  theme: 'dark',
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
        cardView: 'huge',
        collapseSources: 'sometimes',
        collapseVoices: 'sometimes',
        swipeRightAction: 'mute',
        swipeLeftAction: 'delete',
        duoGutterMode: 'diagonal',
        textSize: 'large',
        extra: 1,
      }),
    )

    expect(loadUxSettings()).toEqual({
      ...DEFAULT_UX_SETTINGS,
      swipeRightAction: 'mute',
      textSize: 'large',
    })
  })

  it('keeps valid card view and collapse source preferences', () => {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({ cardView: 'compact', collapseSources: 'always' }),
    )

    expect(loadUxSettings()).toEqual({
      ...DEFAULT_UX_SETTINGS,
      cardView: 'compact',
      collapseSources: 'always',
    })
  })

  it('defaults collapseVoices to mobile and supports round-trip and legacy coercion', () => {
    expect(DEFAULT_UX_SETTINGS.collapseVoices).toBe('mobile')
    expect(loadUxSettings().collapseVoices).toBe('mobile')

    const legacy: Partial<UxSettings> = { ...DEFAULT_UX_SETTINGS }
    delete legacy.collapseVoices
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(legacy))
    expect(loadUxSettings()).toEqual(DEFAULT_UX_SETTINGS)

    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({ collapseVoices: 'invalid' }),
    )
    expect(loadUxSettings().collapseVoices).toBe('mobile')

    for (const value of ['mobile', 'always', 'never'] as const) {
      saveUxSettings({ ...DEFAULT_UX_SETTINGS, collapseVoices: value })
      expect(loadUxSettings().collapseVoices).toBe(value)
    }
  })

  it('defaults the theme preference to system', () => {
    expect(DEFAULT_UX_SETTINGS.theme).toBe('system')
    expect(loadUxSettings().theme).toBe('system')
  })

  it.each(['system', 'light', 'dark'] as const)(
    'loads the stored %s theme preference',
    (theme) => {
      window.localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({ ...DEFAULT_UX_SETTINGS, theme }),
      )

      expect(loadUxSettings().theme).toBe(theme)
    },
  )

  it.each(['system', 'light', 'dark'] as const)(
    'saves and reloads the %s theme preference',
    (theme) => {
      saveUxSettings({ ...DEFAULT_UX_SETTINGS, theme })

      expect(loadUxSettings().theme).toBe(theme)
    },
  )

  it('coerces an invalid stored theme preference to system', () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ theme: 'sepia' }))

    expect(loadUxSettings().theme).toBe('system')
  })

  it('defaults the theme to system for stored settings written before theme existed', () => {
    const legacy: Partial<UxSettings> = { ...DEFAULT_UX_SETTINGS }
    delete legacy.theme
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(legacy))

    expect(loadUxSettings()).toEqual(DEFAULT_UX_SETTINGS)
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

describe('viewport preference helpers', () => {
  const CARD_VIEW_CASES: ReadonlyArray<[CardViewPreference, boolean, boolean]> = [
    ['auto', true, true],
    ['auto', false, false],
    ['compact', true, true],
    ['compact', false, true],
    ['full', true, false],
    ['full', false, false],
  ]

  const COLLAPSE_SOURCES_CASES: ReadonlyArray<
    [CollapseSourcesPreference, boolean, boolean]
  > = [
    ['mobile', true, true],
    ['mobile', false, false],
    ['always', true, true],
    ['always', false, true],
    ['never', true, false],
    ['never', false, false],
  ]

  const COLLAPSE_VOICES_CASES: ReadonlyArray<
    [CollapseVoicesPreference, boolean, boolean]
  > = [
    ['mobile', true, true],
    ['mobile', false, false],
    ['always', true, true],
    ['always', false, true],
    ['never', true, false],
    ['never', false, false],
  ]

  it.each(CARD_VIEW_CASES)(
    'isCompactCardView(%s, mobile=%s) is %s',
    (cardView, mobile, expected) => {
      expect(isCompactCardView(cardView, mobile)).toBe(expected)
    },
  )

  it.each(COLLAPSE_SOURCES_CASES)(
    'areSourcesCollapsedByDefault(%s, mobile=%s) is %s',
    (collapseSources, mobile, expected) => {
      expect(areSourcesCollapsedByDefault(collapseSources, mobile)).toBe(expected)
    },
  )

  it.each(COLLAPSE_VOICES_CASES)(
    'areVoicesCollapsedByDefault(%s, mobile=%s) is %s',
    (collapseVoices, mobile, expected) => {
      expect(areVoicesCollapsedByDefault(collapseVoices, mobile)).toBe(expected)
    },
  )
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

  it('updates the theme preference and restores system on reset', () => {
    const { result } = renderHook(() => useUxSettings())

    act(() => result.current.updateSettings({ theme: 'dark' }))
    expect(result.current.settings.theme).toBe('dark')
    expect(loadUxSettings().theme).toBe('dark')

    act(() => result.current.updateSettings({ theme: 'light' }))
    expect(result.current.settings.theme).toBe('light')
    expect(loadUxSettings().theme).toBe('light')

    act(() => result.current.resetSettings())
    expect(result.current.settings.theme).toBe('system')
    expect(loadUxSettings().theme).toBe('system')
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
