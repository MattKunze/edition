import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type {
  Article,
  AuthStatus,
  SidebarData,
  StreamItem,
  StreamPage,
  TopicBadge,
} from './api/types'
import App from './App'

type FetchRoute = (context: { url: URL; init?: RequestInit }) => Response | Promise<Response>
type Routes = Record<string, FetchRoute>

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as unknown as Response
}

function installFetch(routes: Routes) {
  const mock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const raw =
      typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url
    const url = new URL(raw, 'http://localhost')
    const method = (init?.method ?? 'GET').toUpperCase()
    const key = `${method} ${url.pathname}`
    const route = routes[key]
    if (!route) {
      return Promise.reject(new Error(`No mock route for ${key}`))
    }
    return Promise.resolve(route({ url, init }))
  })
  vi.stubGlobal('fetch', mock)
  return mock
}

async function flushAsyncWork(): Promise<void> {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
}

function topicBadge(id: number, slug: string, name: string): TopicBadge {
  return { id, slug, name, confidence: 0.9 }
}

const authDisabled: AuthStatus = { auth_enabled: false, authenticated: true }

const sidebarFixture: SidebarData = {
  all_unread: 5,
  saved_count: 0,
  topics: [
    {
      id: 7,
      slug: 'nixie',
      name: 'Nixie',
      description: '',
      unread_count: 3,
      feedback_value: 0,
      is_dimmed: false,
      sort_score: 4,
    },
  ],
  feeds: [
    {
      id: 1,
      kind: 'rss',
      title: 'Techmeme',
      url: 'https://techmeme.example/feed',
      unread_count: 3,
      error_count: 0,
      paused: false,
    },
    {
      id: 4,
      kind: 'rss',
      title: 'The Verge',
      url: 'https://verge.example/feed',
      unread_count: 2,
      error_count: 0,
      paused: false,
    },
  ],
  categories: [],
}

function articleEntity(
  id: number,
  feedId: number,
  feedTitle: string,
  title: string,
  contentHtml: string,
): Article {
  return {
    id,
    feed_id: feedId,
    feed_title: feedTitle,
    guid: `guid-${id}`,
    url: `https://example.com/articles/${id}`,
    title,
    content_html: contentHtml,
    published_at: '2026-11-27T07:00:00Z',
    fetched_at: '2026-11-27T07:05:00Z',
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0,
    feedback_value: 0,
    topics: [],
  }
}

const memberAlpha = articleEntity(
  2,
  1,
  'Techmeme',
  'Member Alpha Title',
  '<p>Member article body alpha</p>',
)
const memberBeta = articleEntity(
  3,
  4,
  'The Verge',
  'Member Beta Title',
  '<p>Member article body beta</p>',
)

const standaloneItem: StreamItem = {
  kind: 'article',
  id: 1,
  headline: 'Standalone Lead Story',
  snippet: 'A lead story.',
  published_at: '2026-11-27T08:00:00Z',
  feed_id: 1,
  feed_title: 'Techmeme',
  url: 'https://example.com/articles/1',
  is_read: false,
  is_saved: false,
  is_dimmed: false,
  affinity_score: 0.5,
  rank_score: 1.2,
  feedback_value: 0,
  distinct_feed_count: 1,
  article_count: 1,
  topics: [topicBadge(7, 'nixie', 'Nixie')],
  articles: [],
}

const clusterItem: StreamItem = {
  kind: 'cluster',
  id: 100,
  headline: 'Cluster Fixture Headline',
  overview_html: '<p>Overview fixture paragraph.</p>',
  published_at: '2026-11-27T09:00:00Z',
  is_read: false,
  is_saved: false,
  is_dimmed: false,
  affinity_score: 0.8,
  rank_score: 0.9,
  feedback_value: 0,
  distinct_feed_count: 2,
  article_count: 2,
  topics: [topicBadge(7, 'nixie', 'Nixie')],
  articles: [memberAlpha, memberBeta],
}

const streamPageFixture: StreamPage = {
  items: [standaloneItem, clusterItem],
  has_more: false,
}

