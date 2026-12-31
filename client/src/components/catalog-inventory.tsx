import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { apiFetch } from '@/lib/api'
import { Button } from '@/components/ui/button'

import type { CatalogAccount as Account, CatalogInventoryPage as Inventory } from '@openllmrouter/shared/catalog'

function accountStatus(key: Account) {
  if (!key.enabled) return 'Disabled'
  if (key.status === 'invalid') return 'Invalid key'
  return key.error || (key.syncedMs ? 'Synced' : 'Awaiting scan')
}

const prices = ['verified_free', 'freemium', 'trial', 'paid', 'unknown']
const label = (value: string) => value.replaceAll('_', ' ')

export function CatalogInventory({ provider, onProvider }: { provider: string; onProvider: (value: string) => void }) {
  const [offset, setOffset] = useState(0)
  const [q, setQ] = useState('')
  const [pricing, setPricing] = useState('')
  const [account, setAccount] = useState('')
  const params = new URLSearchParams({ offset: String(offset), q })
  if (provider !== 'all') params.set('platform', provider)
  if (pricing) params.set('pricing', pricing)
  if (account) params.set('keyId', account)
  const { data, isPending, isError } = useQuery({
    queryKey: ['catalog-inventory', params.toString()],
    queryFn: () => apiFetch<Inventory>('/api/models/inventory?' + params),
    refetchInterval: 30000,
  })
  const providers = [...(data?.providers ?? [])].sort((a,b) => a.name.localeCompare(b.name))
  const selected = providers.find(p => p.platform === provider)
  return <section className="router-panel p-4 space-y-3">
    <div>
      <h2 className="font-semibold text-sm">Provider inventory · {providers.length} providers · {data?.total ?? '…'} listings</h2>
      <p className="text-xs text-muted-foreground">Includes paid, unverified and retired models. Only eligible free chat models are added to routing automatically.</p>
    </div>
    <div className="flex flex-wrap gap-2">
      <select aria-label="Inventory provider" className="router-field max-w-full" value={provider} onChange={e => onProvider(e.target.value)}>
        <option value="all">All providers</option>
        {providers.map(p => <option key={p.platform} value={p.platform}>{p.name} · {!p.listing ? 'Local only' : !p.keys.length ? 'Not connected' : p.keys.map(accountStatus).join(', ')}</option>)}
      </select>
      {selected && selected.keys.length > 0 && <select aria-label="Provider account" className="router-field" value={account} onChange={e => { setAccount(e.target.value); setOffset(0) }}>
        <option value="">All keys</option>
        {selected.keys.map(k => <option key={k.keyId} value={k.keyId}>Key #{k.keyId} · {k.models} models</option>)}
      </select>}
      <input className="router-field" aria-label="Search inventory" placeholder="Search model IDs" maxLength={256} value={q} onChange={e => { setQ(e.target.value); setOffset(0) }} />
      <select className="router-field" aria-label="Model pricing" value={pricing} onChange={e => { setPricing(e.target.value); setOffset(0) }}>
        <option value="">All prices</option>
        {prices.map(price => <option key={price} value={price}>{label(price)}</option>)}
      </select>
    </div>
    {selected && <div className="text-xs text-muted-foreground">
      {!selected.listing ? 'This adapter has no listing API. Only locally registered models are shown.' :
        !selected.keys.length ? 'Connect this provider to scan its models.' :
        selected.keys.map(k => <p key={k.keyId}>{k.endpointId} · Key #{k.keyId} · {accountStatus(k)} · {k.syncedMs ? 'Last success ' + new Date(k.syncedMs).toLocaleString() : 'No successful scan'}</p>)}
    </div>}
    {isError ? <p role="alert">Could not load the inventory.</p> : isPending ? <p role="status">Loading inventory…</p> :
      !data.models.length ? <p className="text-sm">No matching listings.</p> :
      <div className="overflow-auto max-h-96">
        <table className="w-full text-left text-xs">
          <thead className="sticky top-0 bg-background"><tr>{['Provider / key','Model ID','Type','Pricing','Context','Discovery','Last seen'].map(h => <th className="py-2 pr-4" key={h}>{h}</th>)}</tr></thead>
          <tbody>{data.models.map((m,i) => <tr key={i} className="border-t">
            <td className="py-2 pr-4">{m.platform}{m.keyId && ' #' + m.keyId}</td>
            <td className="pr-4 break-all"><code>{m.modelId}</code>{m.checkpoint !== m.modelId && <div className="text-muted-foreground">{m.checkpoint}</div>}</td>
            <td className="pr-4">{m.kind}</td><td className="pr-4">{label(m.pricing)}</td>
            <td className="pr-4">{m.contextWindow?.toLocaleString() ?? '—'}</td>
            <td className="pr-4">{label(m.reason ?? 'eligible')}</td><td>{m.lastSeenMs ? new Date(m.lastSeenMs).toLocaleString() : '—'}</td>
          </tr>)}</tbody>
        </table>
      </div>}
    <div className="flex items-center justify-end gap-2 text-xs">
      <Button size="sm" variant="outline" aria-label="Previous listings" disabled={!offset} onClick={() => setOffset(offset-50)}><ChevronLeft size={14}/></Button>
      Page {offset/50+1}
      <Button size="sm" variant="outline" aria-label="Next listings" disabled={offset+50 >= (data?.total ?? 0)} onClick={() => setOffset(offset+50)}><ChevronRight size={14}/></Button>
    </div>
  </section>
}
