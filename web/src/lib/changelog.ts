import rawChangelog from '../../../CHANGELOG.md?raw'

export interface ReleaseNoteSegment {
  kind: 'text' | 'strong' | 'code'
  text: string
}

export interface ReleaseNoteSection {
  heading: string
  items: ReleaseNoteSegment[][]
}

export interface ReleaseNoteEntry {
  date: string
  title: string
  sections: ReleaseNoteSection[]
}

const CODE_DELIMITER = '`'
const STRONG_DELIMITER = '**'

export function parseInlineFormatting(text: string): ReleaseNoteSegment[] {
  const segments: ReleaseNoteSegment[] = []
  let cursor = 0
  let literalStart = 0

  while (cursor < text.length) {
    const codeIndex = text.indexOf(CODE_DELIMITER, cursor)
    const strongIndex = text.indexOf(STRONG_DELIMITER, cursor)
    if (codeIndex === -1 && strongIndex === -1) break

    const codeFirst =
      strongIndex === -1 || (codeIndex !== -1 && codeIndex < strongIndex)
    const openIndex = codeFirst ? codeIndex : strongIndex
    const delimiter = codeFirst ? CODE_DELIMITER : STRONG_DELIMITER
    const closeIndex = text.indexOf(delimiter, openIndex + delimiter.length)

    if (closeIndex === -1) {
      cursor = openIndex + delimiter.length
      continue
    }
    if (closeIndex === openIndex + delimiter.length) {
      cursor = closeIndex + delimiter.length
      continue
    }

    if (openIndex > literalStart) {
      segments.push({ kind: 'text', text: text.slice(literalStart, openIndex) })
    }
    segments.push({
      kind: codeFirst ? 'code' : 'strong',
      text: text.slice(openIndex + delimiter.length, closeIndex),
    })
    cursor = closeIndex + delimiter.length
    literalStart = cursor
  }

  if (literalStart < text.length) {
    segments.push({ kind: 'text', text: text.slice(literalStart) })
  }
  return segments
}

const RELEASE_HEADING = /^##\s+(\d{4}-\d{2}-\d{2})\s*(?::|-)\s*(.+?)\s*$/
const ANY_H2_HEADING = /^##\s+(.*)$/
const SECTION_HEADING = /^###\s+(.+?)\s*$/
const LIST_ITEM = /^[-*]\s+(.*)$/

export function parseChangelog(markdown: string): ReleaseNoteEntry[] {
  const entries: ReleaseNoteEntry[] = []
  let current: ReleaseNoteEntry | null = null
  let section: ReleaseNoteSection | null = null
  let pendingItem: string | null = null

  function flushItem(): void {
    if (section && pendingItem !== null) {
      const trimmed = pendingItem.trim()
      if (trimmed.length > 0) {
        section.items.push(parseInlineFormatting(trimmed))
      }
    }
    pendingItem = null
  }

  function finishSection(): void {
    flushItem()
    if (current && section && section.items.length > 0) {
      current.sections.push(section)
    }
    section = null
  }

  function finishEntry(): void {
    finishSection()
    if (current) entries.push(current)
    current = null
  }

  for (const rawLine of markdown.replace(/\r\n/g, '\n').split('\n')) {
    const line = rawLine.trimEnd()

    const release = RELEASE_HEADING.exec(line)
    if (release) {
      finishEntry()
      current = { date: release[1], title: release[2].trim(), sections: [] }
      continue
    }
    if (ANY_H2_HEADING.test(line)) {
      finishEntry()
      continue
    }
    if (!current) continue

    if (line.trim() === '') {
      flushItem()
      continue
    }

    const heading = SECTION_HEADING.exec(line)
    if (heading) {
      finishSection()
      section = { heading: heading[1].trim(), items: [] }
      continue
    }

    const item = LIST_ITEM.exec(line)
    if (item) {
      flushItem()
      const text = item[1].trim()
      if (!text) continue
      if (!section) section = { heading: 'Changes', items: [] }
      pendingItem = text
      continue
    }

    if (pendingItem !== null) {
      pendingItem = `${pendingItem} ${line.trim()}`
    }
  }

  finishEntry()
  return entries
}

export function validateChangelog(markdown: string): string[] {
  const errors: string[] = []
  let inValidRelease = false
  let lineNumber = 0

  for (const rawLine of markdown.replace(/\r\n/g, '\n').split('\n')) {
    lineNumber += 1
    const line = rawLine.trimEnd()
    if (ANY_H2_HEADING.test(line)) {
      if (RELEASE_HEADING.test(line)) {
        inValidRelease = true
      } else {
        inValidRelease = false
        errors.push(
          `Line ${lineNumber}: unrecognized release heading "${line}" (expected "## YYYY-MM-DD: Title")`,
        )
      }
      continue
    }
    if (!inValidRelease && (SECTION_HEADING.test(line) || LIST_ITEM.test(line))) {
      errors.push(
        `Line ${lineNumber}: changelog content outside a dated release heading ("${line}")`,
      )
    }
  }
  return errors
}

export const RAW_CHANGELOG: string = rawChangelog

export const RELEASE_NOTES: readonly ReleaseNoteEntry[] =
  parseChangelog(rawChangelog)
