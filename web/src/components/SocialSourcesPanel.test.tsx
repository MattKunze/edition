import { useState } from 'react'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type {
  ConnectBlueskyInput,
  ConnectFeedbackInput,
  ConnectJSONFeedInput,
  SocialAccount,
  SocialSource,
  SocialSourcesResponse,
  UpdateSocialSourceInput,
} from '../api/types'
import { DEFAULT_UX_SETTINGS } from '../lib/uxSettings'
import { SettingsModal, type SettingsModalProps } from './SettingsModal'

const CONNECTED_FEEDBACK_SOURCE: SocialSource = {
  id: 21,
  platform: 'feedback',
  account_id: 'https://feedback.example:8444',
  handle: 'Feedback (feedback.example)',
  service_url: 'https://feedback.example:8444',
  auth_mode: 'token',
  config: {
    voice_scope: 'follows_and_network',
    include_reposts: true,
    include_replies: false,
    show_inline_desktop: true,
    disabled_sources: ['x/bookmarks'],
    discovered_sources: [
      {
        platform: 'x',
        kind: 'following',
        title: 'X Following',
        slug: 'following',
        stored_item_count: 553,
      },
      {
        platform: 'x',
        kind: 'bookmarks',
        title: 'X Bookmarks',
        slug: 'bookmarks',
        stored_item_count: 42,
      },
      {
        platform: 'linkedin',
        kind: 'mentions',
        title: 'LinkedIn Comments',
        slug: 'comments',
        stored_item_count: 7,
      },
    ],
  },
  follows_count: 0,
  last_synced_at: new Date().toISOString(),
  error_count: 0,
  enabled: true,
  created_at: '2026-12-09T09:00:00Z',
  updated_at: '2026-12-09T09:05:00Z',
}

const CONNECTED_SOURCE: SocialSource = {
  id: 7,
  platform: 'bluesky',
  account_id: 'did:plc:jesse123',
  handle: 'jesse.bsky.social',
  auth_mode: 'app_password',
  config: {
    voice_scope: 'follows_and_network',
    include_reposts: true,
    include_replies: false,
    show_inline_desktop: true,
  },
  follows_count: 142,
  last_synced_at: new Date().toISOString(),
  error_count: 0,
  enabled: true,
  created_at: '2026-12-06T12:00:00Z',
  updated_at: '2026-12-07T01:00:00Z',
}

const CONNECTED_JSONFEED_SOURCE: SocialSource = {
  id: 12,
  platform: 'jsonfeed',
  account_id: 'sha256:abc123',
  handle: 'X Following',
  service_url: 'https://feedback.example/feeds/***/x/following.json',
  auth_mode: 'feed_url',
  config: {
    voice_scope: 'follows_and_network',
    include_reposts: true,
    include_replies: false,
    show_inline_desktop: true,
  },
  follows_count: 0,
  last_synced_at: new Date().toISOString(),
  error_count: 0,
  enabled: true,
  created_at: '2026-12-09T05:00:00Z',
  updated_at: '2026-12-09T05:00:00Z',
}

const MUTED_ACCOUNT: SocialAccount = {
  id: 55,
  platform: 'bluesky',
  remote_id: 'did:plc:noisy99',
  handle: 'noisy.bsky.social',
  display_name: 'Noisy Poster',
  is_followed: true,
  muted: true,
}

