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
const stylesCss =
  fs && nodeProcess
    ? fs.readFileSync(`${nodeProcess.cwd()}/src/styles.css`, 'utf8')
    : ''

const themeBlock = stylesCss.match(/@theme\s*\{([\s\S]*?)\n\}/)?.[1] ?? ''
const darkBlock =
  stylesCss.match(/:root\[data-theme="dark"\]\s*\{([\s\S]*?)\n\}/)?.[1] ?? ''

function colorTokens(block: string): string[] {
  return [...block.matchAll(/(--color-[a-z0-9-]+)\s*:/g)].map((match) => match[1])
}

describe('dark mode token contract', () => {
  it('registers a dark custom variant keyed on the data-theme attribute', () => {
    expect(stylesCss).toMatch(
      /@custom-variant\s+dark\s+\(&:where\(\[data-theme="dark"\],\s*\[data-theme="dark"\]\s*\*\)\);/,
    )
  })

  it('keeps the light color scheme explicit on :root', () => {
    expect(stylesCss).toMatch(/:root\s*\{[\s\S]*?color-scheme:\s*light;/)
  })

  it('overrides every light @theme color token in the dark theme', () => {
    const lightTokens = colorTokens(themeBlock)
    expect(lightTokens.length).toBeGreaterThanOrEqual(28)

    const darkTokens = new Set(colorTokens(darkBlock))
    const missing = lightTokens.filter((token) => !darkTokens.has(token))
    expect(missing, `dark theme is missing: ${missing.join(', ')}`).toEqual([])
  })

  it('defines the semantic light palette consumed by alerts, fills, scrims, and toasts', () => {
    const required = [
      'cobalt-fill',
      'cobalt-fill-hover',
      'crimson-fill',
      'crimson-fill-hover',
      'crimson-soft',
      'crimson-soft-hover',
      'crimson-border',
      'amber-soft',
      'amber-ink',
      'emerald',
      'scrim',
      'toast-bg',
      'toast-ink',
    ]

    for (const token of required) {
      expect(themeBlock).toContain(`--color-${token}:`)
      expect(darkBlock).toContain(`--color-${token}:`)
    }
  })

  it('sets a dark color scheme and the contrast-verified dark surfaces', () => {
    expect(darkBlock).toContain('color-scheme: dark;')
    expect(darkBlock).toContain('--color-canvas: #111419;')
    expect(darkBlock).toContain('--color-surface: #181c23;')
    expect(darkBlock).toContain('--color-ink: #eef2f6;')
    expect(darkBlock).toContain('--color-prose: #d4dce6;')
    expect(darkBlock).toContain('--color-muted: #9aa6b8;')
    expect(darkBlock).toContain('--color-cobalt: #60a5fa;')
    expect(darkBlock).toContain('--color-scrim: rgba(3, 6, 12, 0.68);')
    expect(darkBlock).toContain('--color-toast-bg: #232a36;')
  })

  it('lets system-dark browsers paint a dark canvas before the theme script runs', () => {
    expect(stylesCss).toMatch(
      /@media\s*\(prefers-color-scheme:\s*dark\)\s*\{[\s\S]*?:root:not\(\[data-theme="light"\]\)\s*\{[\s\S]*?--color-canvas:\s*#111419;[\s\S]*?--color-ink:\s*#eef2f6;/,
    )
  })

  it('keeps explicit light mode light even on a dark operating system', () => {
    expect(stylesCss).not.toMatch(
      /@media\s*\(prefers-color-scheme:\s*dark\)\s*\{[\s\S]*?:root\[data-theme="light"\]\s*\{/,
    )
  })
})

describe('smoked Liquid Glass dark chrome', () => {
  const darkChromeSelectors = [
    ':root[data-theme="dark"] .edition-glass-bar',
    ':root[data-theme="dark"] .edition-glass-orb',
    ':root[data-theme="dark"] button:active .edition-glass-orb',
    ':root[data-theme="dark"] .edition-collapse-btn',
    ':root[data-theme="dark"] .edition-glass-segment::before',
    ':root[data-theme="dark"] .edition-glass-segment-btn',
    ':root[data-theme="dark"] .edition-glass-segment-btn[aria-pressed="true"]',
    ':root[data-theme="dark"] .edition-glass-segment-btn[aria-pressed="true"]::before',
    ':root[data-theme="dark"] .edition-glass-popover',
    ':root[data-theme="dark"] .edition-action-strip::before',
    ':root[data-theme="dark"] .edition-action-btn',
    ':root[data-theme="dark"] .edition-action-btn-active-blue',
    ':root[data-theme="dark"] .edition-action-btn-active-blue::before',
    ':root[data-theme="dark"] .edition-action-btn-active-amber',
    ':root[data-theme="dark"] .edition-action-btn-active-amber::before',
    ':root[data-theme="dark"] .edition-duo-dock',
    ':root[data-theme="dark"] .edition-duo-dock-btn',
    ':root[data-theme="dark"] .edition-duo-dock-btn[data-active="true"]',
    ':root[data-theme="dark"] .edition-mobile-tab-active',
    ':root[data-theme="dark"] [data-read=\'true\'] .edition-prose img',
  ]

  it('scopes every glass and chrome override to the dark theme', () => {
    for (const selector of darkChromeSelectors) {
      expect(stylesCss, `missing dark chrome selector: ${selector}`).toContain(
        `${selector} {`,
      )
    }
  })

  it('uses smoked, translucent dark glass rather than light glass values', () => {
    expect(stylesCss).toContain(
      'linear-gradient(155deg, rgba(22, 27, 35, 0.90), rgba(16, 20, 27, 0.86))',
    )
    expect(stylesCss).toContain(
      'linear-gradient(145deg, rgba(36, 44, 56, 0.90), rgba(24, 30, 39, 0.78))',
    )
    expect(stylesCss).toMatch(
      /:root\[data-theme="dark"\] \.edition-glass-segment::before\s*\{[\s\S]*?background:\s*rgba\(12, 16, 22, 0\.55\);[\s\S]*?inset 0 1px 2px rgba\(0, 0, 0, 0\.45\)/,
    )
    expect(stylesCss).toMatch(
      /:root\[data-theme="dark"\] \.edition-duo-dock\s*\{[\s\S]*?border:\s*0\.75px solid rgba\(176, 204, 228, 0\.18\);/,
    )
    expect(stylesCss).toMatch(
      /:root\[data-theme="dark"\] \.edition-duo-dock-btn\[data-active="true"\]\s*\{[\s\S]*?color:\s*#7cc4fa;/,
    )
    expect(stylesCss).toMatch(
      /:root\[data-theme="dark"\] \.edition-mobile-tab-active\s*\{[\s\S]*?color:\s*#7cc4fa;/,
    )
  })

  it('dims read images only inside the dark theme', () => {
    expect(stylesCss).toMatch(
      /:root\[data-theme="dark"\] \[data-read='true'\] \.edition-prose img\s*\{[\s\S]*?filter:\s*grayscale\(1\);[\s\S]*?opacity:\s*0\.55;/,
    )
  })
})

describe('Tailwind layer precedence for responsive display utilities', () => {
  it('places .edition-action-btn in the components layer so sm:hidden wins at 640px and up', () => {
    const componentsLayer =
      stylesCss.match(/^@layer components \{([\s\S]*?)^\}/m)?.[1] ?? ''
    expect(componentsLayer).toMatch(
      /\.edition-action-btn\s*\{[\s\S]*?display:\s*inline-flex;/,
    )
  })
})
