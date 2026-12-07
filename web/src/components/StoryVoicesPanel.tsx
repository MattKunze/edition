import { Fragment, useEffect, useMemo, useRef, useState, type JSX, type ReactNode } from 'react'
import type { SocialVoice, SocialVoiceRef, StoryVoicesSummary } from '../api/types'
import { formatAge } from '../lib/format'
import { safeExternalUrl } from '../lib/url'

export interface StoryVoicesPanelProps {
  storyKind: 'cluster' | 'article'
  storyId: number
  voices: StoryVoicesSummary
  defaultCollapsed?: boolean
  onLoadAllVoices?: (kind: 'cluster' | 'article', id: number, refresh?: boolean) => Promise<StoryVoicesSummary>
  onMuteAccount?: (accountId: number) => Promise<boolean | void> | boolean | void
  onUnmuteAccount?: (accountId: number) => Promise<boolean | void> | boolean | void
}

const PROVENANCE: Record<SocialVoice['match_kind'], string> = {
  link: 'linked it', quote_link: 'quoted it', semantic: 'discussing it',
}
const PLATFORMS: Record<string, string> = { bluesky: 'Bluesky', mastodon: 'Mastodon', threads: 'Threads', x: 'X' }

function initialsFor(name: string): string {
  const parts = name.trim().replace(/^@/, '').split(/[\s._-]+/).filter(Boolean)
  if (parts.length === 0) return '?'
  if (parts.length === 1) return Array.from(parts[0]).slice(0, 2).join('').toUpperCase()
  const first = Array.from(parts[0])[0] ?? ''
  const second = Array.from(parts[1])[0] ?? ''
  return `${first}${second}`.toUpperCase()
}

function platformLabel(platform: string): string {
  const p = platform.trim().toLowerCase()
  return PLATFORMS[p] ?? (p ? p[0].toUpperCase() + p.slice(1) : 'Social')
}

function SafeLink({ url, className, children }: { url?: string; className: string; children: ReactNode }): JSX.Element {
  const href = safeExternalUrl(url)
  return href ? <a href={href} target="_blank" rel="noopener noreferrer" className={className}>{children}</a> : <span className={className}>{children}</span>
}

function VoiceAvatar({ avatarUrl, name }: { avatarUrl?: string; name: string }): JSX.Element {
  const [failed, setFailed] = useState(false)
  const safe = safeExternalUrl(avatarUrl)
  useEffect(() => { setFailed(false) }, [safe])
  if (safe && !failed) {
    return <img src={safe} alt="" loading="lazy" decoding="async" referrerPolicy="no-referrer" onError={() => setFailed(true)} className="h-5 w-5 shrink-0 rounded-full bg-surface object-cover" />
  }
  return <span aria-hidden="true" className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-surface-hover text-[9.5px] font-semibold text-subtle">{initialsFor(name)}</span>
}

