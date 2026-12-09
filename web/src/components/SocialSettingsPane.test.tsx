import { createRef } from 'react'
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
import {
  SocialSettingsPane,
  type SocialSettingsPaneHandle,
  type SocialSettingsPaneProps,
} from './SocialSettingsPane'

const FEEDBACK_SOURCE: SocialSource = {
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
        platform: 'threads',
        kind: 'following',
        title: 'Threads Following',
        slug: 'following',
        stored_item_count: 19,
      },
      {
        platform: 'linkedin',
        kind: 'mentions',
        title: 'LinkedIn Comments',
        slug: 'comments',
        stored_item_count: 7,
        last_error: 'HTTP 429 rate limited',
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

const BLUESKY_SOURCE: SocialSource = {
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

const JSONFEED_SOURCE: SocialSource = {
  id: 12,
  platform: 'jsonfeed',
  account_id: 'sha256:abc123',
  handle: 'Mastodon Feed',
  service_url: 'https://social.example/feed.json',
  auth_mode: 'feed_url',
  config: {
    voice_scope: 'follows_and_network',
    include_reposts: true,
    include_replies: false,
    show_inline_desktop: true,
  },
  follows_count: 15,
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

function makeProps(
  overrides: Partial<SocialSettingsPaneProps> = {},
): SocialSettingsPaneProps {
  return {
    onLoadSocialSources: vi.fn<() => Promise<SocialSourcesResponse>>(async () => ({
      sources: [],
      muted_accounts: [],
    })),
    onConnectFeedback: vi.fn<(input: ConnectFeedbackInput) => Promise<SocialSource>>(
      async () => ({ ...FEEDBACK_SOURCE }),
    ),
    onConnectBluesky: vi.fn<(input: ConnectBlueskyInput) => Promise<SocialSource>>(
      async () => ({ ...BLUESKY_SOURCE }),
    ),
    onConnectJSONFeed: vi.fn<(input: ConnectJSONFeedInput) => Promise<SocialSource>>(
      async () => ({ ...JSONFEED_SOURCE }),
    ),
    onUpdateSocialSource: vi.fn<
      (id: number, patch: UpdateSocialSourceInput) => Promise<SocialSource>
    >(async (id, patch) => {
      const base = id === 21 ? FEEDBACK_SOURCE : BLUESKY_SOURCE
      return {
        ...base,
        ...(patch.enabled !== undefined ? { enabled: patch.enabled } : {}),
        config: {
          ...base.config,
          ...(patch.voice_scope !== undefined ? { voice_scope: patch.voice_scope } : {}),
          ...(patch.include_reposts !== undefined
            ? { include_reposts: patch.include_reposts }
            : {}),
          ...(patch.include_replies !== undefined
            ? { include_replies: patch.include_replies }
            : {}),
          ...(patch.disabled_sources !== undefined
            ? { disabled_sources: patch.disabled_sources }
            : {}),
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

describe('SocialSettingsPane', () => {
  it('retries failed loads cleanly', async () => {
    const user = userEvent.setup()
    const onLoadSocialSources = vi
      .fn<() => Promise<SocialSourcesResponse>>()
      .mockRejectedValueOnce(new Error('Social service unavailable'))
      .mockResolvedValueOnce({ sources: [BLUESKY_SOURCE], muted_accounts: [] })

    render(<SocialSettingsPane {...makeProps({ onLoadSocialSources })} />)

    expect(await screen.findByRole('alert')).toHaveTextContent('Social service unavailable')
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('@jesse.bsky.social')).toBeInTheDocument()
    expect(onLoadSocialSources).toHaveBeenCalledTimes(2)
  })

  it('connects Feedback in one step with tokenized URL or auto-revealed token field', async () => {
    const user = userEvent.setup()
    const onConnectFeedback = vi
      .fn<(input: ConnectFeedbackInput) => Promise<SocialSource>>()
      .mockRejectedValueOnce(new Error('Feedback token rejected'))
      .mockResolvedValueOnce({ ...FEEDBACK_SOURCE })

    const { container } = render(
      <SocialSettingsPane {...makeProps({ onConnectFeedback })} />,
    )

    const section = await screen.findByRole('region', { name: 'Connect Feedback' })
    const urlInput = within(section).getByLabelText('Feedback URL')
    const submitButton = within(section).getByRole('button', { name: 'Connect Feedback' })

    expect(urlInput).toHaveAttribute(
      'placeholder',
      'https://your-feedback-host/feeds/<token>/all.opml',
    )
    expect(urlInput).toHaveClass('min-h-[44px]')
    expect(submitButton).toHaveClass('min-h-[44px]')
    expect(submitButton).toBeDisabled()

    // Token field starts collapsed behind disclosure button.
    expect(within(section).queryByLabelText('Feed token')).not.toBeInTheDocument()
    expect(
      within(section).getByRole('button', { name: 'Enter feed token separately' }),
    ).toBeInTheDocument()

    // Typing a bare URL without /feeds/<token>/ auto-reveals the Feed token field.
    await user.type(urlInput, 'https://feedback.example:8444')
    const tokenInput = within(section).getByLabelText('Feed token')
    expect(tokenInput).toHaveAttribute('type', 'password')
    expect(tokenInput).toHaveClass('min-h-[44px]')

    // Continuing to a tokenized URL hides the separate token field when token is empty.
    await user.type(urlInput, '/feeds/secret99/all.opml')
    expect(within(section).queryByLabelText('Feed token')).not.toBeInTheDocument()

    await user.type(within(section).getByLabelText('Feedback label'), 'My Feedback')
    await user.click(submitButton)

    // Preserves fields on error.
    expect(await screen.findByRole('alert')).toHaveTextContent('Feedback token rejected')
    expect(urlInput).toHaveValue('https://feedback.example:8444/feeds/secret99/all.opml')

    // Now test bare base URL + manual separate token.
    await user.clear(urlInput)
    await user.type(urlInput, 'https://feedback.example:8444')
    await user.type(within(section).getByLabelText('Feed token'), 'tok-bare')
    await user.click(within(section).getByLabelText('Include replies'))
    await user.click(submitButton)

    expect(onConnectFeedback).toHaveBeenLastCalledWith({
      url: 'https://feedback.example:8444',
      token: 'tok-bare',
      label: 'My Feedback',
      include_reposts: true,
      include_replies: true,
    })

    expect(await screen.findByTestId('social-source-21')).toBeInTheDocument()
    expect(urlInput).toHaveValue('')
    expect(container.textContent).not.toContain('—')
  })

  it('renders connected Feedback card with platform-grouped discovered_sources, updates disabled_sources flatly, and omits dead controls', async () => {
    const user = userEvent.setup()
    const props = makeProps({
      onLoadSocialSources: vi.fn(async () => ({
        sources: [FEEDBACK_SOURCE],
        muted_accounts: [],
      })),
    })

    render(<SocialSettingsPane {...props} />)

    const card = await screen.findByTestId('social-source-21')
    expect(within(card).getByText('Feedback (feedback.example)')).toBeInTheDocument()
    expect(within(card).getByText('https://feedback.example:8444')).toBeInTheDocument()
    expect(within(card).getByText(/Connected · 3 of 4 sources · synced/)).toBeInTheDocument()

    // Grouped by platform headings and showing kinds + stored counts + per-source error.
    expect(within(card).getByRole('heading', { name: 'X' })).toBeInTheDocument()
    expect(within(card).getByRole('heading', { name: 'Threads' })).toBeInTheDocument()
    expect(within(card).getByRole('heading', { name: 'LinkedIn' })).toBeInTheDocument()
    expect(within(card).getByText('553 items')).toBeInTheDocument()
    expect(within(card).getAllByText('following')).toHaveLength(2)
    expect(within(card).getByText('bookmarks')).toBeInTheDocument()
    expect(within(card).getByText('HTTP 429 rate limited')).toBeInTheDocument()

    // No dead Show inline on desktop or Social scope dropdown on Feedback card.
    expect(within(card).queryByLabelText(/Show inline/i)).not.toBeInTheDocument()
    expect(within(card).queryByLabelText('Social scope')).not.toBeInTheDocument()

    const xFollowing = within(card).getByRole('checkbox', { name: /X Following/i })
    const xBookmarks = within(card).getByRole('checkbox', { name: /X Bookmarks/i })
    expect(xFollowing).toBeChecked()
    expect(xBookmarks).not.toBeChecked()

    // Enabling X Bookmarks removes 'x/bookmarks' from disabled_sources.
    await user.click(xBookmarks)
    expect(props.onUpdateSocialSource).toHaveBeenCalledWith(21, {
      disabled_sources: [],
    })

    // Disabling X Following adds 'x/following' to disabled_sources.
    await user.click(xFollowing)
    expect(props.onUpdateSocialSource).toHaveBeenLastCalledWith(21, {
      disabled_sources: ['x/following'],
    })

    // Repost toggle sends flat PATCH field.
    await user.click(within(card).getByLabelText('Include reposts'))
    expect(props.onUpdateSocialSource).toHaveBeenLastCalledWith(21, {
      include_reposts: false,
    })

    // Sync now & confirm disconnect.
    await user.click(within(card).getByRole('button', { name: 'Sync now' }))
    expect(props.onSyncSocialSource).toHaveBeenCalledWith(21)

    await user.click(within(card).getByRole('button', { name: 'Disconnect' }))
    await user.click(within(card).getByRole('button', { name: 'Confirm disconnect' }))
    expect(props.onDisconnectSocialSource).toHaveBeenCalledWith(21)
    await waitFor(() =>
      expect(screen.queryByTestId('social-source-21')).not.toBeInTheDocument(),
    )
  })

  it('connects Bluesky, keeps JSON Feed collapsed inside a details disclosure, unmutes accounts, and handles Escape', async () => {
    const user = userEvent.setup()
    const paneRef = createRef<SocialSettingsPaneHandle>()
    const props = makeProps({
      onLoadSocialSources: vi.fn(async () => ({
        sources: [BLUESKY_SOURCE],
        muted_accounts: [MUTED_ACCOUNT],
      })),
    })

    render(<SocialSettingsPane ref={paneRef} {...props} />)

    const card = await screen.findByTestId('social-source-7')
    await user.selectOptions(within(card).getByLabelText('Social scope'), 'follows_only')
    expect(props.onUpdateSocialSource).toHaveBeenCalledWith(7, {
      voice_scope: 'follows_only',
    })

    // Escape cancels disconnect confirmation before closing parent modal.
    await user.click(within(card).getByRole('button', { name: 'Disconnect' }))
    expect(within(card).getByRole('button', { name: 'Confirm disconnect' })).toBeInTheDocument()
    expect(paneRef.current?.handleEscape()).toBe(true)
    await act(async () => {})
    expect(within(card).queryByRole('button', { name: 'Confirm disconnect' })).not.toBeInTheDocument()
    expect(paneRef.current?.handleEscape()).toBe(false)

    // Generic JSON Feed is tucked inside a closed <details> disclosure by default.
    const jsonSection = screen.getByRole('region', { name: 'Connect JSON Feed' })
    const summary = within(jsonSection).getByText('Connect another JSON Feed 1.1 URL')
    const details = summary.closest('details')
    expect(details).not.toBeNull()
    expect(details).not.toHaveAttribute('open')

    await user.click(summary)
    expect(details).toHaveAttribute('open')
    await user.type(
      within(jsonSection).getByLabelText('JSON Feed URL'),
      'https://social.example/feed.json',
    )
    await user.click(within(jsonSection).getByRole('button', { name: 'Connect JSON Feed' }))
    expect(props.onConnectJSONFeed).toHaveBeenCalledWith({
      feed_url: 'https://social.example/feed.json',
      treat_as_followed: true,
      include_reposts: true,
      include_replies: false,
    })

    // Muted accounts unmute.
    const unmuteBtn = screen.getByRole('button', { name: /Unmute @noisy\.bsky\.social/i })
    await user.click(unmuteBtn)
    expect(props.onSetSocialAccountMuted).toHaveBeenCalledWith(55, false)
    await waitFor(() =>
      expect(screen.queryByText('@noisy.bsky.social')).not.toBeInTheDocument(),
    )
  })
})
