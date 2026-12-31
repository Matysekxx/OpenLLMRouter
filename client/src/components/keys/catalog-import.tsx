import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Search, RefreshCw, Server } from 'lucide-react'
import type { ApiKey } from '@openllmrouter/shared/types'
import { apiFetch } from '@/lib/api'
import { Button, buttonVariants } from '@/components/ui/button'
import { Dialog, DialogPopup, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import { DiscoverModelsDialog } from './discover-models-dialog'
import { PLATFORMS } from './shared'

const STATUS_RANK: Record<string, number> = { healthy: 0, unknown: 1, rate_limited: 2, error: 3, invalid: 4 }

interface CandidateEntry {
  key: ApiKey
  keyCount: number
  title: string
  subtitle: string
}

/** Browse the live roster even when a provider has zero registered routes. */
export function CatalogImport({ onClose, platform }: { onClose: () => void; platform?: string }) {
  const keys = useQuery({ queryKey: ['keys'], queryFn: () => apiFetch<ApiKey[]>('/api/keys') })
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const [dismissedAuto, setDismissedAuto] = useState(false)
  const [search, setSearch] = useState('')

  const candidates = useMemo<CandidateEntry[]>(() => {
    const discoverable = (keys.data ?? []).filter(key => key.enabled && (key.modelDiscovery || (key.platform === 'custom' && !!key.baseUrl)))
    const grouped = new Map<string, ApiKey[]>()
    for (const key of discoverable) {
      const bucket = key.platform === 'custom' ? `custom:${key.baseUrl ?? key.id}` : key.platform
      const list = grouped.get(bucket) ?? []
      list.push(key)
      grouped.set(bucket, list)
    }
    return [...grouped.values()].map(group => {
      const sorted = [...group].sort((a, b) => (STATUS_RANK[a.status] ?? 9) - (STATUS_RANK[b.status] ?? 9) || a.id - b.id)
      const best = sorted[0]!
      const title = best.platform === 'custom'
        ? best.groupLabel || 'Custom endpoint'
        : PLATFORMS.find(p => p.value === best.platform)?.label ?? best.platform
      const subtitle = best.platform === 'custom'
        ? `${best.baseUrl || best.label || `Connection #${best.id}`} · ${best.status}`
        : `${group.length} enabled key${group.length === 1 ? '' : 's'} · ${best.status}`
      return { key: best, keyCount: group.length, title, subtitle }
    }).sort((a, b) => a.title.localeCompare(b.title))
  }, [keys.data])

  const matches = useMemo(() => {
    const term = search.trim().toLowerCase()
    return candidates.filter(({ key, title }) =>
      (!platform || key.platform === platform)
      && `${title} ${key.platform} ${key.label ?? ''} ${key.groupLabel ?? ''} ${key.baseUrl ?? ''}`.toLowerCase().includes(term),
    )
  }, [candidates, platform, search])

  // If opened for a specific provider (e.g. NVIDIA NIM) and there is a single
  // matching provider connection, jump straight into its model list.
  const autoSelected = !dismissedAuto && platform && selectedId === null && matches.length === 1 ? matches[0]!.key : undefined
  const selected = candidates.find(entry => entry.key.id === selectedId)?.key ?? autoSelected

  if (selected) {
    return (
      <DiscoverModelsDialog
        open
        onOpenChange={open => { if (!open) onClose() }}
        endpoint={{ keyId: selected.id }}
        builtin={selected.platform !== 'custom'}
        providerLabel={candidates.find(c => c.key.id === selected.id)?.title}
        onBack={candidates.length > 1 ? () => { setDismissedAuto(true); setSelectedId(null) } : undefined}
      />
    )
  }

  return (
    <Dialog open onOpenChange={open => { if (!open) onClose() }}>
      <DialogPopup maxWidth="max-w-2xl">
        <DialogTitle>Discover provider models</DialogTitle>
        <DialogDescription>
          Read the live model list from a connected provider, then choose which models to register. No inference requests are made.
        </DialogDescription>
        <div className="relative mt-4">
          <Search size={16} className="absolute left-3 top-3 text-muted-foreground" />
          <input
            aria-label="Search connected providers"
            className="router-field w-full pl-9"
            placeholder="Search connected providers"
            value={search}
            onChange={event => setSearch(event.target.value)}
          />
        </div>
        {keys.isPending && <p role="status" className="py-6 text-sm text-muted-foreground">Loading connections…</p>}
        {keys.isError && (
          <p role="alert" className="py-4 text-sm text-destructive">
            {keys.error.message} <button className="underline" onClick={() => keys.refetch()}>Retry</button>
          </p>
        )}
        <div className="max-h-[50dvh] overflow-y-auto mt-3 divide-y rounded-xl border">
          {matches.map(({ key, title, subtitle }) => (
            <div key={key.id} className="flex gap-3 items-center p-3">
              <span className="router-model-icon"><Server size={17} /></span>
              <div className="min-w-0 flex-1">
                <p className="font-medium text-sm break-words">{title}</p>
                <p className="text-xs text-muted-foreground break-all">{subtitle}</p>
              </div>
              <Button size="sm" variant="outline" onClick={() => setSelectedId(key.id)}>
                <RefreshCw size={14} /> Fetch models
              </Button>
            </div>
          ))}
          {!keys.isPending && !keys.isError && matches.length === 0 && (
            <p className="text-sm text-muted-foreground p-4">
              No matching enabled connection supports discovery. Add a provider or enable its saved key first.
            </p>
          )}
        </div>
        <div className="flex flex-wrap justify-end gap-2 mt-4">
          <Link className={buttonVariants({ variant: 'outline', size: 'sm' })} to={`/keys?add=${encodeURIComponent(platform ?? 'provider')}`}>
            Add provider
          </Link>
          <Button size="sm" variant="ghost" onClick={onClose}>Cancel</Button>
        </div>
      </DialogPopup>
    </Dialog>
  )
}
