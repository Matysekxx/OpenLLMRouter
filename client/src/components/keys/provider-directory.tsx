import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { CircleCheck, ExternalLink, KeyRound, Plus, Search, Server, Unlock } from 'lucide-react'
import { apiFetch } from '@/lib/api'
import { Button } from '@/components/ui/button'
import { PLATFORMS } from './shared'
import type { Platform } from '@openllmrouter/shared/types'

type Provider = {
  platform: string
  name: string
  keyless: boolean
  configured: boolean
  keyCount: number
  enabledKeyCount: number
}

type ProviderDirectoryData = {
  providers: Provider[]
  summary: {
    total: number
    configured: number
    unconfigured: number
  }
}

const preferred = [
  'nvidia',
  'openrouter',
  'google',
  'groq',
  'cerebras',
  'anthropic',
  'openai',
  'deepseek',
  'xai',
  'together',
  'fireworks',
  'mistral',
  'cloudflare',
  'orcarouter',
  'unorouter',
  'tokenharbor',
  'aihorde',
]

export function ProviderDirectory({ onConnect }: { onConnect: (platform: Platform) => void }) {
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState('all')
  const [limit, setLimit] = useState(15)

  const { data, isPending, isError, refetch } = useQuery({
    queryKey: ['keys-providers'],
    queryFn: () => apiFetch<ProviderDirectoryData>('/api/keys/providers'),
  })

  const entries = data?.providers ?? []
  const visible = useMemo(
    () =>
      entries
        .filter(
          (p) =>
            p.platform !== 'custom' &&
            `${p.name} ${p.platform}`.toLowerCase().includes(search.trim().toLowerCase()) &&
            (filter === 'all' ||
              (filter === 'unconnected' && !p.configured) ||
              (filter === 'connected' && p.configured) ||
              (filter === 'keyless' && p.keyless)),
        )
        .sort((a, b) => {
          const aRank = preferred.indexOf(a.platform)
          const bRank = preferred.indexOf(b.platform)
          return (aRank < 0 ? 100 : aRank) - (bRank < 0 ? 100 : bRank) || a.name.localeCompare(b.name)
        }),
    [entries, search, filter],
  )

  return (
    <section className="router-panel p-4 sm:p-5 space-y-4">
      <div className="flex flex-wrap justify-between items-end gap-3">
        <div>
          <h2 className="text-lg font-semibold">Provider directory</h2>
          <p className="text-xs text-muted-foreground mt-1">
            {data?.summary?.configured ?? 0} of {data?.summary?.total ?? 0} providers configured. Free-tier limits and key requirements vary by provider.
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <div className="relative">
            <Search className="absolute left-3 top-3 text-muted-foreground" size={15} />
            <input
              aria-label="Search providers"
              className="router-field pl-9 max-w-full"
              placeholder="Search providers"
              value={search}
              onChange={(e) => {
                setSearch(e.target.value)
                setLimit(15)
              }}
            />
          </div>
          <select
            aria-label="Provider directory filter"
            className="router-field"
            value={filter}
            onChange={(e) => {
              setFilter(e.target.value)
              setLimit(15)
            }}
          >
            <option value="all">All providers</option>
            <option value="unconnected">Not connected</option>
            <option value="connected">Configured</option>
            <option value="keyless">No key required</option>
          </select>
        </div>
      </div>

      {isPending && (
        <p role="status" className="text-sm text-muted-foreground">
          Loading providers…
        </p>
      )}
      {isError && (
        <p role="alert" className="text-sm text-destructive">
          Could not load providers.{' '}
          <button className="underline" onClick={() => refetch()}>
            Retry
          </button>
        </p>
      )}

      <div className="grid sm:grid-cols-2 2xl:grid-cols-3 gap-3">
        {visible.slice(0, limit).map((p) => {
          const official = PLATFORMS.find((entry) => entry.value === p.platform)
          return (
            <article key={p.platform} className="rounded-xl bg-background border p-4 flex flex-col gap-3">
              <div className="flex items-start gap-3">
                <div className="router-model-icon">
                  <Server size={18} />
                </div>
                <div className="flex-1 min-w-0">
                  <h3 className="text-sm font-semibold break-words">{p.name}</h3>
                  <span className="text-xs text-muted-foreground inline-flex items-center gap-1">
                    {p.configured ? (
                      <>
                        <CircleCheck size={12} className="text-primary" />
                        {p.enabledKeyCount}/{p.keyCount} active key{p.keyCount !== 1 ? 's' : ''}
                      </>
                    ) : p.keyless ? (
                      <>
                        <Unlock size={12} /> No personal key needed
                      </>
                    ) : (
                      <>
                        <KeyRound size={12} /> API key required
                      </>
                    )}
                  </span>
                </div>
              </div>
              <div className="flex items-center justify-between gap-2 mt-auto">
                {official?.url ? (
                  <a
                    href={official.url}
                    rel="noreferrer"
                    target="_blank"
                    className="inline-flex gap-1 items-center text-xs text-muted-foreground hover:text-primary"
                  >
                    Provider website <ExternalLink size={12} />
                  </a>
                ) : (
                  <span />
                )}
                <Button
                  size="sm"
                  variant={p.configured ? 'outline' : 'default'}
                  onClick={() => onConnect(p.platform as Platform)}
                >
                  <Plus size={14} />
                  {p.configured ? 'Add key' : p.keyless ? 'Connect' : 'Add provider'}
                </Button>
              </div>
            </article>
          )
        })}
      </div>

      {!isPending && !isError && visible.length === 0 && (
        <p className="text-sm text-muted-foreground py-3">No matching providers.</p>
      )}
      {visible.length > limit && (
        <Button variant="outline" size="sm" onClick={() => setLimit((n) => n + 15)}>
          Show {Math.min(15, visible.length - limit)} more providers ({visible.length} total)
        </Button>
      )}
    </section>
  )
}
