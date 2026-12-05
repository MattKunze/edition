import { describe, expect, it } from 'vitest'
import {
  RAW_CHANGELOG,
  RELEASE_NOTES,
  parseChangelog,
  parseInlineFormatting,
  validateChangelog,
  type ReleaseNoteEntry,
} from './changelog'

describe('parseInlineFormatting', () => {
  it('returns a single text segment for plain text', () => {
    expect(parseInlineFormatting('Plain release note text')).toEqual([
      { kind: 'text', text: 'Plain release note text' },
    ])
  })

  it('splits a bold span and keeps the surrounding text', () => {
    expect(parseInlineFormatting('Read **Settings -> Releases** today')).toEqual([
      { kind: 'text', text: 'Read ' },
      { kind: 'strong', text: 'Settings -> Releases' },
      { kind: 'text', text: ' today' },
    ])
  })

  it('splits a code span and keeps the surrounding text', () => {
    expect(parseInlineFormatting('Run `edition reset-password` now')).toEqual([
      { kind: 'text', text: 'Run ' },
      { kind: 'code', text: 'edition reset-password' },
      { kind: 'text', text: ' now' },
    ])
  })

  it('handles mixed bold and code spans in order', () => {
    expect(
      parseInlineFormatting(
        'Use `edition reset-password` then **restart the server**.',
      ),
    ).toEqual([
      { kind: 'text', text: 'Use ' },
      { kind: 'code', text: 'edition reset-password' },
      { kind: 'text', text: ' then ' },
      { kind: 'strong', text: 'restart the server' },
      { kind: 'text', text: '.' },
    ])
  })

  it('keeps an unmatched backtick as literal text', () => {
    expect(parseInlineFormatting('see `unclosed code')).toEqual([
      { kind: 'text', text: 'see `unclosed code' },
    ])
  })

  it('keeps unmatched bold markers as literal text', () => {
    expect(parseInlineFormatting('see **unclosed strong')).toEqual([
      { kind: 'text', text: 'see **unclosed strong' },
    ])
  })

  it('does not parse emphasis inside a code span', () => {
    expect(parseInlineFormatting('`**not bold**`')).toEqual([
      { kind: 'code', text: '**not bold**' },
    ])
  })

  it('does not strip text around an empty code pair', () => {
    expect(parseInlineFormatting('before `` after')).toEqual([
      { kind: 'text', text: 'before `` after' },
    ])
  })

  it('keeps scanning after an empty code pair', () => {
    expect(parseInlineFormatting('`` `x`')).toEqual([
      { kind: 'text', text: '`` ' },
      { kind: 'code', text: 'x' },
    ])
  })
})

