import { CatalogInventory } from '@/components/catalog-inventory'
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Activity, AlertTriangle, ArrowUpRight, Boxes, ChevronDown, ChevronRight, CircleCheck, Code2, Copy, GitBranch, Layers, Plus, RefreshCw, Search, Server, SlidersHorizontal, Trash2, X } from 'lucide-react'
import { apiFetch } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { toast } from '@/lib/toast'
import { useRouterCatalog, routeConnected, groupCodexEligible, groupMatches, groupSuccessRate, formatMetric, type ModelRoute, type ModelGroup } from '@/lib/router-catalog'
import { Button, buttonVariants } from '@/components/ui/button'
import { CatalogImport } from '@/components/keys/catalog-import'
import { PLATFORMS } from '@/components/keys/shared'

const PAGE_SIZE = 25

type ProviderDirectoryEntry = { platform: string; name: string; configured: boolean; enabledKeyCount: number; supportsChat?: boolean }
type ProviderDirectoryResponse = { providers: ProviderDirectoryEntry[] }

export function RouterSwitch({ checked, label, onChange, disabled }: { checked: boolean; label: string; onChange: () => void; disabled?: boolean }) {
  return <button type="button" className="router-switch" role="switch" aria-checked={checked} aria-label={label} onClick={onChange} disabled={disabled}><span /></button>
}

function Stat({ icon: Icon, label, value, detail }: { icon: typeof Layers; label: string; value: number | string; detail?: string }) {
  return (
    <div className="router-panel router-stat">
      <span className="router-stat-icon"><Icon size={20} /></span>
      <div className="min-w-0">
        <p className="text-[12px] text-muted-foreground truncate">{label}</p>
        <p className="text-[24px] leading-tight font-semibold tabular-nums">{value}</p>
        {detail && <span className="text-[11px] text-muted-foreground">{detail}</span>}
      </div>
    </div>
  )
}

function platformDisplayName(slug: string, directoryMap: Map<string, string>): string {
  if (slug === 'custom') return 'Custom endpoints'
  return directoryMap.get(slug) ?? PLATFORMS.find(p => p.value === slug)?.label.split(' (')[0] ?? slug
}

function ProviderRoute({
  route,
  providerName,
  onToggle,
  onDelete,
  disabled,
}: {
  route: ModelRoute
  providerName: string
  onToggle: () => void
  onDelete: () => void
  disabled: boolean
}) {
  return (
    <tr className="border-t">
      <td className="px-4 py-3">
        <div className="font-medium text-sm">{providerName}</div>
        <code className="text-xs text-muted-foreground break-all">{route.modelId}</code>
        {route.endpointScope && <p className="text-xs text-muted-foreground break-all">{route.endpointScope}</p>}
        <p className="text-[11px] text-muted-foreground">
          {route.source === 'catalog' ? 'Local seed' : route.source}
          {' · '}
          {route.supportsTools ? 'Tools' : 'No tools'}
          {' · '}
          {route.contextWindow ? `${Math.round(route.contextWindow / 1024)}K context` : 'Context unknown'}
        </p>
      </td>
      <td className="px-4 py-3 whitespace-nowrap">
        <span className="inline-flex items-center gap-1.5">
          <span className={`size-2 rounded-full ${routeConnected(route) ? 'router-dot-ready' : 'router-dot-idle'}`} />
          {route.providerConnected ? 'Connected' : 'Needs key'}
        </span>
      </td>
      <td className="px-4 py-3 tabular-nums">{route.stats?.attempts ?? 0}</td>
      <td className="px-4 py-3 tabular-nums">{route.stats?.attempts ? formatMetric(route.stats.successes / route.stats.attempts * 100, '%') : '—'}</td>
      <td className="px-4 py-3 tabular-nums whitespace-nowrap">{formatMetric(route.stats?.ttfb, ' ms')}</td>
      <td className="px-4 py-3 tabular-nums whitespace-nowrap">{formatMetric(route.stats?.tokensPerSecond, ' t/s', 1)}</td>
      <td className="px-4 py-3">
        <div className="flex items-center gap-2">
          <RouterSwitch checked={route.enabled} label={`Enable ${route.platform} ${route.modelId}`} onChange={onToggle} disabled={disabled} />
          {route.source !== 'catalog' && (
            <button
              type="button"
              className="router-icon-button text-muted-foreground hover:text-destructive"
              title="Remove route from catalog"
              aria-label={`Remove ${route.platform} ${route.modelId}`}
              disabled={disabled}
              onClick={onDelete}
            >
              <Trash2 size={14} />
            </button>
          )}
        </div>
      </td>
    </tr>
  )
}

