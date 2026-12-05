import { useState } from 'react'
import type { FormEvent } from 'react'

export interface SetupScreenProps {
  onSetup: (username: string, password: string) => Promise<void>
}

const USERNAME_PATTERN = /^[a-zA-Z0-9._-]{1,40}$/
const labelClass = 'mt-5 block text-[13px] font-medium text-prose'
const inputClass = 'mt-1.5 min-h-[44px] w-full rounded-lg border border-border bg-canvas px-3 text-sm text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none focus:ring-1 focus:ring-cobalt sm:min-h-[38px]'

function validate(username: string, password: string, confirm: string): string | null {
  if (!username) return 'Enter a username.'
  if (!USERNAME_PATTERN.test(username)) return 'Use 1-40 letters, numbers, dots, dashes, or underscores for the username.'
  const bytes = new TextEncoder().encode(password).length
  if (bytes < 8) return 'Password must be at least 8 bytes.'
  if (bytes > 72) return 'Password must be 72 bytes or fewer.'
  if (password !== confirm) return 'Passwords do not match.'
  return null
}

export function SetupScreen({ onSetup }: SetupScreenProps) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function handleSubmit(event: FormEvent<HTMLFormElement>): Promise<void> {
    event.preventDefault()
    if (pending) return
    const trimmed = username.trim()
    const problem = validate(trimmed, password, confirm)
    if (problem) { setError(problem); return }
    setPending(true)
    setError(null)
    try {
      await onSetup(trimmed, password)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not create your account.')
    } finally {
      setPending(false)
    }
  }

  return (
    <div className="edition-app-shell flex items-center justify-center bg-canvas safe-px-4 pt-[var(--safe-top)] pb-[var(--safe-bottom)] text-ink">
      <form noValidate onSubmit={handleSubmit} className="w-full max-w-sm">
        <h1 className="font-serif text-[32px] font-semibold leading-none tracking-[-0.03em] text-ink">Edition</h1>
        <p className="mt-2 text-sm text-muted">Create your account</p>
        <p className="mt-1 text-[13px] leading-relaxed text-muted">Set a username and password to protect your reader on this tailnet.</p>

        <label htmlFor="setup-username" className={labelClass}>Username</label>
        <input id="setup-username" aria-label="Username" autoComplete="username" placeholder="e.g. jesse" value={username} className={inputClass}
          onChange={(event) => { setUsername(event.target.value); setError(null) }} />
        <label htmlFor="setup-password" className={labelClass}>Password</label>
        <input id="setup-password" type="password" aria-label="Password" autoComplete="new-password" value={password} className={inputClass}
          onChange={(event) => { setPassword(event.target.value); setError(null) }} />
        <label htmlFor="setup-confirm-password" className={labelClass}>Confirm password</label>
        <input id="setup-confirm-password" type="password" aria-label="Confirm password" autoComplete="new-password" value={confirm} className={inputClass}
          onChange={(event) => { setConfirm(event.target.value); setError(null) }} />

        {error ? <p role="alert" className="mt-3 text-[13px] text-crimson">{error}</p> : null}
        <button type="submit" disabled={pending}
          className="mt-6 min-h-[44px] w-full rounded-lg bg-cobalt-fill px-3 text-sm font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[38px]">
          {pending ? 'Creating account...' : 'Create account'}
        </button>
      </form>
    </div>
  )
}