describe('parseChangelog', () => {
  const markdown = [
    '# Changelog',
    '',
    'Preamble text that must be ignored.',
    '',
    '## 2026-12-05: Newer release',
    '',
    '### Added',
    '- **Thing:** Ships with `code`.',
    '- Plain item',
    '',
    '### Fixed',
    '- Fixed it',
    '',
    '### Empty',
    '',
    '## 2026-12-01 - Older release',
    '',
    '- Direct bullet without a subsection',
    '',
    '### Changed',
    '* **Second section:** Changed.',
  ].join('\r\n')

  it('normalizes CRLF, ignores preamble, and parses releases with subsections', () => {
    const entries = parseChangelog(markdown)

    expect(entries).toHaveLength(2)
    expect(entries[0].date).toBe('2026-12-05')
    expect(entries[0].title).toBe('Newer release')
    expect(entries[0].sections).toEqual([
      {
        heading: 'Added',
        items: [
          [
            { kind: 'strong', text: 'Thing:' },
            { kind: 'text', text: ' Ships with ' },
            { kind: 'code', text: 'code' },
            { kind: 'text', text: '.' },
          ],
          [{ kind: 'text', text: 'Plain item' }],
        ],
      },
      {
        heading: 'Fixed',
        items: [[{ kind: 'text', text: 'Fixed it' }]],
      },
    ])
  })

  it('tolerates dash headings and puts direct bullets under Changes', () => {
    const entries = parseChangelog(markdown)

    expect(entries[1].date).toBe('2026-12-01')
    expect(entries[1].title).toBe('Older release')
    expect(entries[1].sections).toEqual([
      {
        heading: 'Changes',
        items: [[{ kind: 'text', text: 'Direct bullet without a subsection' }]],
      },
      {
        heading: 'Changed',
        items: [
          [
            { kind: 'strong', text: 'Second section:' },
            { kind: 'text', text: ' Changed.' },
          ],
        ],
      },
    ])
  })

  it('drops empty sections and ignores empty list items', () => {
    const entries = parseChangelog(
      '## 2026-11-01: One\n\n### Added\n\n- \n\n### Fixed\n- Real fix\n',
    )

    expect(entries).toEqual<ReleaseNoteEntry[]>([
      {
        date: '2026-11-01',
        title: 'One',
        sections: [
          {
            heading: 'Fixed',
            items: [[{ kind: 'text', text: 'Real fix' }]],
          },
        ],
      },
    ])
  })

  it('joins wrapped continuation lines onto the current bullet item', () => {
    const entries = parseChangelog(
      '## 2026-12-05: Wrapped release\n\n### Added\n- **Long item:** first line\n  second line with `code`\n- Second bullet\n',
    )

    expect(entries[0].sections[0].items).toEqual([
      [
        { kind: 'strong', text: 'Long item:' },
        { kind: 'text', text: ' first line second line with ' },
        { kind: 'code', text: 'code' },
      ],
      [{ kind: 'text', text: 'Second bullet' }],
    ])
  })

  it('returns no entries when the markdown has no release headings', () => {
    expect(parseChangelog('# Changelog\n\nIntro only.\n')).toEqual([])
  })
})

describe('validateChangelog', () => {
  it('flags non-dated release headings like ## Unreleased and orphaned bullets', () => {
    const errors = validateChangelog(
      '# Changelog\n\n## Unreleased\n\n### Added\n- Hidden item\n\n## 2026-12-05: Valid\n\n### Added\n- Shown item\n',
    )

    expect(errors.length).toBeGreaterThanOrEqual(1)
    expect(errors[0]).toMatch(/Unreleased/)
  })

  it('accepts properly dated reverse-chronological markdown', () => {
    expect(
      validateChangelog(
        '# Changelog\n\nIntro line.\n\n## 2026-12-05: New\n\n### Added\n- Item\n',
      ),
    ).toEqual([])
  })
})

describe('RELEASE_NOTES contract with the repository CHANGELOG.md', () => {
  it('parses at least six dated releases in newest-first order with no format errors', () => {
    expect(validateChangelog(RAW_CHANGELOG)).toEqual([])
    expect(RELEASE_NOTES.length).toBeGreaterThanOrEqual(6)

    for (const entry of RELEASE_NOTES) {
      expect(entry.date).toMatch(/^\d{4}-\d{2}-\d{2}$/)
      expect(entry.title.trim().length).toBeGreaterThan(0)
      expect(entry.sections.length).toBeGreaterThanOrEqual(1)
      for (const section of entry.sections) {
        expect(section.heading.trim().length).toBeGreaterThan(0)
        expect(section.items.length).toBeGreaterThanOrEqual(1)
        for (const item of section.items) {
          expect(item.length).toBeGreaterThanOrEqual(1)
        }
      }
    }

    for (let index = 0; index < RELEASE_NOTES.length - 1; index += 1) {
      expect(RELEASE_NOTES[index].date >= RELEASE_NOTES[index + 1].date).toBe(
        true,
      )
    }

    expect(RELEASE_NOTES[0].date >= '2026-12-05').toBe(true)
    expect(RELEASE_NOTES[RELEASE_NOTES.length - 1].date).toBe('2026-11-27')
  })
})
