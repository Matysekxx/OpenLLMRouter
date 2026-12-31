import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import {
  ArrowRight,
  ChevronDown,
  ChevronRight,
  Copy,
  GitBranch,
  Layers,
  Plus,
  Search,
  Settings2,
  Trash2,
  X,
  Zap,
} from 'lucide-react'
import { apiFetch } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { toast } from '@/lib/toast'
import { useRouterCatalog, groupMatches, routeConnected, type ModelGroup } from '@/lib/router-catalog'
import { Button, buttonVariants } from '@/components/ui/button'
import { Dialog, DialogClose, DialogDescription, DialogPopup, DialogTitle } from '@/components/ui/dialog'
import { RouterSwitch } from './CatalogPage'

type Profile = {
  id: number
  name: string
  type: string
  routing_strategy: string | null
  auto_include_new_models: number | boolean
}

type ProfileMember = {
  model_db_id: number
  priority: number
  enabled: boolean
  platform: string
  model_id: string
  display_name: string
}

const reserved = new Set(['auto', 'smart', 'fast', 'cheap', 'budget', 'intelligence', 'speed', 'active', 'default'])

export const validEndpointName = (name: string, existing: string[]) =>
  /^[a-zA-Z0-9_-]{1,20}$/.test(name) &&
  !reserved.has(name.toLowerCase()) &&
  !existing.some((n) => n.toLowerCase() === name.toLowerCase())

export function selectedEndpointRoutes(groups: ModelGroup[], selected: Set<number>) {
  return groups.flatMap((g) => g.members).filter((m) => selected.has(m.id))
}

