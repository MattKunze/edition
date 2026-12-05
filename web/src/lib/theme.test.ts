import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import indexHtml from '../../index.html?raw'
import { STORAGE_KEY, type ThemePreference } from './uxSettings'
import {
  DARK_THEME_COLOR,
  LIGHT_THEME_COLOR,
  SYSTEM_DARK_QUERY,
  applyThemeToDocument,
  getSystemPrefersDark,
  resolveTheme,
  useThemeSync,
  type ResolvedTheme,
} from './theme'

type ChangeListener = (event: MediaQueryListEvent) => void

function resetDocument(withThemeColorMeta = true): void {
  document.head.innerHTML = withThemeColorMeta
    ? `<meta name="theme-color" content="${LIGHT_THEME_COLOR}" />`
    : ''
  document.body.innerHTML = ''
  delete document.documentElement.dataset.theme
  delete document.documentElement.dataset.themePreference
  document.documentElement.classList.remove('dark')
  document.documentElement.removeAttribute('style')
}

function createMediaQuery(
  initialMatches: boolean,
  mode: 'modern' | 'legacy' = 'modern',
): {
  query: MediaQueryList
  matchMedia: (query: string) => MediaQueryList
  fire: (matches: boolean) => void
  listenerCount: () => number
} {
  const listeners = new Set<ChangeListener>()
  const state = { matches: initialMatches }
  const query: Record<string, unknown> = {
    get matches() {
      return state.matches
    },
    media: SYSTEM_DARK_QUERY,
    onchange: null,
    dispatchEvent: () => true,
  }

  if (mode === 'modern') {
    query.addEventListener = (type: string, listener: ChangeListener): void => {
      if (type === 'change') listeners.add(listener)
    }
    query.removeEventListener = (type: string, listener: ChangeListener): void => {
      if (type === 'change') listeners.delete(listener)
    }
  } else {
    query.addListener = (listener: ChangeListener): void => {
      listeners.add(listener)
    }
    query.removeListener = (listener: ChangeListener): void => {
      listeners.delete(listener)
    }
  }

  return {
    query: query as unknown as MediaQueryList,
    matchMedia: (queryString: string): MediaQueryList => {
      if (queryString !== SYSTEM_DARK_QUERY) {
        throw new Error(`unexpected media query: ${queryString}`)
      }
      return query as unknown as MediaQueryList
    },
    fire: (matches: boolean): void => {
      state.matches = matches
      for (const listener of listeners) listener({ matches } as MediaQueryListEvent)
    },
    listenerCount: (): number => listeners.size,
  }
}

function stubMatchMedia(fake: ReturnType<typeof createMediaQuery>): void {
  vi.stubGlobal('matchMedia', fake.matchMedia)
}

function expectThemeApplied(preference: ThemePreference, resolved: ResolvedTheme): void {
  const root = document.documentElement
  expect(root.dataset.theme).toBe(resolved)
  expect(root.dataset.themePreference).toBe(preference)
  expect(root.classList.contains('dark')).toBe(resolved === 'dark')
  expect(root.style.colorScheme).toBe(resolved)
  expect(
    document.querySelector('meta[name="theme-color"]')?.getAttribute('content'),
  ).toBe(resolved === 'dark' ? DARK_THEME_COLOR : LIGHT_THEME_COLOR)
}

function getPrePaintScript(): string {
  const match = indexHtml.match(/<script>([\s\S]*?)<\/script>/)
  if (!match) throw new Error('index.html is missing the inline pre-paint script')
  return match[1]
}

function runPrePaintScript(): void {
  new Function(getPrePaintScript())()
}

describe('resolveTheme', () => {
  const CASES: ReadonlyArray<[ThemePreference, boolean, ResolvedTheme]> = [
    ['light', true, 'light'],
    ['light', false, 'light'],
    ['dark', true, 'dark'],
    ['dark', false, 'dark'],
    ['system', true, 'dark'],
    ['system', false, 'light'],
  ]

  it.each(CASES)(
    'resolves (%s, systemDark=%s) to %s',
    (preference, systemPrefersDark, expected) => {
      expect(resolveTheme(preference, systemPrefersDark)).toBe(expected)
    },
  )
})

