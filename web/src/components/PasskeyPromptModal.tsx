import { useEffect, useRef, useState } from 'react'
import { suggestedPasskeyDeviceName } from '../lib/webauthn'

export interface PasskeyPromptModalProps {
  open: boolean
  onRegisterPasskey: (name: string) => Promise<unknown>
  onDismiss: () => void
}

const inputClass = 'mt-1.5 min-h-[44px] w-full rounded-lg border border-border bg-canvas px-3 text-sm text-ink focus:border-cobalt focus:outline-none focus:ring-1 focus:ring-cobalt sm:min-h-[38px]'
const primaryClass = 'mt-5 min-h-[44px] w-full rounded-lg bg-cobalt-fill px-3 text-sm font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[38px]'
const quietClass = 'mt-2 min-h-[44px] w-full rounded-lg px-3 text-sm font-medium text-muted transition-colors duration-150 hover:text-ink disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[38px]'
const FOCUSABLE_SELECTOR =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

export function PasskeyPromptModal({ open, onRegisterPasskey, onDismiss }: PasskeyPromptModalProps) {
  const dialogRef = useRef<HTMLDivElement>(null)
  const pendingRef = useRef(false)
  const [name, setName] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  pendingRef.current = pending

  useEffect(() => {
    if (!open) return
    setName(suggestedPasskeyDeviceName())
    setError(null)
    setPending(false)
  }, [open])

  useEffect(() => {
    if (!open) return
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    dialogRef.current?.focus()
    function handleKeyDown(event: KeyboardEvent): void {
      if (event.key === 'Escape') {
        if (pendingRef.current) return
        event.preventDefault()
        onDismiss()
        return
      }
      if (event.key !== 'Tab' || !dialogRef.current) return
      const dialog = dialogRef.current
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
      const active = document.activeElement
      if (!dialog.contains(active)) {
        event.preventDefault()
        ;(event.shiftKey ? last : first).focus()
        return
      }
      const wraps = event.shiftKey
        ? active === first || active === dialog
        : active === last
      if (wraps) {
        event.preventDefault()
        ;(event.shiftKey ? last : first).focus()
      }
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => {
      document.removeEventListener('keydown', handleKeyDown)
      if (previousFocus?.isConnected) previousFocus.focus()
    }
  }, [open, onDismiss])

  if (!open) return null

  async function handleAdd(): Promise<void> {
    if (pending) return
    setPending(true)
    setError(null)
    try {
      await onRegisterPasskey(name.trim() || suggestedPasskeyDeviceName())
      onDismiss()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not add your passkey.')
    } finally {
      setPending(false)
    }
  }

  return (
    <div data-testid="passkey-prompt-backdrop" className="fixed inset-0 z-50 flex items-center justify-center bg-scrim p-4 backdrop-blur-[2px]"
      onClick={(event) => { if (event.target === event.currentTarget && !pending) onDismiss() }}>
      <div ref={dialogRef} role="dialog" aria-modal="true" aria-label="Set up a passkey"
        aria-describedby="passkey-prompt-description" tabIndex={-1}
        className="w-full max-w-sm rounded-xl border border-border bg-canvas p-5 shadow-2xl">
        <h2 className="font-serif text-xl font-semibold text-ink">Set up a passkey</h2>
        <p id="passkey-prompt-description" className="mt-2 text-[13px] leading-relaxed text-muted">
          Sign in faster on this device with Face ID, Touch ID, or your password manager next time.
        </p>
        <label htmlFor="passkey-name" className="mt-5 block text-[13px] font-medium text-prose">Passkey name</label>
        <input id="passkey-name" aria-label="Passkey name" value={name} className={inputClass}
          onChange={(event) => { setName(event.target.value); setError(null) }} />
        {error ? <p role="alert" className="mt-3 text-[13px] text-crimson">{error}</p> : null}
        <button type="button" disabled={pending} onClick={() => void handleAdd()} className={primaryClass}>
          {pending ? 'Adding passkey...' : 'Add passkey'}
        </button>
        <button type="button" disabled={pending} onClick={onDismiss} className={quietClass}>Not now</button>
      </div>
    </div>
  )
}
