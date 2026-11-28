import { useState } from 'react'
import type { FormEvent, JSX } from 'react'

export interface LoginScreenProps {
  onLogin: (password: string) => Promise<boolean>
  error?: string | null
}

export function LoginScreen({ onLogin, error }: LoginScreenProps): JSX.Element {
  const [password, setPassword] = useState('')
  const [pending, setPending] = useState(false)
  const [failed, setFailed] = useState(false)

  async function handleSubmit(event: FormEvent<HTMLFormElement>): Promise<void> {
    event.preventDefault()
    if (pending) return
    setPending(true)
    setFailed(false)
    const accepted = await onLogin(password)
    setPending(false)
    if (!accepted) {
      setFailed(true)
    }
  }

  const message = failed ? 'Incorrect password.' : (error ?? null)

  return (
    <div className="flex min-h-screen items-center justify-center bg-canvas px-4 text-zinc-900">
      <form onSubmit={handleSubmit} className="w-full max-w-sm">
        <h1 className="text-2xl font-semibold tracking-tight text-zinc-900">
          Edition
        </h1>
        <p className="mt-1 text-sm text-zinc-500">Sign in to your reader.</p>

        <label
          htmlFor="login-password"
          className="mt-8 block text-sm font-medium text-zinc-700"
        >
          Password
        </label>
        <input
          id="login-password"
          type="password"
          aria-label="Password"
          autoComplete="current-password"
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          className="mt-1 w-full rounded-md border border-zinc-300 bg-white px-3 py-2 text-sm text-zinc-900 placeholder:text-zinc-400 focus:border-cobalt focus:outline-none focus:ring-1 focus:ring-cobalt"
        />

        {message ? (
          <p role="alert" className="mt-3 text-sm text-red-600">
            {message}
          </p>
        ) : null}

        <button
          type="submit"
          disabled={pending}
          className="mt-5 w-full rounded-md bg-cobalt px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-blue-800 disabled:cursor-not-allowed disabled:opacity-60"
        >
          Sign in
        </button>
      </form>
    </div>
  )
}

export default LoginScreen