describe('getSystemPrefersDark', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('returns false when matchMedia is unavailable', () => {
    vi.stubGlobal('matchMedia', undefined)
    expect(getSystemPrefersDark()).toBe(false)
  })

  it('returns the media query result', () => {
    stubMatchMedia(createMediaQuery(true))
    expect(getSystemPrefersDark()).toBe(true)

    stubMatchMedia(createMediaQuery(false))
    expect(getSystemPrefersDark()).toBe(false)
  })
})

describe('applyThemeToDocument', () => {
  beforeEach(() => resetDocument())
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('applies dark theme state to the root element and theme-color meta', () => {
    applyThemeToDocument('dark', 'dark')

    expectThemeApplied('dark', 'dark')
  })

  it('applies light theme state to the root element and theme-color meta', () => {
    applyThemeToDocument('system', 'light')

    expectThemeApplied('system', 'light')
  })

  it('creates a canonical theme-color meta when one is absent', () => {
    resetDocument(false)

    applyThemeToDocument('dark', 'dark')

    const metas = document.querySelectorAll('meta[name="theme-color"]')
    expect(metas).toHaveLength(1)
    expect(metas[0].getAttribute('content')).toBe(DARK_THEME_COLOR)
  })

  it('leaves media-scoped theme-color metas alone', () => {
    document.head.innerHTML =
      `<meta name="theme-color" content="${LIGHT_THEME_COLOR}" />` +
      '<meta name="theme-color" media="(prefers-color-scheme: light)" content="#ffffff" />'

    applyThemeToDocument('dark', 'dark')

    expect(
      document.querySelector('meta[name="theme-color"]:not([media])')?.getAttribute('content'),
    ).toBe(DARK_THEME_COLOR)
    expect(
      document
        .querySelector('meta[name="theme-color"][media]')
        ?.getAttribute('content'),
    ).toBe('#ffffff')
  })

  it('does not change apple-mobile-web-app-status-bar-style', () => {
    document.head.insertAdjacentHTML(
      'beforeend',
      '<meta name="apple-mobile-web-app-status-bar-style" content="default" />',
    )

    applyThemeToDocument('dark', 'dark')

    expect(
      document
        .querySelector('meta[name="apple-mobile-web-app-status-bar-style"]')
        ?.getAttribute('content'),
    ).toBe('default')
  })
})

describe('useThemeSync', () => {
  beforeEach(() => resetDocument())
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('applies the system appearance on mount', () => {
    stubMatchMedia(createMediaQuery(true))

    const { result } = renderHook(() => useThemeSync('system'))

    expect(result.current).toBe('dark')
    expectThemeApplied('system', 'dark')
  })

  it('switches between system, light, and dark preferences', () => {
    stubMatchMedia(createMediaQuery(false))
    const { result, rerender } = renderHook(
      ({ preference }: { preference: ThemePreference }) => useThemeSync(preference),
      { initialProps: { preference: 'system' as ThemePreference } },
    )

    expect(result.current).toBe('light')
    expectThemeApplied('system', 'light')

    rerender({ preference: 'dark' })
    expect(result.current).toBe('dark')
    expectThemeApplied('dark', 'dark')

    rerender({ preference: 'light' })
    expect(result.current).toBe('light')
    expectThemeApplied('light', 'light')

    rerender({ preference: 'system' })
    expect(result.current).toBe('light')
    expectThemeApplied('system', 'light')
  })

  it('follows live system appearance changes in both directions', () => {
    const media = createMediaQuery(false)
    stubMatchMedia(media)
    const { result } = renderHook(() => useThemeSync('system'))
    expect(result.current).toBe('light')

    act(() => media.fire(true))
    expect(result.current).toBe('dark')
    expectThemeApplied('system', 'dark')

    act(() => media.fire(false))
    expect(result.current).toBe('light')
    expectThemeApplied('system', 'light')
  })

  it('ignores system appearance changes when the preference is light', () => {
    const media = createMediaQuery(false)
    stubMatchMedia(media)
    const { result } = renderHook(() => useThemeSync('light'))

    act(() => media.fire(true))

    expect(result.current).toBe('light')
    expectThemeApplied('light', 'light')
  })

  it('ignores system appearance changes when the preference is dark', () => {
    const media = createMediaQuery(true)
    stubMatchMedia(media)
    const { result } = renderHook(() => useThemeSync('dark'))

    act(() => media.fire(false))

    expect(result.current).toBe('dark')
    expectThemeApplied('dark', 'dark')
  })

  it('unsubscribes its matchMedia listener on unmount', () => {
    const media = createMediaQuery(false)
    stubMatchMedia(media)
    const { unmount } = renderHook(() => useThemeSync('system'))
    expect(media.listenerCount()).toBe(1)

    unmount()

    expect(media.listenerCount()).toBe(0)
  })

  it('falls back to legacy addListener and removeListener', () => {
    const media = createMediaQuery(false, 'legacy')
    stubMatchMedia(media)
    const { result, unmount } = renderHook(() => useThemeSync('system'))

    expect(result.current).toBe('light')
    expect(media.listenerCount()).toBe(1)

    act(() => media.fire(true))
    expect(result.current).toBe('dark')

    unmount()
    expect(media.listenerCount()).toBe(0)
  })

  it('applies light when matchMedia is unavailable', () => {
    vi.stubGlobal('matchMedia', undefined)

    const { result } = renderHook(() => useThemeSync('system'))

    expect(result.current).toBe('light')
    expectThemeApplied('system', 'light')
  })
})

