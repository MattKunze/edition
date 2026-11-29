import { fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { DEFAULT_UX_SETTINGS, type UxSettings } from '../lib/uxSettings'
import { SettingsModal, type SettingsModalProps } from './SettingsModal'

function renderModal(overrides: Partial<SettingsModalProps> = {}) {
  const props: SettingsModalProps = {
    open: true,
    settings: { ...DEFAULT_UX_SETTINGS },
    onChange: vi.fn(),
    onReset: vi.fn(),
    onClose: vi.fn(),
    ...overrides,
  }
  render(<SettingsModal {...props} />)
  return props
}

function customSettings(overrides: Partial<UxSettings> = {}): UxSettings {
  return { ...DEFAULT_UX_SETTINGS, ...overrides }
}

function FocusHarness() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>
        Open settings
      </button>
      <SettingsModal
        open={open}
        settings={{ ...DEFAULT_UX_SETTINGS }}
        onChange={vi.fn()}
        onReset={vi.fn()}
        onClose={() => setOpen(false)}
      />
    </>
  )
}

describe('SettingsModal', () => {
  it('renders nothing when closed', () => {
    renderModal({ open: false })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('shows all six controls with plain-language helper text', () => {
    renderModal()

    expect(
      screen.getByRole('dialog', { name: 'Reading & UX settings' }),
    ).toHaveAttribute('aria-modal', 'true')
    expect(
      screen.getByRole('switch', { name: 'Mark read on scroll' }),
    ).toHaveAttribute('aria-checked', 'true')
    expect(
      screen.getByRole('switch', { name: 'Collapse cluster sources on mobile' }),
    ).toHaveAttribute('aria-checked', 'true')
    expect(screen.getByRole('group', { name: 'Swipe right' })).toBeInTheDocument()
    expect(screen.getByRole('group', { name: 'Swipe left' })).toBeInTheDocument()
    expect(
      screen.getByRole('group', { name: 'Navigation buttons' }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('group', { name: 'Reading text size' }),
    ).toBeInTheDocument()

    expect(
      screen.getByText('Automatically mark posts read as you scroll past them.'),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        'Keep multi-source story links closed until you tap to expand them on phones.',
      ),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        'Moves mobile navigation buttons into the side gutter on the iPhone Duo cover screen.',
      ),
    ).toBeInTheDocument()
  })

  it('reflects stored settings and toggles both switches', async () => {
    const user = userEvent.setup()
    const props = renderModal({
      settings: customSettings({
        autoMarkReadOnScroll: false,
        collapseSourcesOnMobile: false,
      }),
    })

    const autoRead = screen.getByRole('switch', { name: 'Mark read on scroll' })
    const collapse = screen.getByRole('switch', {
      name: 'Collapse cluster sources on mobile',
    })
    expect(autoRead).toHaveAttribute('aria-checked', 'false')
    expect(collapse).toHaveAttribute('aria-checked', 'false')

    await user.click(autoRead)
    expect(props.onChange).toHaveBeenCalledWith({ autoMarkReadOnScroll: true })

    await user.click(collapse)
    expect(props.onChange).toHaveBeenCalledWith({ collapseSourcesOnMobile: true })
  })

  it('changes every swipe right action', async () => {
    const user = userEvent.setup()
    const props = renderModal()
    const group = screen.getByRole('group', { name: 'Swipe right' })

    expect(within(group).getByRole('button', { name: 'Mark read' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )

    await user.click(within(group).getByRole('button', { name: 'Save' }))
    expect(props.onChange).toHaveBeenCalledWith({ swipeRightAction: 'save' })

    await user.click(within(group).getByRole('button', { name: 'Less like this' }))
    expect(props.onChange).toHaveBeenCalledWith({ swipeRightAction: 'mute' })

    await user.click(within(group).getByRole('button', { name: 'Off' }))
    expect(props.onChange).toHaveBeenCalledWith({ swipeRightAction: 'off' })
  })

  it('changes every swipe left action', async () => {
    const user = userEvent.setup()
    const props = renderModal()
    const group = screen.getByRole('group', { name: 'Swipe left' })

    expect(within(group).getByRole('button', { name: 'Save' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )

    await user.click(within(group).getByRole('button', { name: 'Mark read' }))
    expect(props.onChange).toHaveBeenCalledWith({ swipeLeftAction: 'read' })

    await user.click(within(group).getByRole('button', { name: 'Less like this' }))
    expect(props.onChange).toHaveBeenCalledWith({ swipeLeftAction: 'mute' })

    await user.click(within(group).getByRole('button', { name: 'Off' }))
    expect(props.onChange).toHaveBeenCalledWith({ swipeLeftAction: 'off' })
  })

  it('changes the Duo navigation mode', async () => {
    const user = userEvent.setup()
    const props = renderModal()
    const group = screen.getByRole('group', { name: 'Navigation buttons' })

    expect(
      within(group).getByRole('button', { name: 'Auto (Duo gutter)' }),
    ).toHaveAttribute('aria-pressed', 'true')

    await user.click(within(group).getByRole('button', { name: 'Right gutter' }))
    expect(props.onChange).toHaveBeenCalledWith({ duoGutterMode: 'right' })

    await user.click(within(group).getByRole('button', { name: 'Left gutter' }))
    expect(props.onChange).toHaveBeenCalledWith({ duoGutterMode: 'left' })

    await user.click(within(group).getByRole('button', { name: 'Bottom bar' }))
    expect(props.onChange).toHaveBeenCalledWith({ duoGutterMode: 'bottom' })

    await user.click(
      within(group).getByRole('button', { name: 'Auto (Duo gutter)' }),
    )
    expect(props.onChange).toHaveBeenCalledWith({ duoGutterMode: 'auto' })
  })

  it('changes the reading text size', async () => {
    const user = userEvent.setup()
    const props = renderModal({ settings: customSettings({ textSize: 'large' }) })
    const group = screen.getByRole('group', { name: 'Reading text size' })

    expect(within(group).getByRole('button', { name: 'Large' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )

    await user.click(within(group).getByRole('button', { name: 'Standard' }))
    expect(props.onChange).toHaveBeenCalledWith({ textSize: 'standard' })
  })

  it('resets to defaults and closes from the footer', async () => {
    const user = userEvent.setup()
    const props = renderModal()

    await user.click(screen.getByRole('button', { name: 'Reset to defaults' }))
    expect(props.onReset).toHaveBeenCalledTimes(1)

    await user.click(screen.getByRole('button', { name: 'Done' }))
    expect(props.onClose).toHaveBeenCalledTimes(1)
  })

  it('closes with Escape, the close button, and a backdrop click', async () => {
    const user = userEvent.setup()
    const props = renderModal()

    await user.click(screen.getByRole('button', { name: 'Close settings' }))
    expect(props.onClose).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByTestId('settings-backdrop'))
    expect(props.onClose).toHaveBeenCalledTimes(2)

    fireEvent.click(screen.getByRole('dialog'))
    expect(props.onClose).toHaveBeenCalledTimes(2)

    await user.keyboard('{Escape}')
    expect(props.onClose).toHaveBeenCalledTimes(3)
  })

  it('moves focus into the dialog, wraps Tab inside it, and restores focus to the trigger', async () => {
    const user = userEvent.setup()
    render(<FocusHarness />)

    const trigger = screen.getByRole('button', { name: 'Open settings' })
    await user.click(trigger)

    const dialog = screen.getByRole('dialog', { name: 'Reading & UX settings' })
    expect(dialog).toHaveAttribute('tabindex', '-1')
    expect(dialog).toHaveFocus()

    const closeButton = within(dialog).getByRole('button', {
      name: 'Close settings',
    })
    const doneButton = within(dialog).getByRole('button', { name: 'Done' })

    await user.tab()
    expect(closeButton).toHaveFocus()

    await user.tab({ shift: true })
    expect(doneButton).toHaveFocus()

    await user.tab()
    expect(closeButton).toHaveFocus()

    await user.click(doneButton)
    expect(
      screen.queryByRole('dialog', { name: 'Reading & UX settings' }),
    ).not.toBeInTheDocument()
    expect(trigger).toHaveFocus()
  })
})
