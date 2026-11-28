export interface ShortcutsModalProps {
  open: boolean
  onClose: () => void
}

interface ShortcutRow {
  keys: string[]
  description: string
}

interface ShortcutGroup {
  title: string
  rows: ShortcutRow[]
}

const SHORTCUT_GROUPS: ShortcutGroup[] = [
  {
    title: 'Navigation',
    rows: [
      { keys: ['j'], description: 'Next item (collapses the open cluster first)' },
      { keys: ['k'], description: 'Previous item' },
      { keys: ['n'], description: 'Move selection down without expanding' },
      { keys: ['p'], description: 'Move selection up without expanding' },
      { keys: ['o', 'Enter'], description: 'Expand or collapse the selected item' },
      { keys: ['[', ']'], description: 'Previous / next source tab in an expanded cluster' },
    ],
  },
  {
    title: 'Triage',
    rows: [
      { keys: ['m'], description: 'Toggle read / unread' },
      { keys: ['s'], description: 'Toggle saved' },
      { keys: ['+', '='], description: 'Toggle "Into this"' },
      { keys: ['-'], description: 'Toggle "Not into this" (dim, stays unread)' },
      { keys: ['v'], description: 'Open the original in a new tab' },
    ],
  },
  {
    title: 'Stream',
    rows: [
      { keys: ['r'], description: 'Toggle ranked / chronological order' },
      { keys: ['Shift+A'], description: 'Mark all unread in the stream as read' },
    ],
  },
  {
    title: 'Jump',
    rows: [
      { keys: ['g a'], description: 'Jump to All Unread' },
      { keys: ['g s'], description: 'Jump to Saved' },
      { keys: ['g t'], description: 'Open the quick topic / feed switcher' },
      { keys: ['/'], description: 'Focus search' },
    ],
  },
  {
    title: 'Help',
    rows: [
      { keys: ['?'], description: 'Show this keyboard shortcut sheet' },
      { keys: ['Esc'], description: 'Collapse an expanded item or close a modal / palette' },
    ],
  },
]

export function ShortcutsModal({ open, onClose }: ShortcutsModalProps) {
  if (!open) {
    return null
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/30 p-4">
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Keyboard shortcuts"
        className="max-h-[85vh] w-full max-w-2xl overflow-y-auto rounded-lg bg-white p-6 shadow-xl"
      >
        <div className="mb-4 flex items-center justify-between">
          <h2 className="text-lg font-semibold text-gray-900">Keyboard shortcuts</h2>
          <button
            type="button"
            aria-label="Close keyboard shortcuts"
            onClick={onClose}
            className="rounded px-2 py-1 text-gray-500 hover:bg-gray-100 hover:text-gray-900"
          >
            ×
          </button>
        </div>
        <div className="grid gap-6 sm:grid-cols-2">
          {SHORTCUT_GROUPS.map((group) => (
            <section key={group.title}>
              <h3 className="mb-2 text-xs font-semibold uppercase tracking-wide text-gray-500">{group.title}</h3>
              <dl className="space-y-2">
                {group.rows.map((row) => (
                  <div key={row.description} className="flex items-start justify-between gap-4">
                    <dt className="flex flex-shrink-0 gap-1">
                      {row.keys.map((key) => (
                        <kbd
                          key={key}
                          className="rounded border border-gray-300 bg-gray-50 px-1.5 py-0.5 font-mono text-xs text-gray-700"
                        >
                          {key}
                        </kbd>
                      ))}
                    </dt>
                    <dd className="text-right text-sm text-gray-600">{row.description}</dd>
                  </div>
                ))}
              </dl>
            </section>
          ))}
        </div>
      </div>
    </div>
  )
}