function EndpointComposer({
  groups,
  profiles,
  initialGroup,
  close,
}: {
  groups: ModelGroup[]
  profiles: Profile[]
  initialGroup?: string
  close: () => void
}) {
  const queryClient = useQueryClient()
  const [name, setName] = useState('')
  const [search, setSearch] = useState('')
  const [scope, setScope] = useState<'all' | 'connected'>('all')
  const [expanded, setExpanded] = useState<Set<string>>(new Set(initialGroup ? [initialGroup] : []))
  const [selected, setSelected] = useState<Set<number>>(
    () => new Set(groups.find((g) => g.id === initialGroup)?.members.map((m) => m.id) ?? []),
  )
  const [limit, setLimit] = useState(40)

  const filtered = useMemo(
    () =>
      groups
        .filter((g) => groupMatches(g, search) && (scope === 'all' || g.members.some(routeConnected)))
        .sort(
          (a, b) =>
            Number(b.members.some(routeConnected)) - Number(a.members.some(routeConnected)) ||
            a.label.localeCompare(b.label),
        ),
    [groups, search, scope],
  )

  const routes = selectedEndpointRoutes(groups, selected)
  const selectedGroups = groups.filter((g) => g.members.some((m) => selected.has(m.id)))
  const connectedCount = routes.filter(routeConnected).length
  const valid = validEndpointName(
    name,
    profiles.map((p) => p.name),
  )
  const validRoutes = routes.length > 0 && routes.length <= 5000

  const create = useMutation({
    mutationFn: () =>
      apiFetch('/api/profiles', {
        method: 'POST',
        body: JSON.stringify({
          name: name.trim(),
          empty: true,
          memberIds: routes.map((r) => r.id),
        }),
      }),
    onSuccess: async () => {
      await queryClient.invalidateQueries()
      toast.success(`Created auto:${name.toLowerCase()}`)
      close()
    },
  })

  const selectMany = (ids: number[], enabled: boolean) =>
    setSelected((old) => {
      const next = new Set(old)
      for (const id of ids) {
        if (enabled) next.add(id)
        else next.delete(id)
      }
      return next
    })

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !create.isPending) close()
      }}
    >
      <DialogPopup maxWidth="max-w-3xl" className="p-0 overflow-hidden flex flex-col max-h-[88dvh]">
        <div className="flex items-start justify-between gap-4 border-b p-5">
          <div className="flex gap-3">
            <span className="router-stat-icon">
              <GitBranch size={21} />
            </span>
            <div>
              <DialogTitle className="text-xl font-semibold">Create an endpoint</DialogTitle>
              <DialogDescription className="mt-1">
                Pick models and provider routes for a dedicated API model ID.
              </DialogDescription>
            </div>
          </div>
          <DialogClose className="router-icon-button" aria-label="Close endpoint builder" disabled={create.isPending}>
            <X size={20} />
          </DialogClose>
        </div>

        <form
          className="flex min-h-0 flex-col"
          onSubmit={(e) => {
            e.preventDefault()
            if (valid && validRoutes && !create.isPending) create.mutate()
          }}
        >
          <div className="p-5 space-y-3 border-b">
            <label className="text-sm font-medium" htmlFor="endpoint-name">
              Endpoint name
            </label>
            <div className="flex items-center border border-input rounded-lg bg-background overflow-hidden">
              <span className="px-3 text-sm text-muted-foreground font-mono border-r">auto:</span>
              <input
                id="endpoint-name"
                className="flex-1 min-w-0 px-3 py-2.5 bg-transparent text-sm outline-none"
                placeholder="coding"
                value={name}
                onChange={(e) => setName(e.target.value)}
                maxLength={20}
                autoFocus
                required
              />
            </div>
            <p className="text-xs text-muted-foreground">
              Letters, numbers, hyphens or underscores; up to 20 characters. The router selects eligible routes using
              reliability scoring.
            </p>
            {name && !valid && (
              <p className="text-xs text-destructive" role="alert">
                Use a valid, unique name that is not reserved.
              </p>
            )}
          </div>

          <div className="px-5 py-3 flex flex-wrap items-center gap-2">
            <div className="relative min-w-40 flex-1">
              <Search size={16} className="absolute left-3 top-3 text-muted-foreground" />
              <input
                aria-label="Search endpoint models"
                className="router-field pl-9 w-full"
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value)
                  setLimit(40)
                }}
                placeholder="Search model groups"
              />
            </div>
            <select
              aria-label="Endpoint route filter"
              className="router-field"
              value={scope}
              onChange={(e) => {
                setScope(e.target.value as typeof scope)
                setLimit(40)
              }}
            >
              <option value="all">All routes</option>
              <option value="connected">Connected routes</option>
            </select>
            <Button
              variant="outline"
              type="button"
              size="sm"
              onClick={() =>
                selectMany(
                  filtered.flatMap((g) => g.members.filter((m) => scope === 'all' || routeConnected(m)).map((m) => m.id)),
                  true,
                )
              }
            >
              Select matching
            </Button>
            <Button variant="ghost" type="button" size="sm" onClick={() => setSelected(new Set())}>
              Clear
            </Button>
          </div>

          <div className="overflow-y-auto min-h-32 max-h-[42vh] mx-5 mb-4 rounded-lg border bg-background">
            {filtered.length === 0 && (
              <p className="p-6 text-center text-sm text-muted-foreground">No matching model groups.</p>
            )}
            {filtered.slice(0, limit).map((g) => {
              const available = g.members.filter((m) => scope === 'all' || routeConnected(m))
              const count = available.filter((m) => selected.has(m.id)).length
              const open = expanded.has(g.id)
              return (
                <div key={g.key} className="border-b last:border-b-0">
                  <div className="flex items-center gap-3 p-3">
                    <input
                      type="checkbox"
                      aria-label={`Select all ${g.label} routes`}
                      aria-checked={count > 0 && count < available.length ? 'mixed' : count === available.length}
                      checked={count === available.length && available.length > 0}
                      onChange={() => selectMany(available.map((m) => m.id), count !== available.length)}
                    />
                    <button
                      type="button"
                      aria-expanded={open}
                      aria-label={`Expand ${g.label}`}
                      onClick={() =>
                        setExpanded((old) => {
                          const next = new Set(old)
                          if (next.has(g.id)) next.delete(g.id)
                          else next.add(g.id)
                          return next
                        })
                      }
                    >
                      {open ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
                    </button>
                    <div className="flex-1 min-w-0">
                      <p className="font-medium text-sm break-words">{g.label}</p>
                      <p className="text-xs text-muted-foreground">
                        {g.members.filter(routeConnected).length} connected · {g.members.length} routes
                      </p>
                    </div>
                    <span className="text-xs text-muted-foreground tabular-nums">
                      {g.members.filter((m) => selected.has(m.id)).length} selected
                    </span>
                  </div>
                  {open && (
                    <div className="border-t bg-muted/40 py-1 px-4">
                      {available.map((m) => (
                        <label key={m.id} className="flex items-center gap-3 py-2 text-sm">
                          <input
                            type="checkbox"
                            checked={selected.has(m.id)}
                            onChange={(e) => selectMany([m.id], e.target.checked)}
                          />
                          <span className="min-w-0 flex-1">
                            <span className="font-medium">{m.platform}</span>
                            <code className="block text-xs text-muted-foreground break-all">{m.modelId}</code>
                          </span>
                          <span className="text-xs text-muted-foreground shrink-0">
                            {routeConnected(m) ? 'Connected' : m.enabled ? 'Needs key' : 'Disabled'}
                          </span>
                        </label>
                      ))}
                    </div>
                  )}
                </div>
              )
            })}
            {filtered.length > limit && (
              <button
                type="button"
                onClick={() => setLimit((n) => n + 40)}
                className="w-full text-sm p-3 text-primary hover:bg-muted"
              >
                Show {Math.min(40, filtered.length - limit)} more
              </button>
            )}
          </div>

          {create.isError && (
            <p role="alert" className="text-sm text-destructive px-5 pb-3">
              {create.error.message}
            </p>
          )}

          <div className="bg-card border-t px-5 py-4 flex flex-wrap items-center justify-between gap-3">
            <div>
              <p className="text-sm font-medium">
                {selectedGroups.length} models · {routes.length} routes selected
              </p>
              <p className="text-xs text-muted-foreground">
                {connectedCount} connected now. New provider routes are not added automatically.
              </p>
            </div>
            <Button type="submit" disabled={!valid || !validRoutes || create.isPending}>
              {create.isPending ? 'Creating…' : 'Create endpoint'}
              <ArrowRight size={16} />
            </Button>
          </div>
        </form>
      </DialogPopup>
    </Dialog>
  )
}

