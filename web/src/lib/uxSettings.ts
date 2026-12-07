import { useCallback, useEffect, useState } from 'react'

export type SwipeAction = 'read' | 'save' | 'mute' | 'off'
export type DuoGutterPreference = 'auto' | 'right' | 'left' | 'bottom'
export type TextSizePreference = 'standard' | 'large'
export type CardViewPreference = 'auto' | 'compact' | 'full'
export type CollapseSourcesPreference = 'mobile' | 'always' | 'never'
export type CollapseVoicesPreference = 'mobile' | 'always' | 'never'
export type ThemePreference = 'system' | 'light' | 'dark'

export interface UxSettings {
  autoMarkReadOnScroll: boolean
  cardView: CardViewPreference
  collapseSources: CollapseSourcesPreference
  collapseVoices: CollapseVoicesPreference
  swipeRightAction: SwipeAction
  swipeLeftAction: SwipeAction
  duoGutterMode: DuoGutterPreference
  textSize: TextSizePreference
  theme: ThemePreference
}

export const STORAGE_KEY = 'edition.uxSettings.v1'

export const DEFAULT_UX_SETTINGS: UxSettings = {
  autoMarkReadOnScroll: true,
  cardView: 'auto',
  collapseSources: 'mobile',
  collapseVoices: 'mobile',
  swipeRightAction: 'read',
  swipeLeftAction: 'save',
  duoGutterMode: 'auto',
  textSize: 'standard',
  theme: 'system',
}

const SWIPE_ACTIONS: readonly SwipeAction[] = ['read', 'save', 'mute', 'off']
const DUO_GUTTER_MODES: readonly DuoGutterPreference[] = ['auto', 'right', 'left', 'bottom']
const TEXT_SIZES: readonly TextSizePreference[] = ['standard', 'large']
const CARD_VIEWS: readonly CardViewPreference[] = ['auto', 'compact', 'full']
const COLLAPSE_SOURCES: readonly CollapseSourcesPreference[] = ['mobile', 'always', 'never']
const COLLAPSE_VOICES: readonly CollapseVoicesPreference[] = ['mobile', 'always', 'never']
const THEMES: readonly ThemePreference[] = ['system', 'light', 'dark']

export function isCompactCardView(cardView: CardViewPreference, isMobileViewport: boolean): boolean {
  return cardView === 'compact' || (cardView === 'auto' && isMobileViewport)
}

export function areSourcesCollapsedByDefault(
  collapseSources: CollapseSourcesPreference,
  isMobileViewport: boolean,
): boolean {
  return collapseSources === 'always' || (collapseSources === 'mobile' && isMobileViewport)
}

export function areVoicesCollapsedByDefault(collapseVoices: CollapseVoicesPreference, isMobileViewport: boolean): boolean {
  return collapseVoices === 'always' || (collapseVoices === 'mobile' && isMobileViewport)
}

function pick<T extends string>(value: unknown, allowed: readonly T[], fallback: T): T {
  return typeof value === 'string' && (allowed as readonly string[]).includes(value)
    ? (value as T)
    : fallback
}

function pickBoolean(value: unknown, fallback: boolean): boolean {
  return typeof value === 'boolean' ? value : fallback
}

/** Validate a parsed value field by field, falling back to defaults. */
function coerceUxSettings(value: unknown): UxSettings {
  const raw =
    value !== null && typeof value === 'object' ? (value as Record<string, unknown>) : {}
  const d = DEFAULT_UX_SETTINGS
  return {
    autoMarkReadOnScroll: pickBoolean(raw.autoMarkReadOnScroll, d.autoMarkReadOnScroll),
    cardView: pick(raw.cardView, CARD_VIEWS, d.cardView),
    collapseSources: pick(raw.collapseSources, COLLAPSE_SOURCES, d.collapseSources),
    collapseVoices: pick(raw.collapseVoices, COLLAPSE_VOICES, d.collapseVoices),
    swipeRightAction: pick(raw.swipeRightAction, SWIPE_ACTIONS, d.swipeRightAction),
    swipeLeftAction: pick(raw.swipeLeftAction, SWIPE_ACTIONS, d.swipeLeftAction),
    duoGutterMode: pick(raw.duoGutterMode, DUO_GUTTER_MODES, d.duoGutterMode),
    textSize: pick(raw.textSize, TEXT_SIZES, d.textSize),
    theme: pick(raw.theme, THEMES, d.theme),
  }
}

function getLocalStorage(): Storage | null {
  try {
    return typeof window === 'undefined' ? null : window.localStorage
  } catch {
    return null
  }
}

export function loadUxSettings(): UxSettings {
  try {
    const raw = getLocalStorage()?.getItem(STORAGE_KEY)
    return raw ? coerceUxSettings(JSON.parse(raw)) : { ...DEFAULT_UX_SETTINGS }
  } catch {
    return { ...DEFAULT_UX_SETTINGS }
  }
}

export function saveUxSettings(settings: UxSettings): void {
  try {
    getLocalStorage()?.setItem(STORAGE_KEY, JSON.stringify(settings))
  } catch {
    // Settings still apply in this tab when storage is full or blocked.
  }
}

export function useUxSettings(): {
  settings: UxSettings
  updateSettings: (patch: Partial<UxSettings>) => void
  resetSettings: () => void
} {
  const [settings, setSettings] = useState<UxSettings>(loadUxSettings)

  useEffect(() => {
    const handleStorage = (event: StorageEvent): void => {
      if (event.key !== null && event.key !== STORAGE_KEY) return
      setSettings(loadUxSettings())
    }
    window.addEventListener('storage', handleStorage)
    return () => window.removeEventListener('storage', handleStorage)
  }, [])

  const updateSettings = useCallback((patch: Partial<UxSettings>) => {
    setSettings((current) => {
      const next = coerceUxSettings({ ...current, ...patch })
      saveUxSettings(next)
      return next
    })
  }, [])

  const resetSettings = useCallback(() => {
    const defaults = { ...DEFAULT_UX_SETTINGS }
    saveUxSettings(defaults)
    setSettings(defaults)
  }, [])

  return { settings, updateSettings, resetSettings }
}
