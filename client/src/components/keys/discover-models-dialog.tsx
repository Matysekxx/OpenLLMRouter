import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Info } from 'lucide-react'
import { apiFetch } from '@/lib/api'
import { Button } from '@/components/ui/button'
import { Dialog, DialogPopup, DialogTitle } from '@/components/ui/dialog'
import { useI18n } from '@/i18n'
import { toast } from '@/lib/toast'
import { formatContext } from '@/lib/routing'

// #488: relays add and drop models weekly, so keeping a custom endpoint's model
// list current by hand means re-running `curl .../v1/models | jq` every so
// often. Ask the endpoint instead, tick the ones to keep, register them in one
// call. Reads only the user's OWN endpoint with the user's OWN key.
//
// #1348: the same dialog serves built-in provider keys whose platform the
// catalog carries no models for. The list comes from that provider's own
// /models, picks register as discovered rows, and only chat models can be
// picked (the catalog owns media and embedding rows for built-in platforms).

export interface DiscoveredModel {
  id: string
  ownedBy: string | null
  registered: boolean
  /** Approximate context window in tokens when the upstream advertises one. */
  contextWindow?: number
  /** Human-readable price hint ("free", "$1.25/M in $2/M out") when present (#685). */
  priceNote?: string
  /** The server's verdict on whether the note means free — the only thing this
   *  picker badges green, so "$10/M in" can never read as free. */
  isFree?: boolean
  freeEvidence?: 'provider-price' | 'provider-alias' | 'provider-policy' | 'unverified'
  /** True when the upstream advertises image input. */
  vision?: boolean
  /** Present only when the model is discernibly NOT a chat model (#1051). The
   *  server routes it to the matching table on register; video is skipped. */
  kind?: 'embedding' | 'image' | 'audio' | 'transcription' | 'video'
}

interface DiscoverResponse {
  baseUrl: string
  keyId: number | null
  models: DiscoveredModel[]
  total: number
  registeredCount: number
}

/** How the endpoint is named to the server: a saved key row, or a base URL the
 *  user is still typing (with the key they typed alongside it). */
export interface EndpointRef {
  keyId?: number
  baseUrl?: string
  apiKey?: string
  /** Group to file a NEW endpoint under on register (#1176); blank leaves it. */
  groupLabel?: string
}

