import { useEffect, useRef, useState, type JSX } from 'react'
import type { PromptSetting } from '../api/types'
import type {
  CardViewPreference, CollapseSourcesPreference, DuoGutterPreference,
  SwipeAction, TextSizePreference, UxSettings,
} from '../lib/uxSettings'

export interface SettingsModalProps {
  open: boolean
  settings: UxSettings
  onChange: (patch: Partial<UxSettings>) => void
  onReset: () => void
  onClose: () => void
  isOffline?: boolean
  onLoadPrompts?: () => Promise<PromptSetting[]>
  onSavePrompt?: (key: string, prompt: string) => Promise<PromptSetting>
  onResetPrompt?: (key: string) => Promise<PromptSetting>
}

interface PillOption<T extends string> {
  value: T
  label: string
}

const SWIPE_OPTIONS: ReadonlyArray<PillOption<SwipeAction>> = [
  { value: 'read', label: 'Mark read' }, { value: 'save', label: 'Save' },
  { value: 'mute', label: 'Less like this' }, { value: 'off', label: 'Off' },
]

const GUTTER_OPTIONS: ReadonlyArray<PillOption<DuoGutterPreference>> = [
  { value: 'auto', label: 'Auto (Duo gutter)' }, { value: 'right', label: 'Right gutter' },
  { value: 'left', label: 'Left gutter' }, { value: 'bottom', label: 'Bottom bar' },
]

const TEXT_SIZE_OPTIONS: ReadonlyArray<PillOption<TextSizePreference>> = [
  { value: 'standard', label: 'Standard' }, { value: 'large', label: 'Large' },
]

const CARD_VIEW_OPTIONS: ReadonlyArray<PillOption<CardViewPreference>> = [
  { value: 'auto', label: 'Auto (mobile)' }, { value: 'compact', label: 'Compact' },
  { value: 'full', label: 'Full' },
]

const COLLAPSE_SOURCES_OPTIONS: ReadonlyArray<PillOption<CollapseSourcesPreference>> = [
  { value: 'mobile', label: 'Mobile only' }, { value: 'always', label: 'Always' },
  { value: 'never', label: 'Never' },
]

const headingClass =
  'border-b border-border-subtle bg-surface/60 px-4 py-2 text-[11px] font-semibold uppercase tracking-[0.09em] text-muted sm:px-5'
const footerButtonClass =
  'inline-flex min-h-[44px] items-center rounded-lg px-3.5 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[36px]'
const pillClass =
  'inline-flex min-h-[44px] items-center justify-center rounded-full border px-3.5 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt sm:min-h-[34px]'
const promptButtonClass =
  'inline-flex min-h-[44px] items-center rounded-lg px-3.5 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-[34px]'
const promptPrimaryClass = `${promptButtonClass} bg-cobalt text-white hover:bg-cobalt-hover`
const promptSecondaryClass = `${promptButtonClass} border border-border bg-canvas text-prose hover:bg-surface-hover hover:text-ink`
const confirmButtonClass =
  'inline-flex min-h-[44px] items-center rounded-lg px-3.5 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt'
const tabPanelClass = 'min-w-0 flex-1 overflow-x-hidden overflow-y-auto'
const tabButtonClass = (active: boolean): string =>
  `flex min-h-[44px] flex-1 items-center justify-center rounded-[6px] px-3 text-[13px] transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[34px] ${
    active ? 'bg-canvas font-medium text-ink shadow-[0_1px_2px_rgba(17,19,24,0.08)]' : 'text-muted hover:text-ink'
  }`

type SettingsTab = 'ux' | 'prompts'

const TAB_UX_ID = 'settings-tab-ux'
const TAB_PROMPTS_ID = 'settings-tab-prompts'
const PANEL_UX_ID = 'settings-panel-ux'
const PANEL_PROMPTS_ID = 'settings-panel-prompts'

function errorText(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback
}

const FOCUSABLE_SELECTOR =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

