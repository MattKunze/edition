import { useEffect, useLayoutEffect, useState } from 'react'
import type { ThemePreference } from './uxSettings'

export type ResolvedTheme = 'light' | 'dark'

export const LIGHT_THEME_COLOR = '#fcfdfd'
export const DARK_THEME_COLOR = '#111419'
export const SYSTEM_DARK_QUERY = '(prefers-color-scheme: dark)'

const useIsomorphicLayoutEffect =
  typeof window !== 'undefined' ? useLayoutEffect : useEffect

export function resolveTheme(
  preference: ThemePreference,
  systemPrefersDark: boolean,
): ResolvedTheme {
  if (preference === 'light') return 'light'
  if (preference === 'dark') return 'dark'
  return systemPrefersDark ? 'dark' : 'light'
}

export function getSystemPrefersDark(): boolean {
  try {
    return (
      typeof window !== 'undefined' &&
      typeof window.matchMedia === 'function' &&
      window.matchMedia(SYSTEM_DARK_QUERY).matches === true
    )
  } catch {
    return false
  }
}

function updateThemeColorMeta(doc: Document, resolved: ResolvedTheme): void {
  const content = resolved === 'dark' ? DARK_THEME_COLOR : LIGHT_THEME_COLOR
  const metas = Array.from(
    doc.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]:not([media])'),
  )
  if (metas.length === 0) {
    const meta = doc.createElement('meta')
    meta.setAttribute('name', 'theme-color')
    doc.head.appendChild(meta)
    metas.push(meta)
  }
  for (const meta of metas) meta.setAttribute('content', content)
}

export function applyThemeToDocument(
  preference: ThemePreference,
  resolved: ResolvedTheme,
  doc: Document = document,
): void {
  const root = doc.documentElement
  root.dataset.theme = resolved
  root.dataset.themePreference = preference
  root.classList.toggle('dark', resolved === 'dark')
  root.style.colorScheme = resolved
  updateThemeColorMeta(doc, resolved)
}

export function useThemeSync(preference: ThemePreference): ResolvedTheme {
  const [systemDark, setSystemDark] = useState<boolean>(getSystemPrefersDark)
  const resolved = resolveTheme(preference, systemDark)

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
    const query = window.matchMedia(SYSTEM_DARK_QUERY)
    const handleChange = (event: MediaQueryListEvent): void => setSystemDark(event.matches)

    if (typeof query.addEventListener === 'function') {
      query.addEventListener('change', handleChange)
      return () => query.removeEventListener('change', handleChange)
    }

    if (typeof query.addListener === 'function') {
      query.addListener(handleChange)
      return () => {
        if (typeof query.removeListener === 'function') query.removeListener(handleChange)
      }
    }
  }, [])

  useIsomorphicLayoutEffect(() => {
    applyThemeToDocument(preference, resolved)
  }, [preference, resolved])

  return resolved
}
