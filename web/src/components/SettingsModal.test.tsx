import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { PromptSetting } from '../api/types'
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

const clusterPrompt: PromptSetting = {
  key: 'story_overview',
  title: 'Story cluster overview',
  description: 'Guides the overview for multi-source story clusters.',
  output_contract: 'Return JSON with "headline" and "overview_md".',
  default_prompt: 'Summarize the cluster.',
  prompt: 'Summarize the cluster.',
  is_custom: false,
}

const topicPrompt: PromptSetting = {
  key: 'topic_brief',
  title: 'Topic brief',
  description: 'Guides each topic section in the Front Page edition.',
  output_contract: 'Return JSON with "summary_md".',
  default_prompt: 'Summarize the topic.',
  prompt: 'Summarize the topic.',
  is_custom: false,
}

function promptSettings(): PromptSetting[] {
  return [{ ...clusterPrompt }, { ...topicPrompt }]
}

function promptCallbacks() {
  return {
    onLoadPrompts: vi.fn().mockResolvedValue(promptSettings()),
    onSavePrompt: vi
      .fn()
      .mockImplementation(async (key: string, prompt: string) => {
        const item = promptSettings().find((entry) => entry.key === key)!
        return { ...item, prompt, is_custom: true }
      }),
    onResetPrompt: vi.fn().mockImplementation(async (key: string) => {
      const item = promptSettings().find((entry) => entry.key === key)!
      return { ...item, prompt: item.default_prompt, is_custom: false }
    }),
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

function renderPromptModal(overrides: Partial<SettingsModalProps> = {}) {
  const props: SettingsModalProps = {
    open: true,
    settings: { ...DEFAULT_UX_SETTINGS },
    onChange: vi.fn(),
    onReset: vi.fn(),
    onClose: vi.fn(),
    ...promptCallbacks(),
    ...overrides,
  }
  render(<SettingsModal {...props} />)
  return props
}

async function openPromptsTab(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('tab', { name: 'Prompts' }))
  return screen.findByText('Story cluster overview')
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

  it('shows all controls with plain-language helper text', () => {
    renderModal()

    expect(
      screen.getByRole('dialog', { name: 'Reading & UX settings' }),
    ).toHaveAttribute('aria-modal', 'true')
    expect(
      screen.getByRole('switch', { name: 'Mark read on scroll' }),
    ).toHaveAttribute('aria-checked', 'true')
    expect(
      within(screen.getByRole('group', { name: 'Card view' })).getByRole(
        'button',
        { name: 'Auto (mobile)' },
      ),
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(
        screen.getByRole('group', { name: 'Collapse cluster sources' }),
      ).getByRole('button', { name: 'Mobile only' }),
    ).toHaveAttribute('aria-pressed', 'true')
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
        'Compact view shows a 5-line preview with a small thumbnail on the right. Auto uses compact on phones and full on tablet and desktop.',
      ),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        'Keep multi-source story links closed until you expand them.',
      ),
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        'Moves mobile navigation buttons into the side gutter on the iPhone Duo cover screen.',
      ),
    ).toBeInTheDocument()
  })

  it('reflects stored settings and toggles the reading switch', async () => {
    const user = userEvent.setup()
    const props = renderModal({
      settings: customSettings({
        autoMarkReadOnScroll: false,
        cardView: 'full',
        collapseSources: 'never',
      }),
    })

    const autoRead = screen.getByRole('switch', { name: 'Mark read on scroll' })
    expect(autoRead).toHaveAttribute('aria-checked', 'false')
    expect(
      within(screen.getByRole('group', { name: 'Card view' })).getByRole(
        'button',
        { name: 'Full' },
      ),
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(
        screen.getByRole('group', { name: 'Collapse cluster sources' }),
      ).getByRole('button', { name: 'Never' }),
    ).toHaveAttribute('aria-pressed', 'true')

    await user.click(autoRead)
    expect(props.onChange).toHaveBeenCalledWith({ autoMarkReadOnScroll: true })
  })

  it('changes every card view option', async () => {
    const user = userEvent.setup()
    const props = renderModal()
    const group = screen.getByRole('group', { name: 'Card view' })

    await user.click(within(group).getByRole('button', { name: 'Compact' }))
    expect(props.onChange).toHaveBeenCalledWith({ cardView: 'compact' })

    await user.click(within(group).getByRole('button', { name: 'Full' }))
    expect(props.onChange).toHaveBeenCalledWith({ cardView: 'full' })

    await user.click(
      within(group).getByRole('button', { name: 'Auto (mobile)' }),
    )
    expect(props.onChange).toHaveBeenCalledWith({ cardView: 'auto' })
  })

  it('changes every collapse cluster sources option', async () => {
    const user = userEvent.setup()
    const props = renderModal()
    const group = screen.getByRole('group', {
      name: 'Collapse cluster sources',
    })

    await user.click(within(group).getByRole('button', { name: 'Always' }))
    expect(props.onChange).toHaveBeenCalledWith({ collapseSources: 'always' })

    await user.click(within(group).getByRole('button', { name: 'Never' }))
    expect(props.onChange).toHaveBeenCalledWith({ collapseSources: 'never' })

    await user.click(within(group).getByRole('button', { name: 'Mobile only' }))
    expect(props.onChange).toHaveBeenCalledWith({ collapseSources: 'mobile' })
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

  it('hides the section tabs when no prompt callbacks are provided', () => {
    renderModal()

    expect(screen.queryByRole('tablist')).not.toBeInTheDocument()
    expect(
      screen.getByRole('switch', { name: 'Mark read on scroll' }),
    ).toBeInTheDocument()
  })

  it('lazily loads prompts when the Prompts tab is selected', async () => {
    const user = userEvent.setup()
    const props = renderPromptModal()

    const tablist = screen.getByRole('tablist', { name: 'Settings sections' })
    expect(
      within(tablist).getByRole('tab', { name: 'Reading & UX' }),
    ).toHaveAttribute('aria-selected', 'true')
    expect(
      within(tablist).getByRole('tab', { name: 'Prompts' }),
    ).toHaveAttribute('aria-selected', 'false')
    expect(props.onLoadPrompts).not.toHaveBeenCalled()
    expect(
      screen.getByRole('switch', { name: 'Mark read on scroll' }),
    ).toBeInTheDocument()

    await openPromptsTab(user)

    expect(props.onLoadPrompts).toHaveBeenCalledTimes(1)
    expect(
      within(tablist).getByRole('tab', { name: 'Prompts' }),
    ).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tabpanel')).toHaveAccessibleName('Prompts')
    expect(
      screen.getByText(
        'Changes apply to the next generated story overview, Front Page edition, or topic refresh. Existing summaries keep their current text until regenerated.',
      ),
    ).toBeInTheDocument()
    expect(screen.getByText(clusterPrompt.description)).toBeInTheDocument()
    expect(screen.getByText(clusterPrompt.output_contract)).toBeInTheDocument()
    expect(
      screen.getByRole('textbox', { name: 'Story cluster overview' }),
    ).toHaveValue(clusterPrompt.prompt)
    expect(screen.getByText(topicPrompt.description)).toBeInTheDocument()
    expect(
      screen.getByRole('textbox', { name: 'Topic brief' }),
    ).toHaveValue(topicPrompt.prompt)
    expect(
      screen.queryByRole('switch', { name: 'Mark read on scroll' }),
    ).not.toBeInTheDocument()
  })

  it('saves an edited prompt and marks it Customized', async () => {
    const user = userEvent.setup()
    const props = renderPromptModal()
    await openPromptsTab(user)
    const region = screen.getByRole('region', {
      name: 'Story cluster overview',
    })
    const field = within(region).getByRole('textbox', {
      name: 'Story cluster overview',
    })
    const save = within(region).getByRole('button', { name: 'Save prompt' })

    expect(within(region).queryByText('Customized')).not.toBeInTheDocument()
    expect(save).toBeDisabled()
    expect(
      within(region).queryByRole('button', { name: 'Discard' }),
    ).not.toBeInTheDocument()

    await user.clear(field)
    await user.type(field, 'Fresh cluster overview prompt.')

    expect(save).toBeEnabled()
    expect(
      within(region).getByRole('button', { name: 'Discard' }),
    ).toBeInTheDocument()

    await user.click(save)

    expect(props.onSavePrompt).toHaveBeenCalledWith(
      'story_overview',
      'Fresh cluster overview prompt.',
    )
    expect(await within(region).findByText('Customized')).toBeInTheDocument()
    expect(within(region).getByRole('status')).toHaveTextContent('Saved')
    expect(save).toBeDisabled()
    expect(field).toHaveValue('Fresh cluster overview prompt.')
    expect(
      within(region).queryByRole('button', { name: 'Discard' }),
    ).not.toBeInTheDocument()
  })

  it('discards an edit without saving it', async () => {
    const user = userEvent.setup()
    const props = renderPromptModal()
    await openPromptsTab(user)
    const region = screen.getByRole('region', {
      name: 'Story cluster overview',
    })
    const field = within(region).getByRole('textbox', {
      name: 'Story cluster overview',
    })

    await user.clear(field)
    await user.type(field, 'Temporary edit')
    await user.click(within(region).getByRole('button', { name: 'Discard' }))

    expect(field).toHaveValue(clusterPrompt.prompt)
    expect(
      within(region).getByRole('button', { name: 'Save prompt' }),
    ).toBeDisabled()
    expect(props.onSavePrompt).not.toHaveBeenCalled()
  })

  it('resets a customized prompt to its default text', async () => {
    const user = userEvent.setup()
    const customized = {
      ...clusterPrompt,
      prompt: 'Custom cluster prompt.',
      is_custom: true,
    }
    const props = renderPromptModal({
      onLoadPrompts: vi.fn().mockResolvedValue([customized, { ...topicPrompt }]),
    })
    await openPromptsTab(user)
    const region = screen.getByRole('region', {
      name: 'Story cluster overview',
    })
    const field = within(region).getByRole('textbox', {
      name: 'Story cluster overview',
    })

    expect(within(region).getByText('Customized')).toBeInTheDocument()
    expect(field).toHaveValue('Custom cluster prompt.')

    await user.click(
      within(region).getByRole('button', { name: 'Reset to default' }),
    )

    expect(props.onResetPrompt).toHaveBeenCalledWith('story_overview')
    await waitFor(() => expect(field).toHaveValue(clusterPrompt.default_prompt))
    expect(within(region).queryByText('Customized')).not.toBeInTheDocument()
    expect(
      within(region).queryByRole('button', { name: 'Reset to default' }),
    ).not.toBeInTheDocument()
  })

  it('disables Save and Reset and explains the offline state', async () => {
    const user = userEvent.setup()
    const customized = {
      ...clusterPrompt,
      prompt: 'Custom cluster prompt.',
      is_custom: true,
    }
    const props: SettingsModalProps = {
      open: true,
      settings: { ...DEFAULT_UX_SETTINGS },
      onChange: vi.fn(),
      onReset: vi.fn(),
      onClose: vi.fn(),
      isOffline: false,
      onLoadPrompts: vi.fn().mockResolvedValue([customized]),
      onSavePrompt: vi.fn(),
      onResetPrompt: vi.fn(),
    }
    const { rerender } = render(<SettingsModal {...props} />)
    await openPromptsTab(user)
    rerender(<SettingsModal {...props} isOffline />)
    const region = screen.getByRole('region', {
      name: 'Story cluster overview',
    })

    expect(
      screen.getByText('Connect to the server to edit summarization prompts.'),
    ).toBeInTheDocument()

    await user.type(
      within(region).getByRole('textbox', { name: 'Story cluster overview' }),
      ' more',
    )
    expect(
      within(region).getByRole('button', { name: 'Save prompt' }),
    ).toBeDisabled()
    expect(
      within(region).getByRole('button', { name: 'Reset to default' }),
    ).toBeDisabled()
  })

  it('skips loading prompts while offline and loads them when the connection returns', async () => {
    const user = userEvent.setup()
    const onLoadPrompts = vi.fn().mockResolvedValue(promptSettings())
    const props: SettingsModalProps = {
      open: true,
      settings: { ...DEFAULT_UX_SETTINGS },
      onChange: vi.fn(),
      onReset: vi.fn(),
      onClose: vi.fn(),
      isOffline: true,
      onLoadPrompts,
    }
    const { rerender } = render(<SettingsModal {...props} />)

    await user.click(screen.getByRole('tab', { name: 'Prompts' }))
    expect(
      screen.getByText('Connect to the server to edit summarization prompts.'),
    ).toBeInTheDocument()
    expect(onLoadPrompts).not.toHaveBeenCalled()
    expect(
      screen.queryByRole('button', { name: 'Retry' }),
    ).not.toBeInTheDocument()

    rerender(<SettingsModal {...props} isOffline={false} />)
    expect(await screen.findByText('Story cluster overview')).toBeInTheDocument()
    expect(onLoadPrompts).toHaveBeenCalledTimes(1)
  })

  it('ignores a stale load that resolves after closing and reopening', async () => {
    const user = userEvent.setup()
    const stale = deferred<PromptSetting[]>()
    const fresh = deferred<PromptSetting[]>()
    const onLoadPrompts = vi
      .fn()
      .mockReturnValueOnce(stale.promise)
      .mockReturnValueOnce(fresh.promise)
    const props: SettingsModalProps = {
      open: true,
      settings: { ...DEFAULT_UX_SETTINGS },
      onChange: vi.fn(),
      onReset: vi.fn(),
      onClose: vi.fn(),
      onLoadPrompts,
    }
    const { rerender } = render(<SettingsModal {...props} />)

    await user.click(screen.getByRole('tab', { name: 'Prompts' }))
    expect(onLoadPrompts).toHaveBeenCalledTimes(1)

    rerender(<SettingsModal {...props} open={false} />)
    rerender(<SettingsModal {...props} open />)
    await user.click(screen.getByRole('tab', { name: 'Prompts' }))
    expect(onLoadPrompts).toHaveBeenCalledTimes(2)

    await act(async () => {
      stale.resolve([{ ...clusterPrompt, title: 'Stale overview' }])
      await stale.promise
    })
    expect(screen.queryByText('Stale overview')).not.toBeInTheDocument()
    expect(
      screen.queryByText('Story cluster overview'),
    ).not.toBeInTheDocument()

    await act(async () => {
      fresh.resolve(promptSettings())
      await fresh.promise
    })
    expect(await screen.findByText('Story cluster overview')).toBeInTheDocument()
  })

  it('does not overwrite a fresh draft when a save from a closed session resolves', async () => {
    const user = userEvent.setup()
    const pendingSave = deferred<PromptSetting>()
    const onSavePrompt = vi.fn().mockReturnValueOnce(pendingSave.promise)
    const props: SettingsModalProps = {
      open: true,
      settings: { ...DEFAULT_UX_SETTINGS },
      onChange: vi.fn(),
      onReset: vi.fn(),
      onClose: vi.fn(),
      ...promptCallbacks(),
      onSavePrompt,
    }
    const { rerender } = render(<SettingsModal {...props} />)
    await openPromptsTab(user)
    const region = screen.getByRole('region', {
      name: 'Story cluster overview',
    })
    const field = within(region).getByRole('textbox', {
      name: 'Story cluster overview',
    })

    await user.clear(field)
    await user.type(field, 'First draft')
    await user.click(within(region).getByRole('button', { name: 'Save prompt' }))
    expect(onSavePrompt).toHaveBeenCalledTimes(1)

    rerender(<SettingsModal {...props} open={false} />)
    rerender(<SettingsModal {...props} open />)
    await openPromptsTab(user)
    const freshRegion = screen.getByRole('region', {
      name: 'Story cluster overview',
    })
    const freshField = within(freshRegion).getByRole('textbox', {
      name: 'Story cluster overview',
    })
    await user.clear(freshField)
    await user.type(freshField, 'Second draft after reopen')

    await act(async () => {
      pendingSave.resolve({
        ...clusterPrompt,
        prompt: 'Stale saved prompt.',
        is_custom: true,
      })
      await pendingSave.promise
    })

    expect(freshField).toHaveValue('Second draft after reopen')
    expect(
      within(freshRegion).queryByText('Customized'),
    ).not.toBeInTheDocument()
    expect(within(freshRegion).queryByText('Saved')).not.toBeInTheDocument()
    expect(
      within(freshRegion).getByRole('button', { name: 'Save prompt' }),
    ).toBeEnabled()
  })

  it('confirms before discarding unsaved drafts', async () => {
    const user = userEvent.setup()
    const props = renderPromptModal()
    await openPromptsTab(user)
    const region = screen.getByRole('region', {
      name: 'Story cluster overview',
    })
    const field = within(region).getByRole('textbox', {
      name: 'Story cluster overview',
    })

    await user.clear(field)
    await user.type(field, 'Unsaved edit')
    await user.click(screen.getByRole('button', { name: 'Done' }))

    expect(props.onClose).not.toHaveBeenCalled()
    expect(
      screen.getByText('You have unsaved prompt changes.'),
    ).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Keep editing' }))
    expect(
      screen.queryByText('You have unsaved prompt changes.'),
    ).not.toBeInTheDocument()
    expect(field).toHaveValue('Unsaved edit')

    await user.keyboard('{Escape}')
    expect(props.onClose).not.toHaveBeenCalled()
    expect(
      screen.getByText('You have unsaved prompt changes.'),
    ).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Discard & close' }))
    expect(props.onClose).toHaveBeenCalledTimes(1)
  })

  it('uses a roving tabindex and only the active tab controls its panel', () => {
    renderPromptModal()
    const uxTab = screen.getByRole('tab', { name: 'Reading & UX' })
    const promptsTab = screen.getByRole('tab', { name: 'Prompts' })

    expect(uxTab).toHaveAttribute('tabindex', '0')
    expect(promptsTab).toHaveAttribute('tabindex', '-1')
    expect(uxTab).toHaveAttribute('aria-controls', 'settings-panel-ux')
    expect(promptsTab).not.toHaveAttribute('aria-controls')
  })

  it('switches tabs with arrow keys and moves focus', async () => {
    const user = userEvent.setup()
    renderPromptModal()
    const uxTab = screen.getByRole('tab', { name: 'Reading & UX' })
    const promptsTab = screen.getByRole('tab', { name: 'Prompts' })

    uxTab.focus()
    await user.keyboard('{ArrowRight}')

    expect(promptsTab).toHaveFocus()
    expect(promptsTab).toHaveAttribute('aria-selected', 'true')
    expect(promptsTab).toHaveAttribute('tabindex', '0')
    expect(uxTab).toHaveAttribute('tabindex', '-1')
    expect(promptsTab).toHaveAttribute('aria-controls', 'settings-panel-prompts')
    expect(uxTab).not.toHaveAttribute('aria-controls')

    await user.keyboard('{ArrowLeft}')
    expect(uxTab).toHaveFocus()
    expect(uxTab).toHaveAttribute('aria-selected', 'true')
  })

  it('keeps Save disabled for whitespace-only edits but still allows Discard', async () => {
    const user = userEvent.setup()
    renderPromptModal()
    await openPromptsTab(user)
    const region = screen.getByRole('region', {
      name: 'Story cluster overview',
    })
    const field = within(region).getByRole('textbox', {
      name: 'Story cluster overview',
    })
    const save = within(region).getByRole('button', { name: 'Save prompt' })

    await user.type(field, '   ')

    expect(save).toBeDisabled()
    expect(
      within(region).getByRole('button', { name: 'Discard' }),
    ).toBeInTheDocument()

    await user.click(within(region).getByRole('button', { name: 'Discard' }))
    expect(field).toHaveValue(clusterPrompt.prompt)
    expect(save).toBeDisabled()
  })

  it('clears the Saved indicator when switching tabs', async () => {
    const user = userEvent.setup()
    renderPromptModal()
    await openPromptsTab(user)
    const region = screen.getByRole('region', {
      name: 'Story cluster overview',
    })
    const field = within(region).getByRole('textbox', {
      name: 'Story cluster overview',
    })

    await user.clear(field)
    await user.type(field, 'Saved edit')
    await user.click(within(region).getByRole('button', { name: 'Save prompt' }))
    expect(await within(region).findByText('Saved')).toBeInTheDocument()

    await user.click(screen.getByRole('tab', { name: 'Reading & UX' }))
    await user.click(screen.getByRole('tab', { name: 'Prompts' }))
    expect(screen.queryByText('Saved')).not.toBeInTheDocument()
  })

  it('pulls focus back into the dialog when Tab is pressed after focus left it', async () => {
    const user = userEvent.setup()
    render(
      <>
        <button type="button">Outside before</button>
        <SettingsModal
          open
          settings={{ ...DEFAULT_UX_SETTINGS }}
          onChange={vi.fn()}
          onReset={vi.fn()}
          onClose={vi.fn()}
        />
        <button type="button">Outside after</button>
      </>,
    )
    const dialog = screen.getByRole('dialog', {
      name: 'Reading & UX settings',
    })
    const closeButton = within(dialog).getByRole('button', {
      name: 'Close settings',
    })

    screen.getByRole('button', { name: 'Outside after' }).focus()
    await user.keyboard('{Tab}')

    expect(closeButton).toHaveFocus()
  })

  it('shows a Retry button when prompts fail to load', async () => {
    const user = userEvent.setup()
    const onLoadPrompts = vi
      .fn()
      .mockRejectedValueOnce(new Error('Network down'))
      .mockResolvedValueOnce([{ ...clusterPrompt }])
    renderPromptModal({ onLoadPrompts })

    await user.click(screen.getByRole('tab', { name: 'Prompts' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Network down')
    await user.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByText('Story cluster overview')).toBeInTheDocument()
    expect(onLoadPrompts).toHaveBeenCalledTimes(2)
  })

  it('keeps typed text and shows an inline error when a save fails', async () => {
    const user = userEvent.setup()
    renderPromptModal({
      onSavePrompt: vi
        .fn()
        .mockRejectedValueOnce(new Error('Server is down'))
        .mockResolvedValueOnce({
          ...clusterPrompt,
          prompt: 'Draft that must survive.',
          is_custom: true,
        }),
    })
    await openPromptsTab(user)
    const region = screen.getByRole('region', {
      name: 'Story cluster overview',
    })
    const field = within(region).getByRole('textbox', {
      name: 'Story cluster overview',
    })

    await user.clear(field)
    await user.type(field, 'Draft that must survive.')
    await user.click(within(region).getByRole('button', { name: 'Save prompt' }))

    expect(await within(region).findByRole('alert')).toHaveTextContent(
      'Server is down',
    )
    expect(field).toHaveValue('Draft that must survive.')
    expect(within(region).queryByText('Customized')).not.toBeInTheDocument()
    expect(
      within(region).getByRole('button', { name: 'Save prompt' }),
    ).toBeEnabled()

    await user.click(within(region).getByRole('button', { name: 'Save prompt' }))
    await waitFor(() =>
      expect(within(region).queryByRole('alert')).not.toBeInTheDocument(),
    )
    expect(within(region).getByText('Customized')).toBeInTheDocument()
  })

  it('shows only Done in the Prompts footer', async () => {
    const user = userEvent.setup()
    renderPromptModal()
    await openPromptsTab(user)

    expect(
      screen.queryByRole('button', { name: 'Reset to defaults' }),
    ).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Done' })).toBeInTheDocument()
  })

  it('returns to the Reading & UX tab after closing and reopening', async () => {
    const user = userEvent.setup()
    const props: SettingsModalProps = {
      open: true,
      settings: { ...DEFAULT_UX_SETTINGS },
      onChange: vi.fn(),
      onReset: vi.fn(),
      onClose: vi.fn(),
      ...promptCallbacks(),
    }
    const { rerender } = render(<SettingsModal {...props} />)
    await openPromptsTab(user)

    rerender(<SettingsModal {...props} open={false} />)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    rerender(<SettingsModal {...props} open />)
    expect(
      screen.getByRole('tab', { name: 'Reading & UX' }),
    ).toHaveAttribute('aria-selected', 'true')
    expect(
      screen.getByRole('switch', { name: 'Mark read on scroll' }),
    ).toBeInTheDocument()
    expect(props.onLoadPrompts).toHaveBeenCalledTimes(1)
  })
})