function VoiceRow({ voice, expanded, showDivider, onMute }: {
  voice: SocialVoice; expanded: boolean; showDivider: boolean; onMute: (accountId: number, displayName: string) => void
}): JSX.Element {
  const displayName = voice.display_name?.trim() || voice.handle
  const age = formatAge(voice.posted_at)
  return (
    <li className={`${showDivider ? 'border-t border-border-subtle ' : ''}relative min-w-0 break-words py-2 first:pt-1 last:pb-1`}>
      <span aria-hidden="true" title={voice.is_followed ? 'You follow' : 'Wider network'} className={`absolute -left-[20px] top-[14px] h-[7px] w-[7px] rounded-full ${voice.is_followed ? 'bg-cobalt' : 'border-[1.5px] border-subtle bg-canvas'}`} />
      <div className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[12.5px] leading-snug">
        <VoiceAvatar avatarUrl={voice.avatar_url} name={displayName} />
        <span className={`min-w-0 break-words font-semibold ${voice.is_followed ? 'text-cobalt' : 'text-ink'}`}>{displayName}</span>
        <span className="sr-only">{voice.is_followed ? '(you follow)' : '(wider network)'}</span>
        <SafeLink url={voice.profile_url} className="min-w-0 break-all text-[12px] text-subtle hover:underline">{`@${voice.handle}`}</SafeLink>
        <span className="font-serif italic text-[12px] text-muted">{PROVENANCE[voice.match_kind] ?? 'linked it'}</span>
        <span className="text-[11px] text-subtle">{`· ${platformLabel(voice.platform)}`}</span>
        <span className="ml-auto flex shrink-0 items-center gap-1.5">
          {age ? <time dateTime={voice.posted_at} className="shrink-0 text-[11.5px] tabular-nums text-subtle">{age}</time> : null}
          <button type="button" aria-label={`Mute @${voice.handle}`} onClick={() => onMute(voice.account_id, displayName)}
            className="inline-flex min-h-[44px] -my-2.5 shrink-0 items-center rounded px-1.5 text-[11.5px] text-subtle transition-colors hover:bg-surface-hover hover:text-crimson focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:my-0 sm:min-h-[26px]">
            Mute
          </button>
        </span>
      </div>
      {voice.text?.trim() ? <SafeLink url={voice.post_url} className={`mt-1 block font-serif italic text-[14.5px] leading-[1.5] text-prose break-words hover:text-ink ${expanded ? '' : 'line-clamp-2'}`}>{voice.text}</SafeLink> : null}
      {voice.quoted_text?.trim() ? (
        <div className="mt-1 min-w-0 break-words border-l border-border pl-2 text-[12.5px] text-muted">
          {voice.quoted_author_handle ? <SafeLink url={voice.quoted_url} className="mr-1 font-medium text-cobalt hover:underline">{`@${voice.quoted_author_handle}`}</SafeLink> : null}
          <span>{voice.quoted_text}</span>
        </div>
      ) : null}
      {voice.reposted_by?.length ? <p className="mt-0.5 break-words text-[11.5px] text-subtle">{`Reposted by ${voice.reposted_by.map((h) => (h.startsWith('@') ? h : `@${h}`)).join(', ')}`}</p> : null}
    </li>
  )
}

function CorroborationLine({ refs, moreCount, hasInline }: { refs: SocialVoiceRef[]; moreCount: number; hasInline: boolean }): JSX.Element {
  const parts: ReactNode[] = refs.map((ref) => {
    const label = ref.display_name?.trim() || `@${ref.handle}`
    const isHandle = !ref.display_name?.trim()
    return (
      <strong key={ref.account_id} className={`font-sans not-italic font-semibold text-ink ${isHandle ? 'break-all' : ''}`}>
        <SafeLink url={safeExternalUrl(ref.post_url) ? ref.post_url : ref.profile_url} className="hover:underline">{label}</SafeLink>
      </strong>
    )
  })
  if (moreCount > 0) parts.push(`${moreCount} ${moreCount === 1 ? 'other' : 'others'}`)
  return (
    <p className={`ml-3.5 min-w-0 break-words border-l border-border pl-4 pr-3.5 pb-2.5 ${hasInline ? 'pt-0.5' : 'pt-2.5'} font-serif italic text-[13px] leading-[1.5] text-muted`}>
      {'Also passed along by '}
      {parts.map((part, i) => <Fragment key={i}>{i > 0 ? (i === parts.length - 1 ? (parts.length > 2 ? ', and ' : ' and ') : ', ') : null}{part}</Fragment>)}
      {'.'}
    </p>
  )
}