function SwitchRow({
  id,
  label,
  description,
  checked,
  onToggle,
}: {
  id: string
  label: string
  description: string
  checked: boolean
  onToggle: (checked: boolean) => void
}): JSX.Element {
  return (
    <div className="flex items-center justify-between gap-4 px-4 py-3 sm:px-5">
      <div className="min-w-0">
        <p id={`${id}-label`} className="text-sm font-medium text-ink">{label}</p>
        <p className="mt-0.5 text-[13px] leading-[1.45] text-muted">{description}</p>
      </div>
      <button
        type="button" role="switch" aria-checked={checked} aria-labelledby={`${id}-label`}
        onClick={() => onToggle(!checked)}
        className="flex min-h-[44px] min-w-[44px] shrink-0 items-center justify-center rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt sm:min-h-[36px] sm:min-w-[36px]"
      >
        <span aria-hidden="true" className={`relative inline-flex h-6 w-10 items-center rounded-full transition-colors duration-150 ${checked ? 'bg-cobalt' : 'bg-border'}`}>
          <span className={`inline-block h-[18px] w-[18px] rounded-full bg-white shadow transition-transform duration-150 ${checked ? 'translate-x-[20px]' : 'translate-x-[3px]'}`} />
        </span>
      </button>
    </div>
  )
}

function PillGroup<T extends string>({
  label,
  description,
  value,
  options,
  onChange,
}: {
  label: string
  description?: string
  value: T
  options: ReadonlyArray<PillOption<T>>
  onChange: (value: T) => void
}): JSX.Element {
  return (
    <div className="px-4 py-3 sm:px-5">
      <p className="text-sm font-medium text-ink">{label}</p>
      {description ? <p className="mt-0.5 text-[13px] leading-[1.45] text-muted">{description}</p> : null}
      <div role="group" aria-label={label} className="mt-2 flex flex-wrap gap-1.5">
        {options.map((option) => (
          <button
            key={option.value} type="button" aria-pressed={option.value === value} onClick={() => onChange(option.value)}
            className={`${pillClass} ${option.value === value ? 'border-cobalt/40 bg-cobalt-soft text-cobalt' : 'border-border bg-canvas text-muted hover:bg-surface-hover hover:text-ink'}`}
          >
            {option.label}
          </button>
        ))}
      </div>
    </div>
  )
}

