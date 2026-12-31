import { useQuery } from '@tanstack/react-query'
import { apiFetch } from '@/lib/api'

export type RouteStats = { attempts: number; successes: number; ttfb: number | null; latency: number | null; tokensPerSecond: number | null }
export type ModelRoute = { id: number; platform: string; modelId: string; endpointScope: string | null; providerConnected: boolean; enabled: boolean; contextWindow: number | null; supportsTools: boolean; supportsVision: boolean; source: string; stats: RouteStats | null }
export type ModelGroup = { id: string; canonicalId: string; key: string; label: string; codexVisible: boolean; members: ModelRoute[] }
export type RouterCatalog = { groups: ModelGroup[]; virtual: { id: string; codexVisible: boolean }[] }
export const routeConnected = (route: ModelRoute) => route.enabled && route.providerConnected
export const groupCodexEligible = (group: ModelGroup) => group.members.some(m => routeConnected(m) && m.supportsTools && !!m.contextWindow)
export const formatMetric = (n: number | null | undefined, suffix: string, digits = 0) => n == null ? '—' : `${n.toFixed(digits)}${suffix}`
export const groupMatches = (g: ModelGroup, term: string) => !term || [g.label, g.id, ...g.members.flatMap(m => [m.platform, m.modelId])].join(' ').toLowerCase().includes(term.trim().toLowerCase())
export const groupSuccessRate = (g: ModelGroup) => {
  const attempts = g.members.reduce((n, m) => n + (m.stats?.attempts ?? 0), 0)
  const successes = g.members.reduce((n, m) => n + (m.stats?.successes ?? 0), 0)
  return attempts ? successes / attempts * 100 : null
}
export function useRouterCatalog() {
  return useQuery({ queryKey: ['router-catalog'], queryFn: () => apiFetch<RouterCatalog>('/api/models/groups'), refetchInterval: 30000 })
}
