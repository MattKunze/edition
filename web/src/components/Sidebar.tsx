import { useMemo, useState } from 'react'
import type { Category, SidebarData, SidebarFeed, SidebarTopic, StreamScope } from '../api/types'

export interface SidebarProps {
  sidebar: SidebarData | null
  activeScope: StreamScope
  scopeId: number | null
  mobileOpen?: boolean
  onCloseMobile?: () => void
  onSelectScope: (scope: StreamScope, scopeId?: number | null) => void
  onTopicFeedback: (topicId: number, value: -1 | 0 | 1) => void
  onAddFeed: () => void
}

function isActiveTopic(topic: SidebarTopic): boolean {
  return topic.feedback_value !== -1 && !topic.is_dimmed
}

function bySortScore(a: SidebarTopic, b: SidebarTopic): number {
  return (
    b.sort_score - a.sort_score ||
    b.unread_count - a.unread_count ||
    a.name.localeCompare(b.name)
  )
}

function feedCategoryName(feed: SidebarFeed, categories: Category[]): string {
  return (
    feed.category_name ??
    categories.find((category) => category.id === feed.category_id)?.name ??
    'Uncategorized'
  )
}

interface FeedGroup {
  name: string
  feeds: SidebarFeed[]
}

function groupFeeds(feeds: SidebarFeed[], categories: Category[]): FeedGroup[] {
  const byCategory = new Map<string, SidebarFeed[]>()
  for (const feed of feeds) {
    const name = feedCategoryName(feed, categories)
    const group = byCategory.get(name) ?? []
    group.push(feed)
    byCategory.set(name, group)
  }

  return [...byCategory.entries()]
    .map(([name, groupedFeeds]) => ({
      name,
      feeds: groupedFeeds.sort((a, b) => a.title.localeCompare(b.title)),
    }))
    .sort((a, b) => {
      if (a.name === 'Uncategorized') return b.name === 'Uncategorized' ? 0 : 1
      if (b.name === 'Uncategorized') return -1
      return a.name.localeCompare(b.name)
    })
}

const rowBase =
  'flex w-full items-center gap-2 rounded-md px-3 py-1.5 text-left text-sm transition-colors'
const rowSelected = 'bg-stone-200/70 font-medium text-stone-900'
const rowIdle = 'text-stone-700 hover:bg-stone-200/50'

const feedbackBase =
  'flex h-6 w-6 items-center justify-center rounded text-xs leading-none transition-colors'
const feedbackIdle = 'text-stone-400 hover:bg-stone-200 hover:text-stone-700'

