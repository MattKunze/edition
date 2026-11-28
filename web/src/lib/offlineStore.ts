import type { StreamQuery } from '../api/client'
import type {
  Article,
  AuthStatus,
  SidebarData,
  StreamPage,
} from '../api/types'

export type OfflineMutation =
  | {
      key: string
      kind: 'article_read'
      articleId: number
      isRead: boolean
      updatedAt: number
    }
  | {
      key: string
      kind: 'cluster_read'
      clusterId: number
      isRead: boolean
      updatedAt: number
    }
  | {
      key: string
      kind: 'article_save'
      articleId: number
      isSaved: boolean
      updatedAt: number
    }
  | {
      key: string
      kind: 'feedback'
      targetType: 'article' | 'cluster' | 'topic'
      targetId: number
      value: -1 | 0 | 1
      updatedAt: number
    }

export type OfflineMutationInput =
  | { kind: 'article_read'; articleId: number; isRead: boolean }
  | { kind: 'cluster_read'; clusterId: number; isRead: boolean }
  | { kind: 'article_save'; articleId: number; isSaved: boolean }
  | {
      kind: 'feedback'
      targetType: 'article' | 'cluster' | 'topic'
      targetId: number
      value: -1 | 0 | 1
    }

export interface OfflineStore {
  saveAuth(auth: AuthStatus): Promise<void>
  loadAuth(): Promise<AuthStatus | null>
  saveSidebar(sidebar: SidebarData): Promise<void>
  loadSidebar(): Promise<SidebarData | null>
  saveStream(key: string, page: StreamPage): Promise<void>
  loadStream(key: string): Promise<StreamPage | null>
  saveArticles(articles: Article[]): Promise<void>
  loadArticle(id: number): Promise<Article | null>
  enqueueMutation(input: OfflineMutationInput): Promise<OfflineMutation>
  listMutations(): Promise<OfflineMutation[]>
  removeMutation(key: string): Promise<void>
  clearMutations(): Promise<void>
  clearAll(): Promise<void>
}

export function streamCacheKey(query: StreamQuery): string {
  return [
    query.scope,
    query.id ?? '',
    query.sort ?? 'ranked',
    query.filter ?? 'unread',
    (query.q ?? '').trim().toLowerCase(),
  ].join('|')
}

export function mutationKey(input: OfflineMutationInput): string {
  switch (input.kind) {
    case 'article_read':
      return `article_read:${input.articleId}`
    case 'cluster_read':
      return `cluster_read:${input.clusterId}`
    case 'article_save':
      return `article_save:${input.articleId}`
    case 'feedback':
      return `feedback:${input.targetType}:${input.targetId}`
  }
}

const DB_NAME = 'edition-offline-v1'
const DB_VERSION = 1
const MAX_CACHED_ARTICLES = 300
const MAX_CACHED_STREAMS = 24

interface CachedArticleRecord {
  id: number
  article: Article
  cachedAt: number
}

interface CachedStreamRecord {
  key: string
  page: StreamPage
  cachedAt: number
}

/**
 * In-memory OfflineStore implementation used in unit tests and as a fallback
 * when IndexedDB is unavailable.
 */
