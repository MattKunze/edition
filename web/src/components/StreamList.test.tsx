import { fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Article, StreamItem } from '../api/types'
import StreamList, { itemKey, type StreamListProps } from './StreamList'
import { formatAge } from './StreamRow'

const BASE_NOW = new Date('2026-11-27T20:42:00.000Z')

function hoursAgo(hours: number): string {
  return new Date(BASE_NOW.getTime() - hours * 60 * 60 * 1000).toISOString()
}

function makeArticle(overrides: Partial<Article> = {}): Article {
  const base: Article = {
    id: 101,
    feed_id: 1,
    feed_title: 'The Verge',
    guid: 'guid-101',
    url: 'https://example.com/articles/101',
    title: 'Standalone article',
    author: 'Jane Doe',
    content_html: '<p>Feed body text</p>',
    content_text: 'Feed body text',
    extracted_html: '<p>Readable body text</p>',
    extracted_text: 'Readable body text',
    extraction_status: 'ok',
    published_at: hoursAgo(4),
    fetched_at: BASE_NOW.toISOString(),
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0,
    feedback_value: 0,
    topics: [],
  }
  return { ...base, ...overrides }
}

function makeItem(overrides: Partial<StreamItem> = {}): StreamItem {
  const article = makeArticle()
  const base: StreamItem = {
    kind: 'article',
    id: article.id,
    headline: article.title,
    published_at: article.published_at,
    feed_id: article.feed_id,
    feed_title: article.feed_title,
    url: article.url,
    author: article.author,
    is_read: article.is_read,
    is_saved: article.is_saved,
    is_dimmed: article.is_dimmed,
    affinity_score: article.affinity_score,
    rank_score: 0,
    feedback_value: article.feedback_value,
    distinct_feed_count: 1,
    article_count: 1,
    topics: [],
    articles: [article],
  }
  return { ...base, ...overrides }
}

