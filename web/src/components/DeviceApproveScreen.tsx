import { useCallback, useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import type { DeviceAuthDecision, DeviceAuthLookup } from '../api/types'

export interface DeviceApproveScreenProps {
  initialCode?: string
  onLookup: (code: string) => Promise<DeviceAuthLookup>
  onApprove: (userCode: string, approve: boolean) => Promise<DeviceAuthDecision>
  onBack: () => void
}

const cardClass = 'w-full max-w-md rounded-xl border border-border bg-canvas p-6 shadow-sm'
const primaryClass = 'min-h-[44px] flex-1 rounded-lg bg-cobalt-fill px-3 text-sm font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[38px]'
const quietClass = 'min-h-[44px] flex-1 rounded-lg border border-border px-3 text-sm font-medium text-crimson transition-colors duration-150 hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[38px]'
const codeClass = 'mt-1.5 min-h-[44px] w-full rounded-lg border border-border bg-canvas px-3 font-mono text-sm uppercase tracking-[0.1em] text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none focus:ring-1 focus:ring-cobalt sm:min-h-[38px]'

export function DeviceApproveScreen({ initialCode, onLookup, onApprove, onBack }: DeviceApproveScreenProps) {
  const [code, setCode] = useState(initialCode ?? '')
  const [lookup, setLookup] = useState<DeviceAuthLookup | null>(null)
  const [lookupError, setLookupError] = useState<string | null>(null)
  const [lookingUp, setLookingUp] = useState(false)
  const [decision, setDecision] = useState<DeviceAuthDecision | null>(null)
  const [decisionError, setDecisionError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const lookupSeq = useRef(0)
  const autoLookedUp = useRef<string | null>(null)

  useEffect(() => () => { lookupSeq.current += 1 }, [])

  const runLookup = useCallback(async (raw: string): Promise<void> => {
    const value = raw.trim()
    if (!value) { setLookupError('Enter the code shown in your terminal.'); return }
    const seq = ++lookupSeq.current
    setLookingUp(true)
    setLookupError(null)
    try {
      const result = await onLookup(value)
      if (seq === lookupSeq.current) setLookup(result)
    } catch {
      if (seq === lookupSeq.current) setLookupError('Code not found or expired.')
    } finally {
      if (seq === lookupSeq.current) setLookingUp(false)
    }
  }, [onLookup])

  useEffect(() => {
    const value = initialCode?.trim()
    if (!value || autoLookedUp.current === value) return
    autoLookedUp.current = value
    void runLookup(value)
  }, [initialCode, runLookup])

  async function handleLookup(event: FormEvent<HTMLFormElement>): Promise<void> {
    event.preventDefault()
    if (!lookingUp) await runLookup(code)
  }

  async function decide(approve: boolean): Promise<void> {
    if (!lookup || submitting) return
    setSubmitting(true)
    setDecisionError(null)
    try {
      setDecision(await onApprove(lookup.user_code, approve))
    } catch (err) {
      setDecisionError(err instanceof Error ? err.message : 'Could not record your decision.')
    } finally {
      setSubmitting(false)
    }
  }

  const expiry = lookup ? new Date(lookup.expires_at).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) : ''

  return (
    <div className="edition-app-shell flex items-center justify-center bg-canvas safe-px-4 pt-[var(--safe-top)] pb-[var(--safe-bottom)] text-ink">
      <div className={cardClass}>
        <h1 className="font-serif text-[28px] font-semibold leading-tight tracking-[-0.02em] text-ink">Authorize API client</h1>

        {decision ? (
          <div role="status" className="mt-5 rounded-lg bg-surface/60 p-4 text-sm text-prose">
            <p>{decision.status === 'approved' ? 'Device approved. You can return to your terminal.' : 'Request denied.'}</p>
            <p className="mt-1 text-[13px] text-muted">{decision.client_name}</p>
          </div>
        ) : lookup ? (
          lookup.status === 'pending' ? (
            <div className="mt-5">
              <p className="text-sm font-medium text-ink">{lookup.client_name}</p>
              <p className="mt-2 font-mono text-xl tracking-[0.14em] text-ink">{lookup.user_code}</p>
              <p className="mt-1 text-[13px] text-muted">Expires {expiry}</p>
              {decisionError ? <p role="alert" className="mt-3 text-[13px] text-crimson">{decisionError}</p> : null}
              <div className="mt-5 flex gap-2">
                <button type="button" disabled={submitting} onClick={() => void decide(true)} className={primaryClass}>Approve device</button>
                <button type="button" disabled={submitting} onClick={() => void decide(false)} className={quietClass}>Deny</button>
              </div>
            </div>
          ) : (
            <p role="status" className="mt-5 text-sm text-prose">{lookup.status === 'approved' ? 'This request was already approved. You can return to your terminal.' : lookup.status === 'denied' ? 'This request was already denied.' : `This request is ${lookup.status}.`}</p>
          )
        ) : (
          <form noValidate onSubmit={handleLookup} className="mt-5">
            <p className="text-[13px] leading-relaxed text-muted">Enter the code shown by the client that is requesting access.</p>
            <label htmlFor="device-code" className="mt-4 block text-[13px] font-medium text-prose">Device code</label>
            <input id="device-code" aria-label="Device code" placeholder="ABCD-EFGH" autoCapitalize="characters" value={code} className={codeClass}
              onChange={(event) => { setCode(event.target.value); setLookupError(null) }} />
            {lookupError ? <p role="alert" className="mt-3 text-[13px] text-crimson">{lookupError}</p> : null}
            <button type="submit" disabled={lookingUp} className={`mt-5 w-full ${primaryClass}`}>
              {lookingUp ? 'Checking code...' : 'Continue'}
            </button>
          </form>
        )}

        <button type="button" onClick={onBack} className="mt-4 min-h-[44px] w-full rounded-lg px-3 text-sm font-medium text-muted transition-colors duration-150 hover:text-ink sm:min-h-[38px]">Back to Edition</button>
      </div>
    </div>
  )
}