function makeModalProps(
  overrides: Partial<SettingsModalProps> = {},
): SettingsModalProps {
  return {
    open: true,
    settings: { ...DEFAULT_UX_SETTINGS },
    onChange: vi.fn(),
    onReset: vi.fn(),
    onClose: vi.fn(),
    feeds: [
      {
        id: 1,
        kind: 'rss',
        title: 'Example RSS',
        url: 'https://example.com/feed.xml',
        unread_count: 2,
        error_count: 0,
        paused: false,
      },
    ],
    categories: [],
    onDiscover: vi.fn(async () => []),
    onCreateFeed: vi.fn(async () => {}),
    onUpdateFeed: vi.fn(async () => {}),
    onDeleteFeed: vi.fn(async () => {}),
    onImportOPML: vi.fn(async () => {}),
    onLoadSocialSources: vi.fn<() => Promise<SocialSourcesResponse>>(async () => ({
      sources: [],
      muted_accounts: [],
    })),
    onConnectFeedback: vi.fn<(input: ConnectFeedbackInput) => Promise<SocialSource>>(
      async () => ({ ...CONNECTED_FEEDBACK_SOURCE }),
    ),
    onConnectBluesky: vi.fn<(input: ConnectBlueskyInput) => Promise<SocialSource>>(
      async () => ({ ...CONNECTED_SOURCE }),
    ),
    onConnectJSONFeed: vi.fn<(input: ConnectJSONFeedInput) => Promise<SocialSource>>(
      async () => ({ ...CONNECTED_JSONFEED_SOURCE }),
    ),
    onUpdateSocialSource: vi.fn<
      (id: number, patch: UpdateSocialSourceInput) => Promise<SocialSource>
    >(async (id, patch) => {
      const base = id === 21 ? CONNECTED_FEEDBACK_SOURCE : CONNECTED_SOURCE
      return {
        ...base,
        config: {
          ...base.config,
          ...(patch.voice_scope !== undefined ? { voice_scope: patch.voice_scope } : {}),
          ...(patch.include_reposts !== undefined ? { include_reposts: patch.include_reposts } : {}),
          ...(patch.include_replies !== undefined ? { include_replies: patch.include_replies } : {}),
          ...(patch.disabled_sources !== undefined ? { disabled_sources: patch.disabled_sources } : {}),
        },
      }
    }),
    onDisconnectSocialSource: vi.fn<(id: number) => Promise<void>>(async () => {}),
    onSyncSocialSource: vi.fn<(id: number) => Promise<void>>(async () => {}),
    onSetSocialAccountMuted: vi.fn<
      (id: number, muted: boolean) => Promise<SocialAccount>
    >(async (id, muted) => ({ ...MUTED_ACCOUNT, id, muted })),
    ...overrides,
  }
}

