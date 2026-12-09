import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Article, SocialVoice, SocialVoiceRef, StoryVoicesSummary } from '../api/types'
import { StoryContextPanel, type StoryContextPanelProps } from './StoryContextPanel'
import { SubArticleRow } from './SubArticleRow'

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

function makeArticle(overrides: Partial<Article> = {}): Article {
  return {
    id: 501,
    feed_id: 10,
    feed_title: 'Ars Technica',
    guid: 'guid-501',
    url: 'https://arstechnica.com/story/501',
    title: 'Member Article Headline',
    snippet: 'Brief member article excerpt.',
    published_at: '2026-12-07T01:00:00.000Z',
    fetched_at: '2026-12-07T01:05:00.000Z',
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0,
    feedback_value: 0,
    topics: [],
    ...overrides,
  }
}

function renderPanel(overrides: Partial<StoryContextPanelProps> = {}) {
  const props: StoryContextPanelProps = {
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
  return render(<StoryContextPanel {...props} />)
}

describe('StoryContextPanel', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-07T03:00:00.000Z'))
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('returns null when articleCount is omitted or zero and voices are empty', () => {
    const { container, rerender } = renderPanel({
      articleCount: 0,
      voices: {
        total_voices: 0,
        followed_count: 0,
        inline_voices: [],
        also_voices: [],
      },
    })
    expect(container.firstChild).toBeNull()

    rerender(<StoryContextPanel storyKind="article" storyId={42} />)
    expect(container.firstChild).toBeNull()
  })

  it('renders Articles-only mode with adaptive counts, controlled open state, and no inner kickers or posts footer', () => {
    const onToggleOpen = vi.fn()
    const { container, rerender } = renderPanel({
      articleCount: 2,
      articlesContent: <ol><li>Article One</li><li>Article Two</li></ol>,
      voices: undefined,
      open: false,
      onToggleOpen,
    })

    const section = container.querySelector('section[aria-label="Articles"]')
    expect(section).toHaveClass('rounded-lg', 'border', 'border-border-subtle', 'bg-surface/50')
    const toggle = screen.getByTestId('story-context-toggle')
    expect(toggle).toHaveTextContent('Articles')
    expect(toggle).toHaveTextContent('2 articles')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(toggle).toHaveClass('min-h-[44px]', 'sm:min-h-[40px]', 'focus-visible:-outline-offset-2')
    expect(screen.queryByTestId('story-context-tray')).not.toBeInTheDocument()

    fireEvent.click(toggle)
    expect(onToggleOpen).toHaveBeenCalledTimes(1)
    expect(screen.queryByTestId('story-context-tray')).not.toBeInTheDocument()

    rerender(
      <StoryContextPanel
        storyKind="cluster"
        storyId={42}
        articleCount={1}
        articlesContent={<ol><li>Solo Member Article</li></ol>}
        voices={{ total_voices: 0, followed_count: 0, inline_voices: [], also_voices: [] }}
        open={true}
        onToggleOpen={onToggleOpen}
      />,
    )

    expect(screen.getByTestId('story-context-toggle')).toHaveTextContent('1 article')
    expect(screen.getByTestId('story-context-toggle')).toHaveAttribute('aria-expanded', 'true')
    const tray = screen.getByTestId('story-context-tray')
    expect(tray).toHaveClass('border-t', 'border-border-subtle')
    expect(within(tray).getByText('Solo Member Article')).toBeInTheDocument()
    expect(within(tray).queryByRole('heading')).not.toBeInTheDocument()
    expect(within(tray).queryByRole('button', { name: /Show all/ })).not.toBeInTheDocument()
  })

  it('renders Social-only mode with adaptive post counts and syncs defaultCollapsed', () => {
    const { container, rerender } = renderPanel({
      storyKind: 'article',
      articleCount: 0,
      defaultCollapsed: true,
      voices: {
        total_voices: 1,
        followed_count: 0,
        inline_voices: [makeVoice({ is_followed: false })],
      },
    })

    expect(container.querySelector('section[aria-label="Social"]')).toBeInTheDocument()
    const toggle = screen.getByTestId('story-context-toggle')
    expect(toggle).toHaveTextContent('Social')
    expect(toggle).toHaveTextContent('1 post')
    expect(toggle).not.toHaveTextContent('followed')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByTestId('story-context-tray')).not.toBeInTheDocument()

    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    const tray = screen.getByTestId('story-context-tray')
    expect(within(tray).queryByRole('heading')).not.toBeInTheDocument()

    rerender(
      <StoryContextPanel
        storyKind="article"
        storyId={42}
        defaultCollapsed={false}
        voices={{
          total_voices: 5,
          followed_count: 2,
          inline_voices: [makeVoice()],
        }}
      />,
    )
    const updatedToggle = screen.getByTestId('story-context-toggle')
    expect(within(updatedToggle).getByText('2 followed')).toHaveClass('text-cobalt')
    expect(within(updatedToggle).getByText('5 posts')).toHaveClass('text-subtle')
    expect(updatedToggle).toHaveAttribute('aria-expanded', 'true')

    fireEvent.click(updatedToggle)
    expect(updatedToggle).toHaveAttribute('aria-expanded', 'false')

    rerender(
      <StoryContextPanel
        storyKind="article"
        storyId={42}
        defaultCollapsed={true}
        voices={{
          total_voices: 4,
          followed_count: 0,
          inline_voices: [makeVoice({ is_followed: false })],
        }}
      />,
    )
    expect(screen.getByTestId('story-context-toggle')).toHaveTextContent('4 posts')
    expect(screen.getByTestId('story-context-toggle')).toHaveAttribute('aria-expanded', 'false')
  })

  it('renders combined Articles & social mode with wrapping header counts and inner uppercase kickers', () => {
    const { container, rerender } = renderPanel({
      articleCount: 3,
      articlesContent: <ol><li>Member Report</li></ol>,
      voices: {
        total_voices: 5,
        followed_count: 2,
        inline_voices: [makeVoice()],
      },
    })

    expect(container.querySelector('section[aria-label="Articles & social"]')).toBeInTheDocument()
    const toggle = screen.getByTestId('story-context-toggle')
    expect(toggle).toHaveClass('flex-wrap')
    expect(toggle).toHaveTextContent('Articles & social')
    expect(within(toggle).getByText('3 articles')).toHaveClass('text-subtle')
    expect(within(toggle).getByText('2 followed')).toHaveClass('text-cobalt')
    expect(within(toggle).getByText('5 posts')).toHaveClass('text-subtle')

    const tray = screen.getByTestId('story-context-tray')
    const articlesHeading = within(tray).getByRole('heading', { name: 'Articles' })
    const socialHeading = within(tray).getByRole('heading', { name: 'Social' })
    expect(articlesHeading).toHaveClass('text-[10.5px]', 'font-semibold', 'uppercase', 'tracking-[0.08em]', 'text-subtle')
    expect(socialHeading).toHaveClass('text-[10.5px]', 'font-semibold', 'uppercase', 'tracking-[0.08em]', 'text-subtle')
    expect(socialHeading.parentElement).toHaveClass('border-t', 'border-border-subtle')
    expect(within(tray).getByText('Member Report')).toBeInTheDocument()
    expect(within(tray).getByText('This benchmark detail explains why latency dropped.')).toBeInTheDocument()

    rerender(
      <StoryContextPanel
        storyKind="cluster"
        storyId={42}
        articleCount={3}
        articlesContent={<ol><li>Member Report</li></ol>}
        voices={{
          total_voices: 5,
          followed_count: 0,
          inline_voices: [makeVoice({ is_followed: false })],
        }}
      />,
    )
    const toggleNoFollows = screen.getByTestId('story-context-toggle')
    expect(toggleNoFollows).toHaveTextContent('3 articles')
    expect(toggleNoFollows).toHaveTextContent('5 posts')
    expect(toggleNoFollows).not.toHaveTextContent('followed')
  })

  it('renders up to 3 timeline-ruled posts with dots, sr-only labels, provenance verbs, platform, age, and monogram fallback', () => {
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
          display_name: '🦊 Fox',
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
          quoted_text: 'Original claim',
          quoted_author_handle: 'author.bsky.social',
          quoted_url: 'https://bsky.app/profile/author.bsky.social/post/9',
          text: 'Third inline post',
        }),
        makeVoice({
          post_id: 4,
          account_id: 104,
          handle: 'frank.bsky.social',
          display_name: 'Frank',
          is_followed: false,
          text: 'Fourth inline post hidden until expanded',
        }),
      ],
    }

    const { container } = renderPanel({ voices })
    const tray = screen.getByTestId('story-context-tray')
    const list = tray.querySelector('ol')
    expect(list).toHaveClass('ml-3.5', 'border-l', 'border-border', 'pl-4', 'pr-3.5', 'py-2')

    expect(within(tray).getByText('Alice')).toHaveClass('text-cobalt')
    expect(within(tray).getByText('🦊 Fox')).toHaveClass('text-cobalt')
    expect(within(tray).getByText('Erin')).toHaveClass('text-ink')
    expect(within(tray).queryByText('Frank')).not.toBeInTheDocument()

    expect(within(tray).getAllByTitle('You follow')).toHaveLength(2)
    expect(within(tray).getAllByTitle('You follow')[0]).toHaveClass('bg-cobalt')
    expect(within(tray).getByTitle('Wider network')).toHaveClass('border-[1.5px]', 'border-subtle', 'bg-canvas')
    expect(within(tray).getAllByText('(you follow)')).toHaveLength(2)
    expect(within(tray).getAllByText('(you follow)')[0]).toHaveClass('sr-only')
    expect(within(tray).getByText('(wider network)')).toHaveClass('sr-only')

    expect(within(tray).getByText('linked it')).toHaveClass('font-serif', 'italic')
    expect(within(tray).getByText('discussing it')).toHaveClass('font-serif', 'italic')
    expect(within(tray).getByText('quoted it')).toHaveClass('font-serif', 'italic')
    expect(within(tray).getAllByText(/Bluesky/)).toHaveLength(2)
    expect(within(tray).getByText(/Mastodon/)).toBeInTheDocument()

    const firstTime = within(tray).getAllByText('2h')[0]
    expect(firstTime).toHaveClass('tabular-nums', 'text-subtle')
    expect(firstTime.parentElement).toHaveClass('ml-auto', 'flex', 'shrink-0')
    expect(within(tray).getByRole('button', { name: 'Mute @alice.bsky.social' })).toHaveClass('min-h-[44px]', '-my-2.5', 'sm:my-0', 'sm:min-h-[26px]')
    expect(within(tray).getByText(/Reposted by/)).toHaveTextContent('Reposted by @carol.bsky.social')
    expect(within(tray).getByText('Original claim')).toBeInTheDocument()

    expect(within(tray).getByText('🦊F')).toHaveClass('bg-surface-hover', 'text-subtle')
    const aliceImg = tray.querySelector<HTMLImageElement>('img[src="https://cdn.bsky.app/img/avatar/alice.jpg"]')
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

    const tray = screen.getByTestId('story-context-tray')
    expect(tray).toHaveTextContent(`Evil ${xss}`)
    expect(tray).toHaveTextContent(`Comment ${xss}`)
    expect(tray).toHaveTextContent(`Quoted ${xss}`)
  })

  it('renders wrapping corroboration line, loads all posts with Retry, and ignores stale story responses', async () => {
    vi.useRealTimers()
    let resolveLoad!: (value: StoryVoicesSummary) => void
    const fullSummary: StoryVoicesSummary = {
      total_voices: 6,
      followed_count: 2,
      inline_voices: [
        makeVoice({ post_id: 1, account_id: 101, handle: 'one.bsky.social', text: 'First post' }),
        makeVoice({ post_id: 2, account_id: 102, handle: 'two.bsky.social', text: 'Second post' }),
        makeVoice({ post_id: 3, account_id: 103, handle: 'three.bsky.social', text: 'Third post' }),
        makeVoice({ post_id: 4, account_id: 104, handle: 'four.bsky.social', text: 'Fourth post' }),
      ],
      also_voices: [
        makeRef({ account_id: 201, display_name: '', handle: 'very-long-unbroken-handle.example.bsky.social' }),
        makeRef({ account_id: 202, display_name: 'Dan Park', handle: 'danp.bsky.social' }),
      ],
    }

    const onLoadAllVoices = vi
      .fn<NonNullable<StoryContextPanelProps['onLoadAllVoices']>>()
      .mockRejectedValueOnce(new Error('Network offline'))
      .mockImplementationOnce(() => new Promise<StoryVoicesSummary>((resolve) => { resolveLoad = resolve }))
      .mockImplementationOnce(() => new Promise<StoryVoicesSummary>((resolve) => { resolveLoad = resolve }))

    const initialVoices: StoryVoicesSummary = {
      total_voices: 6,
      followed_count: 2,
      inline_voices: fullSummary.inline_voices!.slice(0, 2),
      also_voices: [
        makeRef({ account_id: 201, display_name: '', handle: 'very-long-unbroken-handle.example.bsky.social' }),
        makeRef({ account_id: 202, display_name: 'Dan Park', handle: 'danp.bsky.social' }),
        makeRef({ account_id: 203, display_name: 'Erin Kim', handle: 'erin.bsky.social' }),
        makeRef({ account_id: 204, display_name: 'Frank Wu', handle: 'frank.bsky.social' }),
      ],
    }

    const { rerender } = renderPanel({ voices: initialVoices, onLoadAllVoices })

    const tray = screen.getByTestId('story-context-tray')
    const corroboration = within(tray).getByText(/Also passed along by/).closest('p')
    expect(corroboration).toHaveClass('min-w-0', 'break-words')
    expect(corroboration).toHaveTextContent('Also passed along by @very-long-unbroken-handle.example.bsky.social, Dan Park, and 2 others.')
    expect(within(tray).getByText('@very-long-unbroken-handle.example.bsky.social').closest('strong')).toHaveClass('break-all')

    fireEvent.click(screen.getByRole('button', { name: 'Show all 6 posts' }))
    expect(onLoadAllVoices).toHaveBeenCalledWith('cluster', 42)
    expect(await screen.findByRole('alert')).toHaveTextContent('Network offline')

    const retry = screen.getByRole('button', { name: 'Retry' })
    expect(retry).toHaveClass('min-h-[44px]', 'sm:min-h-[28px]')
    fireEvent.click(retry)
    expect(onLoadAllVoices).toHaveBeenCalledWith('cluster', 42, true)
    expect(screen.getByRole('status')).toHaveTextContent('Loading posts...')

    await act(async () => { resolveLoad(fullSummary) })
    await waitFor(() => expect(screen.getByText('Fourth post')).toBeInTheDocument())
    expect(screen.getByText('First post').closest('a')).not.toHaveClass('line-clamp-2')
    expect(tray).toHaveTextContent('Also passed along by @very-long-unbroken-handle.example.bsky.social and Dan Park.')

    fireEvent.click(screen.getByRole('button', { name: 'Show fewer' }))
    expect(screen.queryByText('Fourth post')).not.toBeInTheDocument()

    // Singular footer button and fetchGenRef story-switch guard
    rerender(
      <StoryContextPanel
        storyKind="cluster"
        storyId={43}
        voices={{
          total_voices: 1,
          followed_count: 0,
          inline_voices: [],
          also_voices: [makeRef({ account_id: 301, display_name: 'Solo Ref' })],
        }}
        onLoadAllVoices={onLoadAllVoices}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Show all 1 post' }))

    rerender(
      <StoryContextPanel
        storyKind="cluster"
        storyId={99}
        voices={{
          total_voices: 1,
          followed_count: 1,
          inline_voices: [makeVoice({ post_id: 99, display_name: 'Zoe', text: 'Story 99 post' })],
        }}
        onLoadAllVoices={onLoadAllVoices}
      />,
    )
    await act(async () => {
      resolveLoad({
        total_voices: 4,
        followed_count: 1,
        inline_voices: [makeVoice({ post_id: 77, display_name: 'Stale Author', text: 'Stale post from 43' })],
      })
    })
    expect(screen.getByText('Story 99 post')).toBeInTheDocument()
    expect(screen.queryByText('Stale post from 43')).not.toBeInTheDocument()
  })

  it('expands full corroboration list when Show all posts is active', () => {
    renderPanel({
      voices: {
        total_voices: 5,
        followed_count: 1,
        inline_voices: [makeVoice({ post_id: 1, account_id: 101, display_name: 'Alice' })],
        also_voices: [
          makeRef({ account_id: 201, display_name: 'Carol Lin', handle: 'carol.bsky.social' }),
          makeRef({ account_id: 202, display_name: 'Dan Park', handle: 'danp.bsky.social' }),
          makeRef({ account_id: 203, display_name: 'Erin Kim', handle: 'erin.bsky.social' }),
          makeRef({ account_id: 204, display_name: 'Frank Wu', handle: 'frank.bsky.social' }),
        ],
      },
    })

    const tray = screen.getByTestId('story-context-tray')
    expect(tray).toHaveTextContent('Also passed along by Carol Lin, Dan Park, and 2 others.')
    fireEvent.click(screen.getByRole('button', { name: 'Show all 5 posts' }))
    expect(tray).toHaveTextContent('Also passed along by Carol Lin, Dan Park, Erin Kim, and Frank Wu.')
  })

  it('hides muted account locally from cached expanded summary and ignores stale mute rejection after storyId changes', async () => {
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
    let rejectMute!: (err: Error) => void
    const onLoadAllVoices = vi.fn().mockResolvedValue(fullSummary)
    const onMuteAccount = vi
      .fn<NonNullable<StoryContextPanelProps['onMuteAccount']>>()
      .mockResolvedValueOnce(undefined)
      .mockImplementationOnce(() => new Promise<void>((_resolve, reject) => { rejectMute = reject }))

    const { rerender } = renderPanel({
      storyId: 42,
      voices: {
        total_voices: 2,
        followed_count: 1,
        inline_voices: [fullSummary.inline_voices![0]],
        also_voices: [makeRef({ account_id: 102, handle: 'bob.bsky.social' })],
      },
      onLoadAllVoices,
      onMuteAccount,
    })

    fireEvent.click(screen.getByRole('button', { name: 'Show all 2 posts' }))
    await waitFor(() => expect(screen.getByText('Bob take')).toBeInTheDocument())

    fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    expect(screen.queryByText('Alice take')).not.toBeInTheDocument()
    expect(screen.getByText('Bob take')).toBeInTheDocument()
    expect(screen.getByText("Muted Alice. Their posts won't appear on stories.")).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Mute @bob.bsky.social' }))
    rerender(<StoryContextPanel storyKind="cluster" storyId={99} voices={{ total_voices: 1, followed_count: 1, inline_voices: [makeVoice({ post_id: 9, account_id: 109, display_name: 'Nora', text: 'Nora take' })] }} />)
    await act(async () => { rejectMute(new Error('Stale mute failure')) })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByText('Nora take')).toBeInTheDocument()
  })

  it('keeps inline Undo banner beneath articles when muting last social post on a clustered story', async () => {
    vi.useRealTimers()
    const onMuteAccount = vi.fn().mockResolvedValue(true)
    const onUnmuteAccount = vi.fn().mockResolvedValue(true)

    renderPanel({
      articleCount: 2,
      articlesContent: <ol><li>Article One</li><li>Article Two</li></ol>,
      voices: {
        total_voices: 1,
        followed_count: 1,
        inline_voices: [makeVoice({ post_id: 1, account_id: 101, handle: 'alice.bsky.social', display_name: 'Alice', text: 'Alice take' })],
      },
      onMuteAccount,
      onUnmuteAccount,
    })

    fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    expect(onMuteAccount).toHaveBeenCalledWith(101)
    expect(screen.queryByText('Alice take')).not.toBeInTheDocument()
    expect(screen.getByText('Article One')).toBeInTheDocument()
    expect(screen.getByText("Muted Alice. Their posts won't appear on stories.")).toBeInTheDocument()
    expect(screen.getByTestId('story-context-toggle')).toHaveTextContent('Articles & social')
    const tray = screen.getByTestId('story-context-tray')
    expect(within(tray).getByRole('heading', { name: 'Articles' })).toBeInTheDocument()
    expect(within(tray).getByRole('heading', { name: 'Social' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    await waitFor(() => expect(onUnmuteAccount).toHaveBeenCalledWith(101))
    expect(screen.queryByText("Muted Alice. Their posts won't appear on stories.")).not.toBeInTheDocument()
    expect(screen.getByText('Alice take')).toBeInTheDocument()
  })

  it('keeps Undo mounted and shows alert when onUnmuteAccount resolves false or rejects on standalone article', async () => {
    vi.useRealTimers()
    const onMuteAccount = vi.fn().mockResolvedValue(true)
    const onUnmuteAccount = vi
      .fn()
      .mockResolvedValueOnce(false)
      .mockRejectedValueOnce(new Error('Unmute failed'))

    renderPanel({
      storyKind: 'article',
      articleCount: 0,
      voices: {
        total_voices: 1,
        followed_count: 1,
        inline_voices: [makeVoice({ post_id: 1, account_id: 101, handle: 'alice.bsky.social', display_name: 'Alice', text: 'Alice take' })],
      },
      onMuteAccount,
      onUnmuteAccount,
    })

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    })
    expect(screen.getByText("Muted Alice. Their posts won't appear on stories.")).toBeInTheDocument()

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    })
    expect(screen.getByRole('alert')).toHaveTextContent('Could not unmute account.')
    expect(screen.getByText("Muted Alice. Their posts won't appear on stories.")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Undo' })).toBeInTheDocument()

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    })
    expect(screen.getByRole('alert')).toHaveTextContent('Unmute failed')
    expect(screen.getByRole('button', { name: 'Undo' })).toBeInTheDocument()
  })

  it('clears Undo and shows alert when onMuteAccount resolves false or rejects', async () => {
    vi.useRealTimers()
    let rejectMute!: (err: Error) => void
    const onMuteAccount = vi
      .fn<NonNullable<StoryContextPanelProps['onMuteAccount']>>()
      .mockResolvedValueOnce(false)
      .mockImplementationOnce(() => new Promise<void>((_resolve, reject) => { rejectMute = reject }))

    renderPanel({
      voices: {
        total_voices: 2,
        followed_count: 1,
        inline_voices: [
          makeVoice({ post_id: 1, account_id: 101, handle: 'alice.bsky.social', display_name: 'Alice', text: 'Alice take' }),
          makeVoice({ post_id: 2, account_id: 102, handle: 'bob.bsky.social', display_name: 'Bob', is_followed: false, text: 'Bob take' }),
        ],
      },
      onMuteAccount,
    })

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    })
    expect(screen.getByRole('alert')).toHaveTextContent('Could not mute account.')
    expect(screen.queryByText("Muted Alice. Their posts won't appear on stories.")).not.toBeInTheDocument()
    expect(screen.getByText('Alice take')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    expect(screen.queryByText('Alice take')).not.toBeInTheDocument()
    await act(async () => { rejectMute(new Error('Mute failed on server')) })
    expect(screen.getByRole('alert')).toHaveTextContent('Mute failed on server')
    expect(screen.queryByText("Muted Alice. Their posts won't appear on stories.")).not.toBeInTheDocument()
    expect(screen.getByText('Alice take')).toBeInTheDocument()
  })

  it('renders LinkedIn and JSON Feed platform labels with exact casing', () => {
    const voices: StoryVoicesSummary = {
      total_voices: 2,
      followed_count: 2,
      inline_voices: [
        makeVoice({
          post_id: 11,
          account_id: 111,
          platform: 'linkedin',
          handle: 'pat-lee',
          display_name: 'Pat Lee',
          text: 'LinkedIn take on the release.',
        }),
        makeVoice({
          post_id: 12,
          account_id: 112,
          platform: 'jsonfeed',
          handle: 'sam@feed.example',
          display_name: 'Sam',
          text: 'Generic JSON Feed commentary.',
        }),
      ],
    }

    renderPanel({ voices })
    const tray = screen.getByTestId('story-context-tray')
    expect(within(tray).getByText('· LinkedIn')).toBeInTheDocument()
    expect(within(tray).getByText('· JSON Feed')).toBeInTheDocument()
  })
})

