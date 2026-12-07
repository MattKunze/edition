import type { SyncWorkerRequest, SyncWorkerResponse } from '../workers/syncWorker'
import { defaultOfflineStore, type OfflineStore } from './offlineStore'
import {
  SyncCoordinator,
  clearImageCache,
  type SyncFetchFn,
  type SyncStatus,
} from './syncEngine'

export const BACKGROUND_SYNC_TAG = 'edition-sync-outbox'
export const PERIODIC_SYNC_TAG = 'edition-periodic-sync'
const DEFAULT_INTERVAL_MS = 5 * 60 * 1000
const DEFAULT_VISIBILITY_COOLDOWN_MS = 15 * 1000
const PERIODIC_SYNC_MIN_INTERVAL_MS = 15 * 60 * 1000

interface SyncManagerLike {
  register(tag: string): Promise<void>
}

interface PeriodicSyncManagerLike {
  register(tag: string, options: { minInterval: number }): Promise<void>
}

interface ExtendedSWRegistration extends ServiceWorkerRegistration {
  sync?: SyncManagerLike
  periodicSync?: PeriodicSyncManagerLike
}

export interface SyncClientOptions {
  store?: OfflineStore
  fetchFn?: SyncFetchFn
  enableWorker?: boolean
  workerFactory?: () => Worker
  intervalMs?: number
  visibilityCooldownMs?: number
  now?: () => number
}

export interface SyncClient {
  start(): void
  stop(): void
  syncNow(opts?: { forceFull?: boolean; flushOnly?: boolean }): Promise<void>
  notifyOutboxChanged(): void
  clearLocalData(): Promise<void>
  subscribe(listener: (status: SyncStatus) => void): () => void
  getStatus(): SyncStatus
}

function isStandalonePWA(): boolean {
  if (typeof window === 'undefined') return false
  const nav = navigator as Navigator & { standalone?: boolean }
  if (nav.standalone === true) return true
  try {
    return window.matchMedia?.('(display-mode: standalone)').matches ?? false
  } catch {
    return false
  }
}

async function requestPersistentStorage(): Promise<void> {
  if (!isStandalonePWA()) return
  if (typeof navigator === 'undefined' || !navigator.storage?.persist) return
  try {
    const already = await navigator.storage.persisted?.()
    if (!already) {
      await navigator.storage.persist()
    }
  } catch {
    // Best-effort storage durability hint.
  }
}

async function registerBackgroundSyncTag(tag: string): Promise<void> {
  if (typeof navigator === 'undefined' || !('serviceWorker' in navigator)) return
  try {
    const reg = (await navigator.serviceWorker.ready) as ExtendedSWRegistration
    await reg.sync?.register(tag)
  } catch {
    // Safari/iOS does not implement Background Sync; Web Worker online/visibility sync covers it.
  }
}

async function registerPeriodicSync(): Promise<void> {
  if (typeof navigator === 'undefined' || !('serviceWorker' in navigator)) return
  try {
    const reg = (await navigator.serviceWorker.ready) as ExtendedSWRegistration
    if (!reg.periodicSync) return
    if (navigator.permissions?.query) {
      const status = await navigator.permissions
        .query({ name: 'periodic-background-sync' as PermissionName })
        .catch(() => null)
      if (status && status.state !== 'granted') {
        return
      }
    }
    await reg.periodicSync.register(PERIODIC_SYNC_TAG, {
      minInterval: PERIODIC_SYNC_MIN_INTERVAL_MS,
    })
  } catch {
    // Best-effort periodic sync registration; zero notification APIs used.
  }
}

const LEGACY_API_CACHES = ['edition-api-v1', 'edition-api-v2', 'edition-api-v3']
const API_CACHE_NAME = 'edition-api-v4'

