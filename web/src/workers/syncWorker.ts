import { defaultOfflineStore } from '../lib/offlineStore'
import { SyncCoordinator, type SyncStatus } from '../lib/syncEngine'

export type SyncWorkerRequest =
  | { type: 'start'; intervalMs?: number }
  | { type: 'sync'; forceFull?: boolean; flushOnly?: boolean }
  | { type: 'stop' }

export type SyncWorkerResponse = { type: 'status'; status: SyncStatus }

interface DedicatedWorkerScopeLike {
  postMessage(message: SyncWorkerResponse): void
  addEventListener(
    type: 'message',
    listener: (event: MessageEvent<SyncWorkerRequest>) => void,
  ): void
  setInterval: typeof globalThis.setInterval
  clearInterval: typeof globalThis.clearInterval
}

const DEFAULT_INTERVAL_MS = 5 * 60 * 1000

const workerScope = self as unknown as DedicatedWorkerScopeLike

let timerId: ReturnType<typeof setInterval> | null = null

const coordinator = new SyncCoordinator({
  store: defaultOfflineStore,
  warmImages: true,
  onStatus(status) {
    workerScope.postMessage({ type: 'status', status })
  },
})

function stopTimer(): void {
  if (timerId !== null) {
    workerScope.clearInterval(timerId)
    timerId = null
  }
}

workerScope.addEventListener('message', (event) => {
  const msg = event.data
  if (!msg || typeof msg !== 'object') return

  switch (msg.type) {
    case 'start': {
      stopTimer()
      const intervalMs = Math.max(30_000, msg.intervalMs ?? DEFAULT_INTERVAL_MS)
      timerId = workerScope.setInterval(() => {
        void coordinator.sync()
      }, intervalMs)
      void coordinator.sync()
      break
    }
    case 'sync': {
      void coordinator.sync({
        forceFull: msg.forceFull,
        flushOnly: msg.flushOnly,
      })
      break
    }
    case 'stop': {
      stopTimer()
      break
    }
  }
})