function readerRoutes(overrides: Routes = {}): Routes {
  const feedbackRoute: FetchRoute = ({ init }) => {
    const body = JSON.parse(String(init?.body)) as {
      target_type: 'article' | 'cluster' | 'topic'
      target_id: number
      value: -1 | 0 | 1
    }
    return jsonResponse({ ...body, is_dimmed: body.value === -1 })
  }
  const readRoute: FetchRoute = ({ init }) => {
    const body = JSON.parse(String(init?.body)) as { is_read: boolean }
    return jsonResponse({ is_read: body.is_read })
  }
  return {
    'GET /api/auth/status': () => jsonResponse(clone(authDisabled)),
    'GET /api/sidebar': () => jsonResponse(clone(sidebarFixture)),
    'GET /api/stream': () => jsonResponse(clone(streamPageFixture)),
    'GET /api/articles/1': () =>
      jsonResponse(
        clone(
          articleEntity(
            1,
            1,
            'Techmeme',
            'Standalone Lead Story',
            '<p>Lead story body</p>',
          ),
        ),
      ),
    'GET /api/articles/2': () => jsonResponse(clone(memberAlpha)),
    'GET /api/articles/3': () => jsonResponse(clone(memberBeta)),
    'POST /api/feedback': feedbackRoute,
    'POST /api/clusters/100/read': readRoute,
    'POST /api/articles/1/read': readRoute,
    'POST /api/articles/2/read': readRoute,
    'POST /api/articles/3/read': readRoute,
    'POST /api/stream/mark-all-read': () => jsonResponse({ affected_article_ids: [] }),
    ...overrides,
  }
}

async function renderLoadedApp(routes: Routes = readerRoutes()) {
  const fetchMock = installFetch(routes)
  render(<App />)
  await screen.findByText('Standalone Lead Story')
  await flushAsyncWork()
  return fetchMock
}

function streamCalls(fetchMock: ReturnType<typeof installFetch>) {
  return fetchMock.mock.calls.filter(([input]) =>
    String(input).startsWith('/api/stream'),
  )
}

function readMutationCalls(fetchMock: ReturnType<typeof installFetch>) {
  return fetchMock.mock.calls.filter(([input, init]) => {
    const path = new URL(String(input), 'http://localhost').pathname
    const method = (init?.method ?? 'GET').toUpperCase()
    return method === 'POST' && path.endsWith('/read')
  })
}