async function clearRuntimeCaches(): Promise<void> {
  if (typeof caches !== 'undefined') {
    await Promise.all([
      ...LEGACY_API_CACHES.map((name) => caches.delete(name)),
      caches.delete(API_CACHE_NAME),
      clearImageCache(),
    ]).catch(() => {})
  }
  if (typeof navigator !== 'undefined' && 'serviceWorker' in navigator) {
    try {
      navigator.serviceWorker.controller?.postMessage({ type: 'CLEAR_API_CACHE' })
      const reg = await navigator.serviceWorker.getRegistration?.()
      reg?.active?.postMessage({ type: 'CLEAR_API_CACHE' })
    } catch {
      // Best-effort SW cache notification (direct caches.delete above already cleared).
    }
  }
}

function defaultWorkerFactory(): Worker {
  return new Worker(new URL('../workers/syncWorker.ts', import.meta.url), {
    type: 'module',
  })
}

export function createSyncClient(options: SyncClientOptions = {}): SyncClient {
  const store = options.store ?? defaultOfflineStore
  const intervalMs = options.intervalMs ?? DEFAULT_INTERVAL_MS
  const visibilityCooldownMs =
    options.visibilityCooldownMs ?? DEFAULT_VISIBILITY_COOLDOWN_MS
  const now = options.now ?? (() => Date.now())

  const listeners = new Set<(status: SyncStatus) => void>()
  let status: SyncStatus = {
    phase:
      typeof navigator !== 'undefined' && navigator.onLine === false
        ? 'offline'
        : 'idle',
    syncMeta: null,
    pendingOutbox: 0,
    authExpired: false,
    dataChanged: false,
    error: null,
    updatedAt: now(),
  }

  let started = false
  let lastCompletedAt = 0
  let worker: Worker | null = null
  let inlineTimer: ReturnType<typeof setInterval> | null = null
  let cleanupEvents: (() => void) | null = null
  const pendingSyncWaiters = new Set<() => void>()

  function resolveSyncWaiters(): void {
    for (const resolve of pendingSyncWaiters) {
      resolve()
    }
    pendingSyncWaiters.clear()
  }

  function emit(next: SyncStatus): void {
    status = next
    if (next.phase === 'idle' && !next.authExpired) {
      lastCompletedAt = next.updatedAt
    }
    if (next.phase !== 'syncing') {
      resolveSyncWaiters()
    }
    for (const listener of listeners) {
      listener(next)
    }
  }

  const inlineCoordinator = new SyncCoordinator({
    store,
    fetchFn: options.fetchFn,
    warmImages: options.enableWorker !== false,
    onStatus: emit,
    now,
  })

  function postToWorker(message: SyncWorkerRequest): boolean {
    if (!worker) return false
    try {
      worker.postMessage(message)
      return true
    } catch {
      teardownWorker()
      return false
    }
  }

  function teardownWorker(): void {
    if (!worker) return
    try {
      worker.postMessage({ type: 'stop' } satisfies SyncWorkerRequest)
    } catch {
      // Ignore postMessage errors during shutdown.
    }
    try {
      worker.terminate()
    } catch {
      // Ignore terminate errors.
    }
    worker = null
    resolveSyncWaiters()
  }

  function ensureWorker(): Worker | null {
    if (worker) return worker
    const allowWorker = options.enableWorker ?? typeof Worker !== 'undefined'
    if (!allowWorker) return null
    try {
      const factory = options.workerFactory ?? defaultWorkerFactory
      const instance = factory()
      instance.addEventListener('message', (event: MessageEvent<SyncWorkerResponse>) => {
        const payload = event.data
        if (!payload || typeof payload !== 'object') return
        if (payload.type === 'status' && payload.status) {
          emit(payload.status)
        }
      })
      instance.addEventListener('error', () => {
        // Fall back to inline sync if the worker script fails to boot.
        teardownWorker()
        if (started && inlineTimer === null) {
          inlineTimer = setInterval(() => {
            void inlineCoordinator.sync()
          }, intervalMs)
          void inlineCoordinator.sync()
        }
      })
      worker = instance
      return worker
    } catch {
      return null
    }
  }

  function clearInlineTimer(): void {
    if (inlineTimer !== null) {
      clearInterval(inlineTimer)
      inlineTimer = null
    }
  }

  async function syncNow(opts?: {
    forceFull?: boolean
    flushOnly?: boolean
  }): Promise<void> {
    const forceFull = Boolean(opts?.forceFull)
    const flushOnly = Boolean(opts?.flushOnly)
    if (worker) {
      const completion = new Promise<void>((resolve) => {
        pendingSyncWaiters.add(resolve)
      })
      if (postToWorker({ type: 'sync', forceFull, flushOnly })) {
        await completion
        return
      }
    }
    await inlineCoordinator.sync({ forceFull, flushOnly })
  }

  function attachLifecycleListeners(): void {
    if (typeof window === 'undefined' || cleanupEvents) return

    const onOnline = () => {
      void syncNow()
    }
    const onOffline = () => {
      emit({
        ...status,
        phase: 'offline',
        dataChanged: false,
        updatedAt: now(),
      })
    }
    const onVisibilityChange = () => {
      if (typeof document !== 'undefined' && document.visibilityState !== 'visible') {
        return
      }
      const elapsed = now() - lastCompletedAt
      if (status.pendingOutbox > 0 || elapsed >= visibilityCooldownMs) {
        void syncNow()
      }
    }
    const onSWMessage = (event: MessageEvent) => {
      const data = event.data as { type?: string } | null
      if (data?.type !== 'SYNC_COMPLETE') return
      void Promise.all([store.loadSyncMeta(), store.listMutations()]).then(
        ([syncMeta, outbox]) => {
          emit({
            phase: 'idle',
            syncMeta,
            pendingOutbox: outbox.length,
            authExpired: false,
            dataChanged: true,
            error: null,
            updatedAt: now(),
          })
        },
      )
    }

    window.addEventListener('online', onOnline)
    window.addEventListener('offline', onOffline)
    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', onVisibilityChange)
    }
    if ('serviceWorker' in navigator) {
      navigator.serviceWorker.addEventListener('message', onSWMessage)
    }

    cleanupEvents = () => {
      window.removeEventListener('online', onOnline)
      window.removeEventListener('offline', onOffline)
      if (typeof document !== 'undefined') {
        document.removeEventListener('visibilitychange', onVisibilityChange)
      }
      if ('serviceWorker' in navigator) {
        navigator.serviceWorker.removeEventListener('message', onSWMessage)
      }
    }
  }

  return {
    start() {
      if (started) return
      started = true
      attachLifecycleListeners()
      void requestPersistentStorage()
      void registerPeriodicSync()

      const activeWorker = ensureWorker()
      if (activeWorker) {
        postToWorker({ type: 'start', intervalMs })
      } else {
        clearInlineTimer()
        inlineTimer = setInterval(() => {
          void inlineCoordinator.sync()
        }, intervalMs)
        void inlineCoordinator.sync()
      }
    },

    stop() {
      started = false
      clearInlineTimer()
      teardownWorker()
      cleanupEvents?.()
      cleanupEvents = null
      inlineCoordinator.invalidate()
    },

    syncNow,

    notifyOutboxChanged() {
      void store.listMutations().then((mutations) => {
        emit({
          ...status,
          pendingOutbox: mutations.length,
          dataChanged: false,
          updatedAt: now(),
        })
      })
      void registerBackgroundSyncTag(BACKGROUND_SYNC_TAG)
      if (typeof navigator === 'undefined' || navigator.onLine !== false) {
        void syncNow({ flushOnly: true })
      }
    },

    async clearLocalData() {
      this.stop()
      inlineCoordinator.invalidate()
      await Promise.all([store.clearAll(), clearRuntimeCaches()])
      emit({
        phase: 'idle',
        syncMeta: null,
        pendingOutbox: 0,
        authExpired: false,
        dataChanged: false,
        error: null,
        updatedAt: now(),
      })
    },

    subscribe(listener) {
      listeners.add(listener)
      return () => {
        listeners.delete(listener)
      }
    },

    getStatus() {
      return status
    },
  }
}