export function createMemoryOfflineStore(): OfflineStore {
  let auth: AuthStatus | null = null
  let sidebar: SidebarData | null = null
  const streams = new Map<string, CachedStreamRecord>()
  const articles = new Map<number, CachedArticleRecord>()
  const outbox = new Map<string, OfflineMutation>()

  return {
    async saveAuth(next) {
      auth = next
    },
    async loadAuth() {
      return auth
    },
    async saveSidebar(next) {
      sidebar = next
    },
    async loadSidebar() {
      return sidebar
    },
    async saveStream(key, page) {
      streams.set(key, { key, page, cachedAt: Date.now() })
      if (streams.size > MAX_CACHED_STREAMS) {
        const oldest = [...streams.values()].sort(
          (a, b) => a.cachedAt - b.cachedAt,
        )
        for (const rec of oldest.slice(0, streams.size - MAX_CACHED_STREAMS)) {
          streams.delete(rec.key)
        }
      }
    },
    async loadStream(key) {
      return streams.get(key)?.page ?? null
    },
    async saveArticles(list) {
      const now = Date.now()
      for (const article of list) {
        articles.set(article.id, { id: article.id, article, cachedAt: now })
      }
      if (articles.size > MAX_CACHED_ARTICLES) {
        const oldest = [...articles.values()].sort(
          (a, b) => a.cachedAt - b.cachedAt,
        )
        for (const rec of oldest.slice(0, articles.size - MAX_CACHED_ARTICLES)) {
          articles.delete(rec.id)
        }
      }
    },
    async loadArticle(id) {
      return articles.get(id)?.article ?? null
    },
    async enqueueMutation(input) {
      const key = mutationKey(input)
      const record: OfflineMutation = {
        ...input,
        key,
        updatedAt: Date.now(),
      }
      outbox.set(key, record)
      return record
    },
    async listMutations() {
      return [...outbox.values()].sort((a, b) => a.updatedAt - b.updatedAt)
    },
    async removeMutation(key) {
      outbox.delete(key)
    },
    async clearMutations() {
      outbox.clear()
    },
    async clearAll() {
      auth = null
      sidebar = null
      streams.clear()
      articles.clear()
      outbox.clear()
    },
  }
}

function createNoopOfflineStore(): OfflineStore {
  return {
    async saveAuth() {},
    async loadAuth() {
      return null
    },
    async saveSidebar() {},
    async loadSidebar() {
      return null
    },
    async saveStream() {},
    async loadStream() {
      return null
    },
    async saveArticles() {},
    async loadArticle() {
      return null
    },
    async enqueueMutation(input) {
      return { ...input, key: mutationKey(input), updatedAt: Date.now() }
    },
    async listMutations() {
      return []
    },
    async removeMutation() {},
    async clearMutations() {},
    async clearAll() {},
  }
}

function requestPromise<T>(request: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error ?? new Error('IndexedDB request failed'))
  })
}

function txDone(tx: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error ?? new Error('IndexedDB transaction failed'))
    tx.onabort = () => reject(tx.error ?? new Error('IndexedDB transaction aborted'))
  })
}

