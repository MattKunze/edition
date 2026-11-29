import { useEffect, useRef, type JSX } from 'react'
import type { DuoGutterPreference, SwipeAction, TextSizePreference, UxSettings } from '../lib/uxSettings'

export interface SettingsModalProps {
  open: boolean
  settings: UxSettings
  onChange: (patch: Partial<UxSettings>) => void
  onReset: () => void
  onClose: () => void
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

const headingClass =
  'border-b border-border-subtle bg-surface/60 px-4 py-2 text-[11px] font-semibold uppercase tracking-[0.09em] text-muted sm:px-5'
const footerButtonClass =
  'inline-flex min-h-[44px] items-center rounded-lg px-3.5 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[36px]'
const pillClass =
  'inline-flex min-h-[44px] items-center justify-center rounded-full border px-3.5 text-[13px] font-medium transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt sm:min-h-[34px]'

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

export function SettingsModal({ open, settings, onChange, onReset, onClose }: SettingsModalProps): JSX.Element | null {
  const dialogRef = useRef<HTMLDivElement>(null)
  const previousFocusRef = useRef<HTMLElement | null>(null)
  const onCloseRef = useRef(onClose)

  useEffect(() => {
    onCloseRef.current = onClose
  }, [onClose])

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
        onCloseRef.current()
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

  if (!open) return null

  return (
    <div
      data-testid="settings-backdrop"
      className="fixed inset-0 z-50 flex max-w-full items-center justify-center overflow-x-hidden bg-ink/35 safe-modal-backdrop backdrop-blur-[2px]"
      onClick={(event) => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="Reading & UX settings"
        tabIndex={-1}
        className="flex h-full w-full max-w-full min-w-0 flex-col overflow-hidden bg-canvas outline-none safe-modal-sheet shadow-2xl sm:h-auto sm:max-h-[86dvh] sm:max-w-lg sm:rounded-xl sm:border sm:border-border"
      >
        <div className="flex shrink-0 items-center justify-between gap-2 border-b border-border px-4 py-3.5 sm:px-5">
          <h2 className="text-base font-semibold tracking-[-0.015em] text-ink">
            Reading &amp; UX settings
          </h2>
          <button type="button" aria-label="Close settings" onClick={onClose}
            className="flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-lg leading-none text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:h-8 sm:w-8">
            &times;
          </button>
        </div>

        <div className="min-w-0 flex-1 overflow-x-hidden overflow-y-auto">
          <section aria-label="Reading">
            <h3 className={headingClass}>Reading</h3>
            <div className="divide-y divide-border-subtle">
              <SwitchRow id="settings-mark-read" label="Mark read on scroll"
                description="Automatically mark posts read as you scroll past them."
                checked={settings.autoMarkReadOnScroll}
                onToggle={(autoMarkReadOnScroll) => onChange({ autoMarkReadOnScroll })} />
              <SwitchRow id="settings-collapse-sources" label="Collapse cluster sources on mobile"
                description="Keep multi-source story links closed until you tap to expand them on phones."
                checked={settings.collapseSourcesOnMobile}
                onToggle={(collapseSourcesOnMobile) => onChange({ collapseSourcesOnMobile })} />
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
        </div>

        <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t border-border bg-surface/40 px-4 py-3 sm:px-5">
          <button type="button" onClick={onReset}
            className={`${footerButtonClass} border border-border bg-canvas text-prose hover:bg-surface-hover hover:text-ink`}>
            Reset to defaults
          </button>
          <button type="button" onClick={onClose}
            className={`${footerButtonClass} bg-cobalt px-4 text-white hover:bg-cobalt-hover`}>
            Done
          </button>
        </div>
      </div>
    </div>
  )
}
