import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SyncSnapshot } from '../api/types'
import { createMemoryOfflineStore } from './offlineStore'
import { createSyncClient } from './syncClient'
import type { SyncStatus } from './syncEngine'

function makeSnapshot(serverTime: string, articleID: number): SyncSnapshot {
  return {
    server_time: serverTime,
    full: true,
    sidebar: {
      all_unread: 1,
      saved_count: 0,
      topics: [],
      feeds: [],
      categories: [],
    },
    clusters: [],
    articles: [
      {
        id: articleID,
        feed_id: 1,
        feed_title: 'Feed',
        guid: `guid-${articleID}`,
        title: `Story ${articleID}`,
        url: `https://example.com/${articleID}`,
        author: '',
        snippet: 'Snippet',
        published_at: serverTime,
        fetched_at: serverTime,
        is_read: false,
        is_saved: false,
        is_dimmed: false,
        affinity_score: 0,
        feedback_value: 0,
        topics: [],
      },
    ],
    active_cluster_ids: [],
  }
}

describe('createSyncClient', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('falls back cleanly to inline sync when Worker is unavailable and notifies subscribers', async () => {
    const store = createMemoryOfflineStore()
    const fetchFn = vi.fn(async () => {
      return new Response(JSON.stringify(makeSnapshot('2026-11-28T14:00:00Z', 1)), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })

    const client = createSyncClient({
      store,
      fetchFn,
      enableWorker: false,
      intervalMs: 60_000,
    })

    const observed: SyncStatus[] = []
    const unsub = client.subscribe((s) => observed.push(s))

    await client.syncNow()

    expect(fetchFn).toHaveBeenCalledTimes(1)
    expect(observed.some((s) => s.phase === 'syncing')).toBe(true)
    const latest = client.getStatus()
    expect(latest.phase).toBe('idle')
    expect(latest.syncMeta?.articleCount).toBe(1)
    expect(latest.dataChanged).toBe(true)

    unsub()
    client.stop()
  })

  it('delegates to a Web Worker when workerFactory succeeds and relays status messages', async () => {
    const store = createMemoryOfflineStore()
    const posted: unknown[] = []
    const listeners: Array<(event: MessageEvent) => void> = []
    let terminated = false

    const fakeWorker = {
      postMessage: (msg: unknown) => {
        posted.push(msg)
      },
      addEventListener: (type: string, cb: (event: MessageEvent) => void) => {
        if (type === 'message') listeners.push(cb)
      },
      removeEventListener: () => {},
      terminate: () => {
        terminated = true
      },
    } as unknown as Worker

    const client = createSyncClient({
      store,
      enableWorker: true,
      workerFactory: () => fakeWorker,
      intervalMs: 120_000,
    })

    const observed: SyncStatus[] = []
    client.subscribe((s) => observed.push(s))

    client.start()
    expect(posted).toEqual([{ type: 'start', intervalMs: 120_000 }])

    const workerStatus: SyncStatus = {
      phase: 'idle',
      syncMeta: {
        cursor: '2026-11-28T15:00:00Z',
        lastSyncedAt: '2026-11-28T15:00:01Z',
        articleCount: 42,
        clusterCount: 5,
      },
      pendingOutbox: 0,
      authExpired: false,
      dataChanged: true,
      error: null,
      updatedAt: Date.now(),
    }
    for (const cb of listeners) {
      cb(new MessageEvent('message', { data: { type: 'status', status: workerStatus } }))
    }

    expect(client.getStatus().syncMeta?.articleCount).toBe(42)
    expect(observed[observed.length - 1]?.dataChanged).toBe(true)

    const syncPromise = client.syncNow({ forceFull: true })
    expect(posted).toContainEqual({ type: 'sync', forceFull: true, flushOnly: false })
    for (const cb of listeners) {
      cb(new MessageEvent('message', { data: { type: 'status', status: workerStatus } }))
    }
    await syncPromise

    client.stop()
    expect(posted).toContainEqual({ type: 'stop' })
    expect(terminated).toBe(true)
  })

  it('triggers a sync on window online event and throttles visibilitychange syncs', async () => {
    const store = createMemoryOfflineStore()
    let nowMs = Date.parse('2026-11-28T14:00:00Z')
    let calls = 0
    const fetchFn = vi.fn(async () => {
      calls += 1
      return new Response(
        JSON.stringify(makeSnapshot(`2026-11-28T14:0${calls}:00Z`, calls)),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    })

    const client = createSyncClient({
      store,
      fetchFn,
      enableWorker: false,
      intervalMs: 600_000,
      visibilityCooldownMs: 15_000,
      now: () => nowMs,
    })

    client.start()
    await vi.waitFor(() => expect(calls).toBe(1))

    // Immediate visibilitychange within 15s cooldown should be skipped.
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      value: 'visible',
    })
    document.dispatchEvent(new Event('visibilitychange'))
    await Promise.resolve()
    expect(calls).toBe(1)

    // After cooldown expires, visibilitychange triggers a sync.
    nowMs += 20_000
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.waitFor(() => expect(calls).toBe(2))

    // Online event always triggers sync immediately.
    window.dispatchEvent(new Event('online'))
    await vi.waitFor(() => expect(calls).toBe(3))

    client.stop()
  })

  it('clears local store data, directly deletes API and image caches, and propagates clearAll errors', async () => {
    const store = createMemoryOfflineStore()
    await store.applySyncSnapshot(makeSnapshot('2026-11-28T14:00:00Z', 7))
    await store.enqueueMutation({ kind: 'article_read', articleId: 7, isRead: true })

    const deletedCaches: string[] = []
    vi.stubGlobal('caches', {
      delete: vi.fn(async (name: string) => {
        deletedCaches.push(name)
        return true
      }),
    })

    const client = createSyncClient({
      store,
      enableWorker: false,
    })

    await client.clearLocalData()

    expect(await store.loadSyncMeta()).toBeNull()
    expect(await store.listMutations()).toEqual([])
    expect(client.getStatus().syncMeta).toBeNull()
    expect(client.getStatus().pendingOutbox).toBe(0)
    expect(deletedCaches).toEqual(
      expect.arrayContaining([
        'edition-api-v1',
        'edition-api-v2',
        'edition-api-v3',
        'edition-api-v4',
        'edition-images-v1',
      ]),
    )

    // Failing clearAll must reject rather than silently succeeding.
    const failingStore = {
      ...store,
      clearAll: vi.fn(async () => {
        throw new Error('IndexedDB clear failed')
      }),
    }
    const failingClient = createSyncClient({
      store: failingStore,
      enableWorker: false,
    })
    await expect(failingClient.clearLocalData()).rejects.toThrow('IndexedDB clear failed')
    vi.unstubAllGlobals()
  })

  it('aborts an in-flight inline sync after local data is cleared', async () => {
    const store = createMemoryOfflineStore()
    let resolveFetch!: (response: Response) => void
    let markFetchStarted!: () => void
    const fetchStarted = new Promise<void>((resolve) => {
      markFetchStarted = resolve
    })
    const fetchFn = vi.fn((): Promise<Response> => {
      markFetchStarted()
      return new Promise<Response>((resolve) => {
        resolveFetch = resolve
      })
    })
    const client = createSyncClient({ store, fetchFn, enableWorker: false })
    const observed: SyncStatus[] = []
    client.subscribe((status) => observed.push(status))

    const sync = client.syncNow()
    await fetchStarted
    await client.clearLocalData()

    resolveFetch(
      new Response(JSON.stringify(makeSnapshot('2026-11-28T15:00:00Z', 9)), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    await sync

    expect(await store.loadSyncMeta()).toBeNull()
    expect((await store.loadCorpus()).articles).toEqual([])
    expect(client.getStatus().dataChanged).toBe(false)
    expect(observed.filter((status) => status.dataChanged)).toEqual([])
    client.stop()
  })
})
