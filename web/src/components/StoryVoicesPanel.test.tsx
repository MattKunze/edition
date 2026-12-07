import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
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
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-07T03:00:00.000Z'))
  })

  afterEach(() => {
    vi.useRealTimers()
  })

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

  it('renders editorial Reading notes header with followed/total counts and no avatar stack', () => {
    const { rerender } = renderPanel({
      voices: {
        total_voices: 1,
        followed_count: 0,
        inline_voices: [makeVoice({ is_followed: false })],
      },
    })
    const toggle = screen.getByTestId('story-voices-toggle')
    expect(toggle).toHaveTextContent('Reading notes')
    expect(toggle).toHaveTextContent('1 note')
    expect(toggle).not.toHaveTextContent('followed')
    expect(toggle.querySelectorAll('[data-testid="voice-pill-avatar"]')).toHaveLength(0)

    rerender(
      <StoryVoicesPanel
        storyKind="cluster"
        storyId={42}
        voices={{
          total_voices: 4,
          followed_count: 0,
          inline_voices: [makeVoice({ is_followed: false })],
        }}
      />,
    )
    expect(screen.getByTestId('story-voices-toggle')).toHaveTextContent('4 notes')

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
    const updatedToggle = screen.getByTestId('story-voices-toggle')
    expect(within(updatedToggle).getByText('3 followed')).toHaveClass('text-cobalt')
    expect(within(updatedToggle).getByText('37 total')).toHaveClass('text-subtle')
  })

  it('respects defaultCollapsed, syncs prop changes, and toggles cleanly on mobile and desktop', () => {
    const { container, rerender } = renderPanel({ defaultCollapsed: true })

    const section = container.querySelector('section[aria-label="Reading notes"]')
    expect(section).toHaveClass('rounded-lg', 'border', 'border-border-subtle', 'bg-surface/50')
    const toggle = screen.getByTestId('story-voices-toggle')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(toggle).toHaveClass('min-h-[44px]', 'sm:min-h-[40px]')
    expect(toggle.querySelector('svg')).not.toHaveClass('rotate-180')
    expect(screen.queryByTestId('story-voices-tray')).not.toBeInTheDocument()

    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(toggle.querySelector('svg')).toHaveClass('rotate-180')
    const tray = screen.getByTestId('story-voices-tray')
    expect(tray).toHaveClass('border-t', 'border-border-subtle')
    expect(tray).not.toHaveClass('border-l-2')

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
    fireEvent.click(screen.getByTestId('story-voices-toggle'))
    expect(screen.getByTestId('story-voices-toggle')).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByTestId('story-voices-tray')).not.toBeInTheDocument()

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

  it('renders up to 3 timeline-ruled notes with dots, provenance verbs, platform, relative time, and monogram fallback', () => {
    const voices: StoryVoicesSummary = {
      total_voices: 4,
      followed_count: 2,
      inline_voices: [
        makeVoice({
          post_id: 1,
          account_id: 101,
          platform: 'bluesky',
          handle: 'alice.bsky.social',
          display_name: 'Alice',
          is_followed: true,
          match_kind: 'link',
          reposted_by: ['carol.bsky.social'],
          posted_at: '2026-12-07T01:00:00.000Z',
        }),
        makeVoice({
          post_id: 2,
          account_id: 102,
          platform: 'bluesky',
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
          platform: 'mastodon',
          handle: 'erin@mastodon.social',
          display_name: 'Erin',
          avatar_url: 'https://cdn.bsky.app/img/avatar/erin.jpg',
          is_followed: false,
          match_kind: 'quote_link',
          text: 'Third inline note',
        }),
        makeVoice({
          post_id: 4,
          account_id: 104,
          handle: 'frank.bsky.social',
          display_name: 'Frank',
          is_followed: false,
          text: 'Fourth inline note hidden until expanded',
        }),
      ],
    }

    const { container } = renderPanel({ voices })

    const tray = screen.getByTestId('story-voices-tray')
    const list = tray.querySelector('ol')
    expect(list).toHaveClass('ml-3.5', 'border-l', 'border-border', 'pl-4', 'pr-3.5', 'py-2')
    expect(within(tray).getByText('Alice')).toHaveClass('text-cobalt')
    expect(within(tray).getByText('Dan')).toHaveClass('text-cobalt')
    expect(within(tray).getByText('Erin')).toHaveClass('text-ink')
    expect(within(tray).queryByText('Frank')).not.toBeInTheDocument()

    expect(within(tray).getAllByTitle('You follow')).toHaveLength(2)
    expect(within(tray).getByTitle('Wider network')).toHaveClass('border-subtle', 'bg-canvas')
    expect(within(tray).getAllByTitle('You follow')[0]).toHaveClass('bg-cobalt')

    expect(within(tray).getByText('linked it')).toHaveClass('font-serif', 'italic')
    expect(within(tray).getByText('discussing it')).toHaveClass('font-serif', 'italic')
    expect(within(tray).getByText('quoted it')).toHaveClass('font-serif', 'italic')
    expect(within(tray).getAllByText(/Bluesky/)).toHaveLength(2)
    expect(within(tray).getByText(/Mastodon/)).toBeInTheDocument()
    const firstTime = within(tray).getAllByText('2h')[0]
    expect(firstTime).toHaveClass('tabular-nums', 'text-subtle')
    expect(firstTime.parentElement).toHaveClass('ml-auto', 'flex', 'shrink-0')
    expect(within(tray).getByText(/Reposted by/)).toHaveTextContent('Reposted by @carol.bsky.social')

    const daInitials = within(tray).getByText('DA')
    expect(daInitials).toHaveClass('bg-surface-hover', 'text-subtle')
    const aliceImg = tray.querySelector<HTMLImageElement>(
      'img[src="https://cdn.bsky.app/img/avatar/alice.jpg"]',
    )
    expect(aliceImg).not.toBeNull()
    expect(aliceImg).toHaveAttribute('referrerpolicy', 'no-referrer')
    fireEvent.error(aliceImg as HTMLImageElement)
    expect(within(tray).getByText('AL')).toBeInTheDocument()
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

  it('renders serif corroboration line without avatars and loads all notes with loading, retry, and Show fewer', async () => {
    vi.useRealTimers()
    let resolveLoad!: (value: StoryVoicesSummary) => void
    const fullSummary: StoryVoicesSummary = {
      total_voices: 6,
      followed_count: 2,
      inline_voices: [
        makeVoice({ post_id: 1, account_id: 101, handle: 'one.bsky.social', text: 'First note' }),
        makeVoice({ post_id: 2, account_id: 102, handle: 'two.bsky.social', text: 'Second note' }),
        makeVoice({ post_id: 3, account_id: 103, handle: 'three.bsky.social', text: 'Third note' }),
        makeVoice({ post_id: 4, account_id: 104, handle: 'four.bsky.social', text: 'Fourth note' }),
      ],
      also_voices: [
        makeRef({ account_id: 201, display_name: 'Carol Lin', handle: 'carol.bsky.social' }),
        makeRef({ account_id: 202, display_name: 'Dan Park', handle: 'danp.bsky.social' }),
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
        makeRef({ account_id: 201, display_name: 'Carol Lin', handle: 'carol.bsky.social' }),
        makeRef({ account_id: 202, display_name: 'Dan Park', handle: 'danp.bsky.social' }),
        makeRef({ account_id: 203, display_name: 'Erin Kim', handle: 'erin.bsky.social' }),
        makeRef({ account_id: 204, display_name: 'Frank Wu', handle: 'frank.bsky.social' }),
      ],
    }

    renderPanel({ voices: initialVoices, onLoadAllVoices })

    const tray = screen.getByTestId('story-voices-tray')
    expect(tray).toHaveTextContent('Also passed along by Carol Lin, Dan Park, and 2 others.')
    expect(screen.getByText('Carol Lin').closest('strong')).toHaveClass('font-sans', 'not-italic', 'font-semibold', 'text-ink')
    expect(screen.queryByText('Also on Bluesky:')).not.toBeInTheDocument()
    expect(tray.querySelectorAll('img')).toHaveLength(2)

    expect(screen.getByText('First note').closest('a')).toHaveClass('line-clamp-2', 'font-serif', 'italic')

    fireEvent.click(screen.getByRole('button', { name: 'Show all 6 notes' }))
    expect(onLoadAllVoices).toHaveBeenCalledWith('cluster', 42)

    expect(await screen.findByRole('alert')).toHaveTextContent('Network offline')
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(onLoadAllVoices).toHaveBeenCalledWith('cluster', 42, true)
    expect(screen.getByRole('status')).toHaveTextContent('Loading notes...')

    await act(async () => {
      resolveLoad(fullSummary)
    })

    await waitFor(() => {
      expect(screen.getByText('Fourth note')).toBeInTheDocument()
    })
    expect(screen.getByText('First note').closest('a')).not.toHaveClass('line-clamp-2')
    expect(tray).toHaveTextContent('Also passed along by Carol Lin and Dan Park.')

    const showFewer = screen.getByRole('button', { name: 'Show fewer' })
    fireEvent.click(showFewer)
    expect(screen.queryByText('Fourth note')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Show all 6 notes' })).toBeInTheDocument()
  })

  it('expands full corroboration list when Show all notes is active', () => {
    const voices: StoryVoicesSummary = {
      total_voices: 5,
      followed_count: 1,
      inline_voices: [makeVoice({ post_id: 1, account_id: 101, display_name: 'Alice' })],
      also_voices: [
        makeRef({ account_id: 201, display_name: 'Carol Lin', handle: 'carol.bsky.social' }),
        makeRef({ account_id: 202, display_name: 'Dan Park', handle: 'danp.bsky.social' }),
        makeRef({ account_id: 203, display_name: 'Erin Kim', handle: 'erin.bsky.social' }),
        makeRef({ account_id: 204, display_name: 'Frank Wu', handle: 'frank.bsky.social' }),
      ],
    }

    renderPanel({ voices })

    const tray = screen.getByTestId('story-voices-tray')
    expect(tray).toHaveTextContent('Also passed along by Carol Lin, Dan Park, and 2 others.')
    fireEvent.click(screen.getByRole('button', { name: 'Show all 5 notes' }))
    expect(tray).toHaveTextContent('Also passed along by Carol Lin, Dan Park, Erin Kim, and Frank Wu.')
  })

  it('shows inline Mute confirmation with reversible Undo even when last note is muted', async () => {
    vi.useRealTimers()
    const onMuteAccount = vi.fn().mockResolvedValue(undefined)
    const onUnmuteAccount = vi.fn().mockResolvedValue(undefined)

    renderPanel({
      voices: {
        total_voices: 1,
        followed_count: 1,
        inline_voices: [
          makeVoice({ post_id: 1, account_id: 101, handle: 'alice.bsky.social', display_name: 'Alice', text: 'Alice take' }),
        ],
        also_voices: [],
      },
      onMuteAccount,
      onUnmuteAccount,
    })

    const muteAlice = screen.getByRole('button', { name: 'Mute @alice.bsky.social' })
    expect(muteAlice).toHaveClass('min-h-[44px]', 'sm:min-h-[26px]')
    fireEvent.click(muteAlice)

    expect(onMuteAccount).toHaveBeenCalledWith(101)
    expect(screen.queryByText('Alice take')).not.toBeInTheDocument()
    expect(screen.getByText("Muted Alice. Their notes won't appear on stories.")).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    await waitFor(() => expect(onUnmuteAccount).toHaveBeenCalledWith(101))
    expect(screen.queryByText("Muted Alice. Their notes won't appear on stories.")).not.toBeInTheDocument()
    expect(screen.getByText('Alice take')).toBeInTheDocument()
  })

  it('restores inline Mute confirmation and shows alert when onUnmuteAccount rejects', async () => {
    vi.useRealTimers()
    const onMuteAccount = vi.fn().mockResolvedValue(undefined)
    const onUnmuteAccount = vi.fn().mockRejectedValueOnce(new Error('Unmute failed'))

    renderPanel({
      voices: {
        total_voices: 1,
        followed_count: 1,
        inline_voices: [
          makeVoice({ post_id: 1, account_id: 101, handle: 'alice.bsky.social', display_name: 'Alice', text: 'Alice take' }),
        ],
        also_voices: [],
      },
      onMuteAccount,
      onUnmuteAccount,
    })

    fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Unmute failed')
    expect(screen.queryByText('Alice take')).not.toBeInTheDocument()
    expect(screen.getByText("Muted Alice. Their notes won't appear on stories.")).toBeInTheDocument()
  })

  it('calls onMuteAccount and hides the muted account locally even from cached expanded summary', async () => {
    vi.useRealTimers()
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

    fireEvent.click(screen.getByRole('button', { name: 'Show all 2 notes' }))
    await waitFor(() => expect(screen.getByText('Bob take')).toBeInTheDocument())

    fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    expect(onMuteAccount).toHaveBeenCalledWith(101)
    expect(screen.queryByText('Alice take')).not.toBeInTheDocument()
    expect(screen.getByText('Bob take')).toBeInTheDocument()
    expect(screen.getByText("Muted Alice. Their notes won't appear on stories.")).toBeInTheDocument()
  })

  it('rolls back muted state and shows an alert when onMuteAccount rejects', async () => {
    vi.useRealTimers()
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
    expect(screen.queryByText("Muted Alice. Their notes won't appear on stories.")).not.toBeInTheDocument()
    const toggle = screen.getByTestId('story-voices-toggle')
    expect(within(toggle).getByText('1 followed')).toBeInTheDocument()
    expect(within(toggle).getByText('2 total')).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('Mute failed on server')

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.queryByText('Alice take')).not.toBeInTheDocument()
  })

  it('clears Undo banner and shows alert when onMuteAccount resolves false without throwing', async () => {
    vi.useRealTimers()
    const onMuteAccount = vi.fn().mockResolvedValue(false)

    renderPanel({
      voices: {
        total_voices: 1,
        followed_count: 1,
        inline_voices: [makeVoice({ account_id: 101, display_name: 'Alice', text: 'Alice take' })],
      },
      onMuteAccount,
    })

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    })

    expect(screen.getByRole('alert')).toHaveTextContent('Could not mute account.')
    expect(screen.queryByText("Muted Alice. Their notes won't appear on stories.")).not.toBeInTheDocument()
    expect(screen.getByText('Alice take')).toBeInTheDocument()
  })

  it('keeps inline Undo banner mounted and shows alert when onUnmuteAccount resolves false', async () => {
    vi.useRealTimers()
    const onMuteAccount = vi.fn().mockResolvedValue(true)
    const onUnmuteAccount = vi.fn().mockResolvedValue(false)

    renderPanel({
      voices: {
        total_voices: 1,
        followed_count: 1,
        inline_voices: [makeVoice({ account_id: 101, display_name: 'Alice', text: 'Alice take' })],
      },
      onMuteAccount,
      onUnmuteAccount,
    })

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    })
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    })

    expect(screen.getByRole('alert')).toHaveTextContent('Could not unmute account.')
    expect(screen.getByText("Muted Alice. Their notes won't appear on stories.")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Undo' })).toBeInTheDocument()
  })

  it('ignores stale onLoadAllVoices responses after storyId changes', async () => {
    vi.useRealTimers()
    let resolveStale!: (value: StoryVoicesSummary) => void
    const onLoadAllVoices = vi.fn(
      () =>
        new Promise<StoryVoicesSummary>((resolve) => {
          resolveStale = resolve
        }),
    )

    const { rerender } = renderPanel({
      storyId: 42,
      voices: {
        total_voices: 4,
        followed_count: 1,
        inline_voices: [makeVoice({ post_id: 1, display_name: 'Alice', text: 'Story 42 note' })],
        also_voices: [makeRef({ account_id: 201, display_name: 'Bob' })],
      },
      onLoadAllVoices,
    })

    fireEvent.click(screen.getByRole('button', { name: 'Show all 4 notes' }))

    rerender(
      <StoryVoicesPanel
        storyKind="cluster"
        storyId={99}
        voices={{
          total_voices: 1,
          followed_count: 1,
          inline_voices: [makeVoice({ post_id: 99, display_name: 'Zoe', text: 'Story 99 note' })],
        }}
        onLoadAllVoices={onLoadAllVoices}
      />,
    )

    await act(async () => {
      resolveStale({
        total_voices: 4,
        followed_count: 1,
        inline_voices: [makeVoice({ post_id: 77, display_name: 'Stale Author', text: 'Stale note from 42' })],
      })
    })

    expect(screen.getByText('Story 99 note')).toBeInTheDocument()
    expect(screen.queryByText('Stale note from 42')).not.toBeInTheDocument()
  })

  it('exposes sr-only follow labels, singular footer, 44px Retry target, wrapping corroboration, and emoji initials', async () => {
    vi.useRealTimers()
    const onLoadAllVoices = vi.fn().mockRejectedValueOnce(new Error('Offline'))

    const { rerender } = renderPanel({
      voices: {
        total_voices: 1,
        followed_count: 0,
        inline_voices: [],
        also_voices: [makeRef({ account_id: 301, display_name: '', handle: 'very-long-unbroken-handle.example.bsky.social' })],
      },
      onLoadAllVoices,
    })

    expect(screen.getByTestId('story-voices-toggle')).toHaveClass('focus-visible:-outline-offset-2')
    const corroboration = screen.getByText(/Also passed along by/).closest('p')
    expect(corroboration).toHaveClass('min-w-0', 'break-words')

    const showOne = screen.getByRole('button', { name: 'Show all 1 note' })
    fireEvent.click(showOne)
    const retry = await screen.findByRole('button', { name: 'Retry' })
    expect(retry).toHaveClass('min-h-[44px]', 'sm:min-h-[28px]')

    rerender(
      <StoryVoicesPanel
        storyKind="cluster"
        storyId={77}
        voices={{
          total_voices: 2,
          followed_count: 1,
          inline_voices: [
            makeVoice({ post_id: 11, account_id: 111, display_name: '🦊 Fox', avatar_url: '', is_followed: true }),
            makeVoice({ post_id: 12, account_id: 112, display_name: 'Nora', avatar_url: '', is_followed: false }),
          ],
        }}
      />,
    )

    expect(screen.getByText('(you follow)')).toHaveClass('sr-only')
    expect(screen.getByText('(wider network)')).toHaveClass('sr-only')
    expect(screen.getByText('🦊F')).toBeInTheDocument()
  })
})
