import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { SocialVoice, SocialVoiceRef, StoryVoicesSummary } from '../api/types'
import { StoryVoicesPanel, type StoryVoicesPanelProps } from './StoryVoicesPanel'

function makeVoice(overrides: Partial<SocialVoice> = {}): SocialVoice {
  return {
    post_id: 1,
    account_id: 101,
    platform: 'bluesky',
    remote_id: 'at://did:plc:abc/app.bsky.feed.post/1',
    post_url: 'https://bsky.app/profile/alice.bsky.social/post/1',
    handle: 'alice.bsky.social',
    display_name: 'Alice',
    avatar_url: 'https://cdn.bsky.app/img/avatar/alice.jpg',
    profile_url: 'https://bsky.app/profile/alice.bsky.social',
    is_followed: true,
    text: 'This benchmark detail explains why latency dropped.',
    match_kind: 'link',
    like_count: 14,
    repost_count: 3,
    reply_count: 1,
    quote_count: 0,
    posted_at: '2026-12-07T01:00:00.000Z',
    ...overrides,
  }
}

function makeRef(overrides: Partial<SocialVoiceRef> = {}): SocialVoiceRef {
  return {
    account_id: 201,
    platform: 'bluesky',
    handle: 'bob.bsky.social',
    display_name: 'Bob',
    avatar_url: 'https://cdn.bsky.app/img/avatar/bob.jpg',
    profile_url: 'https://bsky.app/profile/bob.bsky.social',
    post_url: 'https://bsky.app/profile/bob.bsky.social/post/2',
    is_followed: false,
    ...overrides,
  }
}

function renderPanel(overrides: Partial<StoryVoicesPanelProps> = {}) {
  const props: StoryVoicesPanelProps = {
    storyKind: 'cluster',
    storyId: 42,
    voices: {
      total_voices: 1,
      followed_count: 1,
      inline_voices: [makeVoice()],
      also_voices: [],
    },
    ...overrides,
  }
  return render(<StoryVoicesPanel {...props} />)
}

