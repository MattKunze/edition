import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { SetupScreen } from './SetupScreen'

function deferred() {
  let resolve!: () => void
  const promise = new Promise<void>((done) => {
    resolve = done
  })
  return { promise, resolve }
}

async function fill(
  username: string,
  password: string,
  confirm: string,
): Promise<void> {
  const user = userEvent.setup()
  if (username) await user.type(screen.getByLabelText('Username'), username)
  await user.type(screen.getByLabelText('Password'), password)
  await user.type(screen.getByLabelText('Confirm password'), confirm)
}

describe('SetupScreen', () => {
  it('renders the editorial first-run onboarding form', () => {
    render(<SetupScreen onSetup={vi.fn(async () => {})} />)

    expect(screen.getByRole('heading', { name: 'Edition' })).toBeInTheDocument()
    expect(screen.getByText('Create your account')).toBeInTheDocument()
    expect(
      screen.getByText(
        'Set a username and password to protect your reader on this tailnet.',
      ),
    ).toBeInTheDocument()

    expect(screen.getByLabelText('Username')).toHaveAttribute(
      'placeholder',
      'e.g. jesse',
    )
    expect(screen.getByLabelText('Username')).toHaveAttribute(
      'autocomplete',
      'username',
    )
    expect(screen.getByLabelText('Password')).toHaveAttribute(
      'autocomplete',
      'new-password',
    )
    expect(screen.getByLabelText('Confirm password')).toHaveAttribute(
      'autocomplete',
      'new-password',
    )
    expect(
      screen.getByRole('button', { name: 'Create account' }),
    ).toBeInTheDocument()
    expect(document.querySelector('form')).toHaveAttribute('novalidate')
  })

  it('requires a username', async () => {
    const onSetup = vi.fn(async () => {})
    render(<SetupScreen onSetup={onSetup} />)

    await fill('', 'longenough', 'longenough')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))

    expect(screen.getByRole('alert')).toHaveTextContent('Enter a username.')
    expect(onSetup).not.toHaveBeenCalled()
  })

  it('rejects usernames outside the allowed character set', async () => {
    const onSetup = vi.fn(async () => {})
    render(<SetupScreen onSetup={onSetup} />)

    await fill('jesse smith!', 'longenough', 'longenough')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Use 1-40 letters, numbers, dots, dashes, or underscores for the username.',
    )
    expect(onSetup).not.toHaveBeenCalled()
  })

  it('requires a password of at least 8 UTF-8 bytes', async () => {
    const onSetup = vi.fn(async () => {})
    render(<SetupScreen onSetup={onSetup} />)

    await fill('jesse', 'short', 'short')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Password must be at least 8 bytes.',
    )
    expect(onSetup).not.toHaveBeenCalled()
  })

  it('accepts multibyte passwords that reach 8 bytes with fewer characters', async () => {
    const onSetup = vi.fn(async () => {})
    render(<SetupScreen onSetup={onSetup} />)

    fireEvent.change(screen.getByLabelText('Username'), {
      target: { value: 'jesse' },
    })
    fireEvent.change(screen.getByLabelText('Password'), {
      target: { value: '🚀🚀🚀' },
    })
    fireEvent.change(screen.getByLabelText('Confirm password'), {
      target: { value: '🚀🚀🚀' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }))

    await waitFor(() =>
      expect(onSetup).toHaveBeenCalledWith('jesse', '🚀🚀🚀'),
    )
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('rejects passwords longer than 72 UTF-8 bytes', async () => {
    const onSetup = vi.fn(async () => {})
    const tooLong = 'a'.repeat(73)
    render(<SetupScreen onSetup={onSetup} />)

    await fill('jesse', tooLong, tooLong)
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Password must be 72 bytes or fewer.',
    )
    expect(onSetup).not.toHaveBeenCalled()
  })

  it('counts UTF-8 bytes, not characters, for the 72-byte limit', async () => {
    const onSetup = vi.fn(async () => {})
    const multibyte = 'é'.repeat(40)
    render(<SetupScreen onSetup={onSetup} />)

    await fill('jesse', multibyte, multibyte)
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Password must be 72 bytes or fewer.',
    )
    expect(onSetup).not.toHaveBeenCalled()
  })

  it('requires the confirmation to match', async () => {
    const onSetup = vi.fn(async () => {})
    render(<SetupScreen onSetup={onSetup} />)

    await fill('jesse', 'longenough', 'different1')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Passwords do not match.',
    )
    expect(onSetup).not.toHaveBeenCalled()
  })

  it('submits the trimmed username and shows a pending state', async () => {
    const pending = deferred()
    const onSetup = vi.fn(() => pending.promise)
    render(<SetupScreen onSetup={onSetup} />)

    await fill(' jesse ', 'correct horse', 'correct horse')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))

    expect(onSetup).toHaveBeenCalledWith('jesse', 'correct horse')
    expect(
      screen.getByRole('button', { name: 'Creating account...' }),
    ).toBeDisabled()

    pending.resolve()
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Create account' }),
      ).toBeEnabled(),
    )
  })

  it('shows a rejected server error and keeps the form usable', async () => {
    const onSetup = vi
      .fn()
      .mockRejectedValue(new Error('Username already taken.'))
    render(<SetupScreen onSetup={onSetup} />)

    await fill('jesse', 'longenough', 'longenough')
    await userEvent.click(screen.getByRole('button', { name: 'Create account' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Username already taken.',
    )
    expect(
      screen.getByRole('button', { name: 'Create account' }),
    ).toBeEnabled()
  })
})