describe('index.html pre-paint script', () => {
  beforeEach(() => {
    resetDocument()
    window.localStorage.clear()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
    window.localStorage.clear()
  })

  it('applies dark before paint when the device prefers dark and no preference is stored', () => {
    stubMatchMedia(createMediaQuery(true))

    expect(() => runPrePaintScript()).not.toThrow()

    expectThemeApplied('system', 'dark')
  })

  it('honors an explicit dark preference even when the device prefers light', () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ theme: 'dark' }))
    stubMatchMedia(createMediaQuery(false))

    expect(() => runPrePaintScript()).not.toThrow()

    expectThemeApplied('dark', 'dark')
  })

  it('honors an explicit light preference even when the device prefers dark', () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ theme: 'light' }))
    stubMatchMedia(createMediaQuery(true))

    expect(() => runPrePaintScript()).not.toThrow()

    expectThemeApplied('light', 'light')
  })

  it('falls back to the system appearance for corrupt stored JSON', () => {
    window.localStorage.setItem(STORAGE_KEY, '{"theme":')
    stubMatchMedia(createMediaQuery(true))

    expect(() => runPrePaintScript()).not.toThrow()

    expectThemeApplied('system', 'dark')
  })

  it('applies the system appearance when localStorage is blocked', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new DOMException('blocked', 'SecurityError')
    })
    stubMatchMedia(createMediaQuery(false))

    expect(() => runPrePaintScript()).not.toThrow()

    expectThemeApplied('system', 'light')
  })

  it('applies light without throwing when matchMedia is unavailable', () => {
    vi.stubGlobal('matchMedia', undefined)

    expect(() => runPrePaintScript()).not.toThrow()

    expectThemeApplied('system', 'light')
  })

  it('falls back to the system appearance for an unknown stored theme value', () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ theme: 'neon' }))
    stubMatchMedia(createMediaQuery(true))

    expect(() => runPrePaintScript()).not.toThrow()

    expectThemeApplied('system', 'dark')
  })

  it('leaves media-scoped theme-color metas untouched and creates or updates the canonical non-media meta', () => {
    document.head.innerHTML =
      '<meta name="theme-color" media="(prefers-color-scheme: light)" content="#ffffff" />'
    stubMatchMedia(createMediaQuery(true))

    expect(() => runPrePaintScript()).not.toThrow()

    const created = document.querySelectorAll<HTMLMetaElement>(
      'meta[name="theme-color"]:not([media])',
    )
    expect(created).toHaveLength(1)
    expect(created[0].getAttribute('content')).toBe(DARK_THEME_COLOR)
    expect(
      document
        .querySelector('meta[name="theme-color"][media]')
        ?.getAttribute('content'),
    ).toBe('#ffffff')

    stubMatchMedia(createMediaQuery(false))

    expect(() => runPrePaintScript()).not.toThrow()

    const updated = document.querySelectorAll<HTMLMetaElement>(
      'meta[name="theme-color"]:not([media])',
    )
    expect(updated).toHaveLength(1)
    expect(updated[0].getAttribute('content')).toBe(LIGHT_THEME_COLOR)
    expect(
      document
        .querySelector('meta[name="theme-color"][media]')
        ?.getAttribute('content'),
    ).toBe('#ffffff')
  })
})
