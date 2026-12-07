import { Fragment, useEffect, useState, type JSX, type ReactNode } from 'react'
import type { SocialVoice, SocialVoiceRef, StoryVoicesSummary } from '../api/types'
import { safeExternalUrl } from '../lib/url'
import { IconBluesky, IconChevron, IconVoices } from './Icons'

export interface StoryVoicesPanelProps {
  storyKind: 'cluster' | 'article'
  storyId: number
  voices: StoryVoicesSummary
  defaultCollapsed?: boolean
  onLoadAllVoices?: (kind: 'cluster' | 'article', id: number, refresh?: boolean) => Promise<StoryVoicesSummary>
  onMuteAccount?: (accountId: number) => Promise<void> | void
}

function initialsFor(name: string): string {
  const parts = name.trim().replace(/^@/, '').split(/[\s._-]+/).filter(Boolean)
  if (parts.length === 0) return '?'
  return parts.length === 1 ? parts[0].slice(0, 2).toUpperCase() : `${parts[0][0]}${parts[1][0]}`.toUpperCase()
}

function SafeLink({ url, className, children }: { url?: string; className: string; children: ReactNode }): JSX.Element {
  const href = safeExternalUrl(url)
  return href ? (
    <a href={href} target="_blank" rel="noopener noreferrer" className={className}>{children}</a>
  ) : (
    <span className={className}>{children}</span>
  )
}

function VoiceAvatar({ avatarUrl, name, sizeClass, extraClass = '', testId }: {
  avatarUrl?: string; name: string; sizeClass: string; extraClass?: string; testId?: string
}): JSX.Element {
  const [failed, setFailed] = useState(false)
  const safe = safeExternalUrl(avatarUrl)
  useEffect(() => { setFailed(false) }, [safe])
  if (safe && !failed) {
    return (
      <img
        data-testid={testId} src={safe} alt="" loading="lazy" decoding="async" referrerPolicy="no-referrer"
        onError={() => setFailed(true)} className={`${sizeClass} shrink-0 rounded-full bg-surface object-cover ${extraClass}`}
      />
    )
  }
  const compactInitial = sizeClass.includes('h-[18px]') ? initialsFor(name).slice(0, 1) : initialsFor(name)
  return (
    <span data-testid={testId} aria-hidden="true" className={`${sizeClass} inline-flex shrink-0 items-center justify-center rounded-full bg-cobalt-soft text-[9.5px] font-semibold text-cobalt ${extraClass}`}>
      {compactInitial}
    </span>
  )
}

function VoiceRow({ voice, expanded, onMute }: { voice: SocialVoice; expanded: boolean; onMute: (accountId: number) => void }): JSX.Element {
  const displayName = voice.display_name || voice.handle
  const textClass = `mt-1 text-[13.5px] leading-[1.45] text-prose break-words ${expanded ? '' : 'line-clamp-2'}`
  return (
    <li className="min-w-0 break-words">
      <div className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[12.5px]">
        <VoiceAvatar avatarUrl={voice.avatar_url} name={displayName} sizeClass="h-5 w-5" />
        <span className="min-w-0 break-words font-semibold text-ink">{displayName}</span>
        <SafeLink url={voice.profile_url} className="min-w-0 break-all text-cobalt hover:underline">{`@${voice.handle}`}</SafeLink>
        {voice.is_followed ? <span className="rounded-full bg-cobalt-soft px-1.5 py-0.5 text-[11px] font-medium text-cobalt">Following</span> : null}
        {voice.match_kind === 'semantic' ? <span className="rounded-full border border-border bg-surface px-1.5 py-0.5 text-[11px] font-medium text-muted">Discussing</span> : null}
        <button
          type="button" aria-label={`Mute @${voice.handle}`} onClick={() => onMute(voice.account_id)}
          className="ml-auto inline-flex min-h-[44px] shrink-0 items-center rounded px-2 text-[12px] text-subtle transition-colors duration-150 hover:bg-surface-hover hover:text-ink sm:min-h-[28px]"
        >
          Mute
        </button>
      </div>
      {voice.reposted_by?.length ? (
        <p className="mt-0.5 break-words text-[12px] text-subtle">
          {`Reposted by ${voice.reposted_by.map((h) => (h.startsWith('@') ? h : `@${h}`)).join(', ')}`}
        </p>
      ) : null}
      {voice.text?.trim() ? (
        <SafeLink url={voice.post_url} className={`${textClass} block hover:text-ink`}>{voice.text}</SafeLink>
      ) : null}
      {voice.quoted_text?.trim() ? (
        <div className="mt-1 min-w-0 break-words border-l border-border pl-2 text-[12.5px] text-muted">
          {voice.quoted_author_handle ? (
            <SafeLink url={voice.quoted_url} className="mr-1 font-medium text-cobalt hover:underline">{`@${voice.quoted_author_handle}`}</SafeLink>
          ) : null}
          <span>{voice.quoted_text}</span>
        </div>
      ) : null}
    </li>
  )
}

