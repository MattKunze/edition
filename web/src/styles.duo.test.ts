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
})