describe('SubArticleRow timeline alignment', () => {
  it('renders timeline rail dots and hairline dividers only when onTimeline/showDivider are enabled', () => {
    const baseProps = {
      itemIndex: 0,
      subIndex: 0,
      focused: false,
      open: false,
      loading: false,
      onFocus: vi.fn(),
      onToggleOpen: vi.fn(),
      onToggleRead: vi.fn(),
      onToggleSave: vi.fn(),
    }

    const { container, rerender } = render(
      <ol>
        <SubArticleRow article={makeArticle()} {...baseProps} />
      </ol>,
    )
    const defaultRow = container.querySelector('[data-focus-key="sub-0-0"]') as HTMLElement
    expect(defaultRow).not.toHaveClass('border-t')
    expect(defaultRow.querySelector('.rounded-full')).toBeNull()

    rerender(
      <ol className="ml-3.5 border-l border-border pl-4 pr-3.5 py-2">
        <SubArticleRow article={makeArticle({ id: 1, is_read: false })} {...baseProps} subIndex={0} onTimeline showDivider={false} />
        <SubArticleRow article={makeArticle({ id: 2, is_read: true })} {...baseProps} subIndex={1} focused onTimeline showDivider />
      </ol>,
    )

    const unreadRow = container.querySelector('[data-focus-key="sub-0-0"]') as HTMLElement
    expect(unreadRow).toHaveClass('relative', '-ml-[2px]')
    expect(unreadRow).not.toHaveClass('border-t')
    const unreadDot = unreadRow.querySelector('span.rounded-full')
    expect(unreadDot).toHaveClass('absolute', '-left-[20px]', 'top-[14px]', 'h-[7px]', 'w-[7px]', 'rounded-full', 'bg-muted')

    const readFocusedRow = container.querySelector('[data-focus-key="sub-0-1"]') as HTMLElement
    expect(readFocusedRow).toHaveClass('border-t', 'border-border-subtle', 'border-l-2', 'border-l-cobalt', 'bg-cobalt-soft/75', 'rounded-r-md', '-ml-[2px]')
    const readDot = readFocusedRow.querySelector('span.rounded-full')
    expect(readDot).toHaveClass('absolute', '-left-[20px]', 'top-[14px]', 'h-[7px]', 'w-[7px]', 'rounded-full', 'border-[1.5px]', 'border-subtle', 'bg-canvas')
  })

  it('still rolls back failed Mute when Show all posts is clicked while mute is in flight, and omits kickers when articlesContent is absent', async () => {
    vi.useRealTimers()
    let resolveMute!: (value: boolean) => void
    const onMuteAccount = vi.fn(() => new Promise<boolean>((resolve) => { resolveMute = resolve }))
    const onLoadAllVoices = vi.fn().mockResolvedValue({
      total_voices: 4,
      followed_count: 1,
      inline_voices: [makeVoice({ post_id: 1, account_id: 101, display_name: 'Alice', text: 'Alice take' })],
      also_voices: [makeRef({ account_id: 201, display_name: 'Bob' })],
    })

    renderPanel({
      articleCount: 2,
      articlesContent: undefined,
      voices: {
        total_voices: 4,
        followed_count: 1,
        inline_voices: [makeVoice({ post_id: 1, account_id: 101, display_name: 'Alice', text: 'Alice take' })],
        also_voices: [makeRef({ account_id: 201, display_name: 'Bob' })],
      },
      onMuteAccount,
      onLoadAllVoices,
    })

    expect(screen.getByTestId('story-context-toggle')).toHaveTextContent('Social')
    expect(screen.queryByRole('heading', { name: 'Social' })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Mute @alice.bsky.social' }))
    fireEvent.click(screen.getByRole('button', { name: 'Show all 3 posts' }))

    await act(async () => {
      resolveMute(false)
    })

    expect(screen.getByRole('alert')).toHaveTextContent('Could not mute account.')
    expect(screen.queryByText("Muted Alice. Their posts won't appear on stories.")).not.toBeInTheDocument()
  })
})