export function DiscoverModelsDialog({
  open,
  onOpenChange,
  endpoint,
  onRegistered,
  builtin = false,
  providerLabel,
  onBack,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  endpoint: EndpointRef
  onRegistered?: () => void
  /** A built-in provider key rather than a custom endpoint (#1348). */
  builtin?: boolean
  providerLabel?: string
  onBack?: () => void
}) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  // Only the ids the user ticked. Already-registered ones are rendered checked
  // and disabled without living here, so the list reads as "what this endpoint
  // will serve" while the Add button still counts only what is genuinely new.
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [search, setSearch] = useState('')
  const [hideRegistered, setHideRegistered] = useState(false)
  const [chatOnly, setChatOnly] = useState(builtin)

  // A query, not a mutation: the dialog is mounted only while open, so the
  // fetch fires on mount and the component needs no reset effect.
  const discover = useQuery<DiscoverResponse>({
    queryKey: ['custom-endpoint-models', builtin, endpoint.keyId ?? null, endpoint.baseUrl ?? null],
    queryFn: () => apiFetch('/api/keys/custom/discover-models', {
      method: 'POST',
      body: JSON.stringify({ keyId: endpoint.keyId, baseUrl: endpoint.baseUrl, apiKey: endpoint.apiKey }),
    }),
    retry: false,
    gcTime: 0,
    staleTime: 0,
  })
  const models = discover.data?.models ?? []
  const [confirmFreePlan, setConfirmFreePlan] = useState(false)

  const register = useMutation<{ created: number }>({
    meta: { silenceToast: true },
    mutationFn: () => builtin
      ? apiFetch('/api/keys/discovered-models', {
        method: 'POST',
        body: JSON.stringify({ keyId: endpoint.keyId, models: [...selected], confirmFreePlan }),
      })
      : apiFetch('/api/keys/custom', {
        method: 'POST',
        body: JSON.stringify({
          ...(endpoint.keyId === undefined ? { baseUrl: endpoint.baseUrl } : { keyId: endpoint.keyId }),
          ...(endpoint.apiKey ? { apiKey: endpoint.apiKey } : {}),
          ...(endpoint.groupLabel?.trim() ? { groupLabel: endpoint.groupLabel.trim() } : {}),
          // #1506: forward each picked model's discovered kind so the server
          // registers generic-id media/embedding models in the right table
          // instead of re-classifying by id and dropping them to chat.
          models: [...selected].map(id => {
            const discovered = models.find(m => m.id === id)
            return discovered?.kind ? { model: id, kind: discovered.kind } : id
          }),
        }),
      }),
    onSuccess: (data) => {
      for (const key of ['keys', 'health', 'fallback', 'models', 'router-catalog', 'keys-providers']) {
        queryClient.invalidateQueries({ queryKey: [key] })
      }
      toast.success(t('keys.modelsAdded', { count: data.created }))
      onOpenChange(false)
      onRegistered?.()
    },
  })

  const toggle = (id: string) => {
    setSelected(prev => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  // Built-in picks are chat-only, so a media or embedding row stays locked.
  const locked = (m: DiscoveredModel) => m.registered || (builtin && (m.kind !== undefined || (m.freeEvidence === 'unverified' && !confirmFreePlan)))
  const unpricedCount = models.filter(m => m.freeEvidence === 'unverified' && !m.kind && !m.registered).length
  const nonChatCount = models.filter(m => m.kind !== undefined).length
  const registeredCount = models.filter(m => m.registered).length

  const matching = models.filter(m => {
    if (hideRegistered && m.registered) return false
    if (builtin && chatOnly && m.kind !== undefined) return false
    return `${m.id} ${m.ownedBy ?? ''}`.toLowerCase().includes(search.trim().toLowerCase())
  })
  const selectable = matching.filter(m => !locked(m))
  const allSelected = selectable.length > 0 && selectable.every(m => selected.has(m.id))
  const toggleAll = () => {
    setSelected(prev => {
      const next = new Set(prev)
      for (const model of selectable) {
        if (allSelected) next.delete(model.id)
        else next.add(model.id)
      }
      return next
    })
  }

  const newCount = selected.size

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup maxWidth="max-w-2xl">
        <div className="flex items-center gap-2">
          {onBack && (
            <button type="button" onClick={onBack} className="router-icon-button -ms-1" aria-label="Choose another provider">
              <ArrowLeft size={16} />
            </button>
          )}
          <DialogTitle>{providerLabel ? `${t('keys.discoverTitle')} — ${providerLabel}` : t('keys.discoverTitle')}</DialogTitle>
        </div>
        <p className="mt-1 text-xs text-muted-foreground">{t('keys.discoverHint')}</p>

        {discover.isPending && (
          <p className="mt-4 text-xs text-muted-foreground">{t('common.loading')}</p>
        )}

        {discover.isError && (
          <p className="mt-4 text-xs text-destructive">{(discover.error as Error).message}</p>
        )}

        {discover.isSuccess && models.length === 0 && (
          <p className="mt-4 text-xs text-muted-foreground">{t('keys.discoverEmpty')}</p>
        )}

        {builtin && models.some(m => m.freeEvidence === 'unverified') && (
          <label className="mt-3 flex items-start gap-2.5 rounded-xl border border-amber-500/40 bg-amber-500/10 p-3 text-xs cursor-pointer">
            <input
              type="checkbox"
              className="mt-0.5 size-4 shrink-0 accent-primary"
              checked={confirmFreePlan}
              onChange={e => {
                setConfirmFreePlan(e.target.checked)
                if (!e.target.checked) setSelected(prev => new Set([...prev].filter(id => !models.some(m => m.id === id && m.freeEvidence === 'unverified'))))
              }}
            />
            <span className="space-y-0.5">
              <span className="flex items-center gap-1.5 font-medium text-foreground">
                <Info size={13} className="shrink-0 text-amber-600 dark:text-amber-400" />
                Unlock {unpricedCount > 0 ? `${unpricedCount} unpriced` : 'unpriced'} models from this provider
              </span>
              <span className="block text-muted-foreground">
                This provider&apos;s API does not publish per-model pricing (common on NVIDIA NIM, Groq, Mistral, and similar hosts). Check this box to confirm these models are covered by your free plan or credits.
              </span>
            </span>
          </label>
        )}

        {models.length > 0 && (
          <>
            <div className="mt-4 flex flex-wrap items-center gap-2">
              <input
                className="router-field flex-1 min-w-36"
                aria-label="Search discovered models"
                placeholder="Search provider models (e.g. llama, deepseek, qwen)"
                value={search}
                onChange={event => setSearch(event.target.value)}
              />
              <span className="text-xs text-muted-foreground tabular-nums">{matching.length} of {models.length}</span>
            </div>
            <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 text-xs">
              <label className="flex items-center gap-2 font-medium cursor-pointer">
                <input
                  type="checkbox"
                  checked={allSelected}
                  disabled={selectable.length === 0}
                  onChange={toggleAll}
                  className="size-4 accent-primary"
                />
                <span>{search ? 'Select matching models' : t('keys.discoverSelectAll')}</span>
              </label>
              <div className="flex flex-wrap items-center gap-3 text-muted-foreground">
                {registeredCount > 0 && (
                  <label className="flex items-center gap-1.5 cursor-pointer">
                    <input type="checkbox" checked={hideRegistered} onChange={e => setHideRegistered(e.target.checked)} className="size-3.5 accent-primary" />
                    <span>Hide added ({registeredCount})</span>
                  </label>
                )}
                {builtin && nonChatCount > 0 && (
                  <label className="flex items-center gap-1.5 cursor-pointer">
                    <input type="checkbox" checked={chatOnly} onChange={e => setChatOnly(e.target.checked)} className="size-3.5 accent-primary" />
                    <span>Chat only ({nonChatCount} non-chat hidden)</span>
                  </label>
                )}
              </div>
            </div>
            <div className="mt-2 max-h-[45vh] overflow-y-auto rounded-2xl border divide-y">
              {matching.length === 0 && (
                <p className="p-4 text-center text-xs text-muted-foreground">No models match your current filters.</p>
              )}
              {matching.map(model => (
                <label
                  key={model.id}
                  className={`flex items-center gap-2 px-3 py-2 text-xs ${locked(model) ? 'bg-muted/40' : 'cursor-pointer hover:bg-muted/30'}`}
                >
                  <input
                    type="checkbox"
                    checked={model.registered || selected.has(model.id)}
                    disabled={locked(model)}
                    onChange={() => toggle(model.id)}
                    className="size-4 accent-primary"
                  />
                  <code className="min-w-0 flex-1 truncate font-mono" title={model.id}>{model.id}</code>
                  {/* Same chips as the models table, so a discovered row reads
                      the way a registered one will. */}
                  {model.vision && (
                    <span title={t('models.visionTitle')} className="shrink-0 rounded-full bg-cyan-600/15 px-1.5 py-0.5 text-[10px] text-cyan-700 dark:bg-cyan-400/15 dark:text-cyan-400">
                      {t('models.vision')}
                    </span>
                  )}
                  {/* #1051: a non-chat model registers into its own table (or,
                      for video, is skipped), so say what the row IS up front. */}
                  {model.kind && (
                    <span className="shrink-0 rounded-full bg-violet-600/15 px-1.5 py-0.5 text-[10px] text-violet-700 dark:bg-violet-400/15 dark:text-violet-400">
                      {model.kind}
                    </span>
                  )}
                  {model.contextWindow !== undefined && model.contextWindow > 0 && (
                    <span title={t('models.ctxTitle')} className="shrink-0 rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground tabular-nums">
                      {t('models.ctxBadge', { size: formatContext(model.contextWindow) })}
                    </span>
                  )}
                  {model.freeEvidence === 'provider-alias' && !model.priceNote && <span className="shrink-0 rounded-full bg-emerald-600/15 px-1.5 py-0.5 text-[10px] text-emerald-700 dark:text-emerald-400">Free alias</span>}
                  {model.freeEvidence === 'provider-policy' && <span className="shrink-0 rounded-full bg-emerald-600/15 px-1.5 py-0.5 text-[10px] text-emerald-700 dark:text-emerald-400">Free tier</span>}
                  {model.freeEvidence === 'unverified' && <span className="shrink-0 rounded-full bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-700 dark:text-amber-400">Unpriced</span>}
                  {model.priceNote && (
                    <span
                      className={`shrink-0 max-w-[140px] truncate rounded-full px-1.5 py-0.5 text-[10px] ${
                        model.isFree
                          ? 'bg-emerald-600/15 text-emerald-700 dark:bg-emerald-400/15 dark:text-emerald-400'
                          : 'bg-muted text-muted-foreground'
                      }`}
                      title={model.priceNote}
                    >
                      {model.priceNote}
                    </span>
                  )}
                  {model.ownedBy && (
                    <span className="shrink-0 text-[11px] text-muted-foreground">{model.ownedBy}</span>
                  )}
                  {model.registered && (
                    <span className="shrink-0 rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                      {t('keys.discoverAlreadyAdded')}
                    </span>
                  )}
                </label>
              ))}
            </div>
          </>
        )}

        {register.isError && (
          <p className="mt-3 text-xs text-destructive">{(register.error as Error).message}</p>
        )}

        <div className="mt-5 flex items-center justify-end gap-2">
          <Button variant="outline" size="sm" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button
            size="sm"
            onClick={() => register.mutate()}
            disabled={newCount === 0 || register.isPending}
          >
            {newCount === 1 ? t('keys.addModel') : t('keys.addModels', { count: newCount })}
          </Button>
        </div>
      </DialogPopup>
    </Dialog>
  )
}
