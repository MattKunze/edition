import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type {
  DeviceAuthDecision,
  DeviceAuthLookup,
} from '../api/types'
import { DeviceApproveScreen } from './DeviceApproveScreen'

const pendingLookup: DeviceAuthLookup = {
  user_code: 'K7PM-4W9X',
  client_name: 'edition CLI on Mac',
  status: 'pending',
  expires_at: new Date(Date.now() + 10 * 60_000).toISOString(),
}

const approvedDecision: DeviceAuthDecision = {
  status: 'approved',
  client_name: 'edition CLI on Mac',
}

function deferredDecision() {
  let resolve!: (decision: DeviceAuthDecision) => void
  const promise = new Promise<DeviceAuthDecision>((done) => {
    resolve = done
  })
  return { promise, resolve }
}

describe('DeviceApproveScreen', () => {
  it('renders the code entry form and a way back', async () => {
    const onLookup = vi.fn(async () => pendingLookup)
    const onBack = vi.fn()
    render(
      <DeviceApproveScreen
        onLookup={onLookup}
        onApprove={vi.fn(async () => approvedDecision)}
        onBack={onBack}
      />,
    )

    expect(
      screen.getByRole('heading', { name: 'Authorize API client' }),
    ).toBeInTheDocument()
    expect(screen.getByLabelText('Device code')).toHaveAttribute(
      'placeholder',
      'ABCD-EFGH',
    )
    expect(
      screen.getByRole('button', { name: 'Continue' }),
    ).toBeInTheDocument()
    expect(document.querySelector('.edition-app-shell')).not.toBeNull()
    expect(document.querySelector('.max-w-md')).not.toBeNull()
    expect(onLookup).not.toHaveBeenCalled()

    await userEvent.click(
      screen.getByRole('button', { name: 'Back to Edition' }),
    )
    expect(onBack).toHaveBeenCalledTimes(1)
  })

  it('looks up a prefilled code exactly once and shows the pending request', async () => {
    const onLookup = vi.fn(async () => pendingLookup)
    const onApprove = vi.fn(async () => approvedDecision)
    const onBack = vi.fn()
    const { rerender } = render(
      <DeviceApproveScreen
        initialCode="K7PM-4W9X"
        onLookup={onLookup}
        onApprove={onApprove}
        onBack={onBack}
      />,
    )

    await waitFor(() =>
      expect(onLookup).toHaveBeenCalledWith('K7PM-4W9X'),
    )
    expect(await screen.findByText('edition CLI on Mac')).toBeInTheDocument()
    expect(screen.getByText('K7PM-4W9X')).toBeInTheDocument()
    expect(screen.getByText(/Expires/)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Approve device' }),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Deny' })).toBeInTheDocument()

    rerender(
      <DeviceApproveScreen
        initialCode="K7PM-4W9X"
        onLookup={onLookup}
        onApprove={onApprove}
        onBack={onBack}
      />,
    )
    await waitFor(() => expect(onLookup).toHaveBeenCalledTimes(1))
  })

  it('looks up a manually entered code', async () => {
    const onLookup = vi.fn(async () => pendingLookup)
    render(
      <DeviceApproveScreen
        onLookup={onLookup}
        onApprove={vi.fn(async () => approvedDecision)}
        onBack={vi.fn()}
      />,
    )
    const user = userEvent.setup()

    await user.type(screen.getByLabelText('Device code'), 'K7PM-4W9X')
    await user.click(screen.getByRole('button', { name: 'Continue' }))

    await waitFor(() => expect(onLookup).toHaveBeenCalledWith('K7PM-4W9X'))
    expect(await screen.findByText('edition CLI on Mac')).toBeInTheDocument()
  })

  it('shows a not-found alert when the lookup fails', async () => {
    const onLookup = vi.fn().mockRejectedValue(new Error('404'))
    render(
      <DeviceApproveScreen
        onLookup={onLookup}
        onApprove={vi.fn(async () => approvedDecision)}
        onBack={vi.fn()}
      />,
    )
    const user = userEvent.setup()

    await user.type(screen.getByLabelText('Device code'), 'NOPE-0000')
    await user.click(screen.getByRole('button', { name: 'Continue' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Code not found or expired.',
    )
    expect(screen.getByLabelText('Device code')).toBeInTheDocument()
  })

  it('approves the device and shows the success status', async () => {
    const onApprove = vi.fn(async () => approvedDecision)
    render(
      <DeviceApproveScreen
        initialCode="K7PM-4W9X"
        onLookup={vi.fn(async () => pendingLookup)}
        onApprove={onApprove}
        onBack={vi.fn()}
      />,
    )
    const user = userEvent.setup()

    await user.click(
      await screen.findByRole('button', { name: 'Approve device' }),
    )

    expect(onApprove).toHaveBeenCalledWith('K7PM-4W9X', true)
    const status = await screen.findByRole('status')
    expect(status).toHaveTextContent(
      'Device approved. You can return to your terminal.',
    )
    expect(status).toHaveTextContent('edition CLI on Mac')
    expect(
      screen.queryByRole('button', { name: 'Approve device' }),
    ).toBeNull()
  })

  it('denies the device and shows the denied status', async () => {
    const onApprove = vi.fn(async () => ({
      status: 'denied' as const,
      client_name: 'edition CLI on Mac',
    }))
    render(
      <DeviceApproveScreen
        initialCode="K7PM-4W9X"
        onLookup={vi.fn(async () => pendingLookup)}
        onApprove={onApprove}
        onBack={vi.fn()}
      />,
    )
    const user = userEvent.setup()

    await user.click(await screen.findByRole('button', { name: 'Deny' }))

    expect(onApprove).toHaveBeenCalledWith('K7PM-4W9X', false)
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Request denied.',
    )
  })

  it('disables both decisions while submitting', async () => {
    const pending = deferredDecision()
    const onApprove = vi.fn(() => pending.promise)
    render(
      <DeviceApproveScreen
        initialCode="K7PM-4W9X"
        onLookup={vi.fn(async () => pendingLookup)}
        onApprove={onApprove}
        onBack={vi.fn()}
      />,
    )
    const user = userEvent.setup()

    await user.click(
      await screen.findByRole('button', { name: 'Approve device' }),
    )

    expect(screen.getByRole('button', { name: 'Approve device' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Deny' })).toBeDisabled()

    pending.resolve(approvedDecision)
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Device approved.',
    )
  })

  it('shows decision errors and re-enables the buttons', async () => {
    const onApprove = vi
      .fn()
      .mockRejectedValue(new Error('Could not approve device.'))
    render(
      <DeviceApproveScreen
        initialCode="K7PM-4W9X"
        onLookup={vi.fn(async () => pendingLookup)}
        onApprove={onApprove}
        onBack={vi.fn()}
      />,
    )
    const user = userEvent.setup()

    await user.click(
      await screen.findByRole('button', { name: 'Approve device' }),
    )

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not approve device.',
    )
    expect(
      screen.getByRole('button', { name: 'Approve device' }),
    ).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Deny' })).toBeEnabled()
  })

  it('shows an already-decided status instead of approval buttons', async () => {
    render(
      <DeviceApproveScreen
        initialCode="K7PM-4W9X"
        onLookup={vi.fn(async () => ({ ...pendingLookup, status: 'approved' }))}
        onApprove={vi.fn(async () => approvedDecision)}
        onBack={vi.fn()}
      />,
    )

    const status = await screen.findByRole('status')
    expect(status).toHaveTextContent('already approved')
    expect(
      screen.queryByRole('button', { name: 'Approve device' }),
    ).toBeNull()
  })
})