function EndpointCard({
  id,
  visible,
  profile,
  onToggle,
  onDelete,
  disabled,
}: {
  id: string
  visible: boolean
  profile?: Profile
  onToggle: () => void
  onDelete?: () => void
  disabled: boolean
}) {
  const { data: members } = useQuery({
    queryKey: ['endpoint-members', profile?.id],
    queryFn: () => apiFetch<ProfileMember[]>(`/api/profiles/${profile!.id}/models`),
    enabled: !!profile,
  })
  const [expanded, setExpanded] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)

  return (
    <article className="router-panel p-5 space-y-4">
      <div className="flex justify-between gap-3 items-start">
        <span className="router-stat-icon">{profile ? <GitBranch size={22} /> : <Zap size={22} />}</span>
        <div className="flex items-center gap-1">
          <button
            type="button"
            className="router-icon-button"
            aria-label={`Copy ${id}`}
            title="Copy model ID"
            onClick={async () => {
              if (await copyText(id)) toast.success('Model ID copied')
            }}
          >
            <Copy size={17} />
          </button>
          {profile &&
            onDelete &&
            (confirmDelete ? (
              <>
                <Button
                  size="sm"
                  variant="destructive"
                  disabled={disabled}
                  onClick={() => {
                    setConfirmDelete(false)
                    onDelete()
                  }}
                >
                  Delete
                </Button>
                <Button size="sm" variant="ghost" disabled={disabled} onClick={() => setConfirmDelete(false)}>
                  Cancel
                </Button>
              </>
            ) : (
              <button
                type="button"
                className="router-icon-button text-muted-foreground hover:text-destructive"
                aria-label={`Delete ${id}`}
                title="Delete endpoint"
                disabled={disabled}
                onClick={() => setConfirmDelete(true)}
              >
                <Trash2 size={16} />
              </button>
            ))}
        </div>
      </div>

      <div>
        <h2 className="font-semibold break-all text-base font-mono">{id}</h2>
        <p className="mt-1 text-xs text-muted-foreground">
          {profile
            ? `${members?.filter((m) => m.enabled).length ?? '—'} enabled route members · ${profile.routing_strategy ?? 'reliability default'}`
            : id === 'auto'
              ? 'Default automatic routing'
              : 'Multi-model synthesis'}
        </p>
      </div>

      {profile && (
        <div>
          <button
            type="button"
            className="text-xs text-primary flex items-center gap-1"
            aria-expanded={expanded}
            onClick={() => setExpanded((v) => !v)}
          >
            {expanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />} View routes
          </button>
          {expanded && (
            <div className="max-h-48 overflow-y-auto mt-2">
              {members?.length ? (
                members.map((m) => (
                  <div key={m.model_db_id} className="border-t py-2 text-xs">
                    <span className="font-medium">{m.display_name}</span>
                    <span className="text-muted-foreground block break-all">
                      {m.platform} · {m.model_id}
                    </span>
                  </div>
                ))
              ) : (
                <p className="text-xs text-muted-foreground">No globally enabled members.</p>
              )}
            </div>
          )}
        </div>
      )}

      <div className="flex justify-between gap-2 items-center pt-3 border-t">
        <label className="text-xs text-muted-foreground flex items-center gap-2">
          Codex <RouterSwitch label={`Show ${id} in Codex`} checked={visible} disabled={disabled} onChange={onToggle} />
        </label>
        <Link
          to={id === 'fusion' ? '/models/fusion' : '/models/routing'}
          className="text-xs font-medium text-primary inline-flex items-center gap-1"
        >
          <Settings2 size={14} /> Configure
        </Link>
      </div>
    </article>
  )
}

