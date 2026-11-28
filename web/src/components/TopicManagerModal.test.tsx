import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { SidebarTopic } from '../api/types'
import { TopicManagerModal, type TopicManagerModalProps } from './TopicManagerModal'

const TOPICS: SidebarTopic[] = [
  {
    id: 1,
    slug: 'ai-business',
    name: 'AI and Tech Business',
    description: 'AI labs, chipmakers, and tech industry moves.',
    source: 'auto',
    unread_count: 14,
    feedback_value: 0,
    is_dimmed: false,
    sort_score: 14,
  },
  {
    id: 20,
    slug: 'custom-keyboards',
    name: 'Mechanical Keyboards',
    description: 'Split ergonomic keyboards, QMK/ZMK firmware, and custom builds.',
    source: 'manual',
    prompt: 'Split ergonomic keyboards, QMK/ZMK firmware, and custom builds.',
    unread_count: 3,
    feedback_value: 0,
    is_dimmed: false,
    sort_score: 3,
  },
]

function renderModal(overrides: Partial<TopicManagerModalProps> = {}) {
  const actions = {
    onCreateTopic: vi.fn().mockResolvedValue(undefined),
    onUpdateTopic: vi.fn().mockResolvedValue(undefined),
    onDeleteTopic: vi.fn().mockResolvedValue(undefined),
  }
  const props: TopicManagerModalProps = {
    open: true,
    topics: TOPICS.map((topic) => ({ ...topic })),
    onClose: vi.fn(),
    ...actions,
    ...overrides,
  }
  render(<TopicManagerModal {...props} />)
  return { props, actions }
}

describe('TopicManagerModal', () => {
  it('creates a custom topic with a name and clustering prompt', async () => {
    const user = userEvent.setup()
    const { actions } = renderModal()

    await user.type(screen.getByLabelText('Topic name'), 'Outage Postmortems')
    await user.type(
      screen.getByLabelText('Clustering prompt'),
      'Deep engineering postmortems of production outages and root causes.',
    )
    await user.click(screen.getByRole('button', { name: 'Create topic' }))

    expect(actions.onCreateTopic).toHaveBeenCalledWith({
      name: 'Outage Postmortems',
      prompt: 'Deep engineering postmortems of production outages and root causes.',
    })
    expect(await screen.findByRole('status')).toHaveTextContent(/scanning recent posts/i)
    expect(screen.getByLabelText('Topic name')).toHaveValue('')
    expect(screen.getByLabelText('Clustering prompt')).toHaveValue('')
  })

  it('edits and confirms delete on custom topics while keeping auto topics read-only', async () => {
    const user = userEvent.setup()
    const { actions } = renderModal()

    const customRow = screen.getByTestId('manage-topic-20')
    await user.click(within(customRow).getByRole('button', { name: 'Edit Mechanical Keyboards' }))

    const nameInput = within(customRow).getByLabelText('Edit topic name')
    const promptInput = within(customRow).getByLabelText('Edit clustering prompt')
    expect(nameInput).toHaveValue('Mechanical Keyboards')
    expect(promptInput).toHaveValue(
      'Split ergonomic keyboards, QMK/ZMK firmware, and custom builds.',
    )

    await user.clear(nameInput)
    await user.type(nameInput, 'Split Keyboards')
    await user.clear(promptInput)
    await user.type(promptInput, 'Split ergonomic boards and wireless ZMK firmware.')
    await user.click(within(customRow).getByRole('button', { name: 'Save' }))

    expect(actions.onUpdateTopic).toHaveBeenCalledWith(20, {
      name: 'Split Keyboards',
      prompt: 'Split ergonomic boards and wireless ZMK firmware.',
    })

    // Auto-discovered topic is shown in reference section with no edit/delete buttons.
    const autoRow = screen.getByTestId('auto-topic-1')
    expect(within(autoRow).queryByRole('button', { name: /Edit/ })).not.toBeInTheDocument()
    expect(within(autoRow).queryByRole('button', { name: /Delete/ })).not.toBeInTheDocument()

    // Deleting a custom topic requires confirmation.
    await user.click(within(customRow).getByRole('button', { name: 'Delete Mechanical Keyboards' }))
    expect(actions.onDeleteTopic).not.toHaveBeenCalled()
    await user.click(
      within(customRow).getByRole('button', { name: 'Confirm delete Mechanical Keyboards' }),
    )
    expect(actions.onDeleteTopic).toHaveBeenCalledWith(20)
  })

  it('Escape cancels delete confirm, exits inline edit, and closes the modal', async () => {
    const user = userEvent.setup()
    const { props } = renderModal({ initialEditTopicId: 20 })

    const row = screen.getByTestId('manage-topic-20')
    expect(within(row).getByLabelText('Edit topic name')).toHaveValue('Mechanical Keyboards')
    await user.click(within(row).getByRole('button', { name: 'Delete Mechanical Keyboards' }))
    expect(
      within(row).getByRole('button', { name: 'Confirm delete Mechanical Keyboards' }),
    ).toBeInTheDocument()

    await user.keyboard('{Escape}')
    expect(
      within(row).queryByRole('button', { name: 'Confirm delete Mechanical Keyboards' }),
    ).not.toBeInTheDocument()
    expect(within(row).getByLabelText('Edit topic name')).toBeInTheDocument()

    await user.keyboard('{Escape}')
    expect(within(row).queryByLabelText('Edit topic name')).not.toBeInTheDocument()
    expect(props.onClose).not.toHaveBeenCalled()

    await user.keyboard('{Escape}')
    expect(props.onClose).toHaveBeenCalledTimes(1)
  })

  it('surfaces create errors in an alert and traps focus inside the dialog', async () => {
    const user = userEvent.setup()
    const { actions } = renderModal()
    actions.onCreateTopic.mockRejectedValue(new Error('Topic queue offline'))

    await user.type(screen.getByLabelText('Topic name'), 'Broken')
    await user.type(screen.getByLabelText('Clustering prompt'), 'Will fail on submit.')
    await user.click(screen.getByRole('button', { name: 'Create topic' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Topic queue offline')

    const dialog = screen.getByRole('dialog', { name: 'Manage topics' })
    const closeBtn = within(dialog).getByRole('button', { name: 'Close topic manager' })
    closeBtn.focus()
    await user.keyboard('{Shift>}{Tab}{/Shift}')
    expect(dialog.contains(document.activeElement)).toBe(true)
  })
})