export function StoryVoicesPanel({
  storyKind, storyId, voices, defaultCollapsed = false, onLoadAllVoices, onMuteAccount, onUnmuteAccount,
}: StoryVoicesPanelProps): JSX.Element | null {
  const [open, setOpen] = useState(!defaultCollapsed)
  const [expandedAll, setExpandedAll] = useState(false)
  const [loadedVoices, setLoadedVoices] = useState<StoryVoicesSummary | null>(null)
  const [loadingAll, setLoadingAll] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [mutedUndo, setMutedUndo] = useState<Array<{ accountId: number; displayName: string }>>([])
  const [muteError, setMuteError] = useState<string | null>(null)
  const fetchGenRef = useRef(0)

  useEffect(() => { setOpen(!defaultCollapsed) }, [defaultCollapsed])
  useEffect(() => {
    fetchGenRef.current += 1
    setExpandedAll(false); setLoadedVoices(null); setLoadingAll(false); setLoadError(null); setMutedUndo([]); setMuteError(null)
  }, [storyKind, storyId])

  const propVoiceIds = useMemo(() => new Set([...(voices.inline_voices ?? []), ...(voices.also_voices ?? [])].map((v) => v.account_id)), [voices])
  const prevPropVoiceIdsRef = useRef(propVoiceIds)
  useEffect(() => {
    const prev = prevPropVoiceIdsRef.current
    prevPropVoiceIdsRef.current = propVoiceIds
    setMutedUndo((cur) => cur.filter((entry) => prev.has(entry.accountId) || !propVoiceIds.has(entry.accountId)))
  }, [propVoiceIds])

  const mutedIds = useMemo(() => new Set(mutedUndo.map((u) => u.accountId)), [mutedUndo])
  const summary = loadedVoices ?? voices
  const rawInline = summary.inline_voices ?? []
  const rawAlso = summary.also_voices ?? []
  const hiddenIds = new Set<number>()
  const hiddenFollows = new Set<number>()
  for (const v of [...rawInline, ...rawAlso]) {
    if (mutedIds.has(v.account_id)) { hiddenIds.add(v.account_id); if (v.is_followed) hiddenFollows.add(v.account_id) }
  }
  const inlineVoices = rawInline.filter((v) => !mutedIds.has(v.account_id))
  const alsoVoices = rawAlso.filter((v) => !mutedIds.has(v.account_id))
  const totalCount = Math.max(0, summary.total_voices - hiddenIds.size)
  const followedCount = Math.max(0, summary.followed_count - hiddenFollows.size)

  if (totalCount <= 0 && inlineVoices.length === 0 && alsoVoices.length === 0 && mutedUndo.length === 0 && !muteError) return null

  const visibleInline = expandedAll ? inlineVoices : inlineVoices.slice(0, 3)
  const showFooter = alsoVoices.length > 0 || inlineVoices.length > 3 || totalCount > visibleInline.length || expandedAll
  const remainingTotal = Math.max(alsoVoices.length, totalCount - visibleInline.length)
  const shownAlso = expandedAll ? alsoVoices : (remainingTotal > 3 ? alsoVoices.slice(0, 2) : alsoVoices.slice(0, 3))
  const moreCount = Math.max(0, remainingTotal - shownAlso.length)

  const fetchAll = (refresh?: boolean): void => {
    if (!onLoadAllVoices || loadingAll) return
    const gen = ++fetchGenRef.current
    setLoadingAll(true); setLoadError(null)
    ;(refresh ? onLoadAllVoices(storyKind, storyId, true) : onLoadAllVoices(storyKind, storyId))
      .then((res) => { if (fetchGenRef.current === gen) setLoadedVoices(res) })
      .catch((err) => { if (fetchGenRef.current === gen) setLoadError(err instanceof Error && err.message ? err.message : 'Failed to load reading notes.') })
      .finally(() => { if (fetchGenRef.current === gen) setLoadingAll(false) })
  }

  const handleMute = async (id: number, displayName: string): Promise<void> => {
    const gen = fetchGenRef.current
    setMuteError(null)
    setMutedUndo((prev) => [...prev.filter((u) => u.accountId !== id), { accountId: id, displayName }])
    try {
      const ok = await onMuteAccount?.(id)
      if (ok === false && fetchGenRef.current === gen) {
        setMutedUndo((prev) => prev.filter((u) => u.accountId !== id))
        setMuteError('Could not mute account.')
      }
    } catch (err) {
      if (fetchGenRef.current === gen) {
        setMutedUndo((prev) => prev.filter((u) => u.accountId !== id))
        setMuteError(err instanceof Error && err.message ? err.message : 'Could not mute account.')
      }
    }
  }

  const handleUndoMute = async (id: number): Promise<void> => {
    const gen = fetchGenRef.current
    const entry = mutedUndo.find((u) => u.accountId === id)
    setMuteError(null)
    setMutedUndo((prev) => prev.filter((u) => u.accountId !== id))
    try {
      const ok = await onUnmuteAccount?.(id)
      if (fetchGenRef.current !== gen) return
      if (ok === false) {
        if (entry) setMutedUndo((prev) => [...prev.filter((u) => u.accountId !== id), entry])
        setMuteError('Could not unmute account.')
        return
      }
      if (loadedVoices && ![...(loadedVoices.inline_voices ?? []), ...(loadedVoices.also_voices ?? [])].some((v) => v.account_id === id)) setLoadedVoices(null)
    } catch (err) {
      if (fetchGenRef.current === gen) {
        if (entry) setMutedUndo((prev) => [...prev.filter((u) => u.accountId !== id), entry])
        setMuteError(err instanceof Error && err.message ? err.message : 'Could not unmute account.')
      }
    }
  }

  return (
    <section aria-label="Reading notes" className="mt-3 min-w-0 overflow-hidden rounded-lg border border-border-subtle bg-surface/50">
      <button type="button" data-testid="story-voices-toggle" aria-expanded={open} onClick={() => setOpen((cur) => !cur)}
        className="flex min-h-[44px] w-full items-center gap-2.5 px-3.5 py-2 text-left transition-colors hover:bg-surface-hover/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-cobalt sm:min-h-[40px]">
        <span className="font-serif text-[16px] font-medium leading-tight text-ink">Reading notes</span>
        <span className="ml-auto flex shrink-0 items-center gap-1.5 text-[12.5px] tabular-nums">
          {followedCount > 0 ? (<><span className="font-semibold text-cobalt">{`${followedCount} followed`}</span><span aria-hidden="true" className="text-subtle">·</span><span className="text-subtle">{`${totalCount} total`}</span></>) : (<span className="text-subtle">{`${totalCount} ${totalCount === 1 ? 'note' : 'notes'}`}</span>)}
        </span>
        <svg aria-hidden="true" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" className={`h-3.5 w-3.5 shrink-0 text-subtle transition-transform duration-150 ${open ? 'rotate-180' : ''}`}><path d="M4 6l4 4 4-4" /></svg>
      </button>
      {open ? (
        <div data-testid="story-voices-tray" className="border-t border-border-subtle">
          {visibleInline.length > 0 ? <ol className="ml-3.5 border-l border-border pl-4 pr-3.5 py-2">{visibleInline.map((voice, idx) => <VoiceRow key={voice.post_id} voice={voice} expanded={expandedAll} showDivider={idx > 0} onMute={(id, name) => void handleMute(id, name)} />)}</ol> : null}
          {shownAlso.length > 0 ? <CorroborationLine refs={shownAlso} moreCount={moreCount} hasInline={visibleInline.length > 0} /> : null}
          {mutedUndo.map((entry) => (
            <div key={entry.accountId} role="status" className="flex flex-wrap items-center justify-between gap-2 border-t border-border-subtle bg-surface px-3.5 py-2 text-[12.5px] text-muted">
              <span className="min-w-0 break-words">{`Muted ${entry.displayName}. Their notes won't appear on stories.`}</span>
              <button type="button" onClick={() => void handleUndoMute(entry.accountId)} className="inline-flex min-h-[44px] shrink-0 items-center rounded px-2 text-[12.5px] font-medium text-cobalt hover:bg-surface-hover hover:underline focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[28px]">Undo</button>
            </div>
          ))}
          {(showFooter || loadingAll || loadError) ? (
            <div className="border-t border-border-subtle px-3.5 py-2">
              {showFooter ? <button type="button" onClick={() => { const next = !expandedAll; setExpandedAll(next); if (next && onLoadAllVoices && !loadedVoices) fetchAll() }} className="inline-flex min-h-[44px] items-center text-[12.5px] font-medium text-cobalt hover:underline focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[28px]">{expandedAll ? 'Show fewer' : `Show all ${totalCount} ${totalCount === 1 ? 'note' : 'notes'}`}</button> : null}
              {loadingAll ? <p role="status" className="mt-1 text-[12px] text-subtle">Loading notes...</p> : null}
              {loadError ? <div role="alert" className="mt-1 flex flex-wrap items-center gap-2 text-[12.5px] text-crimson"><span>{loadError}</span><button type="button" onClick={() => fetchAll(true)} className="inline-flex min-h-[44px] items-center rounded-full border border-border bg-canvas px-3 text-[12px] font-medium text-prose hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[28px]">Retry</button></div> : null}
            </div>
          ) : null}
          {muteError ? <p role="alert" className="border-t border-border-subtle px-3.5 py-2 text-[12.5px] text-crimson">{muteError}</p> : null}
        </div>
      ) : null}
    </section>
  )
}