export default function EndpointsPage() {
  const catalog = useRouterCatalog()
  const queryClient = useQueryClient()
  const { data: profiles = [], isError: profilesError } = useQuery({
    queryKey: ['profiles'],
    queryFn: () => apiFetch<Profile[]>('/api/profiles'),
  })
  const [params, setParams] = useSearchParams()

  const close = () =>
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        next.delete('new')
        next.delete('group')
        return next
      },
      { replace: true },
    )

  const show = () => setParams({ new: '1' })

  const toggle = useMutation({
    mutationFn: ({ id, visible }: { id: string; visible: boolean }) =>
      apiFetch('/api/models/codex-visibility', {
        method: 'PATCH',
        body: JSON.stringify({ id, visible }),
      }),
    onSuccess: () => queryClient.invalidateQueries(),
  })

  const remove = useMutation({
    mutationFn: (profileId: number) => apiFetch(`/api/profiles/${profileId}`, { method: 'DELETE' }),
    onSuccess: async () => {
      await queryClient.invalidateQueries()
      toast.success('Endpoint deleted')
    },
  })

  return (
    <section className="space-y-5">
      <div className="flex flex-wrap justify-between items-end gap-3">
        <div>
          <h1 className="text-3xl font-semibold tracking-tight">Endpoints</h1>
          <p className="text-sm text-muted-foreground mt-1">
            Give model groups and routing pools their own API model IDs.
          </p>
        </div>
        <Button onClick={show}>
          <Plus size={16} /> New endpoint
        </Button>
      </div>

      <div className="router-panel p-4 flex gap-3 items-start">
        <span className="router-stat-icon">
          <Layers size={20} />
        </span>
        <div>
          <p className="font-medium text-sm">Use an endpoint like any other model</p>
          <p className="text-xs text-muted-foreground mt-1">
            Send its ID in the <code>model</code> field of your Chat Completions or Responses request. Manage which
            endpoints appear in Codex separately.
          </p>
        </div>
      </div>

      {catalog.isPending && (
        <p role="status" className="text-sm text-muted-foreground">
          Loading endpoints…
        </p>
      )}
      {(catalog.isError || profilesError) && (
        <p role="alert" className="text-sm text-destructive">
          Could not load the endpoint catalog.{' '}
          <button className="underline" onClick={() => void queryClient.invalidateQueries()}>
            Retry
          </button>
        </p>
      )}

      <div className="grid md:grid-cols-2 2xl:grid-cols-3 gap-3">
        {catalog.data?.virtual.map((v) => {
          const prof = profiles.find((p) => p.type === 'custom' && `auto:${p.name.toLowerCase()}` === v.id)
          return (
            <EndpointCard
              key={v.id}
              id={v.id}
              visible={v.codexVisible}
              profile={prof}
              disabled={toggle.isPending || remove.isPending}
              onToggle={() => toggle.mutate({ id: v.id, visible: !v.codexVisible })}
              onDelete={prof ? () => remove.mutate(prof.id) : undefined}
            />
          )
        })}
      </div>

      <Link to="/models/routing" className={buttonVariants({ variant: 'outline' })}>
        <Settings2 size={16} /> Advanced routing editor
      </Link>

      {params.get('new') === '1' && !catalog.isPending && !catalog.isError && (
        <EndpointComposer
          groups={catalog.data?.groups ?? []}
          profiles={profiles}
          initialGroup={params.get('group') ?? undefined}
          close={close}
        />
      )}
    </section>
  )
}
