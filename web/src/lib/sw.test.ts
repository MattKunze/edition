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
const swSource =
  fs && nodeProcess
    ? fs.readFileSync(`${nodeProcess.cwd()}/public/sw.js`, 'utf8')
    : ''

function stripLineComments(source: string): string {
  return source.replace(/\/\/.*$/gm, '')
}

describe('service worker security hygiene', () => {
  it('bumps the API cache to v4 so stale social source responses are pruned', () => {
    expect(swSource).toContain("const API_CACHE = 'edition-api-v4'")
  })

  it('bumps the shell cache to v3 so pre-dark-mode HTML is evicted on activate', () => {
    expect(swSource).toContain("const SHELL_CACHE = 'edition-shell-v3'")
  })

  it('never caches /api/settings/ responses in CacheStorage', () => {
    expect(swSource).toContain(
      "!url.pathname.startsWith('/api/settings/')",
    )
  })

  it('never caches /api/social/sources responses in CacheStorage', () => {
    expect(swSource).toContain(
      "!url.pathname.startsWith('/api/social/sources')",
    )
    const start = swSource.indexOf("url.pathname.startsWith('/api/')")
    const end = swSource.indexOf(') {', start)
    expect(start).toBeGreaterThan(-1)
    expect(end).toBeGreaterThan(start)
    const predicate = new Function(
      'url',
      `return ${swSource.slice(start, end)}`,
    ) as unknown as (url: { pathname: string }) => boolean
    expect(predicate({ pathname: '/api/social/sources' })).toBe(false)
    expect(predicate({ pathname: '/api/social/sources/1' })).toBe(false)
    expect(predicate({ pathname: '/api/stream' })).toBe(true)
    expect(predicate({ pathname: '/api/stories/cluster/1/voices' })).toBe(true)
  })

  it('does not cache /device or /device/ navigation URLs in the shell cache', () => {
    const start = swSource.indexOf("if (request.mode === 'navigate')")
    const end = swSource.indexOf('// Content-hashed bundles')
    expect(start).toBeGreaterThan(-1)
    expect(end).toBeGreaterThan(start)
    const navigation = swSource.slice(start, end)
    const deviceIndex = navigation.indexOf('url.pathname.replace')
    const networkFirstIndex = navigation.indexOf(
      'networkFirst(request, SHELL_CACHE',
    )
    expect(deviceIndex).toBeGreaterThan(-1)
    expect(networkFirstIndex).toBeGreaterThan(-1)
    expect(deviceIndex).toBeLessThan(networkFirstIndex)

    const deviceBranch = navigation.slice(deviceIndex, networkFirstIndex)
    expect(deviceBranch).toContain('fetch(request)')
    expect(deviceBranch).toContain("'/index.html'")
    expect(deviceBranch).not.toContain('networkFirst')

    const predicateEnd = navigation.indexOf(') {', deviceIndex)
    expect(predicateEnd).toBeGreaterThan(deviceIndex)
    const predicate = new Function(
      'url',
      `return ${navigation.slice(deviceIndex, predicateEnd)}`,
    ) as unknown as (url: { pathname: string }) => boolean
    expect(predicate({ pathname: '/device' })).toBe(true)
    expect(predicate({ pathname: '/device/' })).toBe(true)
    expect(predicate({ pathname: '/device//' })).toBe(true)
    expect(predicate({ pathname: '/' })).toBe(false)
    expect(predicate({ pathname: '/devices' })).toBe(false)
  })

  it('uses no Notification or push APIs', () => {
    const code = stripLineComments(swSource)
    expect(code).not.toMatch(/\bNotification\b/)
    expect(code).not.toMatch(/\bpushManager\b/)
    expect(code).not.toMatch(/\bshowNotification\b/)
    expect(code).not.toMatch(/\bPushManager\b/)
  })
})
