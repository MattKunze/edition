import type { SidebarData, StreamScope } from '../api/types'

export interface TopicPillsProps {
  sidebar: SidebarData | null
  activeScope: StreamScope
  scopeId: number | null
  onSelectScope: (scope: StreamScope, scopeId?: number | null) => void
}

const pillBase =
  'shrink-0 rounded-full px-3 py-1 text-sm transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-blue-500'
const pillActive = 'bg-blue-700 text-white'
const pillIdle = 'border border-stone-300 bg-white text-stone-700 hover:bg-stone-100'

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
      className="no-scrollbar flex gap-2 overflow-x-auto whitespace-nowrap px-4 py-2"
    >
      <button
        type="button"
        aria-pressed={allActive}
        onClick={() => onSelectScope('all')}
        className={`${pillBase} ${allActive ? pillActive : pillIdle}`}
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
            className={`${pillBase} ${selected ? pillActive : pillIdle}`}
          >
            {topic.name}
          </button>
        )
      })}
    </nav>
  )
}