function baseProps(
  items: StreamItem[],
  overrides: Partial<StreamListProps> = {},
): StreamListProps {
  return {
    items,
    sort: 'ranked',
    selectedIndex: 0,
    expandedKey: null,
    activeTabIndex: 0,
    articlesById: {},
    onSelect: vi.fn(),
    onToggleExpand: vi.fn(),
    onTabChange: vi.fn(),
    onArticleRead: vi.fn(),
    onClusterRead: vi.fn(),
    onSave: vi.fn(),
    onFeedback: vi.fn(),
    ...overrides,
  }
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(BASE_NOW)
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('StreamList', () => {
  it('TestClusterExpandsToOverviewByDefault', () => {
    const techmeme = makeArticle({
      id: 201,
      feed_title: 'Techmeme',
      title: 'Techmeme report',
      content_html: '<p>Techmeme source body</p>',
      published_at: hoursAgo(4),
    })
    const ft = makeArticle({
      id: 202,
      feed_title: 'FT',
      title: 'FT report',
      content_html: '<p>FT source body</p>',
      published_at: hoursAgo(3),
    })
    const cluster = makeItem({
      kind: 'cluster',
      id: 500,
      headline: 'Big story',
      overview_html: '<p>Overview briefing text</p>',
      published_at: hoursAgo(3),
      distinct_feed_count: 2,
      article_count: 2,
      articles: [techmeme, ft],
    })
    const onTabChange = vi.fn()
    const props = baseProps([cluster], {
      expandedKey: itemKey(cluster),
      onTabChange,
    })

    const { rerender } = render(<StreamList {...props} />)

    expect(screen.getByRole('tab', { name: 'Overview' })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    expect(screen.getByText('Overview briefing text')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('tab', { name: 'Techmeme (4h)' }))
    expect(onTabChange).toHaveBeenCalledWith(1)

    rerender(<StreamList {...props} activeTabIndex={1} />)

    expect(screen.getByRole('tab', { name: 'Techmeme (4h)' })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    expect(screen.getByText('Techmeme source body')).toBeInTheDocument()
    expect(screen.queryByText('Overview briefing text')).not.toBeInTheDocument()
  })

  it('TestClusterWithoutOverviewFallsBackToFirstSource', () => {
    const techmeme = makeArticle({
      id: 201,
      feed_title: 'Techmeme',
      title: 'Techmeme report',
      content_html: '<p>Techmeme source body</p>',
      published_at: hoursAgo(4),
    })
    const ft = makeArticle({
      id: 202,
      feed_title: 'FT',
      title: 'FT report',
      content_html: '<p>FT source body</p>',
      published_at: hoursAgo(3),
    })
    const cluster = makeItem({
      kind: 'cluster',
      id: 501,
      headline: 'Pending story',
      overview_html: '   ',
      published_at: hoursAgo(3),
      distinct_feed_count: 2,
      article_count: 2,
      articles: [techmeme, ft],
    })

    render(
      <StreamList
        {...baseProps([cluster], { expandedKey: itemKey(cluster) })}
      />,
    )

    expect(screen.getByText('Generating overview...')).toBeInTheDocument()
    expect(
      screen.queryByRole('tab', { name: 'Overview' }),
    ).not.toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Techmeme (4h)' })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    expect(screen.getByText('Techmeme source body')).toBeInTheDocument()
    expect(screen.queryByText('FT source body')).not.toBeInTheDocument()
  })

  it('TestDimmedDividerInRankedAndInPlaceInChrono', () => {
    const normal = makeItem({ id: 1, headline: 'Normal story' })
    const dimmed = makeItem({
      id: 2,
      headline: 'Dimmed story',
      is_dimmed: true,
      articles: [makeArticle({ id: 2, title: 'Dimmed story' })],
    })
    const onArticleRead = vi.fn()
    const onClusterRead = vi.fn()

    const ranked = render(
      <StreamList
        {...baseProps([normal, dimmed], { onArticleRead, onClusterRead })}
      />,
    )

    expect(screen.getByText('Dimmed')).toBeInTheDocument()
    const rankedRows = screen.getAllByRole('listitem')
    expect(rankedRows).toHaveLength(3)
    expect(rankedRows[0]).toHaveTextContent('Normal story')
    expect(rankedRows[1]).toHaveTextContent('Dimmed')
    expect(rankedRows[2]).toHaveTextContent('Dimmed story')

    const rankedDimmedRow = screen.getByText('Dimmed story').closest('li')
    expect(rankedDimmedRow).not.toBeNull()
    expect(rankedDimmedRow).toHaveClass('opacity-60')
    expect(
      within(rankedDimmedRow as HTMLElement).getByRole('button', {
        name: 'Mark read',
      }),
    ).toBeInTheDocument()
    expect(onArticleRead).not.toHaveBeenCalled()
    expect(onClusterRead).not.toHaveBeenCalled()

    ranked.unmount()

    render(
      <StreamList
        {...baseProps([normal, dimmed], {
          sort: 'chrono',
          onArticleRead,
          onClusterRead,
        })}
      />,
    )

    expect(screen.queryByText('Dimmed')).not.toBeInTheDocument()
    const chronoRows = screen.getAllByRole('listitem')
    expect(chronoRows).toHaveLength(2)
    expect(chronoRows[0]).toHaveTextContent('Normal story')
    expect(chronoRows[1]).toHaveTextContent('Dimmed story')

    const chronoDimmedRow = screen.getByText('Dimmed story').closest('li')
    expect(chronoDimmedRow).not.toBeNull()
    expect(chronoDimmedRow).toHaveClass('opacity-50')
    expect(
      within(chronoDimmedRow as HTMLElement).getByRole('button', {
        name: 'Mark read',
      }),
    ).toBeInTheDocument()
    expect(onArticleRead).not.toHaveBeenCalled()
    expect(onClusterRead).not.toHaveBeenCalled()
  })

  it('TestRowActionsAndActivation', () => {
    const article = makeArticle()
    const item = makeItem({ articles: [article] })
    const onSelect = vi.fn()
    const onToggleExpand = vi.fn()
    const onArticleRead = vi.fn()
    const onSave = vi.fn()
    const onFeedback = vi.fn()

    render(
      <StreamList
        {...baseProps([item], {
          onSelect,
          onToggleExpand,
          onArticleRead,
          onSave,
          onFeedback,
        })}
      />,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Into this' }))
    expect(onFeedback).toHaveBeenCalledWith('article', 101, 1)

    fireEvent.click(screen.getByRole('button', { name: 'Not into this' }))
    expect(onFeedback).toHaveBeenCalledWith('article', 101, -1)

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(onSave).toHaveBeenCalledWith(101, true)

    fireEvent.click(screen.getByRole('button', { name: 'Mark read' }))
    expect(onArticleRead).toHaveBeenCalledWith(101, true)

    expect(onSelect).not.toHaveBeenCalled()
    expect(onToggleExpand).not.toHaveBeenCalled()

    fireEvent.click(screen.getByText('Standalone article'))
    expect(onSelect).toHaveBeenCalledWith(0)
    expect(onToggleExpand).toHaveBeenCalledWith(0)
  })

  it('TestClusterRowActionsTargetTheCluster', () => {
    const cluster = makeItem({
      kind: 'cluster',
      id: 500,
      headline: 'Big story',
      distinct_feed_count: 2,
      article_count: 2,
      articles: [
        makeArticle({ id: 201, feed_title: 'Techmeme' }),
        makeArticle({ id: 202, feed_title: 'FT' }),
      ],
    })
    const onSelect = vi.fn()
    const onToggleExpand = vi.fn()
    const onClusterRead = vi.fn()
    const onSave = vi.fn()

    render(
      <StreamList
        {...baseProps([cluster], {
          onSelect,
          onToggleExpand,
          onClusterRead,
          onSave,
        })}
      />,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(onSave).toHaveBeenCalledWith(500, true)

    fireEvent.click(screen.getByRole('button', { name: 'Mark read' }))
    expect(onClusterRead).toHaveBeenCalledWith(cluster, true)

    expect(onSelect).not.toHaveBeenCalled()
    expect(onToggleExpand).not.toHaveBeenCalled()

    fireEvent.click(screen.getByText('Big story'))
    expect(onSelect).toHaveBeenCalledWith(0)
    expect(onToggleExpand).toHaveBeenCalledWith(0)
  })

  it('TestExpandedArticleRendersFeedTextAndReadableToggle', () => {
    const published = new Date(2026, 10, 27, 15, 42, 0)
    const article = makeArticle({
      content_html: '<p>Feed body text</p>',
      extracted_html: '<p>Readable body text</p>',
      extraction_status: 'ok',
      published_at: published.toISOString(),
    })
    const item = makeItem({
      articles: [article],
      published_at: article.published_at,
    })
    const onArticleRead = vi.fn()
    const onSave = vi.fn()
    const onFeedback = vi.fn()

    render(
      <StreamList
        {...baseProps([item], {
          expandedKey: 'article:101',
          articlesById: {},
          onArticleRead,
          onSave,
          onFeedback,
        })}
      />,
    )

    const panel = screen.getByRole('region', { name: 'Standalone article' })
    const panelQueries = within(panel)

    expect(panelQueries.getByText('Feed body text')).toBeInTheDocument()
    expect(panelQueries.getByText('Jane Doe')).toBeInTheDocument()
    expect(panelQueries.getByText(/Nov 27, 2026, 3:42/)).toBeInTheDocument()

    const originalLinks = panelQueries.getAllByRole('link', {
      name: 'Open original',
    })
    expect(originalLinks).toHaveLength(2)
    for (const link of originalLinks) {
      expect(link).toHaveAttribute('href', article.url)
      expect(link).toHaveAttribute('target', '_blank')
      expect(link).toHaveAttribute('rel', 'noopener noreferrer')
    }

    fireEvent.click(
      panelQueries.getByRole('button', { name: 'Show readable text' }),
    )
    expect(panelQueries.getByText('Readable body text')).toBeInTheDocument()
    expect(panelQueries.queryByText('Feed body text')).not.toBeInTheDocument()
    expect(
      panelQueries.getByRole('button', { name: 'Show feed text' }),
    ).toBeInTheDocument()

    fireEvent.click(panelQueries.getByRole('button', { name: 'Save' }))
    expect(onSave).toHaveBeenCalledWith(101, true)

    fireEvent.click(panelQueries.getByRole('button', { name: 'Mark read' }))
    expect(onArticleRead).toHaveBeenCalledWith(101, true)

    fireEvent.click(panelQueries.getByRole('button', { name: 'Into' }))
    expect(onFeedback).toHaveBeenCalledWith('article', 101, 1)
  })

  it('TestSelectedRowIsTintedAndMarked', () => {
    const first = makeItem({ id: 101, headline: 'First story' })
    const second = makeItem({
      id: 102,
      headline: 'Second story',
      articles: [makeArticle({ id: 102, title: 'Second story' })],
    })

    render(<StreamList {...baseProps([first, second], { selectedIndex: 1 })} />)

    const selectedRow = screen.getByText('Second story').closest('li')
    expect(selectedRow).not.toBeNull()
    expect(selectedRow).toHaveAttribute('aria-selected', 'true')
    expect(selectedRow).toHaveClass(
      'border-l-2',
      'border-blue-700',
      'bg-blue-50/40',
    )

    const firstRow = screen.getByText('First story').closest('li')
    expect(firstRow).not.toBeNull()
    expect(firstRow).toHaveAttribute('aria-selected', 'false')
  })

  it('TestSwipeHandlersAndOffsetApplyToActiveRow', () => {
    const first = makeItem({ id: 101, headline: 'First story' })
    const second = makeItem({
      id: 102,
      headline: 'Second story',
      articles: [makeArticle({ id: 102, title: 'Second story' })],
    })
    const handlers = {
      onPointerDown: vi.fn(),
      onPointerMove: vi.fn(),
      onPointerUp: vi.fn(),
      onPointerCancel: vi.fn(),
    }
    const getRowHandlers = vi.fn(() => handlers)

    render(
      <StreamList
        {...baseProps([first, second], {
          swipe: { activeIndex: 1, offsetX: -36, getRowHandlers },
        })}
      />,
    )

    expect(getRowHandlers).toHaveBeenCalledWith(0)
    expect(getRowHandlers).toHaveBeenCalledWith(1)

    const secondRow = screen.getByText('Second story').closest('li')
    expect(secondRow).not.toBeNull()
    const secondSurface = (secondRow as HTMLElement).querySelector(
      '.relative',
    ) as HTMLElement
    expect(secondSurface).toHaveStyle({ transform: 'translateX(-36px)' })
    expect(secondSurface).not.toHaveClass('transition-transform')

    fireEvent.pointerDown(secondSurface)
    expect(handlers.onPointerDown).toHaveBeenCalledTimes(1)

    const firstRow = screen.getByText('First story').closest('li')
    expect(firstRow).not.toBeNull()
    const firstSurface = (firstRow as HTMLElement).querySelector(
      '.relative',
    ) as HTMLElement
    expect(firstSurface.style.transform).toBe('')
    expect(firstSurface).toHaveClass('transition-transform')
  })

  it('TestLoadingAndEmptyStates', () => {
    const { rerender } = render(
      <StreamList {...baseProps([], { loading: true })} />,
    )
    expect(screen.getByText('Loading...')).toBeInTheDocument()

    rerender(<StreamList {...baseProps([], { loading: false })} />)
    expect(screen.getByText("You're all caught up.")).toBeInTheDocument()

    rerender(
      <StreamList
        {...baseProps([], { loading: false, emptyMessage: 'Nothing to read' })}
      />,
    )
    expect(screen.getByText('Nothing to read')).toBeInTheDocument()
  })

  it('TestExpandedArticlePrefersCachedArticle', () => {
    const fallback = makeArticle({
      content_html: '<p>Fallback body</p>',
    })
    const cached = makeArticle({
      content_html: '<p>Cached body</p>',
    })
    const item = makeItem({ articles: [fallback] })

    render(
      <StreamList
        {...baseProps([item], {
          expandedKey: 'article:101',
          articlesById: { 101: cached },
        })}
      />,
    )

    expect(screen.getByText('Cached body')).toBeInTheDocument()
    expect(screen.queryByText('Fallback body')).not.toBeInTheDocument()
  })

  it('TestExpandedArticleWithoutContent', () => {
    const article = makeArticle({
      content_html: '',
      extracted_html: '<p>Readable body text</p>',
      extraction_status: 'failed',
    })
    const item = makeItem({ articles: [article] })

    render(
      <StreamList
        {...baseProps([item], { expandedKey: 'article:101' })}
      />,
    )

    const panel = screen.getByRole('region', { name: 'Standalone article' })
    const panelQueries = within(panel)
    expect(panelQueries.getByText('No content available.')).toBeInTheDocument()
    expect(
      panelQueries.queryByRole('button', { name: 'Show readable text' }),
    ).not.toBeInTheDocument()
  })

  it('TestExpandedClusterActionsAndSourceCallbacks', () => {
    const techmeme = makeArticle({
      id: 201,
      feed_title: 'Techmeme',
      title: 'Techmeme report',
      content_html: '<p>Techmeme source body</p>',
      published_at: hoursAgo(4),
    })
    const cluster = makeItem({
      kind: 'cluster',
      id: 500,
      headline: 'Big story',
      overview_html: '<p>Overview briefing text</p>',
      feedback_value: 1,
      distinct_feed_count: 1,
      article_count: 1,
      articles: [techmeme],
    })
    const onClusterRead = vi.fn()
    const onArticleRead = vi.fn()
    const onArticleSave = vi.fn()
    const onFeedback = vi.fn()

    render(
      <StreamList
        {...baseProps([cluster], {
          expandedKey: itemKey(cluster),
          activeTabIndex: 1,
          onClusterRead,
          onArticleRead,
          onSave: onArticleSave,
          onFeedback,
        })}
      />,
    )

    const clusterActions = screen.getByRole('group', {
      name: 'Cluster actions',
    })
    fireEvent.click(
      within(clusterActions).getByRole('button', { name: 'Into' }),
    )
    expect(onFeedback).toHaveBeenCalledWith('cluster', 500, 0)

    fireEvent.click(
      within(clusterActions).getByRole('button', { name: 'Not into' }),
    )
    expect(onFeedback).toHaveBeenCalledWith('cluster', 500, -1)

    fireEvent.click(
      within(clusterActions).getByRole('button', {
        name: 'Mark cluster read',
      }),
    )
    expect(onClusterRead).toHaveBeenCalledWith(cluster, true)

    const articleActions = screen.getByRole('group', {
      name: 'Article actions',
    })
    fireEvent.click(
      within(articleActions).getByRole('button', { name: 'Save' }),
    )
    expect(onArticleSave).toHaveBeenCalledWith(201, true)

    fireEvent.click(
      within(articleActions).getByRole('button', { name: 'Mark read' }),
    )
    expect(onArticleRead).toHaveBeenCalledWith(201, true)
  })

  it('TestClusterActiveTabClampsOutOfRange', () => {
    const techmeme = makeArticle({
      id: 201,
      feed_title: 'Techmeme',
      title: 'Techmeme report',
      content_html: '<p>Techmeme source body</p>',
      published_at: hoursAgo(4),
    })
    const cluster = makeItem({
      kind: 'cluster',
      id: 500,
      headline: 'Big story',
      overview_html: '<p>Overview briefing text</p>',
      distinct_feed_count: 1,
      article_count: 1,
      articles: [techmeme],
    })

    render(
      <StreamList
        {...baseProps([cluster], {
          expandedKey: itemKey(cluster),
          activeTabIndex: 99,
        })}
      />,
    )

    expect(screen.getByRole('tab', { name: 'Overview' })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    expect(screen.getByText('Overview briefing text')).toBeInTheDocument()
    expect(screen.queryByText('Techmeme source body')).not.toBeInTheDocument()
  })

  it('TestExpandedArticleOmitsUnsafeOriginalLink', () => {
    const article = makeArticle({ url: 'javascript:alert(1)' })
    const item = makeItem({ articles: [article] })

    render(
      <StreamList
        {...baseProps([item], { expandedKey: 'article:101' })}
      />,
    )

    const panel = screen.getByRole('region', { name: 'Standalone article' })
    expect(
      within(panel).queryByRole('link', { name: 'Open original' }),
    ).not.toBeInTheDocument()
    expect(panel.querySelector('a[href^="javascript:"]')).toBeNull()
  })

  it('TestClusterSourceTabOmitsArticleFeedbackButtons', () => {
    const source = makeArticle({
      id: 201,
      feed_title: 'Techmeme',
      title: 'Techmeme report',
      content_html: '<p>Techmeme source body</p>',
      published_at: hoursAgo(4),
    })
    const cluster = makeItem({
      kind: 'cluster',
      id: 500,
      headline: 'Big story',
      overview_html: '<p>Overview briefing text</p>',
      distinct_feed_count: 1,
      article_count: 1,
      articles: [source],
    })

    render(
      <StreamList
        {...baseProps([cluster], {
          expandedKey: itemKey(cluster),
          activeTabIndex: 1,
        })}
      />,
    )

    const clusterActions = screen.getByRole('group', {
      name: 'Cluster actions',
    })
    expect(
      within(clusterActions).getByRole('button', { name: 'Into' }),
    ).toBeInTheDocument()

    const articleActions = screen.getByRole('group', {
      name: 'Article actions',
    })
    expect(
      within(articleActions).queryByRole('button', { name: 'Into' }),
    ).not.toBeInTheDocument()
    expect(
      within(articleActions).queryByRole('button', { name: 'Not into' }),
    ).not.toBeInTheDocument()
    expect(
      within(articleActions).getByRole('button', { name: 'Save' }),
    ).toBeInTheDocument()
    expect(
      within(articleActions).getByRole('link', { name: 'Open original' }),
    ).toHaveAttribute('href', source.url)
  })
})

describe('formatAge', () => {
  it('formats compact deterministic relative buckets', () => {
    const msAgo = (milliseconds: number) =>
      new Date(BASE_NOW.getTime() - milliseconds).toISOString()

    expect(formatAge(BASE_NOW.toISOString())).toBe('now')
    expect(formatAge(msAgo(5 * 60_000))).toBe('5m')
    expect(formatAge(msAgo(4 * 60 * 60_000))).toBe('4h')
    expect(formatAge(msAgo(3 * 24 * 60 * 60_000))).toBe('3d')
    expect(formatAge(msAgo(14 * 24 * 60 * 60_000))).toBe('2w')
    expect(formatAge(msAgo(90 * 24 * 60 * 60_000))).toBe('3mo')
    expect(formatAge(msAgo(365 * 24 * 60 * 60_000))).toBe('1y')
  })
})