describe('StoryVoicesPanel', () => {
  it('returns null when there are no voices', () => {
    const { container } = renderPanel({
      voices: {
        total_voices: 0,
        followed_count: 0,
        inline_voices: [],
        also_voices: [],
      },
    })
    expect(container.firstChild).toBeNull()
  })

  it('formats count labels for follows-only, singular, and mixed counts', () => {
    const { rerender } = renderPanel({
      voices: {
        total_voices: 1,
        followed_count: 1,
        inline_voices: [makeVoice()],
      },
    })
    expect(screen.getByTestId('story-voices-toggle')).toHaveTextContent('1 voice')

    rerender(
      <StoryVoicesPanel
        storyKind="cluster"
        storyId={42}
        voices={{
          total_voices: 4,
          followed_count: 4,
          inline_voices: [makeVoice()],
        }}
      />,
    )
    expect(screen.getByTestId('story-voices-toggle')).toHaveTextContent('4 voices')
    expect(screen.getByTestId('story-voices-toggle')).not.toHaveTextContent('from follows')

    rerender(
      <StoryVoicesPanel
        storyKind="cluster"
        storyId={42}
        voices={{
          total_voices: 37,
          followed_count: 3,
          inline_voices: [makeVoice()],
        }}
      />,
    )
    expect(screen.getByTestId('story-voices-toggle')).toHaveTextContent(
      '3 from follows · 37 voices',
    )
  })

  it('respects defaultCollapsed, syncs prop changes, and toggles tray', () => {
    const { rerender } = renderPanel({ defaultCollapsed: true })

    const toggle = screen.getByTestId('story-voices-toggle')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(toggle).toHaveClass('min-h-[44px]', 'sm:min-h-[32px]')
    expect(screen.queryByTestId('story-voices-tray')).not.toBeInTheDocument()

    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    const tray = screen.getByTestId('story-voices-tray')
    expect(tray).toHaveClass('border-l-2', 'border-cobalt/40', 'bg-surface/50', 'min-w-0')

    rerender(
      <StoryVoicesPanel
        storyKind="cluster"
        storyId={42}
        defaultCollapsed={false}
        voices={{
          total_voices: 1,
          followed_count: 1,
          inline_voices: [makeVoice()],
        }}
      />,
    )
    expect(screen.getByTestId('story-voices-toggle')).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByTestId('story-voices-tray')).toBeInTheDocument()

    rerender(
      <StoryVoicesPanel
        storyKind="cluster"
        storyId={42}
        defaultCollapsed={true}
        voices={{
          total_voices: 1,
          followed_count: 1,
          inline_voices: [makeVoice()],
        }}
      />,
    )
    expect(screen.getByTestId('story-voices-toggle')).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByTestId('story-voices-tray')).not.toBeInTheDocument()
  })

  it('renders up to 3 inline rows by default with badges, repost context, and initials avatar fallback', () => {
    const voices: StoryVoicesSummary = {
      total_voices: 4,
      followed_count: 2,
      inline_voices: [
        makeVoice({
          post_id: 1,
          account_id: 101,
          handle: 'alice.bsky.social',
          display_name: 'Alice',
          is_followed: true,
          match_kind: 'link',
          reposted_by: ['carol.bsky.social'],
        }),
        makeVoice({
          post_id: 2,
          account_id: 102,
          handle: 'dan.bsky.social',
          display_name: 'Dan',
          avatar_url: '',
          is_followed: true,
          match_kind: 'semantic',
          text: 'Reaction without pasting the link directly.',
        }),
        makeVoice({
          post_id: 3,
          account_id: 103,
          handle: 'erin.bsky.social',
          display_name: 'Erin',
          avatar_url: 'https://cdn.bsky.app/img/avatar/erin.jpg',
          is_followed: false,
          text: 'Third inline voice',
        }),
        makeVoice({
          post_id: 4,
          account_id: 104,
          handle: 'frank.bsky.social',
          display_name: 'Frank',
          is_followed: false,
          text: 'Fourth inline voice hidden until expanded',
        }),
      ],
    }

    const { container } = renderPanel({ voices })

    const tray = screen.getByTestId('story-voices-tray')
    expect(within(tray).getByText('Alice')).toBeInTheDocument()
    expect(within(tray).getByText('Dan')).toBeInTheDocument()
    expect(within(tray).getByText('Erin')).toBeInTheDocument()
    expect(within(tray).queryByText('Frank')).not.toBeInTheDocument()

    expect(within(tray).getAllByText('Following')).toHaveLength(2)
    expect(within(tray).getByText('Discussing')).toBeInTheDocument()
    expect(within(tray).getByText(/Reposted by/)).toHaveTextContent(
      'Reposted by @carol.bsky.social',
    )

    // Initials fallback when avatar_url is empty, plus onError fallback on image
    expect(within(tray).getByText('DA')).toBeInTheDocument()
    const aliceImg = tray.querySelector<HTMLImageElement>(
      'img[src="https://cdn.bsky.app/img/avatar/alice.jpg"]',
    )
    expect(aliceImg).not.toBeNull()
    expect(aliceImg).toHaveAttribute('referrerpolicy', 'no-referrer')
    fireEvent.error(aliceImg as HTMLImageElement)
    expect(within(tray).getByText('AL')).toBeInTheDocument()

    // Top summary pill caps at 3 distinct stacked avatars
    const toggle = screen.getByTestId('story-voices-toggle')
    const stackedAvatars = toggle.querySelectorAll('[data-testid="voice-pill-avatar"]')
    expect(stackedAvatars).toHaveLength(3)
    expect(container.querySelectorAll('a[target="_blank"]')).not.toHaveLength(0)
  })

  it('sanitizes unsafe URLs and renders untrusted strings strictly as text nodes', () => {
    const xss = '<script>alert(1)</script><img src=x onerror=alert(2)>'
    const voices: StoryVoicesSummary = {
      total_voices: 1,
      followed_count: 1,
      inline_voices: [
        makeVoice({
          display_name: `Evil ${xss}`,
          handle: `bad${xss}`,
          text: `Comment ${xss}`,
          quoted_text: `Quoted ${xss}`,
          quoted_author_handle: `q${xss}`,
          reposted_by: [`rep${xss}`],
          post_url: 'javascript:alert(1)',
          profile_url: 'data:text/html,<script>alert(1)</script>',
          avatar_url: 'javascript:alert(2)',
          quoted_url: 'vbscript:msgbox(1)',
        }),
      ],
    }

    const { container } = renderPanel({ voices })

    expect(container.querySelector('script')).toBeNull()
    expect(container.querySelector('a[href^="javascript:"]')).toBeNull()
    expect(container.querySelector('a[href^="data:"]')).toBeNull()
    expect(container.querySelector('a[href^="vbscript:"]')).toBeNull()
    expect(container.querySelector('img[src^="javascript:"]')).toBeNull()
    expect(container.querySelector('img[src="x"]')).toBeNull()

    const tray = screen.getByTestId('story-voices-tray')
    expect(tray).toHaveTextContent(`Evil ${xss}`)
    expect(tray).toHaveTextContent(`Comment ${xss}`)
    expect(tray).toHaveTextContent(`Quoted ${xss}`)
  })

  it('loads all voices on expand, handles loading/error/retry, and toggles Show fewer', async () => {
    let resolveLoad!: (value: StoryVoicesSummary) => void
    const fullSummary: StoryVoicesSummary = {
      total_voices: 6,
      followed_count: 2,
      inline_voices: [
        makeVoice({ post_id: 1, account_id: 101, handle: 'one.bsky.social', text: 'First voice' }),
        makeVoice({ post_id: 2, account_id: 102, handle: 'two.bsky.social', text: 'Second voice' }),
        makeVoice({ post_id: 3, account_id: 103, handle: 'three.bsky.social', text: 'Third voice' }),
        makeVoice({ post_id: 4, account_id: 104, handle: 'four.bsky.social', text: 'Fourth voice' }),
      ],
      also_voices: [
        makeRef({ account_id: 201, handle: 'five.bsky.social' }),
        makeRef({ account_id: 202, handle: 'six.bsky.social' }),
      ],
    }

    const onLoadAllVoices = vi
      .fn<NonNullable<StoryVoicesPanelProps['onLoadAllVoices']>>()
      .mockRejectedValueOnce(new Error('Network offline'))
      .mockImplementationOnce(
        () =>
          new Promise<StoryVoicesSummary>((resolve) => {
            resolveLoad = resolve
          }),
      )

    const initialVoices: StoryVoicesSummary = {
      total_voices: 6,
      followed_count: 2,
      inline_voices: fullSummary.inline_voices!.slice(0, 2),
      also_voices: [
        makeRef({ account_id: 201, handle: 'five.bsky.social' }),
        makeRef({ account_id: 202, handle: 'six.bsky.social' }),
        makeRef({ account_id: 203, handle: 'seven.bsky.social' }),
        makeRef({ account_id: 204, handle: 'eight.bsky.social' }),
      ],
    }

    renderPanel({ voices: initialVoices, onLoadAllVoices })

    expect(screen.getByText('Also on Bluesky:')).toBeInTheDocument()
    expect(screen.getByText('@five.bsky.social')).toBeInTheDocument()
    expect(screen.getByText('@six.bsky.social')).toBeInTheDocument()
    expect(screen.getByText('@seven.bsky.social')).toBeInTheDocument()
    expect(screen.queryByText('@eight.bsky.social')).not.toBeInTheDocument()
    // Total remaining = 6 - 2 = 4; 3 handles shown -> +1 more
    expect(screen.getByText('+1 more')).toBeInTheDocument()

    // First voice commentary is clamped while collapsed
    expect(screen.getByText('First voice')).toHaveClass('line-clamp-2')

    fireEvent.click(screen.getByRole('button', { name: 'All 6 voices' }))
    expect(onLoadAllVoices).toHaveBeenCalledWith('cluster', 42)

    expect(await screen.findByRole('alert')).toHaveTextContent('Network offline')
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(onLoadAllVoices).toHaveBeenCalledWith('cluster', 42, true)
    expect(screen.getByRole('status')).toHaveTextContent('Loading voices...')

    await act(async () => {
      resolveLoad(fullSummary)
    })

    await waitFor(() => {
      expect(screen.getByText('Fourth voice')).toBeInTheDocument()
    })
    expect(screen.getByText('First voice')).not.toHaveClass('line-clamp-2')

    const showFewer = screen.getByRole('button', { name: 'Show fewer' })
    fireEvent.click(showFewer)
    expect(screen.queryByText('Fourth voice')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'All 6 voices' })).toBeInTheDocument()
  })

  it('calls onMuteAccount and hides the muted account locally even from cached expanded summary', async () => {
    const fullSummary: StoryVoicesSummary = {
      total_voices: 2,
      followed_count: 1,
      inline_voices: [
        makeVoice({ post_id: 1, account_id: 101, handle: 'alice.bsky.social', display_name: 'Alice', text: 'Alice take' }),
        makeVoice({ post_id: 2, account_id: 102, handle: 'bob.bsky.social', display_name: 'Bob', is_followed: false, text: 'Bob take' }),
      ],
      also_voices: [],
    }
    const onLoadAllVoices = vi.fn().mockResolvedValue(fullSummary)
    const onMuteAccount = vi.fn().mockResolvedValue(undefined)

    renderPanel({
      voices: {
        total_voices: 2,
        followed_count: 1,
        inline_voices: [fullSummary.inline_voices![0]],
        also_voices: [makeRef({ account_id: 102, handle: 'bob.bsky.social' })],
      },
      onLoadAllVoices,
      onMuteAccount,
    })

    fireEvent.click(screen.getByRole('button', { name: 'All 2 voices' }))
    await waitFor(() => expect(screen.getByText('Bob take')).toBeInTheDocument())

    const muteAlice = screen.getByRole('button', { name: 'Mute @alice.bsky.social' })
    expect(muteAlice).toHaveClass('min-h-[44px]', 'sm:min-h-[28px]')
    fireEvent.click(muteAlice)

    expect(onMuteAccount).toHaveBeenCalledWith(101)
    expect(screen.queryByText('Alice take')).not.toBeInTheDocument()
    expect(screen.getByText('Bob take')).toBeInTheDocument()
  })

  it('rolls back muted state and shows an alert when onMuteAccount rejects', async () => {
    let rejectMute!: (err: Error) => void
    const onMuteAccount = vi
      .fn<NonNullable<StoryVoicesPanelProps['onMuteAccount']>>()
      .mockImplementationOnce(
        () =>
          new Promise<void>((_resolve, reject) => {
            rejectMute = reject
          }),
      )
      .mockResolvedValueOnce(undefined)

    renderPanel({
      voices: {
        total_voices: 2,
        followed_count: 1,
        inline_voices: [
          makeVoice({ post_id: 1, account_id: 101, handle: 'alice.bsky.social', display_name: 'Alice', is_followed: true, text: 'Alice take' }),
          makeVoice({ post_id: 2, account_id: 102, handle: 'bob.bsky.social', display_name: 'Bob', is_followed: false, text: 'Bob take' }),
        ],
        also_voices: [],
      },
      onMuteAccount,
    })

    fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    expect(onMuteAccount).toHaveBeenCalledWith(101)
    expect(screen.queryByText('Alice take')).not.toBeInTheDocument()

    await act(async () => {
      rejectMute(new Error('Mute failed on server'))
    })

    expect(screen.getByText('Alice take')).toBeInTheDocument()
    expect(screen.getByText('Bob take')).toBeInTheDocument()
    expect(screen.getByTestId('story-voices-toggle')).toHaveTextContent('1 from follows · 2 voices')
    expect(screen.getByRole('alert')).toHaveTextContent('Mute failed on server')

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.queryByText('Alice take')).not.toBeInTheDocument()
  })
})
