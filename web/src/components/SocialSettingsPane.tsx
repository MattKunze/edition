import {
  forwardRef,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
  type FormEvent,
} from 'react'
import type {
  ConnectBlueskyInput,
  ConnectFeedbackInput,
  ConnectJSONFeedInput,
  FeedbackDiscoveredSource,
  SocialAccount,
  SocialSource,
  SocialSourcesResponse,
  SocialVoiceScope,
  UpdateSocialSourceInput,
} from '../api/types'
import { formatAge } from '../lib/format'

export interface SocialSettingsPaneHandle {
  handleEscape: () => boolean
}

export interface SocialSettingsPaneProps {
  isOffline?: boolean
  onLoadSocialSources: () => Promise<SocialSourcesResponse>
  onConnectFeedback?: (input: ConnectFeedbackInput) => Promise<SocialSource>
  onConnectBluesky?: (input: ConnectBlueskyInput) => Promise<SocialSource>
  onConnectJSONFeed?: (input: ConnectJSONFeedInput) => Promise<SocialSource>
  onUpdateSocialSource?: (id: number, patch: UpdateSocialSourceInput) => Promise<SocialSource>
  onDisconnectSocialSource?: (id: number) => Promise<void>
  onSyncSocialSource?: (id: number) => Promise<void>
  onSetSocialAccountMuted?: (id: number, muted: boolean) => Promise<SocialAccount>
  onRequestClose?: () => void
}

const fieldInputClass =
  'mt-1 min-h-[44px] w-full rounded-md border border-border bg-canvas px-3 py-1.5 text-sm font-normal text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none sm:min-h-[36px]'

const quietButtonClass =
  'inline-flex min-h-[44px] items-center justify-center rounded-lg border border-border bg-canvas px-3 py-1.5 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-[34px]'

const primaryButtonClass =
  'inline-flex min-h-[44px] items-center justify-center rounded-lg bg-cobalt-fill px-4 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[36px]'

const INITIAL_FEEDBACK_FORM = {
  url: '',
  token: '',
  label: '',
  include_reposts: true,
  include_replies: false,
}

const INITIAL_BLUESKY_FORM = {
  handle: '',
  password: '',
  voice_scope: 'follows_and_network' as SocialVoiceScope,
  include_reposts: true,
  include_replies: false,
}

const INITIAL_JSONFEED_FORM = {
  feed_url: '',
  label: '',
  treat_as_followed: true,
  include_reposts: true,
  include_replies: false,
}

const PLATFORM_ORDER: Record<string, number> = {
  x: 0,
  threads: 1,
  linkedin: 2,
  bluesky: 3,
}

function platformTitle(platform: string): string {
  switch (platform.toLowerCase()) {
    case 'x':
      return 'X'
    case 'threads':
      return 'Threads'
    case 'linkedin':
      return 'LinkedIn'
    case 'bluesky':
      return 'Bluesky'
    default: {
      const trimmed = platform.trim()
      if (!trimmed) return 'Other'
      return trimmed.charAt(0).toUpperCase() + trimmed.slice(1)
    }
  }
}

function feedbackSourceKey(src: FeedbackDiscoveredSource): string {
  return `${src.platform}/${src.slug}`.toLowerCase()
}

function groupDiscoveredSources(
  sources: FeedbackDiscoveredSource[],
): Array<{ platform: string; label: string; items: FeedbackDiscoveredSource[] }> {
  const byPlatform = new Map<string, FeedbackDiscoveredSource[]>()
  for (const item of sources) {
    const plat = item.platform.trim().toLowerCase() || 'other'
    const bucket = byPlatform.get(plat) ?? []
    bucket.push(item)
    byPlatform.set(plat, bucket)
  }
  return [...byPlatform.entries()]
    .sort(([a], [b]) => {
      const aRank = PLATFORM_ORDER[a] ?? 99
      const bRank = PLATFORM_ORDER[b] ?? 99
      if (aRank !== bRank) return aRank - bRank
      return a.localeCompare(b)
    })
    .map(([platform, items]) => ({
      platform,
      label: platformTitle(platform),
      items,
    }))
}

