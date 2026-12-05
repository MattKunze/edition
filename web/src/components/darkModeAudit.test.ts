import { describe, expect, it } from 'vitest'

interface NodeFsLike {
  readFileSync(path: string, encoding: 'utf8'): string
}

interface NodeProcessLike {
  cwd(): string
  getBuiltinModule?(id: string): NodeFsLike | undefined
}

const nodeProcess = (globalThis as { process?: NodeProcessLike }).process
const fs = nodeProcess?.getBuiltinModule?.('node:fs')

/**
 * Reader and modal components that must use the semantic dark-aware palette
 * defined in src/styles.css. Adding a hardcoded light-only Tailwind color
 * here will silently look wrong in dark mode, so this audit fails loudly.
 */
const ownedComponents = [
  'FeedManagerModal.tsx',
  'TopicManagerModal.tsx',
  'FrontPage.tsx',
  'Sidebar.tsx',
  'StoryCard.tsx',
  'QuickSwitcher.tsx',
  'ShortcutsModal.tsx',
  'SaveUrlBar.tsx',
  'ExpandedArticle.tsx',
  'PreviousCoveragePanel.tsx',
  'SubArticleRow.tsx',
  'StreamList.tsx',
  'MobileTabBar.tsx',
] as const

interface ForbiddenColorRule {
  description: string
  pattern: RegExp
}

const forbiddenColorRules: ForbiddenColorRule[] = [
  { description: 'opaque white background', pattern: /\bbg-white\b/ },
  { description: 'ink-tinted modal scrim', pattern: /\bbg-ink\// },
  { description: 'black modal scrim', pattern: /\bbg-black\// },
  {
    description: 'zinc palette utility',
    pattern: /\b(?:bg|text|border|divide)-zinc-/,
  },
  {
    description: 'red soft or solid fill',
    pattern: /\b(?:bg|border)-red-(?:50|100|200|600|700)\b/,
  },
  { description: 'red text', pattern: /\btext-red-(?:600|700)\b/ },
  {
    description: 'amber warning banner surface',
    pattern: /\bbg-amber-50\b/,
  },
  {
    description: 'amber warning banner text',
    pattern: /\btext-amber-800\b/,
  },
  { description: 'blue solid fill', pattern: /\bbg-blue-700\b/ },
  { description: 'blue solid hover', pattern: /\bbg-blue-800\b/ },
  {
    description: 'blue accent utility',
    pattern: /\b(?:text|border|border-l|outline)-blue-(?:700|800)\b/,
  },
  {
    description: 'emerald text palette',
    pattern: /\btext-emerald-(?:600|700)\b/,
  },
  {
    description: 'solid cobalt with white text (use bg-cobalt-fill)',
    pattern: /\bbg-cobalt(?![-\w])[^"'\n]*\btext-white\b/,
  },
  {
    description: 'solid crimson with white text (use bg-crimson-fill)',
    pattern: /\bbg-crimson(?![-\w])[^"'\n]*\btext-white\b/,
  },
]

function sourceFor(file: string): string {
  if (!fs || !nodeProcess) {
    throw new Error('node:fs is unavailable; cannot audit component sources')
  }
  return fs.readFileSync(
    `${nodeProcess.cwd()}/src/components/${file}`,
    'utf8',
  )
}

function violationsFor(file: string): string[] {
  const lines = sourceFor(file).split('\n')
  return lines.flatMap((line, index) =>
    forbiddenColorRules.flatMap(({ description, pattern }) =>
      pattern.test(line)
        ? [`${file}:${index + 1} — ${description}: ${line.trim()}`]
        : [],
    ),
  )
}

describe('dark mode audit: production components', () => {
  for (const file of ownedComponents) {
    it(`${file} uses only dark-aware semantic color tokens`, () => {
      const violations = violationsFor(file)
      expect(
        violations,
        `Light-only color regressions in ${file}:\n${violations.join('\n')}`,
      ).toEqual([])
    })
  }
})