export function SettingsModal({
  open,
  settings,
  onChange,
  onReset,
  onClose,
  isOffline = false,
  onLoadPrompts,
  onSavePrompt,
  onResetPrompt,
}: SettingsModalProps): JSX.Element | null {
  const dialogRef = useRef<HTMLDivElement>(null)
  const previousFocusRef = useRef<HTMLElement | null>(null)
  const sessionGenRef = useRef(0)
  const requestCloseRef = useRef<() => void>(() => onClose())
  const wasOfflineRef = useRef(isOffline)
  const [activeTab, setActiveTab] = useState<SettingsTab>('ux')
  const [prompts, setPrompts] = useState<PromptSetting[] | null>(null)
  const [promptsLoading, setPromptsLoading] = useState(false)
  const [promptsError, setPromptsError] = useState<string | null>(null)
  const [drafts, setDrafts] = useState<Record<string, string>>({})
  const [busyKey, setBusyKey] = useState<string | null>(null)
  const [savedKey, setSavedKey] = useState<string | null>(null)
  const [promptErrors, setPromptErrors] = useState<Record<string, string>>({})
  const [confirmDiscardOpen, setConfirmDiscardOpen] = useState(false)

  const hasUnsavedDrafts =
    prompts?.some((item) => {
      const value = drafts[item.key] ?? item.prompt
      return value.trim() !== item.prompt.trim()
    }) ?? false

  useEffect(() => {
    requestCloseRef.current = requestClose
  })

  useEffect(() => {
    sessionGenRef.current += 1
    if (open) return
    setActiveTab('ux')
    setPrompts(null)
    setPromptsLoading(false)
    setPromptsError(null)
    setDrafts({})
    setBusyKey(null)
    setSavedKey(null)
    setPromptErrors({})
    setConfirmDiscardOpen(false)
  }, [open])

  useEffect(() => {
    if (!hasUnsavedDrafts) setConfirmDiscardOpen(false)
  }, [hasUnsavedDrafts])

  useEffect(() => {
    const wasOffline = wasOfflineRef.current
    wasOfflineRef.current = isOffline
    if (!wasOffline || isOffline) return
    if (!open || activeTab !== 'prompts' || prompts !== null) return
    void loadPrompts()
  }, [isOffline, open, activeTab, prompts, promptsLoading, promptsError])

  useEffect(() => {
    if (!open) return
    previousFocusRef.current =
      document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null
    dialogRef.current?.focus()

    const handleKeyDown = (event: KeyboardEvent): void => {
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        requestCloseRef.current()
        return
      }
      if (event.key !== 'Tab') return
      const dialog = dialogRef.current
      if (!dialog) return
      const focusable = Array.from(
        dialog.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR),
      )
      if (focusable.length === 0) {
        event.preventDefault()
        dialog.focus()
        return
      }
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      if (!dialog.contains(document.activeElement)) {
        event.preventDefault()
        const target = event.shiftKey ? last : first
        target.focus()
        return
      }
      if (event.shiftKey) {
        if (
          document.activeElement === first ||
          document.activeElement === dialog
        ) {
          event.preventDefault()
          last.focus()
        }
      } else if (document.activeElement === last) {
        event.preventDefault()
        first.focus()
      }
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => {
      document.removeEventListener('keydown', handleKeyDown)
      const previousFocus = previousFocusRef.current
      if (previousFocus?.isConnected) previousFocus.focus()
    }
  }, [open])

  const showTabs = Boolean(onLoadPrompts)

  async function loadPrompts(): Promise<void> {
    if (!onLoadPrompts || promptsLoading) return
    const gen = sessionGenRef.current
    setPromptsLoading(true)
    setPromptsError(null)
    try {
      const loaded = await onLoadPrompts()
      if (gen !== sessionGenRef.current) return
      setPrompts(loaded)
    } catch (error) {
      if (gen !== sessionGenRef.current) return
      setPromptsError(errorText(error, 'Could not load prompts.'))
    } finally {
      if (gen === sessionGenRef.current) setPromptsLoading(false)
    }
  }

  function selectTab(tab: SettingsTab): void {
    setActiveTab(tab)
    setSavedKey(null)
    if (tab === 'prompts' && prompts === null && !promptsLoading && !promptsError && !isOffline) void loadPrompts()
  }

  function dropDraft(key: string): void {
    setDrafts((current) => {
      const next = { ...current }
      delete next[key]
      return next
    })
  }

  function updateDraft(key: string, value: string): void {
    setDrafts((current) => ({ ...current, [key]: value }))
    if (savedKey === key) setSavedKey(null)
  }

  function replacePrompt(updated: PromptSetting): void {
    setPrompts((current) => current?.map((item) => (item.key === updated.key ? updated : item)) ?? current)
    dropDraft(updated.key)
  }

  async function savePrompt(item: PromptSetting): Promise<void> {
    if (!onSavePrompt || isOffline || busyKey !== null) return
    const value = drafts[item.key] ?? item.prompt
    if (value.trim().length === 0 || value.trim() === item.prompt.trim()) return
    const gen = sessionGenRef.current
    setBusyKey(item.key)
    setSavedKey(null)
    setPromptErrors({})
    try {
      const updated = await onSavePrompt(item.key, value)
      if (gen !== sessionGenRef.current) return
      replacePrompt(updated)
      setSavedKey(item.key)
    } catch (error) {
      if (gen !== sessionGenRef.current) return
      setPromptErrors((current) => ({ ...current, [item.key]: errorText(error, 'Could not save prompt.') }))
    } finally {
      if (gen === sessionGenRef.current) setBusyKey(null)
    }
  }

  async function resetPromptItem(item: PromptSetting): Promise<void> {
    if (!onResetPrompt || isOffline || busyKey !== null) return
    const gen = sessionGenRef.current
    setBusyKey(item.key)
    setSavedKey(null)
    setPromptErrors({})
    try {
      const updated = await onResetPrompt(item.key)
      if (gen !== sessionGenRef.current) return
      replacePrompt(updated)
    } catch (error) {
      if (gen !== sessionGenRef.current) return
      setPromptErrors((current) => ({ ...current, [item.key]: errorText(error, 'Could not reset prompt.') }))
    } finally {
      if (gen === sessionGenRef.current) setBusyKey(null)
    }
  }

  function requestClose(): void {
    if (hasUnsavedDrafts) {
      setConfirmDiscardOpen(true)
      return
    }
    onClose()
  }

  function focusTab(tab: SettingsTab): void {
    document.getElementById(tab === 'ux' ? TAB_UX_ID : TAB_PROMPTS_ID)?.focus()
  }

  function handleTabArrow(event: { key: string; preventDefault: () => void }): void {
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
    event.preventDefault()
    const next: SettingsTab = activeTab === 'ux' ? 'prompts' : 'ux'
    selectTab(next)
    focusTab(next)
  }

  if (!open) return null

  const sheetWidth = activeTab === 'prompts' ? 'sm:max-w-2xl' : 'sm:max-w-lg'
  const showUxPanel = !showTabs || activeTab === 'ux'

  return (
    <div
      data-testid="settings-backdrop"
      className="fixed inset-0 z-50 flex max-w-full items-center justify-center overflow-x-hidden bg-ink/35 safe-modal-backdrop backdrop-blur-[2px]"
      onClick={(event) => {
        if (event.target === event.currentTarget) requestClose()
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="Reading & UX settings"
        tabIndex={-1}
        className={`flex h-full w-full max-w-full min-w-0 flex-col overflow-hidden bg-canvas outline-none safe-modal-sheet shadow-2xl sm:h-auto sm:max-h-[86dvh] sm:rounded-xl sm:border sm:border-border ${sheetWidth}`}
      >
        <div className="flex shrink-0 items-center justify-between gap-2 border-b border-border px-4 py-3.5 sm:px-5">
          <h2 className="text-base font-semibold tracking-[-0.015em] text-ink">
            {showTabs ? 'Settings' : 'Reading & UX settings'}
          </h2>
          <button type="button" aria-label="Close settings" onClick={requestClose}
            className="flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-lg leading-none text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:h-8 sm:w-8">
            &times;
          </button>
        </div>

        {showTabs ? (
          <div className="shrink-0 border-b border-border bg-surface/40 px-4 py-2 sm:px-5">
            <div role="tablist" aria-label="Settings sections"
              className="flex items-center gap-1 rounded-lg bg-surface p-0.5 ring-1 ring-inset ring-border/80">
              <button type="button" role="tab" id={TAB_UX_ID} aria-selected={activeTab === 'ux'}
                aria-controls={activeTab === 'ux' ? PANEL_UX_ID : undefined}
                tabIndex={activeTab === 'ux' ? 0 : -1}
                onClick={() => selectTab('ux')} onKeyDown={handleTabArrow} className={tabButtonClass(activeTab === 'ux')}>
                Reading &amp; UX
              </button>
              <button type="button" role="tab" id={TAB_PROMPTS_ID} aria-selected={activeTab === 'prompts'}
                aria-controls={activeTab === 'prompts' ? PANEL_PROMPTS_ID : undefined}
                tabIndex={activeTab === 'prompts' ? 0 : -1}
                onClick={() => selectTab('prompts')} onKeyDown={handleTabArrow} className={tabButtonClass(activeTab === 'prompts')}>
                Prompts
              </button>
            </div>
          </div>
        ) : null}

        <div
          role={showTabs ? 'tabpanel' : undefined}
          id={showTabs ? (activeTab === 'ux' ? PANEL_UX_ID : PANEL_PROMPTS_ID) : undefined}
          aria-labelledby={showTabs ? (activeTab === 'ux' ? TAB_UX_ID : TAB_PROMPTS_ID) : undefined}
          className={tabPanelClass}
        >
          {showUxPanel ? (
            <>
          <section aria-label="Reading">
            <h3 className={headingClass}>Reading</h3>
            <div className="divide-y divide-border-subtle">
              <SwitchRow id="settings-mark-read" label="Mark read on scroll"
                description="Automatically mark posts read as you scroll past them."
                checked={settings.autoMarkReadOnScroll}
                onToggle={(autoMarkReadOnScroll) => onChange({ autoMarkReadOnScroll })} />
              <PillGroup label="Card view"
                description="Compact view shows a 5-line preview with a small thumbnail on the right. Auto uses compact on phones and full on tablet and desktop."
                value={settings.cardView} options={CARD_VIEW_OPTIONS}
                onChange={(cardView) => onChange({ cardView })} />
              <PillGroup label="Collapse cluster sources"
                description="Keep multi-source story links closed until you expand them."
                value={settings.collapseSources} options={COLLAPSE_SOURCES_OPTIONS}
                onChange={(collapseSources) => onChange({ collapseSources })} />
            </div>
          </section>

          <section aria-label="Swipe gestures" className="border-t border-border">
            <h3 className={headingClass}>Swipe gestures</h3>
            <div className="divide-y divide-border-subtle">
              <PillGroup label="Swipe right" value={settings.swipeRightAction}
                options={SWIPE_OPTIONS} onChange={(swipeRightAction) => onChange({ swipeRightAction })} />
              <PillGroup label="Swipe left" value={settings.swipeLeftAction}
                options={SWIPE_OPTIONS} onChange={(swipeLeftAction) => onChange({ swipeLeftAction })} />
            </div>
          </section>

          <section aria-label="iPhone Duo & layout" className="border-t border-border">
            <h3 className={headingClass}>iPhone Duo &amp; layout</h3>
            <div className="divide-y divide-border-subtle">
              <PillGroup label="Navigation buttons"
                description="Moves mobile navigation buttons into the side gutter on the iPhone Duo cover screen."
                value={settings.duoGutterMode} options={GUTTER_OPTIONS}
                onChange={(duoGutterMode) => onChange({ duoGutterMode })} />
              <PillGroup label="Reading text size" value={settings.textSize}
                options={TEXT_SIZE_OPTIONS} onChange={(textSize) => onChange({ textSize })} />
            </div>
          </section>
            </>
          ) : (
            <div className="space-y-3.5 px-4 py-4 sm:px-5">
              <p className="rounded-lg border border-border-subtle bg-surface/60 px-3.5 py-3 text-[13px] leading-[1.45] text-muted">
                Changes apply to the next generated story overview, Front Page edition, or topic
                refresh. Existing summaries keep their current text until regenerated.
              </p>
              {isOffline ? (
                <p role="status" className="rounded-lg border border-border-subtle bg-surface/60 px-3.5 py-3 text-[13px] leading-[1.45] text-muted">
                  Connect to the server to edit summarization prompts.
                </p>
              ) : null}
              {promptsLoading ? <p role="status" className="text-[13px] text-muted">Loading prompts...</p> : null}
              {promptsError ? (
                <div role="alert" className="rounded-lg border border-crimson/30 bg-red-50 px-3.5 py-3">
                  <p className="text-[13px] leading-[1.45] text-crimson">{promptsError}</p>
                  <button type="button" onClick={() => void loadPrompts()} className={`${promptSecondaryClass} mt-2`}>
                    Retry
                  </button>
                </div>
              ) : null}
              {prompts?.map((item) => {
                const value = drafts[item.key] ?? item.prompt
                const changed = value !== item.prompt
                const dirty = value.trim() !== item.prompt.trim()
                const busy = busyKey !== null
                return (
                  <section key={item.key} aria-label={item.title} className="rounded-xl border border-border bg-surface/40 px-4 py-3.5 sm:px-5">
                    <div className="flex flex-wrap items-center gap-2">
                      <h4 className="text-sm font-semibold text-ink">{item.title}</h4>
                      {item.is_custom ? <span className="inline-flex items-center rounded-full bg-cobalt-soft px-2 py-0.5 text-[11px] font-semibold uppercase tracking-[0.06em] text-cobalt">Customized</span> : null}
                    </div>
                    <p className="mt-1 text-[13px] leading-[1.45] text-muted">{item.description}</p>
                    <p className="mt-1 text-[12px] leading-[1.5] text-subtle">{item.output_contract}</p>
                    <textarea aria-label={item.title} rows={6} value={value} onChange={(event) => updateDraft(item.key, event.target.value)}
                      className="mt-2.5 w-full resize-y rounded-lg border border-border bg-canvas px-3 py-2 text-sm leading-relaxed text-ink focus:border-cobalt focus:outline-none" />
                    <div className="mt-2.5 flex flex-wrap items-center gap-2">
                      <button type="button" onClick={() => void savePrompt(item)} disabled={!dirty || value.trim().length === 0 || isOffline || busy}
                        className={promptPrimaryClass}>{busyKey === item.key ? 'Saving...' : 'Save prompt'}</button>
                      {changed ? <button type="button" onClick={() => { dropDraft(item.key); setSavedKey(null) }} disabled={busy} className={promptSecondaryClass}>Discard</button> : null}
                      {item.is_custom ? <button type="button" onClick={() => void resetPromptItem(item)} disabled={isOffline || busy} className={promptSecondaryClass}>Reset to default</button> : null}
                      {savedKey === item.key ? <span role="status" className="text-[13px] text-muted">Saved</span> : null}
                    </div>
                    {promptErrors[item.key] ? <p role="alert" className="mt-2 text-[13px] leading-[1.45] text-crimson">{promptErrors[item.key]}</p> : null}
                  </section>
                )
              })}
            </div>
          )}
        </div>

        <div className={`flex shrink-0 flex-wrap items-center gap-2 border-t border-border bg-surface/40 px-4 py-3 sm:px-5 ${showUxPanel ? 'justify-between' : 'justify-end'}`}>
          {confirmDiscardOpen ? (
            <div role="status" className="flex w-full flex-wrap items-center justify-between gap-2 rounded-lg border border-border-subtle bg-surface/70 px-3 py-2 text-[13px] leading-[1.45] text-muted">
              <p>You have unsaved prompt changes.</p>
              <div className="flex flex-wrap items-center gap-2">
                <button type="button" onClick={() => setConfirmDiscardOpen(false)}
                  className={`${confirmButtonClass} border border-border bg-canvas text-prose hover:bg-surface-hover hover:text-ink`}>
                  Keep editing
                </button>
                <button type="button" onClick={() => { setConfirmDiscardOpen(false); onClose() }}
                  className={`${confirmButtonClass} bg-cobalt text-white hover:bg-cobalt-hover`}>
                  Discard &amp; close
                </button>
              </div>
            </div>
          ) : null}
          {showUxPanel ? (
            <button type="button" onClick={onReset}
              className={`${footerButtonClass} border border-border bg-canvas text-prose hover:bg-surface-hover hover:text-ink`}>
              Reset to defaults
            </button>
          ) : null}
          <button type="button" onClick={requestClose}
            className={`${footerButtonClass} bg-cobalt px-4 text-white hover:bg-cobalt-hover`}>
            Done
          </button>
        </div>
      </div>
    </div>
  )
}