function hasEmbeddedFeedToken(rawUrl: string): boolean {
  const trimmed = rawUrl.trim()
  if (!trimmed) return false
  try {
    const u = new URL(trimmed)
    const segs = u.pathname.replace(/^\/+/, '').split('/')
    for (let i = 0; i + 1 < segs.length; i++) {
      if (segs[i] === 'feeds' && segs[i + 1].trim().length > 0) {
        return true
      }
    }
    return false
  } catch {
    return /\/feeds\/[^/?#\s]+/.test(trimmed)
  }
}

function describeError(error: unknown): string {
  if (error instanceof Error && error.message) return error.message
  return 'Something went wrong. Please try again.'
}

function syncedLabel(timestamp?: string): string {
  if (!timestamp) return 'not yet'
  const age = formatAge(timestamp)
  return age === 'now' ? 'just now' : `${age} ago`
}

type VoiceConfigPatch = Partial<{
  voice_scope: SocialVoiceScope
  include_reposts: boolean
  include_replies: boolean
}>

function VoiceToggles({
  value,
  disabled = false,
  onChange,
}: {
  value: { include_reposts: boolean; include_replies: boolean }
  disabled?: boolean
  onChange: (patch: VoiceConfigPatch) => void
}) {
  return (
    <>
      <label className="flex min-h-[44px] items-center gap-2 text-[13px] text-prose sm:min-h-[32px]">
        <input
          type="checkbox"
          checked={value.include_reposts}
          disabled={disabled}
          onChange={(e) => onChange({ include_reposts: e.target.checked })}
        />
        Include reposts
      </label>
      <label className="flex min-h-[44px] items-center gap-2 text-[13px] text-prose sm:min-h-[32px]">
        <input
          type="checkbox"
          checked={value.include_replies}
          disabled={disabled}
          onChange={(e) => onChange({ include_replies: e.target.checked })}
        />
        Include replies
      </label>
    </>
  )
}

function VoiceOptionsFields({
  value,
  disabled = false,
  showScope = true,
  onChange,
}: {
  value: {
    voice_scope: SocialVoiceScope
    include_reposts: boolean
    include_replies: boolean
  }
  disabled?: boolean
  showScope?: boolean
  onChange: (patch: VoiceConfigPatch) => void
}) {
  if (!showScope) {
    return (
      <div className="flex flex-wrap items-center gap-4">
        <VoiceToggles value={value} disabled={disabled} onChange={onChange} />
      </div>
    )
  }
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <label className="block text-[13px] font-medium text-prose">
        Social scope
        <select
          aria-label="Social scope"
          disabled={disabled}
          value={value.voice_scope}
          onChange={(e) =>
            onChange({ voice_scope: e.target.value as SocialVoiceScope })
          }
          className={fieldInputClass}
        >
          <option value="follows_and_network">People I follow + wider Bluesky</option>
          <option value="follows_only">People I follow only</option>
        </select>
      </label>
      <div className="flex flex-wrap items-center gap-4 pt-1 sm:pt-5">
        <VoiceToggles value={value} disabled={disabled} onChange={onChange} />
      </div>
    </div>
  )
}

export const SocialSettingsPane = forwardRef<
  SocialSettingsPaneHandle,
  SocialSettingsPaneProps
