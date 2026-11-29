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

describe('iOS 27 Liquid Glass styling', () => {
  it('defines the frosted single-row header bar surface', () => {
    expect(stylesCss).toContain('.edition-glass-bar {')
    expect(stylesCss).toContain(
      'linear-gradient(155deg, rgba(247, 250, 253, 0.92), rgba(235, 243, 248, 0.88))',
    )
    expect(stylesCss).toContain(
      '-webkit-backdrop-filter: blur(22px) saturate(180%)',
    )
    expect(stylesCss).toContain('backdrop-filter: blur(22px) saturate(180%)')
    expect(stylesCss).toContain(
      'border-bottom: 0.5px solid rgba(138, 165, 184, 0.34)',
    )
  })

  it('defines the 34px glass orb with press feedback inside a 44px hit box', () => {
    expect(stylesCss).toMatch(
      /\.edition-glass-orb\s*\{[\s\S]*?width:\s*34px;[\s\S]*?height:\s*34px;/,
    )
    expect(stylesCss).toContain(
      'linear-gradient(145deg, rgba(255, 255, 255, 0.92), rgba(226, 239, 247, 0.72))',
    )
    expect(stylesCss).toContain(
      'inset 0 -1px 1px rgba(127, 154, 173, 0.25)',
    )
    expect(stylesCss).toContain(
      '-webkit-backdrop-filter: blur(16px) saturate(150%)',
    )
    expect(stylesCss).toMatch(
      /button:active \.edition-glass-orb\s*\{[\s\S]*?transform:\s*scale\(0\.95\)/,
    )
  })

  it('defines the native segmented control with a recessed track and floating pill', () => {
    expect(stylesCss).toContain('.edition-glass-segment {')
    expect(stylesCss).toContain('background: rgba(184, 206, 220, 0.36)')
    expect(stylesCss).toContain(
      'box-shadow: inset 0 1px 2px rgba(68, 100, 121, 0.14)',
    )
    expect(stylesCss).toContain('.edition-glass-segment-btn {')
    expect(stylesCss).toMatch(
      /\.edition-glass-segment-btn\s*\{[\s\S]*?min-height:\s*44px;/,
    )
    expect(stylesCss).toContain(
      '.edition-glass-segment-btn[aria-pressed="true"]::before',
    )
    expect(stylesCss).toContain('linear-gradient(#ffffff, #f3f8fa)')
  })

  it('keeps the All and Unread segments lean enough for the Photography title', () => {
    expect(stylesCss).toMatch(
      /\.edition-glass-segment-btn\s*\{[\s\S]*?min-width:\s*40px;[\s\S]*?padding:\s*0 10px;/,
    )
    expect(stylesCss).toMatch(
      /\.edition-glass-segment-btn \+ \.edition-glass-segment-btn\s*\{\s*min-width:\s*54px;\s*\}/,
    )
  })

  it('reserves the Duo gutter inside the leaner mobile header row', () => {
    expect(stylesCss).toMatch(
      /\.edition-reader-shell\[data-duo-gutter="right"\] \.edition-mobile-header-row\s*\{\s*padding-right:\s*calc\(0\.5rem \+ max\(68px, var\(--safe-right\)\)\);/,
    )
  })

  it('compacts segmented controls inside the 40px short-landscape header', () => {
    expect(stylesCss).toMatch(
      /@media\s*\(max-height:\s*460px\)[^{]*\{[\s\S]*?\.edition-glass-segment,\s*\.edition-glass-segment-btn\s*\{\s*min-height:\s*36px;\s*\}/,
    )
  })

  it('defines the floating glass popover for stream options', () => {
    expect(stylesCss).toContain('.edition-glass-popover {')
    expect(stylesCss).toContain(
      'border: 0.5px solid rgba(154, 180, 198, 0.45)',
    )
    expect(stylesCss).toContain(
      'box-shadow: inset 0 1px 1px #ffffff, 0 12px 32px rgba(18, 46, 64, 0.16), 0 2px 6px rgba(18, 46, 64, 0.08)',
    )
    expect(stylesCss).toContain(
      'backdrop-filter: blur(24px) saturate(180%)',
    )
  })

  it('defines the 32px visual action track with full 44px button hit targets', () => {
    expect(stylesCss).toContain('.edition-action-strip {')
    expect(stylesCss).toMatch(
      /\.edition-action-strip::before\s*\{[\s\S]*?inset:\s*6px 0;[\s\S]*?border-radius:\s*13px;/,
    )
    expect(stylesCss).toContain(
      'linear-gradient(100deg, #ecf3f7, #f3f7fa 60%, #eaf1f6)',
    )
    expect(stylesCss).toMatch(
      /\.edition-action-btn\s*\{[\s\S]*?gap:\s*3px;[\s\S]*?min-width:\s*44px;[\s\S]*?min-height:\s*44px;[\s\S]*?padding:\s*0 4px;[\s\S]*?font-size:\s*11\.5px;/,
    )
    expect(stylesCss).toContain('.edition-action-btn-active-blue::before')
    expect(stylesCss).toContain(
      'rgba(205, 229, 245, 0.85)',
    )
    expect(stylesCss).toContain('.edition-action-btn-active-amber::before')
    expect(stylesCss).toContain('rgba(254, 232, 198, 0.88)')
    expect(stylesCss).toMatch(
      /@media \(min-width: 640px\)[\s\S]*?\.edition-action-strip\s*\{\s*gap:\s*4px;\s*min-height:\s*38px;\s*\}[\s\S]*?\.edition-action-btn\s*\{[\s\S]*?flex:\s*0 0 auto;[\s\S]*?padding:\s*0 10px;[\s\S]*?gap:\s*6px;[\s\S]*?font-size:\s*13px;[\s\S]*?min-height:\s*34px;/,
    )
  })

  it('defines a 44px glass collapse control for expanded mobile articles', () => {
    expect(stylesCss).toMatch(
      /\.edition-collapse-btn\s*\{[\s\S]*?min-height:\s*44px;/,
    )
  })

  it('defines the beveled Duo gutter dock with a luminous active bubble', () => {
    expect(stylesCss).toContain('.edition-duo-dock {')
    expect(stylesCss).toMatch(
      /\.edition-duo-dock\s*\{[\s\S]*?width:\s*64px;[\s\S]*?padding:\s*5px 3px;[\s\S]*?border-radius:\s*31px;/,
    )
    expect(stylesCss).toContain(
      'border: 0.75px solid rgba(255, 255, 255, 0.85)',
    )
    expect(stylesCss).toContain('blur(22px) saturate(185%)')
    expect(stylesCss).toMatch(
      /\.edition-duo-dock-btn\s*\{[\s\S]*?min-height:\s*49px;[\s\S]*?border-radius:\s*24px;[\s\S]*?color:\s*#385467;/,
    )
    expect(stylesCss).toContain('.edition-duo-dock-btn[data-active="true"]')
    expect(stylesCss).toContain(
      'background: linear-gradient(155deg, #f9ffff, #cae3f0 70%, #b9d8e9)',
    )
  })
})