async function expandCluster(): Promise<void> {
  fireEvent.keyDown(document, { key: 'j' })
  const clusterRow = screen.getByText('Cluster Fixture Headline').closest('li')
  await waitFor(() => expect(clusterRow).toHaveAttribute('aria-selected', 'true'))
  fireEvent.keyDown(document, { key: 'o' })
  await screen.findByRole('tab', { name: 'Overview' })
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('App', () => {
  it('TestLoadsStreamInRankedMode', async () => {
    const consoleError = vi.spyOn(console, 'error')
    const fetchMock = await renderLoadedApp()

    expect(screen.getByText('Standalone Lead Story')).toBeInTheDocument()
    expect(screen.getByText('Cluster Fixture Headline')).toBeInTheDocument()

    const rankedButtons = screen.getAllByRole('button', { name: 'Ranked' })
    expect(rankedButtons.length).toBeGreaterThan(0)
    for (const button of rankedButtons) {
      expect(button).toHaveAttribute('aria-pressed', 'true')
    }

    const calls = streamCalls(fetchMock)
    expect(calls.length).toBeGreaterThan(0)
    for (const call of calls) {
      const url = new URL(String(call[0]), 'http://localhost')
      expect(url.searchParams.get('sort')).toBe('ranked')
    }

    expect(consoleError).not.toHaveBeenCalled()
    consoleError.mockRestore()
  })

  it('TestRankedToChronoWithR', async () => {
    const fetchMock = await renderLoadedApp()

    fireEvent.keyDown(document, { key: 'r' })

    await waitFor(() => {
      const chronoCalls = streamCalls(fetchMock).filter(([input]) => {
        const url = new URL(String(input), 'http://localhost')
        return url.searchParams.get('sort') === 'chrono'
      })
      expect(chronoCalls.length).toBeGreaterThan(0)
    })

    const chronological = screen.getByRole('button', { name: 'Chronological' })
    await waitFor(() => expect(chronological).toHaveAttribute('aria-pressed', 'true'))
    expect(screen.getByRole('button', { name: 'Chrono' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
  })

  it('TestJThenOExpandsClusterOverview', async () => {
    await renderLoadedApp()

    fireEvent.keyDown(document, { key: 'j' })
    const clusterRow = screen.getByText('Cluster Fixture Headline').closest('li')
    await waitFor(() => expect(clusterRow).toHaveAttribute('aria-selected', 'true'))

    fireEvent.keyDown(document, { key: 'o' })

    const overviewTab = await screen.findByRole('tab', { name: 'Overview' })
    expect(overviewTab).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByText('Overview fixture paragraph.')).toBeInTheDocument()
  })

  it('TestBracketSwitchesToSourceTab', async () => {
    await renderLoadedApp()
    await expandCluster()

    fireEvent.keyDown(document, { key: ']' })

    const sourceTab = await screen.findByRole('tab', { name: /Techmeme/ })
    await waitFor(() => expect(sourceTab).toHaveAttribute('aria-selected', 'true'))
    expect(screen.getByText('Member article body alpha')).toBeInTheDocument()
  })

  it('TestMMarksClusterReadAndUpdatesSidebar', async () => {
    const fetchMock = await renderLoadedApp()
    await expandCluster()

    fetchMock.mockClear()
    const sidebar = screen.getByTestId('sidebar')
    expect(within(sidebar).getByTestId('scope-all')).toHaveTextContent('5')

    fireEvent.keyDown(document, { key: 'm' })

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        ([input, init]) =>
          String(input) === '/api/clusters/100/read' &&
          (init?.method ?? 'GET').toUpperCase() === 'POST',
      )
      expect(call).toBeDefined()
      const body = JSON.parse(String(call?.[1]?.body)) as { is_read: boolean }
      expect(body).toEqual({ is_read: true })
    })

    await waitFor(() =>
      expect(within(sidebar).getByTestId('scope-all')).toHaveTextContent('4'),
    )
    expect(readMutationCalls(fetchMock)).toHaveLength(1)
  })

  it('TestMinusDimsWithoutMarkingRead', async () => {
    const fetchMock = await renderLoadedApp()

    fetchMock.mockClear()
    const sidebar = screen.getByTestId('sidebar')
    expect(within(sidebar).getByTestId('scope-all')).toHaveTextContent('5')

    fireEvent.keyDown(document, { key: '-' })

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        ([input, init]) =>
          String(input) === '/api/feedback' &&
          (init?.method ?? 'GET').toUpperCase() === 'POST',
      )
      expect(call).toBeDefined()
      const body = JSON.parse(String(call?.[1]?.body)) as {
        target_type: string
        target_id: number
        value: number
      }
      expect(body).toEqual({ target_type: 'article', target_id: 1, value: -1 })
    })

    expect(readMutationCalls(fetchMock)).toHaveLength(0)
    expect(within(sidebar).getByTestId('scope-all')).toHaveTextContent('5')
    expect(screen.getByText('Dimmed')).toBeInTheDocument()

    const row = screen.getByText('Standalone Lead Story').closest('li')
    await waitFor(() => expect(row).toHaveAttribute('data-dimmed', 'true'))
  })

  it('TestLoginScreenWhenAuthRequired', async () => {
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: false }),
      }),
    )

    render(<App />)

    expect(await screen.findByLabelText('Password')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeInTheDocument()
    expect(screen.queryByText('Standalone Lead Story')).not.toBeInTheDocument()

    const calls = streamCalls(fetchMock)
    expect(calls).toHaveLength(0)
  })
})