function createIndexedDBOfflineStore(): OfflineStore {
  let dbPromise: Promise<IDBDatabase> | null = null

  function openDB(): Promise<IDBDatabase> {
    if (dbPromise) return dbPromise
    dbPromise = new Promise<IDBDatabase>((resolve, reject) => {
      const req = indexedDB.open(DB_NAME, DB_VERSION)
      req.onupgradeneeded = () => {
        const db = req.result
        if (!db.objectStoreNames.contains('meta')) {
          db.createObjectStore('meta', { keyPath: 'key' })
        }
        if (!db.objectStoreNames.contains('streams')) {
          db.createObjectStore('streams', { keyPath: 'key' })
        }
        if (!db.objectStoreNames.contains('articles')) {
          db.createObjectStore('articles', { keyPath: 'id' })
        }
        if (!db.objectStoreNames.contains('outbox')) {
          db.createObjectStore('outbox', { keyPath: 'key' })
        }
      }
      req.onsuccess = () => resolve(req.result)
      req.onerror = () => {
        dbPromise = null
        reject(req.error ?? new Error('Failed to open IndexedDB'))
      }
    })
    return dbPromise
  }

  async function safe<T>(fn: (db: IDBDatabase) => Promise<T>, fallback: T): Promise<T> {
    try {
      const db = await openDB()
      return await fn(db)
    } catch {
      return fallback
    }
  }

  return {
    saveAuth(auth) {
      return safe(async (db) => {
        const tx = db.transaction('meta', 'readwrite')
        tx.objectStore('meta').put({ key: 'auth', value: auth, updatedAt: Date.now() })
        await txDone(tx)
      }, undefined)
    },
    loadAuth() {
      return safe(async (db) => {
        const tx = db.transaction('meta', 'readonly')
        const row = (await requestPromise(
          tx.objectStore('meta').get('auth'),
        )) as { value?: AuthStatus } | undefined
        return row?.value ?? null
      }, null)
    },
    saveSidebar(sidebar) {
      return safe(async (db) => {
        const tx = db.transaction('meta', 'readwrite')
        tx.objectStore('meta').put({
          key: 'sidebar',
          value: sidebar,
          updatedAt: Date.now(),
        })
        await txDone(tx)
      }, undefined)
    },
    loadSidebar() {
      return safe(async (db) => {
        const tx = db.transaction('meta', 'readonly')
        const row = (await requestPromise(
          tx.objectStore('meta').get('sidebar'),
        )) as { value?: SidebarData } | undefined
        return row?.value ?? null
      }, null)
    },
    saveStream(key, page) {
      return safe(async (db) => {
        const tx = db.transaction('streams', 'readwrite')
        const store = tx.objectStore('streams')
        store.put({ key, page, cachedAt: Date.now() } satisfies CachedStreamRecord)
        const all = (await requestPromise(store.getAll())) as CachedStreamRecord[]
        if (all.length > MAX_CACHED_STREAMS) {
          all.sort((a, b) => a.cachedAt - b.cachedAt)
          for (const rec of all.slice(0, all.length - MAX_CACHED_STREAMS)) {
            store.delete(rec.key)
          }
        }
        await txDone(tx)
      }, undefined)
    },
    loadStream(key) {
      return safe(async (db) => {
        const tx = db.transaction('streams', 'readonly')
        const row = (await requestPromise(
          tx.objectStore('streams').get(key),
        )) as CachedStreamRecord | undefined
        return row?.page ?? null
      }, null)
    },
    saveArticles(list) {
      if (list.length === 0) return Promise.resolve()
      return safe(async (db) => {
        const tx = db.transaction('articles', 'readwrite')
        const store = tx.objectStore('articles')
        const now = Date.now()
        for (const article of list) {
          store.put({
            id: article.id,
            article,
            cachedAt: now,
          } satisfies CachedArticleRecord)
        }
        const all = (await requestPromise(store.getAll())) as CachedArticleRecord[]
        if (all.length > MAX_CACHED_ARTICLES) {
          all.sort((a, b) => a.cachedAt - b.cachedAt)
          for (const rec of all.slice(0, all.length - MAX_CACHED_ARTICLES)) {
            store.delete(rec.id)
          }
        }
        await txDone(tx)
      }, undefined)
    },
    loadArticle(id) {
      return safe(async (db) => {
        const tx = db.transaction('articles', 'readonly')
        const row = (await requestPromise(
          tx.objectStore('articles').get(id),
        )) as CachedArticleRecord | undefined
        return row?.article ?? null
      }, null)
    },
    enqueueMutation(input) {
      const record: OfflineMutation = {
        ...input,
        key: mutationKey(input),
        updatedAt: Date.now(),
      }
      return safe(async (db) => {
        const tx = db.transaction('outbox', 'readwrite')
        tx.objectStore('outbox').put(record)
        await txDone(tx)
        return record
      }, record)
    },
    listMutations() {
      return safe(async (db) => {
        const tx = db.transaction('outbox', 'readonly')
        const all = (await requestPromise(
          tx.objectStore('outbox').getAll(),
        )) as OfflineMutation[]
        return all.sort((a, b) => a.updatedAt - b.updatedAt)
      }, [])
    },
    removeMutation(key) {
      return safe(async (db) => {
        const tx = db.transaction('outbox', 'readwrite')
        tx.objectStore('outbox').delete(key)
        await txDone(tx)
      }, undefined)
    },
    clearMutations() {
      return safe(async (db) => {
        const tx = db.transaction('outbox', 'readwrite')
        tx.objectStore('outbox').clear()
        await txDone(tx)
      }, undefined)
    },
    clearAll() {
      return safe(async (db) => {
        const tx = db.transaction(['meta', 'streams', 'articles', 'outbox'], 'readwrite')
        tx.objectStore('meta').clear()
        tx.objectStore('streams').clear()
        tx.objectStore('articles').clear()
        tx.objectStore('outbox').clear()
        await txDone(tx)
      }, undefined)
    },
  }
}

export const defaultOfflineStore: OfflineStore =
  typeof indexedDB !== 'undefined'
    ? createIndexedDBOfflineStore()
    : createNoopOfflineStore()
