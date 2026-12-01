import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { PasskeyPromptModal } from './PasskeyPromptModal'

vi.mock('../lib/webauthn', () => ({
  suggestedPasskeyDeviceName: () => 'Test Mac',
}))

describe('PasskeyPromptModal', () => {
  it('renders nothing while closed', () => {
    render(
      <PasskeyPromptModal
        open={false}
        onRegisterPasskey={vi.fn(async () => ({}))}
        onDismiss={vi.fn()}
      />,
    )

    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('renders an accessible prompt with the suggested device name', () => {
    render(
      <PasskeyPromptModal
        open
        onRegisterPasskey={vi.fn(async () => ({}))}
        onDismiss={vi.fn()}
      />,
    )

    const dialog = screen.getByRole('dialog', { name: 'Set up a passkey' })
    expect(dialog).toHaveAttribute('aria-modal', 'true')
    expect(
      screen.getByRole('heading', { name: 'Set up a passkey' }),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        'Sign in faster on this device with Face ID, Touch ID, or your password manager next time.',
      ),
    ).toBeInTheDocument()
    expect(screen.getByLabelText('Passkey name')).toHaveValue('Test Mac')
  })

  it('describes itself, focuses the dialog, and traps Tab focus inside', async () => {
    render(
      <PasskeyPromptModal
        open
        onRegisterPasskey={vi.fn(async () => ({}))}
        onDismiss={vi.fn()}
      />,
    )
    const dialog = screen.getByRole('dialog', { name: 'Set up a passkey' })
    const description = screen.getByText(
      'Sign in faster on this device with Face ID, Touch ID, or your password manager next time.',
    )
    expect(dialog).toHaveAttribute('aria-describedby', description.id)
    expect(dialog).toHaveFocus()

    const user = userEvent.setup()
    const nameInput = screen.getByLabelText('Passkey name')
    const addButton = screen.getByRole('button', { name: 'Add passkey' })
    const dismissButton = screen.getByRole('button', { name: 'Not now' })

    await user.tab()
    expect(nameInput).toHaveFocus()
    await user.tab()
    expect(addButton).toHaveFocus()
    await user.tab()
    expect(dismissButton).toHaveFocus()
    await user.tab()
    expect(nameInput).toHaveFocus()
    await user.tab({ shift: true })
    expect(dismissButton).toHaveFocus()
  })

  it('registers the trimmed device name and dismisses on success', async () => {
    const onRegisterPasskey = vi.fn(async () => ({}))
    const onDismiss = vi.fn()
    render(
      <PasskeyPromptModal
        open
        onRegisterPasskey={onRegisterPasskey}
        onDismiss={onDismiss}
      />,
    )
    const user = userEvent.setup()

    await user.clear(screen.getByLabelText('Passkey name'))
    await user.type(screen.getByLabelText('Passkey name'), '  Studio Mac  ')
    await user.click(screen.getByRole('button', { name: 'Add passkey' }))

    expect(onRegisterPasskey).toHaveBeenCalledWith('Studio Mac')
    await waitFor(() => expect(onDismiss).toHaveBeenCalledTimes(1))
  })

  it('falls back to the suggested name when the label is blank', async () => {
    const onRegisterPasskey = vi.fn(async () => ({}))
    render(
      <PasskeyPromptModal
        open
        onRegisterPasskey={onRegisterPasskey}
        onDismiss={vi.fn()}
      />,
    )
    const user = userEvent.setup()

    await user.clear(screen.getByLabelText('Passkey name'))
    await user.click(screen.getByRole('button', { name: 'Add passkey' }))

    expect(onRegisterPasskey).toHaveBeenCalledWith('Test Mac')
  })

  it('disables both buttons while registering and ignores dismissal', async () => {
    let resolve!: () => void
    const onRegisterPasskey = vi.fn(
      () =>
        new Promise<unknown>((done) => {
          resolve = () => done({})
        }),
    )
    const onDismiss = vi.fn()
    render(
      <PasskeyPromptModal
        open
        onRegisterPasskey={onRegisterPasskey}
        onDismiss={onDismiss}
      />,
    )
    const user = userEvent.setup()

    await user.click(screen.getByRole('button', { name: 'Add passkey' }))

    expect(
      screen.getByRole('button', { name: 'Adding passkey...' }),
    ).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Not now' })).toBeDisabled()

    fireEvent.keyDown(document, { key: 'Escape' })
    fireEvent.click(screen.getByTestId('passkey-prompt-backdrop'))
    expect(onDismiss).not.toHaveBeenCalled()

    resolve()
    await waitFor(() => expect(onDismiss).toHaveBeenCalledTimes(1))
  })

  it('shows registration errors calmly and keeps both buttons usable', async () => {
    const onRegisterPasskey = vi
      .fn()
      .mockRejectedValue(new Error('Passkey prompt was cancelled.'))
    const onDismiss = vi.fn()
    render(
      <PasskeyPromptModal
        open
        onRegisterPasskey={onRegisterPasskey}
        onDismiss={onDismiss}
      />,
    )
    const user = userEvent.setup()

    await user.click(screen.getByRole('button', { name: 'Add passkey' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Passkey prompt was cancelled.',
    )
    expect(screen.getByRole('button', { name: 'Add passkey' })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Not now' })).toBeEnabled()
    expect(onDismiss).not.toHaveBeenCalled()
  })

  it('dismisses via Escape, the backdrop, and Not now', async () => {
    const onDismiss = vi.fn()
    render(
      <PasskeyPromptModal
        open
        onRegisterPasskey={vi.fn(async () => ({}))}
        onDismiss={onDismiss}
      />,
    )
    const user = userEvent.setup()

    fireEvent.keyDown(document, { key: 'Escape' })
    expect(onDismiss).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByTestId('passkey-prompt-backdrop'))
    expect(onDismiss).toHaveBeenCalledTimes(2)

    await user.click(screen.getByRole('button', { name: 'Not now' }))
    expect(onDismiss).toHaveBeenCalledTimes(3)
  })

  it('resets the device name from the suggestion each time it opens', async () => {
    const props = {
      onRegisterPasskey: vi.fn(async () => ({})),
      onDismiss: vi.fn(),
    }
    const { rerender } = render(<PasskeyPromptModal open {...props} />)
    const user = userEvent.setup()

    await user.clear(screen.getByLabelText('Passkey name'))
    await user.type(screen.getByLabelText('Passkey name'), 'Studio')

    rerender(<PasskeyPromptModal open={false} {...props} />)
    expect(screen.queryByRole('dialog')).toBeNull()

    rerender(<PasskeyPromptModal open {...props} />)
    expect(screen.getByLabelText('Passkey name')).toHaveValue('Test Mac')
  })
})