type CatalogChange = { id: string; enabled: boolean; memberId?: number } | { id: string; visible: boolean }
type RefreshResult = {
  added: number
  platforms: number
  skipped: number
  disabledStale?: number
  unpricedSkipped: number
  unpricedPlatforms?: string[]
  paidSkipped: number
  failures: { platform: string; error: string }[]
}
type KeyHealthRow = { id: number; platform: string; enabled: boolean; status: string; lastHealthError?: string | null }

export default function CatalogPage() {
  const queryClient = useQueryClient()
  const query = useRouterCatalog()
  const providerDirectory = useQuery({
    queryKey: ['keys-providers'],
    queryFn: () => apiFetch<ProviderDirectoryResponse>('/api/keys/providers'),
    staleTime: 30_000,
  })
  const keysQuery = useQuery({
    queryKey: ['keys'],
    queryFn: () => apiFetch<KeyHealthRow[]>('/api/keys'),
    staleTime: 30_000,
  })
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState('all')
  const [provider, setProvider] = useState('all')
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const [page, setPage] = useState(0)
  const [notice, setNotice] = useState('')
  const [unpricedPlatforms, setUnpricedPlatforms] = useState<string[]>([])
  const [importPlatform, setImportPlatform] = useState<string | null>(null)

  const mutation = useMutation({
    mutationFn: (change: CatalogChange) => 'visible' in change
      ? apiFetch('/api/models/codex-visibility', { method: 'PATCH', body: JSON.stringify(change) })
      : apiFetch(`/api/models/groups/${encodeURIComponent(change.id)}`, { method: 'PATCH', body: JSON.stringify({ enabled: change.enabled, memberId: change.memberId }) }),
    onSuccess: () => queryClient.invalidateQueries(),
  })

  const deleteRoute = useMutation({
    mutationFn: (modelDbId: number) => apiFetch(`/api/models/${modelDbId}`, { method: 'DELETE' }),
    onSuccess: () => {
      toast.success('Route removed from catalog')
      void queryClient.invalidateQueries()
    },
  })

  const refresh = useMutation({
    mutationFn: () => apiFetch<RefreshResult>('/api/models/refresh-free', {
      method: 'POST',
      body: JSON.stringify(provider !== 'all' ? { platform: provider } : {}),
    }),
    onSuccess: result => {
      setUnpricedPlatforms(result.unpricedPlatforms ?? [])
      setNotice(result.platforms === 0
        ? 'No enabled discoverable provider was scanned. Connect a provider first.'
        : `${result.added} new free routes · ${result.skipped} already registered · ${result.platforms} scanned provider${result.platforms === 1 ? '' : 's'}.${(result.disabledStale ?? 0) > 0 ? ` ${result.disabledStale} unavailable/paid routes disabled.` : ''}${result.unpricedSkipped > 0 ? ` ${result.unpricedSkipped} unpriced models are shown in Provider inventory.` : ''}${result.paidSkipped > 0 ? ` ${result.paidSkipped} paid or filtered models skipped.` : ''}${result.failures.length ? ` Failed: ${result.failures.map(f => `${f.platform}: ${f.error}`).join('; ')}` : ''}`)
      void queryClient.invalidateQueries()
    },
    onError: error => {
      setUnpricedPlatforms([])
      setNotice(error.message)
    },
  })

  const groups = query.data?.groups ?? []
  const directoryEntries = providerDirectory.data?.providers ?? []
  const directoryNames = useMemo(() => new Map(directoryEntries.map(p => [p.platform, p.name])), [directoryEntries])
  const connectedProviderSlugs = useMemo(
    () => new Set(directoryEntries.filter(p => p.configured && p.enabledKeyCount > 0 && p.supportsChat !== false).map(p => p.platform)),
    [directoryEntries],
  )
  // Keep the route filter aligned with inventory selections, even for zero routes.
  const providers = useMemo(() => {
    const all = new Set<string>(groups.flatMap(g => g.members.map(m => m.platform)))
    for (const entry of directoryEntries) all.add(entry.platform)
    all.add('custom')
    if (provider !== 'all') all.add(provider)
    return [...all].sort((a, b) => platformDisplayName(a, directoryNames).localeCompare(platformDisplayName(b, directoryNames)))
  }, [groups, directoryEntries, directoryNames, provider])

  const connected = groups.filter(g => g.members.some(routeConnected)).length
  const codex = groups.filter(g => g.codexVisible && groupCodexEligible(g)).length
  const filtered = useMemo(() => groups.filter(g =>
    groupMatches(g, search)
    && (provider === 'all' || g.members.some(m => m.platform === provider))
    && (filter === 'all'
      || (filter === 'connected' && g.members.some(routeConnected))
      || (filter === 'disabled' && g.members.every(m => !m.enabled))
      || (filter === 'codex' && g.codexVisible && groupCodexEligible(g))),
  ).sort((a, b) => Number(b.members.some(routeConnected)) - Number(a.members.some(routeConnected)) || a.label.localeCompare(b.label)), [groups, search, provider, filter])

  const maxPage = Math.max(0, Math.ceil(filtered.length / PAGE_SIZE) - 1)
  const currentPage = Math.min(page, maxPage)
  const toggleExpand = (g: ModelGroup) => setExpanded(old => { const next = new Set(old); next.has(g.key) ? next.delete(g.key) : next.add(g.key); return next })
  const pending = mutation.isPending || deleteRoute.isPending
  const selectedConnectedProvider = provider !== 'all' && connectedProviderSlugs.has(provider)
  const unhealthyKeys = (keysQuery.data ?? []).filter(k => k.enabled && (k.status === 'invalid' || k.status === 'error' || (k.status === 'unknown' && !!k.lastHealthError)))

  return (
    <section className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-3xl font-semibold tracking-tight">Model catalog</h1>
          <p className="mt-1 text-sm text-muted-foreground">Manage logical models and the provider routes behind them.</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" disabled={refresh.isPending} onClick={() => { setNotice(''); setUnpricedPlatforms([]); refresh.mutate() }}>
            <RefreshCw size={16} className={refresh.isPending ? 'animate-spin' : ''} />
            {refresh.isPending ? 'Refreshing…' : provider !== 'all' ? `Refresh ${platformDisplayName(provider, directoryNames)}` : 'Refresh catalog'}
          </Button>
          <Button onClick={() => setImportPlatform(provider === 'all' ? '' : provider)}>
            <Search size={16} />
            {selectedConnectedProvider ? `Discover ${platformDisplayName(provider, directoryNames)}` : 'Discover models'}
          </Button>
          <Link to="/keys?add=provider" className={buttonVariants({ variant: 'outline' })}>
            <Plus size={16} /> Add provider
          </Link>
        </div>
      </div>

      <div className="grid grid-cols-2 xl:grid-cols-4 gap-3">
        <Stat icon={Layers} label="Model groups" value={query.isPending ? '—' : groups.length} />
        <Stat icon={Server} label="Provider routes" value={query.isPending ? '—' : groups.reduce((n, g) => n + g.members.length, 0)} />
        <Stat icon={CircleCheck} label="Connected models" value={query.isPending ? '—' : connected} />
        <Stat icon={Code2} label="Codex eligible" value={query.isPending ? '—' : codex} />
      </div>

      <CatalogInventory key={provider} provider={provider} onProvider={p => { setProvider(p); setPage(0) }} />

      <div className="router-panel flex flex-wrap items-center justify-between gap-3 p-4">
        <div className="flex items-center gap-3">
          <span className="router-stat-icon"><GitBranch size={21} /></span>
          <div>
            <h2 className="font-semibold text-sm">Named endpoints</h2>
            <p className="text-xs text-muted-foreground">Combine selected models and routes under one API model ID.</p>
          </div>
        </div>
        <Link to="/endpoints?new=1" className={buttonVariants({ variant: 'outline' })}><Plus size={15} /> Create endpoint</Link>
      </div>

      {unhealthyKeys.length > 0 && (
        <div role="alert" className="router-panel border-amber-500/40 bg-amber-500/10 p-3.5 flex flex-wrap items-center justify-between gap-3 text-sm">
          <div className="flex items-start gap-2.5 min-w-0 flex-1">
            <AlertTriangle size={16} className="mt-0.5 shrink-0 text-amber-600 dark:text-amber-400" />
            <div className="min-w-0">
              <p className="font-medium text-xs">Some connected provider keys have errors:</p>
              <ul className="mt-1 space-y-0.5 text-xs text-muted-foreground">
                {unhealthyKeys.map(k => (
                  <li key={k.id} className="break-words">
                    <strong>{platformDisplayName(k.platform, directoryNames)}</strong>: {k.lastHealthError || k.status}
                  </li>
                ))}
              </ul>
            </div>
          </div>
          <Link to="/keys" className={buttonVariants({ variant: 'outline', size: 'sm' })}>Fix in Providers</Link>
        </div>
      )}

      {notice && (
        <div role="status" className="router-panel p-3.5 flex flex-wrap items-center justify-between gap-3 text-sm">
          <div className="space-y-2 min-w-0 flex-1">
            <p>{notice}</p>
            {unpricedPlatforms.length > 0 && (
              <div className="flex flex-wrap gap-2">
                {unpricedPlatforms.map(slug => (
                  <Button key={slug} size="sm" variant="outline" onClick={() => setImportPlatform(slug)}>
                    <Search size={14} /> Review {platformDisplayName(slug, directoryNames)} models
                  </Button>
                ))}
              </div>
            )}
          </div>
          <button type="button" className="router-icon-button shrink-0" aria-label="Dismiss refresh message" onClick={() => { setNotice(''); setUnpricedPlatforms([]) }}>
            <X size={15} />
          </button>
        </div>
      )}

      <div className="router-panel overflow-hidden">
        <div className="p-4 border-b flex flex-wrap gap-3 items-center">
          <div className="relative flex-1 min-w-[180px]">
            <Search size={16} className="absolute left-3 top-3 text-muted-foreground" />
            <input
              className="router-field w-full pl-9"
              aria-label="Search model catalog"
              placeholder="Find a model or provider"
              value={search}
              onChange={e => { setSearch(e.target.value); setPage(0) }}
            />
          </div>
          <select className="router-field" aria-label="Filter catalog" value={filter} onChange={e => { setFilter(e.target.value); setPage(0) }}>
            <option value="all">All models</option>
            <option value="connected">Connected</option>
            <option value="disabled">Disabled</option>
            <option value="codex">Codex eligible</option>
          </select>
          <select className="router-field max-w-56" aria-label="Filter by provider" value={provider} onChange={e => { setProvider(e.target.value); setPage(0) }}>
            <option value="all">All providers</option>
            {providers.map(p => (
              <option key={p} value={p}>
                {platformDisplayName(p, directoryNames)}{connectedProviderSlugs.has(p) ? ' (connected)' : ''}
              </option>
            ))}
          </select>
          <Link to="/models/routing" title="Advanced routing" className={buttonVariants({ variant: 'ghost', size: 'icon' })}>
            <SlidersHorizontal size={17} /><span className="sr-only">Advanced routing</span>
          </Link>
          <span className="text-xs text-muted-foreground tabular-nums">{filtered.length} models</span>
        </div>

        <div className="router-model-row router-model-heading bg-muted/50 border-b text-xs text-muted-foreground font-medium">
          <span>Model</span><span>Connections</span><span>7d success</span><span>Codex</span><span>Enabled</span>
        </div>

        {query.isPending && <div className="p-10 text-center text-muted-foreground" role="status">Loading local catalog…</div>}
        {query.isError && <div className="p-5 text-destructive" role="alert">{query.error.message} <button className="underline" onClick={() => query.refetch()}>Retry</button></div>}
        {!query.isPending && !query.isError && !filtered.length && (
          <div className="p-12 text-center">
            <Boxes className="mx-auto mb-3 text-muted-foreground" size={32} />
            <h3 className="font-semibold">No matching models</h3>
            <p className="text-sm text-muted-foreground mt-1">
              {selectedConnectedProvider
                ? `${platformDisplayName(provider, directoryNames)} is connected, but no models match the current filter yet. Fetch its live model list to add routes.`
                : 'Change filters, discover models from a connected provider, or connect another provider.'}
            </p>
            <div className="mt-4 flex flex-wrap justify-center gap-2">
              {selectedConnectedProvider && (
                <Button size="sm" onClick={() => setImportPlatform(provider)}>
                  <Search size={14} /> Discover {platformDisplayName(provider, directoryNames)} models
                </Button>
              )}
              <Link to="/keys" className={buttonVariants({ variant: 'outline', size: 'sm' })}>Manage providers</Link>
            </div>
          </div>
        )}

        {filtered.slice(currentPage * PAGE_SIZE, (currentPage + 1) * PAGE_SIZE).map(group => {
          const open = expanded.has(group.key)
          const enabled = group.members.filter(m => m.enabled).length
          const ready = group.members.filter(routeConnected).length
          const eligible = groupCodexEligible(group)
          const missingContext = ready > 0 && group.members.some(m => routeConnected(m) && m.supportsTools && !m.contextWindow)
          const codexHint = eligible
            ? undefined
            : missingContext
              ? 'Connected route is missing a context window — set it in Model details to enable Codex'
              : 'No available tool-capable route with a known context window'
          return (
            <article key={group.key} className="border-b last:border-b-0">
              <div className="router-model-row hover:bg-muted/30">
                <div className="flex min-w-0 items-center gap-2.5">
                  <button type="button" aria-label={`${open ? 'Collapse' : 'Expand'} ${group.label}`} aria-expanded={open} onClick={() => toggleExpand(group)} className="router-icon-button shrink-0">
                    {open ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
                  </button>
                  <span className="router-model-icon"><Layers size={18} /></span>
                  <div className="min-w-0 flex-1">
                    <button type="button" onClick={() => toggleExpand(group)} className="block text-left text-sm font-semibold hover:text-primary break-words max-w-full">
                      {group.label}
                    </button>
                    <div className="flex items-center gap-1 min-w-0">
                      <code title={group.id} className="truncate text-[11px] text-muted-foreground">{group.id}</code>
                      <button
                        type="button"
                        className="shrink-0 rounded p-0.5 text-muted-foreground hover:text-foreground"
                        aria-label={`Copy ${group.id}`}
                        title="Copy model ID"
                        onClick={async () => { if (await copyText(group.id)) toast.success('Model ID copied') }}
                      >
                        <Copy size={11} />
                      </button>
                    </div>
                  </div>
                </div>
                <div className="router-model-column min-w-0">
                  <span className="flex items-center gap-1.5 text-sm font-medium">
                    <span className={`size-2 rounded-full ${ready ? 'router-dot-ready' : 'router-dot-idle'}`} />
                    {ready} / {group.members.length}
                  </span>
                  <p className="text-xs text-muted-foreground truncate">
                    {[...new Set(group.members.map(m => platformDisplayName(m.platform, directoryNames)))].join(', ')}
                  </p>
                </div>
                <div className="router-model-column flex items-center gap-1.5 text-sm tabular-nums">
                  <Activity size={14} className="text-muted-foreground" />
                  {formatMetric(groupSuccessRate(group), '%')}
                </div>
                <div className="flex items-center gap-2">
                  <RouterSwitch checked={group.codexVisible} label={`${group.codexVisible ? 'Hide' : 'Show'} ${group.label} in Codex`} onChange={() => mutation.mutate({ id: group.id, visible: !group.codexVisible })} disabled={pending} />
                  <span className="text-[10px] text-muted-foreground" title={codexHint}>
                    <span className="md:hidden">Codex: </span>{eligible ? 'Ready' : missingContext ? 'Needs ctx' : 'Not ready'}
                  </span>
                </div>
                <div className="flex items-center gap-2">
                  <RouterSwitch checked={enabled > 0} label={`${enabled ? 'Disable' : 'Enable'} all ${group.label} routes`} disabled={pending} onChange={() => mutation.mutate({ id: group.id, enabled: enabled === 0 })} />
                  <span className="text-xs tabular-nums text-muted-foreground">
                    <span className="md:hidden">Enabled: </span>{enabled}/{group.members.length}
                  </span>
                </div>
              </div>
              {open && (
                <div className="bg-muted/25 border-t">
                  <div className="px-4 py-3 flex flex-wrap items-center justify-between gap-2">
                    <span className="text-xs text-muted-foreground">{ready} connected · {group.members.length} routes · 7-day statistics</span>
                    <div className="flex flex-wrap gap-2">
                      <Link to={`/endpoints?new=1&group=${encodeURIComponent(group.id)}`} className={buttonVariants({ variant: 'outline', size: 'sm' })}>
                        <GitBranch size={14} /> Use in endpoint
                      </Link>
                      <Link to={`/models/chat/${encodeURIComponent(group.canonicalId)}`} className={buttonVariants({ variant: 'ghost', size: 'sm' })}>
                        Model details <ArrowUpRight size={14} />
                      </Link>
                    </div>
                  </div>
                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs">
                      <thead className="text-muted-foreground">
                        <tr>
                          {['Provider / model ID', 'Connection', 'Attempts', 'Success', 'First token', 'Output/s', 'Enabled'].map(h => (
                            <th key={h} className="px-4 py-2 font-medium whitespace-nowrap">{h}</th>
                          ))}
                        </tr>
                      </thead>
                      <tbody>
                        {group.members.map(route => (
                          <ProviderRoute
                            key={route.id}
                            route={route}
                            providerName={platformDisplayName(route.platform, directoryNames)}
                            onToggle={() => mutation.mutate({ id: group.id, memberId: route.id, enabled: !route.enabled })}
                            onDelete={() => deleteRoute.mutate(route.id)}
                            disabled={pending}
                          />
                        ))}
                      </tbody>
                    </table>
                  </div>
                  <p className="px-4 py-3 text-xs text-muted-foreground">
                    Connected does not guarantee available quota. Metrics exclude cancelled attempts.
                    {missingContext && ' Tip: open Model details to set a context window so this model appears in Codex.'}
                  </p>
                </div>
              )}
            </article>
          )
        })}

        {filtered.length > PAGE_SIZE && (
          <div className="p-3 flex justify-between items-center text-xs text-muted-foreground">
            <Button variant="outline" size="sm" disabled={currentPage === 0} onClick={() => setPage(currentPage - 1)}>Previous</Button>
            <span>Page {currentPage + 1} of {maxPage + 1}</span>
            <Button variant="outline" size="sm" disabled={currentPage === maxPage} onClick={() => setPage(currentPage + 1)}>Next</Button>
          </div>
        )}
      </div>

      {importPlatform !== null && (
        <CatalogImport onClose={() => setImportPlatform(null)} platform={importPlatform || undefined} />
      )}
    </section>
  )
}