export function Sidebar({
  sidebar,
  activeScope,
  scopeId,
  mobileOpen = false,
  onCloseMobile,
  onSelectScope,
  onTopicFeedback,
  onAddFeed,
}: SidebarProps) {
  const [feedsOpen, setFeedsOpen] = useState(false)
  const [feedQuery, setFeedQuery] = useState('')

  const { activeTopics, mutedTopics } = useMemo(() => {
    const topics = sidebar?.topics ?? []
    return {
      activeTopics: topics.filter(isActiveTopic).sort(bySortScore),
      mutedTopics: topics
        .filter((topic) => !isActiveTopic(topic))
        .sort((a, b) => a.name.localeCompare(b.name)),
    }
  }, [sidebar])

  const feedGroups = useMemo(() => {
    const query = feedQuery.trim().toLowerCase()
    const feeds = (sidebar?.feeds ?? []).filter((feed) =>
      feed.title.toLowerCase().includes(query),
    )
    return groupFeeds(feeds, sidebar?.categories ?? [])
  }, [sidebar, feedQuery])

  function isSelected(scope: StreamScope, id?: number): boolean {
    if (activeScope !== scope) return false
    if (scope === 'all' || scope === 'saved') return true
    return scopeId === id
  }

  return (
    <>
      {mobileOpen ? (
        <button
          type="button"
          aria-label="Close sidebar"
          className="fixed inset-0 z-30 bg-stone-900/30 md:hidden"
          onClick={onCloseMobile}
        />
      ) : null}
      <aside
        data-testid="sidebar"
        className={`fixed inset-y-0 left-0 z-40 flex h-full w-60 shrink-0 flex-col border-r border-stone-200 bg-stone-50 text-stone-800 transition-transform md:sticky md:top-0 md:h-screen md:translate-x-0 ${
          mobileOpen ? 'translate-x-0' : '-translate-x-full md:translate-x-0'
        }`}
      >
        <div className="px-4 py-4">
          <span className="text-xs font-semibold uppercase tracking-[0.18em] text-stone-500">
            Edition
          </span>
        </div>

        <div className="flex-1 overflow-y-auto px-2 pb-3">
          <nav aria-label="Scopes" className="space-y-0.5">
            <button
              type="button"
              data-testid="scope-all"
              aria-current={isSelected('all') ? 'page' : undefined}
              onClick={() => onSelectScope('all')}
              className={`${rowBase} ${isSelected('all') ? rowSelected : rowIdle}`}
            >
              <span className="min-w-0 flex-1 truncate">All Unread</span>{' '}
              <span className="shrink-0 text-xs tabular-nums text-stone-500">
                {sidebar?.all_unread ?? 0}
              </span>
            </button>
            <button
              type="button"
              data-testid="scope-saved"
              aria-current={isSelected('saved') ? 'page' : undefined}
              onClick={() => onSelectScope('saved')}
              className={`${rowBase} ${isSelected('saved') ? rowSelected : rowIdle}`}
            >
              <span className="min-w-0 flex-1 truncate">Saved</span>{' '}
              <span className="shrink-0 text-xs tabular-nums text-stone-500">
                {sidebar?.saved_count ?? 0}
              </span>
            </button>
          </nav>

          <section className="mt-5">
            <h2 className="px-3 pb-1 text-[11px] font-semibold uppercase tracking-wider text-stone-500">
              Topics
            </h2>
            <div className="space-y-0.5">
              {[...activeTopics, ...mutedTopics].map((topic) => {
                const selected = isSelected('topic', topic.id)
                const muted = !isActiveTopic(topic)
                return (
                  <div
                    key={topic.id}
                    data-testid="topic-row"
                    data-topic-id={topic.id}
                    className={`group flex min-w-0 items-center gap-0.5 rounded-md pr-1 ${
                      muted ? 'opacity-50' : ''
                    }`}
                  >
                    <button
                      type="button"
                      aria-current={selected ? 'page' : undefined}
                      onClick={() => onSelectScope('topic', topic.id)}
                      className={`${rowBase} min-w-0 flex-1 ${selected ? rowSelected : rowIdle}`}
                    >
                      <span className="min-w-0 flex-1 truncate">{topic.name}</span>{' '}
                      <span className="shrink-0 text-xs tabular-nums text-stone-500">
                        {topic.unread_count}
                      </span>
                    </button>
                    <div
                      className={`shrink-0 items-center ${
                        topic.feedback_value !== 0
                          ? 'flex'
                          : 'hidden group-hover:flex group-focus-within:flex'
                      }`}
                    >
                      <button
                        type="button"
                        aria-label={`Into ${topic.name}`}
                        aria-pressed={topic.feedback_value === 1}
                        onClick={(event) => {
                          event.stopPropagation()
                          onTopicFeedback(topic.id, topic.feedback_value === 1 ? 0 : 1)
                        }}
                        className={`${feedbackBase} ${
                          topic.feedback_value === 1
                            ? 'bg-blue-100 text-blue-700'
                            : feedbackIdle
                        }`}
                      >
                        +
                      </button>
                      <button
                        type="button"
                        aria-label={`Not into ${topic.name}`}
                        aria-pressed={topic.feedback_value === -1}
                        onClick={(event) => {
                          event.stopPropagation()
                          onTopicFeedback(topic.id, topic.feedback_value === -1 ? 0 : -1)
                        }}
                        className={`${feedbackBase} ${
                          topic.feedback_value === -1
                            ? 'bg-red-100 text-red-700'
                            : feedbackIdle
                        }`}
                      >
                        &minus;
                      </button>
                    </div>
                  </div>
                )
              })}
            </div>
          </section>

          <section className="mt-5 border-t border-stone-200 pt-3">
            <h2>
              <button
                type="button"
                aria-expanded={feedsOpen}
                onClick={() => setFeedsOpen((open) => !open)}
                className="flex w-full items-center justify-between px-3 py-1 text-[11px] font-semibold uppercase tracking-wider text-stone-500 transition-colors hover:text-stone-700"
              >
                <span>Feeds</span>
                <span aria-hidden="true" className="text-xs">
                  {feedsOpen ? '\u25be' : '\u25b8'}
                </span>
              </button>
            </h2>
            {feedsOpen ? (
              <div className="mt-1">
                <div className="px-2 pb-2">
                  <input
                    type="search"
                    aria-label="Search feeds"
                    placeholder="Search feeds"
                    value={feedQuery}
                    onChange={(event) => setFeedQuery(event.target.value)}
                    className="w-full rounded-md border border-stone-300 bg-white px-2 py-1 text-sm text-stone-800 placeholder:text-stone-400 focus:border-stone-400 focus:outline-none"
                  />
                </div>
                {feedGroups.length === 0 ? (
                  <p className="px-3 py-2 text-xs text-stone-500">No feeds match.</p>
                ) : (
                  feedGroups.map((group) => (
                    <div key={group.name} className="mb-2">
                      <h3 className="px-3 pb-0.5 text-[11px] font-medium text-stone-400">
                        {group.name}
                      </h3>
                      {group.feeds.map((feed) => (
                        <button
                          key={feed.id}
                          type="button"
                          data-testid={`feed-row-${feed.id}`}
                          aria-current={isSelected('feed', feed.id) ? 'page' : undefined}
                          onClick={() => onSelectScope('feed', feed.id)}
                          className={`${rowBase} ${isSelected('feed', feed.id) ? rowSelected : rowIdle}`}
                        >
                          <span
                            className={`min-w-0 flex-1 truncate ${
                              feed.paused ? 'text-stone-400' : ''
                            }`}
                          >
                            {feed.title}
                          </span>
                          {feed.error_count > 0 ? (
                            <span
                              role="img"
                              title={feed.last_error || 'Feed error'}
                              aria-label={`Error: ${feed.last_error || 'feed error'}`}
                              className="flex h-4 w-4 shrink-0 items-center justify-center rounded-full bg-red-100 text-[10px] font-bold text-red-700"
                            >
                              !
                            </span>
                          ) : null}
                          {feed.paused ? (
                            <span className="shrink-0 text-[10px] uppercase tracking-wide text-stone-400">
                              paused
                            </span>
                          ) : null}
                          <span className="shrink-0 text-xs tabular-nums text-stone-500">
                            {feed.unread_count}
                          </span>
                        </button>
                      ))}
                    </div>
                  ))
                )}
              </div>
            ) : null}
          </section>
        </div>

        <div className="border-t border-stone-200 p-3">
          <button
            type="button"
            onClick={onAddFeed}
            className="flex w-full items-center justify-center gap-1 rounded-md border border-stone-300 bg-white px-3 py-1.5 text-sm font-medium text-stone-700 transition-colors hover:border-stone-400 hover:bg-stone-50 hover:text-stone-900"
          >
            Manage Feeds
          </button>
        </div>
      </aside>
    </>
  )
}