export function StoryVoicesPanel({
  storyKind, storyId, voices, defaultCollapsed = false, onLoadAllVoices, onMuteAccount,
}: StoryVoicesPanelProps): JSX.Element | null {
  const [open, setOpen] = useState(!defaultCollapsed)
  const [expandedAll, setExpandedAll] = useState(false)
  const [loadedVoices, setLoadedVoices] = useState<StoryVoicesSummary | null>(null)
  const [loadingAll, setLoadingAll] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [mutedIds, setMutedIds] = useState<ReadonlySet<number>>(() => new Set())
  const [muteError, setMuteError] = useState<string | null>(null)

  useEffect(() => { setOpen(!defaultCollapsed) }, [defaultCollapsed])
  useEffect(() => {
    setExpandedAll(false); setLoadedVoices(null); setLoadingAll(false); setLoadError(null); setMuteError(null)
  }, [storyKind, storyId])

  const summary = loadedVoices ?? voices
  const rawInline = summary.inline_voices ?? []
  const rawAlso = summary.also_voices ?? []
  const hiddenIds = new Set<number>()
  const hiddenFollows = new Set<number>()
  for (const v of [...rawInline, ...rawAlso]) {
    if (mutedIds.has(v.account_id)) {
      hiddenIds.add(v.account_id)
      if (v.is_followed) hiddenFollows.add(v.account_id)
    }
  }
  const inlineVoices = rawInline.filter((v) => !mutedIds.has(v.account_id))
  const alsoVoices = rawAlso.filter((v) => !mutedIds.has(v.account_id))
  const totalVoices = Math.max(0, summary.total_voices - hiddenIds.size)
  const followedCount = Math.max(0, summary.followed_count - hiddenFollows.size)

  if (totalVoices <= 0 && inlineVoices.length === 0 && alsoVoices.length === 0) return null

  const seenPillIds = new Set<number>()
  const pillAvatars = [...inlineVoices, ...alsoVoices].filter((entry) => {
    if (seenPillIds.has(entry.account_id) || seenPillIds.size >= 3) return false
    seenPillIds.add(entry.account_id)
    return true
  })
  const countLabel = followedCount > 0 && followedCount < totalVoices
    ? `${followedCount} from follows · ${totalVoices} ${totalVoices === 1 ? 'voice' : 'voices'}`
    : `${totalVoices} ${totalVoices === 1 ? 'voice' : 'voices'}`
  const visibleInline = expandedAll ? inlineVoices : inlineVoices.slice(0, 3)
  const showFooter = expandedAll || alsoVoices.length > 0 || inlineVoices.length > 3 || totalVoices > visibleInline.length
  const shownHandles = alsoVoices.slice(0, 3)
  const moreCount = Math.max(0, Math.max(alsoVoices.length, totalVoices - visibleInline.length) - shownHandles.length)
  const hasBluesky = [...inlineVoices, ...alsoVoices].some((v) => v.platform === 'bluesky')

  const fetchAll = (refresh?: boolean): void => {
    if (!onLoadAllVoices || loadingAll) return
    setLoadingAll(true); setLoadError(null)
    ;(refresh ? onLoadAllVoices(storyKind, storyId, true) : onLoadAllVoices(storyKind, storyId))
      .then((res) => setLoadedVoices(res))
      .catch((err) => setLoadError(err instanceof Error && err.message ? err.message : 'Failed to load voices.'))
      .finally(() => setLoadingAll(false))
  }

  const handleMute = async (id: number): Promise<void> => {
    setMuteError(null)
    setMutedIds((prev) => new Set(prev).add(id))
    try {
      await onMuteAccount?.(id)
    } catch (err) {
      setMutedIds((prev) => {
        const next = new Set(prev)
        next.delete(id)
        return next
      })
      setMuteError(err instanceof Error && err.message ? err.message : 'Could not mute account.')
    }
  }

  return (
    <div className="mt-2.5 min-w-0">
      <button
        type="button" data-testid="story-voices-toggle" aria-expanded={open} onClick={() => setOpen((cur) => !cur)}
        className="inline-flex min-h-[44px] max-w-full flex-wrap items-center gap-2 rounded-full border border-border bg-surface px-3 py-1 text-[12.5px] font-medium text-muted transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt sm:min-h-[32px]"
      >
        {hasBluesky ? <IconBluesky className="h-3.5 w-3.5 shrink-0 text-cobalt" /> : <IconVoices className="h-3.5 w-3.5 shrink-0 text-cobalt" />}
        {pillAvatars.length > 0 ? (
          <span className="flex shrink-0 items-center -space-x-1.5">
            {pillAvatars.map((a) => (
              <VoiceAvatar key={a.account_id} testId="voice-pill-avatar" avatarUrl={a.avatar_url} name={a.display_name || a.handle} sizeClass="h-[18px] w-[18px]" extraClass="ring-2 ring-canvas" />
            ))}
          </span>
        ) : null}
        <span className="min-w-0 truncate">{countLabel}</span>
        <IconChevron open={open} className="h-3.5 w-3.5 shrink-0 text-subtle" />
      </button>

      {open ? (
        <div data-testid="story-voices-tray" className="mt-2 min-w-0 rounded-r-lg border-l-2 border-cobalt/40 bg-surface/50 px-3 py-2.5">
          {visibleInline.length > 0 ? (
            <ul className="space-y-2.5">
              {visibleInline.map((voice) => (
                <VoiceRow key={voice.post_id} voice={voice} expanded={expandedAll} onMute={(id) => void handleMute(id)} />
              ))}
            </ul>
          ) : null}
          {showFooter ? (
            <div className={`${visibleInline.length > 0 ? 'mt-2.5 border-t border-border-subtle pt-2' : ''} flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[12px] text-muted`}>
              <span className="font-medium text-subtle">Also on Bluesky:</span>
              {alsoVoices.length > 0 ? (
                <span className="flex shrink-0 items-center -space-x-1.5">
                  {alsoVoices.slice(0, 5).map((ref) => (
                    <VoiceAvatar key={ref.account_id} avatarUrl={ref.avatar_url} name={ref.display_name || ref.handle} sizeClass="h-[18px] w-[18px]" extraClass="ring-2 ring-canvas" />
                  ))}
                </span>
              ) : null}
              {shownHandles.map((ref: SocialVoiceRef, idx) => (
                <Fragment key={ref.account_id}>
                  {idx > 0 ? <span aria-hidden="true">·</span> : null}
                  <SafeLink url={safeExternalUrl(ref.post_url) ? ref.post_url : ref.profile_url} className="break-all text-cobalt hover:underline">{`@${ref.handle}`}</SafeLink>
                </Fragment>
              ))}
              {moreCount > 0 ? <span className="text-subtle">{`+${moreCount} more`}</span> : null}
              <button
                type="button"
                onClick={() => {
                  const next = !expandedAll
                  setExpandedAll(next)
                  if (next && onLoadAllVoices && !loadedVoices) fetchAll()
                }}
                className="ml-auto inline-flex min-h-[44px] shrink-0 items-center font-medium text-cobalt hover:underline sm:min-h-[28px]"
              >
                {expandedAll ? 'Show fewer' : `All ${totalVoices} voices`}
              </button>
            </div>
          ) : null}
          {loadingAll ? <p role="status" className="mt-2 text-[12.5px] text-subtle">Loading voices...</p> : null}
          {loadError ? (
            <div role="alert" className="mt-2 flex flex-wrap items-center gap-2 text-[12.5px] text-crimson">
              <span>{loadError}</span>
              <button type="button" onClick={() => fetchAll(true)} className="rounded-full border border-border bg-canvas px-2.5 py-0.5 text-[12px] font-medium text-prose hover:bg-surface-hover hover:text-ink">Retry</button>
            </div>
          ) : null}
          {muteError ? <p role="alert" className="mt-2 text-[12.5px] text-crimson">{muteError}</p> : null}
        </div>
      ) : null}
    </div>
  )
}
