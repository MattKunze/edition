import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ShortcutsModal } from './ShortcutsModal'

describe('ShortcutsModal', () => {
  it('renders nothing when closed', () => {
    const onClose = vi.fn<() => void>()
    render(<ShortcutsModal open={false} onClose={onClose} />)

    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('renders every Edition keyboard binding in a dialog', () => {
    const onClose = vi.fn<() => void>()
    render(<ShortcutsModal open onClose={onClose} />)

    const dialog = screen.getByRole('dialog', { name: 'Keyboard shortcuts' })
    expect(dialog).toHaveAttribute('aria-modal', 'true')

    const keys = Array.from(dialog.querySelectorAll('kbd')).map((kbd) => kbd.textContent)
    expect(keys).toEqual(
      expect.arrayContaining([
        'j',
        'k',
        'n',
        'p',
        'o',
        'Enter',
        '[',
        ']',
        'm',
        's',
        '+',
        '=',
        '-',
        'v',
        'r',
        'Shift+A',
        'g a',
        'g s',
        'g t',
        '/',
        '?',
        'Esc',
      ]),
    )
  })

  it('calls onClose from the close button', () => {
    const onClose = vi.fn<() => void>()
    render(<ShortcutsModal open onClose={onClose} />)

    fireEvent.click(screen.getByRole('button', { name: 'Close keyboard shortcuts' }))

    expect(onClose).toHaveBeenCalledTimes(1)
  })
})
