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

describe('iPhone Duo Safari CSS architecture', () => {
  it('defines all four physical safe-area custom properties on :root', () => {
    expect(stylesCss).toContain('--safe-top: env(safe-area-inset-top, 0px)')
    expect(stylesCss).toContain('--safe-right: env(safe-area-inset-right, 0px)')
    expect(stylesCss).toContain('--safe-bottom: env(safe-area-inset-bottom, 0px)')
    expect(stylesCss).toContain('--safe-left: env(safe-area-inset-left, 0px)')
  })

  it('uses physical padding-left/right and scroll-padding-right with additive gutter', () => {
    expect(stylesCss).toContain('padding-left: calc(1rem + var(--safe-left))')
    expect(stylesCss).toContain('padding-right: calc(1rem + var(--safe-right))')
    expect(stylesCss).toContain('scroll-padding-right: calc(1rem + var(--safe-right))')
    expect(stylesCss).not.toMatch(/padding-inline-(start|end):\s*.*--safe-(left|right)/)
  })

  it('uses 100dvh and overflow-x: clip for sticky header safety across Safari chrome transitions', () => {
    expect(stylesCss).toContain('min-height: 100dvh')
    expect(stylesCss).toContain('overflow-x: clip')
  })

  it('compacts mobile chrome on short landscape viewports and progressively supports book pose', () => {
    expect(stylesCss).toMatch(/@media\s*\(max-height:\s*460px\)/)
    expect(stylesCss).toContain('@media (horizontal-viewport-segments: 2)')
    expect(stylesCss).toContain('env(viewport-segment-width 0 0)')
    expect(stylesCss).toContain('env(viewport-segment-width 1 0)')
  })

  it('sets 16px font size on touch inputs under pointer: coarse to prevent iOS Safari auto-zoom', () => {
    expect(stylesCss).toMatch(/@media\s*\(pointer:\s*coarse\)[\s\S]*textarea[\s\S]*font-size:\s*16px/)
  })

  it('anchors the gutter rail in the safe-area column and reclaims bottom chrome space', () => {
    expect(stylesCss).toContain('.edition-duo-gutter-rail')
    expect(stylesCss).toContain('bottom: max(0.75rem, var(--safe-bottom))')
    expect(stylesCss).toContain(
      'max-height: calc(100dvh - 260px - max(0.75rem, var(--safe-bottom)))',
    )
    expect(stylesCss).toContain('overflow-y: auto')
    expect(stylesCss).toContain('[data-duo-gutter="right"]')
    expect(stylesCss).toContain('right: 0')
    expect(stylesCss).toContain('width: max(68px, var(--safe-right))')
    expect(stylesCss).toContain('[data-duo-gutter="left"]')
    expect(stylesCss).toContain('left: 0')
    expect(stylesCss).toContain('width: max(68px, var(--safe-left))')
    expect(stylesCss).toContain(
      '.edition-reader-shell[data-duo-gutter] .edition-main',
    )
    expect(stylesCss).toContain(
      'padding-bottom: calc(1.25rem + var(--safe-bottom))',
    )
    expect(stylesCss).toContain(
      '.edition-reader-shell[data-duo-gutter] .edition-mobile-toast',
    )
    expect(stylesCss).toContain('bottom: calc(1rem + var(--safe-bottom))')
    expect(stylesCss).toContain(
      '.edition-reader-shell[data-duo-gutter] [data-testid="mobile-header-search"]',
    )
  })

  it('reserves a forced 68px gutter and clears card padding even when the safe inset is zero', () => {
    expect(stylesCss).toContain(
      'padding-right: calc(1rem + max(68px, var(--safe-right)))',
    )
    expect(stylesCss).toContain(
      'padding-left: calc(1rem + max(68px, var(--safe-left)))',
    )
  })

  it('scales reading typography when the text size preference is large', () => {
    expect(stylesCss).toContain('[data-text-size="large"]')
    expect(stylesCss).toContain('font-size: 1.125rem')
    expect(stylesCss).toContain('line-height: 1.72')
  })

  it('gives coarse-pointer sidebar buttons a 44px minimum touch target', () => {
    expect(stylesCss).toMatch(
      /@media\s*\(pointer:\s*coarse\)\s*\{[\s\S]*?\[data-testid="sidebar"\] button\s*\{[\s\S]*?min-height:\s*44px/,
    )
  })

  it('keeps short-landscape header rows compact while buttons stay touch-sized', () => {
    expect(stylesCss).toMatch(
      /@media\s*\(max-height:\s*460px\)[^{]*\{[\s\S]*?\.edition-mobile-header-row\s*\{[\s\S]*?min-height:\s*2\.5rem;[\s\S]*?padding-top:\s*0\.125rem;[\s\S]*?padding-bottom:\s*0\.125rem;/,
    )
    expect(stylesCss).toMatch(
      /@media\s*\(max-height:\s*460px\)[^{]*\{[\s\S]*?\.edition-mobile-header-row button\s*\{[\s\S]*?min-height:\s*2\.25rem;[\s\S]*?min-width:\s*2\.25rem;/,
    )
  })

  it('resets forced gutter padding and search hiding in book pose', () => {
    const bookPose = stylesCss.slice(
      stylesCss.indexOf('@media (horizontal-viewport-segments: 2)'),
    )
    expect(bookPose).toContain(
      '.edition-reader-shell[data-duo-gutter="right"] .safe-px-4',
    )
    expect(bookPose).toContain(
      '.edition-reader-shell[data-duo-gutter="left"] .safe-px-4',
    )
    expect(bookPose).toContain('padding-right: calc(1rem + var(--safe-right))')
    expect(bookPose).toContain('padding-left: calc(1rem + var(--safe-left))')
    expect(bookPose).toMatch(
      /\.edition-reader-shell\[data-duo-gutter\] \[data-testid="mobile-header-search"\]\s*\{\s*display:\s*flex;/,
    )
  })
})
