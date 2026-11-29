import { fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { PreviousCoverage, PreviousCoverageItem } from '../api/types'
import { PreviousCoveragePanel } from './PreviousCoveragePanel'

const BASE_NOW = new Date('2026-11-27T20:42:00.000Z')

function daysAgo(days: number): string {
  return new Date(BASE_NOW.getTime() - days * 24 * 60 * 60 * 1000).toISOString()
}

function makeCoverageItem(
  overrides: Partial<PreviousCoverageItem> = {},
): PreviousCoverageItem {
  return {
    kind: 'article',
    id: 901,
    article_id: 901,
    headline: 'Earlier report',
    feed_title: 'The Verge',
    source_count: 1,
    url: 'https://example.com/earlier',
    snippet: 'Earlier coverage brief',
    published_at: daysAgo(3),
    is_read: false,
    confidence: 0.82,
    ...overrides,
  }
}

function makeCoverage(
  overrides: Partial<PreviousCoverage> = {},
): PreviousCoverage {
  return {
    items: [makeCoverageItem()],
    cached: false,
    embedded_coverage_pct: 100,
    ...overrides,
  }
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(BASE_NOW)
})

afterEach(() => {
  vi.useRealTimers()
})

describe('PreviousCoveragePanel', () => {
  it('TestLoadingState', () => {
    render(
      <PreviousCoveragePanel
        coverage={null}
        loading
        error={null}
        onRetry={vi.fn()}
      />,
    )

    expect(screen.getByRole('status')).toHaveTextContent(
      'Loading previous coverage...',
    )
  })

  it('TestEmptyState', () => {
    render(
      <PreviousCoveragePanel
        coverage={makeCoverage({ items: [] })}
        loading={false}
        error={null}
        onRetry={vi.fn()}
      />,
    )

    expect(screen.getByText('No earlier coverage found')).toBeInTheDocument()
    expect(screen.queryByText(/Archive index/)).not.toBeInTheDocument()
  })

  it('TestRendersDatedTimelineWithSafeLinks', () => {
    const coverage = makeCoverage({
      embedded_coverage_pct: 42,
      items: [
        makeCoverageItem({
          kind: 'cluster',
          id: 900,
          article_id: 899,
          headline: 'Earlier cluster report',
          feed_title: 'Techmeme',
          source_count: 3,
          url: 'https://example.com/earlier-cluster',
          snippet: 'Earlier cluster brief',
          published_at: daysAgo(3),
        }),
        makeCoverageItem({
          id: 902,
          article_id: 902,
          headline: 'Older archived report',
          feed_title: 'FT',
          url: 'https://example.com/older',
          snippet: 'Older article brief',
          published_at: '2025-10-12T12:00:00.000Z',
          is_read: true,
        }),
        makeCoverageItem({
          id: 903,
          article_id: 903,
          headline: 'Unsafe archived report',
          feed_title: 'The Verge',
          url: 'javascript:alert(1)',
          snippet: 'Unsafe brief',
          published_at: daysAgo(10),
        }),
      ],
    })

    const { container } = render(
      <PreviousCoveragePanel
        coverage={coverage}
        loading={false}
        error={null}
        onRetry={vi.fn()}
      />,
    )

    expect(screen.getByText('3 sources')).toBeInTheDocument()
    expect(screen.getByText('3d ago')).toBeInTheDocument()
    expect(screen.getByText('Oct 2025')).toBeInTheDocument()
    expect(screen.getByText('Earlier cluster brief')).toBeInTheDocument()
    expect(screen.getByText('Archive index 42% complete')).toBeInTheDocument()

    const safeLink = screen.getByRole('link', {
      name: /Earlier cluster report/,
    })
    expect(safeLink).toHaveAttribute(
      'href',
      'https://example.com/earlier-cluster',
    )
    expect(safeLink).toHaveAttribute('target', '_blank')
    expect(safeLink).toHaveAttribute('rel', 'noopener noreferrer')

    expect(
      screen.queryByRole('link', { name: /Unsafe archived report/ }),
    ).not.toBeInTheDocument()
    expect(container.querySelector('a[href^="javascript:"]')).toBeNull()
    expect(screen.getByText('Unsafe archived report').closest('a')).toBeNull()

    const readRow = screen
      .getByText('Older archived report')
      .closest('li') as HTMLElement
    expect(readRow).toHaveAttribute('data-read', 'true')
    expect(within(readRow).getByText('Read')).toBeInTheDocument()
  })

  it('TestErrorStateOffersRetry', () => {
    const onRetry = vi.fn()
    render(
      <PreviousCoveragePanel
        coverage={null}
        loading={false}
        error="Couldn't load previous coverage. Please try again."
        onRetry={onRetry}
      />,
    )

    expect(screen.getByRole('alert')).toHaveTextContent(
      "Couldn't load previous coverage. Please try again.",
    )

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(onRetry).toHaveBeenCalledTimes(1)
  })
})
