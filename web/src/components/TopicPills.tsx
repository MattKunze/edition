import type { SidebarData, StreamScope } from '../api/types'

export interface TopicPillsProps {
  sidebar: SidebarData | null
  activeScope: StreamScope
  scopeId: number | null
  onSelectScope: (scope: StreamScope, scopeId?: number | null) => void
}

const tabBase =
  'edition-topic-pill shrink-0 border-b-2 px-1 py-2.5 text-[13px] transition-colors duration-150 focus:outline-none focus-visible:rounded-sm focus-visible:text-cobalt focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-cobalt'
const tabActive = 'border-cobalt font-medium text-ink'
const tabIdle = 'border-transparent text-muted hover:text-ink'

export function TopicPills({
  sidebar,
  activeScope,
  scopeId,
  onSelectScope,
}: TopicPillsProps) {
  const topics = (sidebar?.topics ?? [])
    .filter((topic) => topic.feedback_value !== -1 && !topic.is_dimmed)
    .sort(
      (a, b) =>
        b.sort_score - a.sort_score ||
        b.unread_count - a.unread_count ||
        a.name.localeCompare(b.name),
    )

  const allActive = activeScope === 'all'

  return (
    <nav
      data-testid="topic-pills"
      aria-label="Topics"
      className="no-scrollbar flex gap-2 overflow-x-auto whitespace-nowrap safe-px-4 safe-scroll-px-4"
    >
      <button
        type="button"
        aria-pressed={allActive}
        onClick={() => onSelectScope('all')}
        className={`${tabBase} ${allActive ? tabActive : tabIdle}`}
      >
        All
      </button>
      {topics.map((topic) => {
        const selected = activeScope === 'topic' && scopeId === topic.id
        return (
          <button
            key={topic.id}
            type="button"
            aria-pressed={selected}
            onClick={() => onSelectScope('topic', topic.id)}
            className={`${tabBase} ml-2 ${selected ? tabActive : tabIdle}`}
          >
            {topic.name}
          </button>
        )
      })}
    </nav>
  )
}