>(function SocialSettingsPane(
  {
    isOffline = false,
    onLoadSocialSources,
    onConnectFeedback,
    onConnectBluesky,
    onConnectJSONFeed,
    onUpdateSocialSource,
    onDisconnectSocialSource,
    onSyncSocialSource,
    onSetSocialAccountMuted,
    onRequestClose,
  },
  ref,
) {
  const [socialData, setSocialData] = useState<{
    loaded: boolean
    loading: boolean
    loadError: string | null
    sources: SocialSource[]
    muted: SocialAccount[]
  }>({
    loaded: false,
    loading: false,
    loadError: null,
    sources: [],
    muted: [],
  })
  const [error, setError] = useState<string | null>(null)
  const [socialStatus, setSocialStatus] = useState<string | null>(null)
  const [feedbackForm, setFeedbackForm] = useState(INITIAL_FEEDBACK_FORM)
  const [tokenFieldExpanded, setTokenFieldExpanded] = useState(false)
  const [blueskyForm, setBlueskyForm] = useState(INITIAL_BLUESKY_FORM)
  const [jsonFeedForm, setJsonFeedForm] = useState(INITIAL_JSONFEED_FORM)
  const [socialBusy, setSocialBusy] = useState<string | null>(null)
  const [confirmDisconnectId, setConfirmDisconnectId] = useState<number | null>(null)

  const socialGenRef = useRef(0)
  const wasOfflineRef = useRef(isOffline)
  const escapeStateRef = useRef({ socialBusy, confirmDisconnectId })
  escapeStateRef.current = { socialBusy, confirmDisconnectId }

  function handleEscape(): boolean {
    const cur = escapeStateRef.current
    if (cur.socialBusy?.startsWith('disconnect:')) return true
    if (cur.confirmDisconnectId !== null) {
      setConfirmDisconnectId(null)
      return true
    }
    return false
  }

  useImperativeHandle(ref, () => ({
    handleEscape,
  }))

  async function loadSocialSources(): Promise<void> {
    const gen = ++socialGenRef.current
    setSocialData((prev) => ({ ...prev, loading: true, loadError: null }))
    try {
      const data = await onLoadSocialSources()
      if (gen !== socialGenRef.current) return
      setSocialData({
        loaded: true,
        loading: false,
        loadError: null,
        sources: data.sources,
        muted: data.muted_accounts,
      })
    } catch (loadErr) {
      if (gen !== socialGenRef.current) return
      setSocialData((prev) => ({
        ...prev,
        loading: false,
        loadError: describeError(loadErr),
      }))
    }
  }

  useEffect(() => {
    const gen = ++socialGenRef.current
    if (!isOffline) {
      setSocialData((prev) => ({ ...prev, loading: true, loadError: null }))
      void onLoadSocialSources()
        .then((data) => {
          if (gen !== socialGenRef.current) return
          setSocialData({
            loaded: true,
            loading: false,
            loadError: null,
            sources: data.sources,
            muted: data.muted_accounts,
          })
        })
        .catch((loadErr) => {
          if (gen !== socialGenRef.current) return
          setSocialData((prev) => ({
            ...prev,
            loading: false,
            loadError: describeError(loadErr),
          }))
        })
    }
    return () => {
      socialGenRef.current += 1
    }
    // Load social sources on mount.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    const wasOffline = wasOfflineRef.current
    wasOfflineRef.current = isOffline
    if (
      wasOffline &&
      !isOffline &&
      !socialData.loaded &&
      !socialData.loading
    ) {
      void loadSocialSources()
    }
    // Retry loading once connectivity returns.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isOffline, socialData.loaded, socialData.loading])

  const onRequestCloseRef = useRef(onRequestClose)
  onRequestCloseRef.current = onRequestClose

  useEffect(() => {
    if (!onRequestClose) return
    const handleKeyDown = (event: KeyboardEvent): void => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      event.stopPropagation()
      if (handleEscape()) return
      onRequestCloseRef.current?.()
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [onRequestClose])

  async function runSocialAction(busyKey: string, action: () => Promise<void>) {
    if (socialBusy !== null || isOffline) return
    setSocialBusy(busyKey)
    setError(null)
    try {
      await action()
    } catch (err) {
      setError(describeError(err))
    } finally {
      setSocialBusy(null)
    }
  }

  async function handleConnectFeedback(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const url = feedbackForm.url.trim()
    if (!onConnectFeedback || !url) return
    setSocialStatus(null)
    await runSocialAction('connect-feedback', async () => {
      const token = feedbackForm.token.trim()
      const label = feedbackForm.label.trim()
      const source = await onConnectFeedback({
        url,
        ...(token ? { token } : {}),
        ...(label ? { label } : {}),
        include_reposts: feedbackForm.include_reposts,
        include_replies: feedbackForm.include_replies,
      })
      setSocialData((prev) => ({
        ...prev,
        sources: [...prev.sources.filter((s) => s.id !== source.id), source],
      }))
      setFeedbackForm(INITIAL_FEEDBACK_FORM)
      setTokenFieldExpanded(false)
      setSocialStatus(`Connected ${source.handle}. Syncing sources...`)
    })
  }

  async function handleConnectBluesky(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const handle = blueskyForm.handle.trim()
    if (!onConnectBluesky || !handle || !blueskyForm.password) return
    setSocialStatus(null)
    await runSocialAction('connect', async () => {
      const { password, voice_scope, include_reposts, include_replies } =
        blueskyForm
      const source = await onConnectBluesky({
        handle,
        app_password: password,
        voice_scope,
        include_reposts,
        include_replies,
      })
      setSocialData((prev) => ({
        ...prev,
        sources: [...prev.sources.filter((s) => s.id !== source.id), source],
      }))
      setBlueskyForm(INITIAL_BLUESKY_FORM)
      setSocialStatus(`Connected @${source.handle}.`)
    })
  }

  async function handleConnectJSONFeed(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const feed_url = jsonFeedForm.feed_url.trim()
    if (!onConnectJSONFeed || !feed_url) return
    setSocialStatus(null)
    await runSocialAction('connect-jsonfeed', async () => {
      const label = jsonFeedForm.label.trim()
      const { treat_as_followed, include_reposts, include_replies } = jsonFeedForm
      const source = await onConnectJSONFeed({
        feed_url,
        ...(label ? { label } : {}),
        treat_as_followed,
        include_reposts,
        include_replies,
      })
      setSocialData((prev) => ({
        ...prev,
        sources: [...prev.sources.filter((s) => s.id !== source.id), source],
      }))
      setJsonFeedForm(INITIAL_JSONFEED_FORM)
      setSocialStatus('JSON Feed connected. Syncing posts...')
    })
  }

  const updateSource = (
    source: SocialSource,
    patch: UpdateSocialSourceInput,
  ) =>
    onUpdateSocialSource &&
    runSocialAction(`update:${source.id}`, async () => {
      const updated = await onUpdateSocialSource(source.id, patch)
      setSocialData((prev) => ({
        ...prev,
        sources: prev.sources.map((s) => (s.id === updated.id ? updated : s)),
      }))
    })

  const showTokenInput = useMemo(() => {
    if (tokenFieldExpanded || feedbackForm.token.trim().length > 0) {
      return true
    }
    const trimmedUrl = feedbackForm.url.trim()
    return trimmedUrl.length > 0 && !hasEmbeddedFeedToken(trimmedUrl)
  }, [tokenFieldExpanded, feedbackForm.url, feedbackForm.token])

  return (
    <div className="min-w-0 flex-1 overflow-x-hidden overflow-y-auto px-4 py-4 sm:px-5">
      <div className="mx-auto w-full max-w-2xl space-y-5">
        {isOffline ? (
          <p
            role="status"
            className="rounded-lg border border-border-subtle bg-surface/60 px-3.5 py-3 text-[13px] leading-[1.45] text-muted"
          >
            Connect to the server to manage social connections.
          </p>
        ) : null}

        {error ? (
          <div
            role="alert"
            className="flex items-center justify-between gap-3 rounded-lg border border-crimson-border bg-crimson-soft px-3.5 py-2.5 text-[13px] font-medium text-crimson"
          >
            <span>{error}</span>
            <button
              type="button"
              aria-label="Dismiss error"
              onClick={() => setError(null)}
              className="flex min-h-[44px] min-w-[44px] items-center justify-center rounded text-crimson hover:bg-crimson-soft-hover sm:min-h-[28px] sm:min-w-[28px]"
            >
              &times;
            </button>
          </div>
        ) : null}

        {socialStatus ? (
          <p
            role="status"
            className="rounded-lg border border-border-subtle bg-surface px-3.5 py-2 text-[13px] text-prose"
          >
            {socialStatus}
          </p>
        ) : null}

        {socialData.loading ? (
          <p role="status" className="text-sm text-muted">
            Loading social sources...
          </p>
        ) : null}

        {socialData.loadError ? (
          <div
            role="alert"
            className="rounded-lg border border-crimson-border bg-crimson-soft px-4 py-3 text-[13px] text-crimson"
          >
            <p>{socialData.loadError}</p>
            <button
              type="button"
              disabled={isOffline}
              onClick={() => void loadSocialSources()}
              className={`${quietButtonClass} mt-2`}
            >
              Retry
            </button>
          </div>
        ) : null}

        {!socialData.loading && !socialData.loadError ? (
          <>
            {socialData.sources.map((source) => {
              const isFeedback = source.platform === 'feedback'
              const isBluesky = source.platform === 'bluesky'
              const hasErr = source.error_count > 0 || Boolean(source.last_error)

              const discovered = Array.isArray(source.config.discovered_sources)
                ? source.config.discovered_sources
                : []
              const disabledList = Array.isArray(source.config.disabled_sources)
                ? source.config.disabled_sources
                : []
              const disabledSet = new Set(disabledList.map((s) => s.toLowerCase()))

              let countText = ''
              if (isFeedback) {
                if (discovered.length > 0) {
                  const enabledCount = discovered.filter(
                    (ds) => !disabledSet.has(feedbackSourceKey(ds)),
                  ).length
                  countText =
                    enabledCount === discovered.length
                      ? `${discovered.length} ${discovered.length === 1 ? 'source' : 'sources'}`
                      : `${enabledCount} of ${discovered.length} sources`
                }
              } else if (isBluesky) {
                countText = `${source.follows_count} follows`
              } else if (source.follows_count > 0) {
                countText = `${source.follows_count} authors`
              }

              const summary = hasErr
                ? countText
                  ? `Error · ${countText}`
                  : 'Error'
                : `Connected · ${countText ? `${countText} · ` : ''}synced ${syncedLabel(source.last_synced_at)}`

              const badgeLabel = isFeedback
                ? 'Feedback'
                : source.platform === 'jsonfeed'
                  ? 'JSON Feed'
                  : source.platform

              const syncStatusText = isFeedback
                ? 'Feedback sync started.'
                : isBluesky
                  ? 'Bluesky sync started.'
                  : 'JSON Feed sync started.'

              const platformGroups = isFeedback
                ? groupDiscoveredSources(discovered)
                : []

              return (
                <section
                  key={source.id}
                  data-testid={`social-source-${source.id}`}
                  className="space-y-3 rounded-xl border border-border bg-surface/50 p-4"
                >
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <p className="truncate text-sm font-semibold text-ink">
                          {isBluesky ? `@${source.handle}` : source.handle}
                        </p>
                        {!isBluesky ? (
                          <span className="shrink-0 rounded-full border border-border bg-canvas px-2 py-0.5 text-[11px] font-medium text-muted">
                            {badgeLabel}
                          </span>
                        ) : null}
                      </div>
                      {!isBluesky && source.service_url ? (
                        <p className="mt-0.5 truncate text-[12px] text-subtle">
                          {source.service_url}
                        </p>
                      ) : null}
                      <p className="mt-0.5 text-[13px] text-muted">{summary}</p>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <button
                        type="button"
                        disabled={isOffline || socialBusy === `sync:${source.id}`}
                        onClick={() =>
                          onSyncSocialSource &&
                          void runSocialAction(`sync:${source.id}`, async () => {
                            setSocialStatus(null)
                            await onSyncSocialSource(source.id)
                            setSocialStatus(syncStatusText)
                          })
                        }
                        className={quietButtonClass}
                      >
                        {socialBusy === `sync:${source.id}`
                          ? 'Syncing...'
                          : 'Sync now'}
                      </button>
                      {confirmDisconnectId === source.id ? (
                        <>
                          <button
                            type="button"
                            disabled={
                              isOffline || socialBusy === `disconnect:${source.id}`
                            }
                            onClick={() =>
                              onDisconnectSocialSource &&
                              void runSocialAction(
                                `disconnect:${source.id}`,
                                async () => {
                                  await onDisconnectSocialSource(source.id)
                                  setSocialData((prev) => ({
                                    ...prev,
                                    sources: prev.sources.filter(
                                      (s) => s.id !== source.id,
                                    ),
                                  }))
                                  setConfirmDisconnectId(null)
                                },
                              )
                            }
                            className="inline-flex min-h-[44px] items-center rounded-lg bg-crimson-fill px-3 py-1.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-crimson-fill-hover disabled:opacity-60 sm:min-h-[34px]"
                          >
                            {socialBusy === `disconnect:${source.id}`
                              ? 'Disconnecting...'
                              : 'Confirm disconnect'}
                          </button>
                          <button
                            type="button"
                            disabled={socialBusy === `disconnect:${source.id}`}
                            onClick={() => setConfirmDisconnectId(null)}
                            className={quietButtonClass}
                          >
                            Cancel
                          </button>
                        </>
                      ) : (
                        <button
                          type="button"
                          disabled={isOffline}
                          onClick={() => setConfirmDisconnectId(source.id)}
                          className="inline-flex min-h-[44px] items-center rounded-lg border border-crimson-border px-3 py-1.5 text-[13px] font-medium text-crimson transition-colors duration-150 hover:bg-crimson-soft disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-[34px]"
                        >
                          Disconnect
                        </button>
                      )}
                    </div>
                  </div>

                  {hasErr ? (
                    <p
                      role="alert"
                      className="rounded-lg border border-crimson-border bg-crimson-soft px-3 py-2 text-[13px] text-crimson"
                    >
                      {source.last_error || 'Sync failed'}
                    </p>
                  ) : null}

                  {isFeedback && platformGroups.length > 0 ? (
                    <div className="space-y-2.5 pt-1">
                      {platformGroups.map((group) => (
                        <div
                          key={group.platform}
                          className="rounded-lg border border-border-subtle bg-canvas p-2.5"
                        >
                          <h4 className="px-1.5 pb-1 text-[11px] font-semibold uppercase tracking-[0.08em] text-muted">
                            {group.label}
                          </h4>
                          <ul className="divide-y divide-border-subtle">
                            {group.items.map((ds) => {
                              const key = feedbackSourceKey(ds)
                              const enabled = !disabledSet.has(key)
                              const countLabel = `${ds.stored_item_count} ${
                                ds.stored_item_count === 1 ? 'item' : 'items'
                              }`
                              return (
                                <li key={key}>
                                  <label className="flex min-h-[44px] cursor-pointer items-center justify-between gap-3 rounded-md px-1.5 py-1.5 transition-colors duration-150 hover:bg-surface-hover sm:min-h-[36px]">
                                    <span className="flex min-w-0 items-center gap-2.5">
                                      <input
                                        type="checkbox"
                                        checked={enabled}
                                        disabled={
                                          isOffline ||
                                          socialBusy === `update:${source.id}`
                                        }
                                        onChange={(e) => {
                                          const checked = e.target.checked
                                          const nextDisabled = checked
                                            ? disabledList.filter(
                                                (k) => k.toLowerCase() !== key,
                                              )
                                            : [
                                                ...new Set([
                                                  ...disabledList.map((k) =>
                                                    k.toLowerCase(),
                                                  ),
                                                  key,
                                                ]),
                                              ]
                                          void updateSource(source, {
                                            disabled_sources: nextDisabled,
                                          })
                                        }}
                                      />
                                      <span className="min-w-0">
                                        <span className="flex flex-wrap items-center gap-1.5">
                                          <span className="truncate text-[13px] font-medium text-ink">
                                            {ds.title || ds.slug}
                                          </span>
                                          <span className="shrink-0 rounded-full border border-border bg-surface px-1.5 py-0.5 text-[11px] font-medium text-muted">
                                            {ds.kind}
                                          </span>
                                        </span>
                                        {enabled && ds.last_error ? (
                                          <span className="mt-0.5 block text-[12px] text-crimson">
                                            {ds.last_error}
                                          </span>
                                        ) : null}
                                      </span>
                                    </span>
                                    <span className="shrink-0 text-[12px] tabular-nums text-subtle">
                                      {countLabel}
                                    </span>
                                  </label>
                                </li>
                              )
                            })}
                          </ul>
                        </div>
                      ))}
                    </div>
                  ) : null}

                  <VoiceOptionsFields
                    value={source.config}
                    disabled={isOffline || socialBusy === `update:${source.id}`}
                    showScope={isBluesky}
                    onChange={(patch) => void updateSource(source, patch)}
                  />
                </section>
              )
            })}

            {onConnectFeedback ? (
              <section
                aria-label="Connect Feedback"
                className="rounded-xl border border-border bg-surface/40 p-4"
              >
                <h3 className="text-sm font-semibold text-ink">
                  Connect Feedback
                </h3>
                <p className="mt-1 text-[12px] text-muted">
                  Paste any Feedback feed or OPML URL (or enter a base URL and feed
                  token separately).
                </p>
                <form
                  onSubmit={(e) => void handleConnectFeedback(e)}
                  className="mt-3 space-y-3"
                >
                  <label className="block text-[13px] font-medium text-prose">
                    Feedback URL
                    <input
                      type="url"
                      aria-label="Feedback URL"
                      placeholder="https://your-feedback-host/feeds/<token>/all.opml"
                      value={feedbackForm.url}
                      disabled={isOffline}
                      onChange={(e) =>
                        setFeedbackForm((prev) => ({
                          ...prev,
                          url: e.target.value,
                        }))
                      }
                      className={fieldInputClass}
                    />
                  </label>

                  {showTokenInput ? (
                    <div className="grid gap-3 sm:grid-cols-2">
                      <label className="block text-[13px] font-medium text-prose">
                        Feed token
                        <input
                          type="password"
                          aria-label="Feed token"
                          placeholder="Paste Feedback feed token"
                          value={feedbackForm.token}
                          disabled={isOffline}
                          onChange={(e) =>
                            setFeedbackForm((prev) => ({
                              ...prev,
                              token: e.target.value,
                            }))
                          }
                          className={fieldInputClass}
                        />
                      </label>
                      <label className="block text-[13px] font-medium text-prose">
                        Label (optional)
                        <input
                          type="text"
                          aria-label="Feedback label"
                          placeholder="e.g. Feedback"
                          value={feedbackForm.label}
                          disabled={isOffline}
                          onChange={(e) =>
                            setFeedbackForm((prev) => ({
                              ...prev,
                              label: e.target.value,
                            }))
                          }
                          className={fieldInputClass}
                        />
                      </label>
                    </div>
                  ) : (
                    <div className="space-y-3">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <button
                          type="button"
                          aria-expanded={false}
                          onClick={() => setTokenFieldExpanded(true)}
                          className="inline-flex min-h-[44px] items-center text-[12px] font-medium text-cobalt hover:text-cobalt-hover focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[30px]"
                        >
                          Enter feed token separately
                        </button>
                      </div>
                      <label className="block text-[13px] font-medium text-prose">
                        Label (optional)
                        <input
                          type="text"
                          aria-label="Feedback label"
                          placeholder="e.g. Feedback"
                          value={feedbackForm.label}
                          disabled={isOffline}
                          onChange={(e) =>
                            setFeedbackForm((prev) => ({
                              ...prev,
                              label: e.target.value,
                            }))
                          }
                          className={fieldInputClass}
                        />
                      </label>
                    </div>
                  )}

                  <div className="flex flex-wrap items-center gap-4">
                    <VoiceToggles
                      value={feedbackForm}
                      disabled={isOffline}
                      onChange={(patch) =>
                        setFeedbackForm((prev) => ({ ...prev, ...patch }))
                      }
                    />
                  </div>

                  <button
                    type="submit"
                    disabled={
                      isOffline ||
                      socialBusy === 'connect-feedback' ||
                      !feedbackForm.url.trim()
                    }
                    className={primaryButtonClass}
                  >
                    {socialBusy === 'connect-feedback'
                      ? 'Connecting...'
                      : 'Connect Feedback'}
                  </button>
                </form>
              </section>
            ) : null}

            {onConnectBluesky ? (
              <section
                aria-label="Connect Bluesky"
                className="rounded-xl border border-border bg-surface/40 p-4"
              >
                <h3 className="text-sm font-semibold text-ink">
                  {socialData.sources.some((s) => s.platform === 'bluesky')
                    ? 'Connect another Bluesky account'
                    : 'Connect Bluesky'}
                </h3>
                <form
                  onSubmit={(e) => void handleConnectBluesky(e)}
                  className="mt-3 space-y-3"
                >
                  <div className="grid gap-3 sm:grid-cols-2">
                    <label className="block text-[13px] font-medium text-prose">
                      Bluesky handle
                      <input
                        type="text"
                        aria-label="Bluesky handle"
                        placeholder="e.g. jesse.bsky.social"
                        value={blueskyForm.handle}
                        disabled={isOffline}
                        onChange={(e) =>
                          setBlueskyForm((prev) => ({
                            ...prev,
                            handle: e.target.value,
                          }))
                        }
                        className={fieldInputClass}
                      />
                    </label>
                    <label className="block text-[13px] font-medium text-prose">
                      App Password
                      <input
                        type="password"
                        aria-label="App Password"
                        placeholder="xxxx-xxxx-xxxx-xxxx"
                        value={blueskyForm.password}
                        disabled={isOffline}
                        onChange={(e) =>
                          setBlueskyForm((prev) => ({
                            ...prev,
                            password: e.target.value,
                          }))
                        }
                        className={fieldInputClass}
                      />
                    </label>
                  </div>
                  <p className="text-[12px] text-muted">
                    Create a dedicated{' '}
                    <a
                      href="https://bsky.app/settings/app-passwords"
                      target="_blank"
                      rel="noopener noreferrer"
                      className="font-medium text-cobalt underline hover:text-cobalt-hover"
                    >
                      App Password in Bluesky settings
                    </a>{' '}
                    to connect your account.
                  </p>
                  <VoiceOptionsFields
                    value={blueskyForm}
                    disabled={isOffline}
                    onChange={(patch) =>
                      setBlueskyForm((prev) => ({ ...prev, ...patch }))
                    }
                  />
                  <button
                    type="submit"
                    disabled={
                      isOffline ||
                      socialBusy === 'connect' ||
                      !blueskyForm.handle.trim() ||
                      !blueskyForm.password
                    }
                    className={primaryButtonClass}
                  >
                    {socialBusy === 'connect' ? 'Connecting...' : 'Connect Bluesky'}
                  </button>
                </form>
              </section>
            ) : null}

            {onConnectJSONFeed ? (
              <section
                aria-label="Connect JSON Feed"
                className="rounded-xl border border-border bg-surface/40 p-4"
              >
                <details className="group">
                  <summary className="flex min-h-[44px] cursor-pointer list-none items-center justify-between gap-2 text-sm font-semibold text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt sm:min-h-[32px] [&::-webkit-details-marker]:hidden">
                    <span>Connect another JSON Feed 1.1 URL</span>
                    <span
                      aria-hidden="true"
                      className="text-xs text-subtle transition-transform duration-150 group-open:rotate-90"
                    >
                      ▸
                    </span>
                  </summary>
                  <p className="mt-2 text-[12px] text-muted">
                    Pull social commentary and shared links from any standalone JSON Feed 1.1 URL.
                  </p>
                  <form
                    onSubmit={(e) => void handleConnectJSONFeed(e)}
                    className="mt-3 space-y-3"
                  >
                    <div className="grid gap-3 sm:grid-cols-2">
                      <label className="block text-[13px] font-medium text-prose">
                        JSON Feed URL
                        <input
                          type="url"
                          aria-label="JSON Feed URL"
                          placeholder="https://example.com/social.json"
                          value={jsonFeedForm.feed_url}
                          disabled={isOffline}
                          onChange={(e) =>
                            setJsonFeedForm((prev) => ({
                              ...prev,
                              feed_url: e.target.value,
                            }))
                          }
                          className={fieldInputClass}
                        />
                      </label>
                      <label className="block text-[13px] font-medium text-prose">
                        Label (optional)
                        <input
                          type="text"
                          aria-label="Feed label"
                          placeholder="e.g. Mastodon Links"
                          value={jsonFeedForm.label}
                          disabled={isOffline}
                          onChange={(e) =>
                            setJsonFeedForm((prev) => ({
                              ...prev,
                              label: e.target.value,
                            }))
                          }
                          className={fieldInputClass}
                        />
                      </label>
                    </div>
                    <div className="flex flex-wrap items-center gap-4">
                      <label className="flex min-h-[44px] items-center gap-2 text-[13px] text-prose sm:min-h-[32px]">
                        <input
                          type="checkbox"
                          checked={jsonFeedForm.treat_as_followed}
                          disabled={isOffline}
                          onChange={(e) =>
                            setJsonFeedForm((prev) => ({
                              ...prev,
                              treat_as_followed: e.target.checked,
                            }))
                          }
                        />
                        Treat authors as people I follow
                      </label>
                      <VoiceToggles
                        value={jsonFeedForm}
                        disabled={isOffline}
                        onChange={(patch) =>
                          setJsonFeedForm((prev) => ({ ...prev, ...patch }))
                        }
                      />
                    </div>
                    <button
                      type="submit"
                      disabled={
                        isOffline ||
                        socialBusy === 'connect-jsonfeed' ||
                        !jsonFeedForm.feed_url.trim()
                      }
                      className={primaryButtonClass}
                    >
                      {socialBusy === 'connect-jsonfeed'
                        ? 'Connecting...'
                        : 'Connect JSON Feed'}
                    </button>
                  </form>
                </details>
              </section>
            ) : null}

            <section
              aria-label="Muted accounts"
              className="rounded-xl border border-border bg-surface/40 p-4"
            >
              <h3 className="text-sm font-semibold text-ink">Muted accounts</h3>
              {socialData.muted.length === 0 ? (
                <p className="mt-2 text-[13px] text-muted">
                  No muted accounts.
                </p>
              ) : (
                <ul className="mt-2.5 divide-y divide-border-subtle rounded-lg border border-border-subtle bg-canvas">
                  {socialData.muted.map((account) => (
                    <li
                      key={account.id}
                      className="flex items-center justify-between gap-3 px-3 py-2"
                    >
                      <div className="min-w-0">
                        <p className="truncate text-sm font-medium text-ink">
                          @{account.handle}
                        </p>
                        {account.display_name ? (
                          <p className="truncate text-[12px] text-muted">
                            {account.display_name}
                          </p>
                        ) : null}
                      </div>
                      <button
                        type="button"
                        disabled={isOffline || socialBusy === `unmute:${account.id}`}
                        aria-label={`Unmute @${account.handle}`}
                        onClick={() =>
                          onSetSocialAccountMuted &&
                          void runSocialAction(
                            `unmute:${account.id}`,
                            async () => {
                              await onSetSocialAccountMuted(account.id, false)
                              setSocialData((prev) => ({
                                ...prev,
                                muted: prev.muted.filter(
                                  (a) => a.id !== account.id,
                                ),
                              }))
                            },
                          )
                        }
                        className={`${quietButtonClass} shrink-0 sm:min-h-[32px]`}
                      >
                        {socialBusy === `unmute:${account.id}`
                          ? 'Unmuting...'
                          : 'Unmute'}
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </>
        ) : null}
      </div>
    </div>
  )
})