describe('SettingsModal Social pane', () => {
  it('hides the Social tab when onLoadSocialSources is omitted and shows it when provided', async () => {
    const user = userEvent.setup()
    const withoutSocial = makeModalProps({ onLoadSocialSources: undefined })
    const { rerender } = render(<SettingsModal {...withoutSocial} />)

    expect(screen.queryByRole('tab', { name: 'Social' })).not.toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Feeds' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Reading' })).toHaveAttribute('aria-selected', 'true')

    const withSocial = makeModalProps()
    rerender(<SettingsModal {...withSocial} />)

    const feedsTab = screen.getByRole('tab', { name: 'Feeds' })
    const socialTab = screen.getByRole('tab', { name: 'Social' })
    const readingTab = screen.getByRole('tab', { name: 'Reading' })
    expect(readingTab).toHaveAttribute('aria-selected', 'true')
    expect(socialTab).toHaveAttribute('aria-selected', 'false')
    expect(feedsTab).toHaveClass('min-h-[44px]')
    expect(socialTab).toHaveClass('min-h-[44px]')

    await user.click(socialTab)
    expect(socialTab).toHaveAttribute('aria-selected', 'true')
    expect(withSocial.onLoadSocialSources).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('button', { name: 'Add feed' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Export OPML' })).not.toBeInTheDocument()

    await user.click(feedsTab)
    expect(feedsTab).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('button', { name: 'Add feed' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Export OPML' })).toBeInTheDocument()
  })

  it('opens directly on the Social tab when initialTab is social and retries failed loads', async () => {
    const user = userEvent.setup()
    const onLoadSocialSources = vi
      .fn<() => Promise<SocialSourcesResponse>>()
      .mockRejectedValueOnce(new Error('Social service unavailable'))
      .mockResolvedValueOnce({ sources: [CONNECTED_SOURCE], muted_accounts: [] })

    render(
      <SettingsModal
        {...makeModalProps({
          initialTab: 'social',
          onLoadSocialSources,
        })}
      />,
    )

    expect(screen.getByRole('tab', { name: 'Social' })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Social service unavailable',
    )

    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('@jesse.bsky.social')).toBeInTheDocument()
    expect(onLoadSocialSources).toHaveBeenCalledTimes(2)
  })

  it('supports one-step Connect Feedback via tokenized URL or separate token flow, discovered_sources toggles, and omits dead Show inline checkbox', async () => {
    const user = userEvent.setup()
    const onConnectFeedback = vi
      .fn<(input: ConnectFeedbackInput) => Promise<SocialSource>>()
      .mockResolvedValueOnce({ ...CONNECTED_FEEDBACK_SOURCE })
      .mockResolvedValueOnce({ ...CONNECTED_FEEDBACK_SOURCE })

    const props = makeModalProps({
      initialTab: 'social',
      onConnectFeedback,
    })
    render(<SettingsModal {...props} />)

    const section = await screen.findByRole('region', { name: 'Connect Feedback' })
    const urlInput = within(section).getByLabelText('Feedback URL')
    const submitButton = within(section).getByRole('button', { name: 'Connect Feedback' })

    // Tokenized URL flow: keeps separate Feed token input hidden.
    expect(within(section).queryByLabelText('Feed token')).not.toBeInTheDocument()
    await user.type(urlInput, 'https://feedback.example:8444/feeds/tok123/all.opml')
    expect(within(section).queryByLabelText('Feed token')).not.toBeInTheDocument()
    await user.click(submitButton)

    expect(onConnectFeedback).toHaveBeenNthCalledWith(1, {
      url: 'https://feedback.example:8444/feeds/tok123/all.opml',
      include_reposts: true,
      include_replies: false,
    })

    const card = await screen.findByTestId('social-source-21')
    expect(within(card).getByText('Feedback (feedback.example)')).toBeInTheDocument()
    expect(within(card).queryByLabelText(/Show inline on desktop/i)).not.toBeInTheDocument()

    // Per-platform discovered_sources toggles update disabled_sources.
    const xBookmarks = within(card).getByRole('checkbox', { name: /X Bookmarks/i })
    const xFollowing = within(card).getByRole('checkbox', { name: /X Following/i })
    expect(xBookmarks).not.toBeChecked()
    expect(xFollowing).toBeChecked()

    await user.click(xBookmarks)
    expect(props.onUpdateSocialSource).toHaveBeenCalledWith(21, {
      disabled_sources: [],
    })

    await user.click(xFollowing)
    expect(props.onUpdateSocialSource).toHaveBeenLastCalledWith(21, {
      disabled_sources: ['x/following'],
    })

    // Separate token flow via bare URL / disclosure button.
    await user.type(urlInput, 'https://feedback.example:8444')
    const tokenInput = within(section).getByLabelText('Feed token')
    await user.type(tokenInput, 'manual-tok')
    await user.type(within(section).getByLabelText('Feedback label'), 'Home Feedback')
    await user.click(submitButton)

    expect(onConnectFeedback).toHaveBeenNthCalledWith(2, {
      url: 'https://feedback.example:8444',
      token: 'manual-tok',
      label: 'Home Feedback',
      include_reposts: true,
      include_replies: false,
    })
  })

  it('connects Bluesky with scope and repost/reply options and surfaces errors', async () => {
    const user = userEvent.setup()
    let resolveConnect: (source: SocialSource) => void = () => {}
    const onConnectBluesky = vi
      .fn<(input: ConnectBlueskyInput) => Promise<SocialSource>>()
      .mockRejectedValueOnce(new Error('Invalid app password'))
      .mockImplementationOnce(
        () =>
          new Promise<SocialSource>((resolve) => {
            resolveConnect = resolve
          }),
      )

    render(
      <SettingsModal
        {...makeModalProps({
          initialTab: 'social',
          onConnectBluesky,
        })}
      />,
    )

    const blueskyCard = await screen.findByRole('region', { name: 'Connect Bluesky' })
    const handleInput = within(blueskyCard).getByLabelText('Bluesky handle')
    const passwordInput = within(blueskyCard).getByLabelText('App Password')
    const scopeSelect = within(blueskyCard).getByLabelText('Social scope')
    const repostsCheckbox = within(blueskyCard).getByLabelText('Include reposts')
    const repliesCheckbox = within(blueskyCard).getByLabelText('Include replies')
    expect(within(blueskyCard).queryByLabelText(/Show inline/i)).not.toBeInTheDocument()
    const submitButton = within(blueskyCard).getByRole('button', { name: 'Connect Bluesky' })
    expect(within(scopeSelect).getByRole('option', { name: 'People I follow + wider Bluesky' })).toHaveValue(
      'follows_and_network',
    )
    expect(within(scopeSelect).getByRole('option', { name: 'People I follow only' })).toHaveValue('follows_only')

    expect(handleInput).toHaveAttribute('placeholder', 'e.g. jesse.bsky.social')
    expect(passwordInput).toHaveAttribute('type', 'password')
    const appPasswordLink = within(blueskyCard).getByRole('link', { name: /app password/i })
    expect(appPasswordLink).toHaveAttribute(
      'href',
      'https://bsky.app/settings/app-passwords',
    )
    expect(appPasswordLink).toHaveAttribute('target', '_blank')
    expect(appPasswordLink).toHaveAttribute('rel', 'noopener noreferrer')
    expect(repostsCheckbox).toBeChecked()
    expect(repliesCheckbox).not.toBeChecked()
    expect(submitButton).toHaveClass('min-h-[44px]', 'sm:min-h-[36px]')

    await user.type(handleInput, 'jesse.bsky.social')
    await user.type(passwordInput, 'bad-password')
    await user.selectOptions(scopeSelect, 'follows_only')
    await user.click(repostsCheckbox)
    await user.click(repliesCheckbox)
    await user.click(submitButton)

    expect(await screen.findByRole('alert')).toHaveTextContent('Invalid app password')
    expect(handleInput).toHaveValue('jesse.bsky.social')
    expect(passwordInput).toHaveValue('bad-password')

    await user.clear(passwordInput)
    await user.type(passwordInput, 'abcd-efgh-ijkl-mnop')
    await user.click(submitButton)

    expect(submitButton).toBeDisabled()
    expect(submitButton).toHaveTextContent('Connecting...')
    expect(onConnectBluesky).toHaveBeenLastCalledWith({
      handle: 'jesse.bsky.social',
      app_password: 'abcd-efgh-ijkl-mnop',
      voice_scope: 'follows_only',
      include_reposts: false,
      include_replies: true,
    })

    await act(async () => {
      resolveConnect({
        ...CONNECTED_SOURCE,
        config: {
          ...CONNECTED_SOURCE.config,
          voice_scope: 'follows_only',
          include_reposts: false,
          include_replies: true,
        },
      })
    })

    expect(await screen.findByText('@jesse.bsky.social')).toBeInTheDocument()
    expect(screen.getByText(/Connected · 142 follows · synced/)).toBeInTheDocument()
  })

  it('updates connected source config, syncs now, shows source errors, and confirms disconnect', async () => {
    const user = userEvent.setup()
    const props = makeModalProps({
      initialTab: 'social',
      onLoadSocialSources: vi.fn(async () => ({
        sources: [
          {
            ...CONNECTED_SOURCE,
            error_count: 2,
            last_error: 'ATProto rate limit exceeded',
          },
        ],
        muted_accounts: [],
      })),
    })

    render(<SettingsModal {...props} />)

    const card = await screen.findByTestId('social-source-7')
    expect(within(card).getByText('@jesse.bsky.social')).toBeInTheDocument()
    expect(within(card).getByText(/ATProto rate limit exceeded/)).toBeInTheDocument()

    await user.selectOptions(
      within(card).getByLabelText('Social scope'),
      'follows_only',
    )
    expect(props.onUpdateSocialSource).toHaveBeenCalledWith(7, {
      voice_scope: 'follows_only',
    })

    await user.click(within(card).getByLabelText('Include reposts'))
    expect(props.onUpdateSocialSource).toHaveBeenCalledWith(7, {
      include_reposts: false,
    })

    await user.click(within(card).getByLabelText('Include replies'))
    expect(props.onUpdateSocialSource).toHaveBeenCalledWith(7, {
      include_replies: true,
    })

    const syncButton = within(card).getByRole('button', { name: 'Sync now' })
    expect(syncButton).toHaveClass('min-h-[44px]', 'sm:min-h-[34px]')
    await user.click(syncButton)
    expect(props.onSyncSocialSource).toHaveBeenCalledWith(7)

    const disconnectButton = within(card).getByRole('button', { name: 'Disconnect' })
    expect(disconnectButton).toHaveClass('min-h-[44px]', 'sm:min-h-[34px]')
    await user.click(disconnectButton)
    expect(props.onDisconnectSocialSource).not.toHaveBeenCalled()

    const cancelButton = within(card).getByRole('button', { name: 'Cancel' })
    const confirmButton = within(card).getByRole('button', {
      name: 'Confirm disconnect',
    })
    expect(confirmButton).toHaveClass('min-h-[44px]', 'sm:min-h-[34px]')
    expect(cancelButton).toHaveClass('min-h-[44px]', 'sm:min-h-[34px]')

    await user.click(cancelButton)
    expect(
      within(card).queryByRole('button', { name: 'Confirm disconnect' }),
    ).not.toBeInTheDocument()

    await user.click(within(card).getByRole('button', { name: 'Disconnect' }))
    await user.click(
      within(card).getByRole('button', { name: 'Confirm disconnect' }),
    )
    expect(props.onDisconnectSocialSource).toHaveBeenCalledWith(7)
    await waitFor(() =>
      expect(screen.queryByTestId('social-source-7')).not.toBeInTheDocument(),
    )
  })

  it('lists muted accounts and unmutes them with one tap', async () => {
    const user = userEvent.setup()
    const props = makeModalProps({
      initialTab: 'social',
      onLoadSocialSources: vi.fn(async () => ({
        sources: [CONNECTED_SOURCE],
        muted_accounts: [MUTED_ACCOUNT],
      })),
    })

    render(<SettingsModal {...props} />)

    expect(await screen.findByText('@noisy.bsky.social')).toBeInTheDocument()
    expect(screen.getByText('Noisy Poster')).toBeInTheDocument()

    const unmuteButton = screen.getByRole('button', {
      name: /Unmute @noisy\.bsky\.social/i,
    })
    expect(unmuteButton).toHaveClass('min-h-[44px]', 'sm:min-h-[32px]')
    await user.click(unmuteButton)

    expect(props.onSetSocialAccountMuted).toHaveBeenCalledWith(55, false)
    await waitFor(() =>
      expect(screen.queryByText('@noisy.bsky.social')).not.toBeInTheDocument(),
    )
  })

  it('clears partially entered Bluesky handle and App Password when closed without submitting', async () => {
    const user = userEvent.setup()
    const baseProps = makeModalProps({ initialTab: 'social' })
    function ModalHarness() {
      const [open, setOpen] = useState(true)
      return (
        <>
          <button type="button" onClick={() => setOpen(true)}>
            Reopen modal
          </button>
          <SettingsModal {...baseProps} open={open} onClose={() => setOpen(false)} />
        </>
      )
    }

    render(<ModalHarness />)

    const handleInput = await screen.findByLabelText('Bluesky handle')
    const passwordInput = screen.getByLabelText('App Password')
    await user.type(handleInput, 'jesse.bsky.social')
    await user.type(passwordInput, 'abcd-efgh-ijkl-mnop')
    expect(handleInput).toHaveValue('jesse.bsky.social')
    expect(passwordInput).toHaveValue('abcd-efgh-ijkl-mnop')

    await user.click(screen.getByRole('button', { name: 'Close settings' }))
    expect(screen.queryByRole('dialog', { name: 'Settings' })).not.toBeInTheDocument()
    expect(baseProps.onConnectBluesky).not.toHaveBeenCalled()

    await user.click(screen.getByRole('button', { name: 'Reopen modal' }))
    expect(await screen.findByLabelText('Bluesky handle')).toHaveValue('')
    expect(screen.getByLabelText('App Password')).toHaveValue('')
  })

  it('keeps generic JSON Feed inside a collapsible disclosure, connects with options, handles errors, and omits dead controls', async () => {
    const user = userEvent.setup()
    let resolveConnect: (source: SocialSource) => void = () => {}
    const onConnectJSONFeed = vi
      .fn<(input: ConnectJSONFeedInput) => Promise<SocialSource>>()
      .mockRejectedValueOnce(new Error('Invalid JSON Feed URL'))
      .mockImplementationOnce(
        () =>
          new Promise<SocialSource>((resolve) => {
            resolveConnect = resolve
          }),
      )

    render(
      <SettingsModal
        {...makeModalProps({
          initialTab: 'social',
          onConnectJSONFeed,
        })}
      />,
    )

    const section = await screen.findByRole('region', { name: 'Connect JSON Feed' })
    const summary = within(section).getByText('Connect another JSON Feed 1.1 URL')
    const details = summary.closest('details')
    expect(details).not.toBeNull()
    expect(details).not.toHaveAttribute('open')

    await user.click(summary)
    expect(details).toHaveAttribute('open')

    const urlInput = within(section).getByLabelText('JSON Feed URL')
    const labelInput = within(section).getByLabelText('Feed label')
    const followedCheckbox = within(section).getByLabelText('Treat authors as people I follow')
    const repostsCheckbox = within(section).getByLabelText('Include reposts')
    const repliesCheckbox = within(section).getByLabelText('Include replies')
    expect(within(section).queryByLabelText(/Show inline/i)).not.toBeInTheDocument()
    const submitButton = within(section).getByRole('button', { name: 'Connect JSON Feed' })

    expect(urlInput).toHaveAttribute('type', 'url')
    expect(urlInput).toHaveAttribute('placeholder', 'https://example.com/social.json')
    expect(labelInput).toHaveAttribute('type', 'text')
    expect(labelInput).toHaveAttribute('placeholder', 'e.g. Mastodon Links')
    expect(followedCheckbox).toBeChecked()
    expect(repostsCheckbox).toBeChecked()
    expect(repliesCheckbox).not.toBeChecked()
    expect(submitButton).toBeDisabled()
    expect(submitButton).toHaveClass('min-h-[44px]', 'sm:min-h-[36px]')

    await user.type(urlInput, 'https://feedback.example/feeds/secret99/x/search.json')
    await user.type(labelInput, 'X Search')
    await user.click(followedCheckbox)
    await user.click(repostsCheckbox)
    await user.click(repliesCheckbox)
    expect(submitButton).toBeEnabled()
    await user.click(submitButton)

    expect(await screen.findByRole('alert')).toHaveTextContent('Invalid JSON Feed URL')
    expect(urlInput).toHaveValue('https://feedback.example/feeds/secret99/x/search.json')
    expect(labelInput).toHaveValue('X Search')
    expect(followedCheckbox).not.toBeChecked()

    await user.click(submitButton)
    expect(submitButton).toBeDisabled()
    expect(submitButton).toHaveTextContent('Connecting...')
    expect(onConnectJSONFeed).toHaveBeenLastCalledWith({
      feed_url: 'https://feedback.example/feeds/secret99/x/search.json',
      label: 'X Search',
      treat_as_followed: false,
      include_reposts: false,
      include_replies: true,
    })

    await act(async () => {
      resolveConnect({
        ...CONNECTED_JSONFEED_SOURCE,
        handle: 'X Search',
        service_url: 'https://feedback.example/feeds/***/x/search.json',
      })
    })

    expect(await screen.findByRole('status')).toHaveTextContent('JSON Feed connected. Syncing posts...')
    expect(urlInput).toHaveValue('')
    expect(labelInput).toHaveValue('')
    expect(followedCheckbox).toBeChecked()
    const card = await screen.findByTestId('social-source-12')
    expect(within(card).getByText('X Search')).toBeInTheDocument()
    expect(within(card).queryByText('@X Search')).not.toBeInTheDocument()
    expect(within(card).getByText('JSON Feed')).toBeInTheDocument()
    const serviceLine = within(card).getByText('https://feedback.example/feeds/***/x/search.json')
    expect(serviceLine).toHaveClass('truncate', 'text-[12px]', 'text-subtle')
    expect(within(card).getByText(/Connected · synced/)).toBeInTheDocument()
    expect(within(card).queryByText(/0 follows/)).not.toBeInTheDocument()
  })

  it('renders non-bluesky jsonfeed cards with author counts, errors, and repost/reply updates', async () => {
    const user = userEvent.setup()
    const props = makeModalProps({
      initialTab: 'social',
      onLoadSocialSources: vi.fn(async () => ({
        sources: [
          { ...CONNECTED_JSONFEED_SOURCE, id: 20, follows_count: 27 },
          { ...CONNECTED_JSONFEED_SOURCE, id: 21, handle: 'Threads Search', follows_count: 0, error_count: 1, last_error: 'HTTP 401' },
        ],
        muted_accounts: [],
      })),
    })

    render(<SettingsModal {...props} />)

    const healthyCard = await screen.findByTestId('social-source-20')
    expect(within(healthyCard).getByText('X Following')).toBeInTheDocument()
    expect(within(healthyCard).getByText('JSON Feed')).toBeInTheDocument()
    expect(within(healthyCard).getByText(/Connected · 27 authors · synced/)).toBeInTheDocument()
    expect(within(healthyCard).queryByLabelText('Social scope')).not.toBeInTheDocument()

    await user.click(within(healthyCard).getByLabelText('Include replies'))
    expect(props.onUpdateSocialSource).toHaveBeenCalledWith(20, {
      include_replies: true,
    })

    const errCard = screen.getByTestId('social-source-21')
    expect(within(errCard).getByText('Error')).toBeInTheDocument()
    expect(within(errCard).getByRole('alert')).toHaveTextContent('HTTP 401')
  })

  it('clears partially entered JSON Feed URL and label when closed without submitting', async () => {
    const user = userEvent.setup()
    const baseProps = makeModalProps({ initialTab: 'social' })
    function ModalHarness() {
      const [open, setOpen] = useState(true)
      return (
        <>
          <button type="button" onClick={() => setOpen(true)}>Reopen modal</button>
          <SettingsModal {...baseProps} open={open} onClose={() => setOpen(false)} />
        </>
      )
    }

    render(<ModalHarness />)

    const section = await screen.findByRole('region', { name: 'Connect JSON Feed' })
    await user.click(within(section).getByText('Connect another JSON Feed 1.1 URL'))
    await user.type(within(section).getByLabelText('JSON Feed URL'), 'https://feedback.example/feeds/secret-tok/all.json')
    await user.type(within(section).getByLabelText('Feed label'), 'All Social')
    await user.click(within(section).getByLabelText('Treat authors as people I follow'))

    await user.click(screen.getByRole('button', { name: 'Close settings' }))
    await user.click(screen.getByRole('button', { name: 'Reopen modal' }))

    const reopened = await screen.findByRole('region', { name: 'Connect JSON Feed' })
    await user.click(within(reopened).getByText('Connect another JSON Feed 1.1 URL'))
    expect(within(reopened).getByLabelText('JSON Feed URL')).toHaveValue('')
    expect(within(reopened).getByLabelText('Feed label')).toHaveValue('')
    expect(within(reopened).getByLabelText('Treat authors as people I follow')).toBeChecked()
  })
})
