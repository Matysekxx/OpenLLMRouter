import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { apiFetch } from '@/lib/api'
import { invalidateSearchQueries } from '@/lib/search'
import { Button } from '@/components/ui/button'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { PageHeader } from '@/components/page-header'
import type { ApiKey, Platform } from '../../../shared/types'
import { Plus, Download } from 'lucide-react'
import { useI18n } from '@/i18n'
import { LISTED_PLATFORMS, type HealthData } from '@/components/keys/shared'
import { QuotaSignalsSection } from '@/components/keys/quota-signals-section'
import { UnifiedKeySection } from '@/components/keys/unified-key-section'
import { ClientProfilesSection } from '@/components/keys/client-profiles-section'
import { ProxySettingsSection } from '@/components/keys/proxy-settings-section'
import { BackupsSection } from '@/components/keys/backups-section'
import { AnthropicSection } from '@/components/keys/anthropic-section'
import { ProviderList } from '@/components/keys/provider-list'
import { ProviderDirectory } from '@/components/keys/provider-directory'
import { KeylessNotice } from '@/components/keys/keyless-notice'
import { PausedKeysBanner } from '@/components/paused-keys-banner'
import { AddKeyDialog } from '@/components/keys/add-key-dialog'
import { ExportKeysDialog } from '@/components/keys/export-keys-dialog'
import { AgentCompatibilitySection } from '@/components/keys/agent-compatibility-section'

type KeysTab = 'providers' | 'quotaSignals' | 'apiKey' | 'anthropic' | 'agents'
const KEYS_TABS: { id: KeysTab; labelKey: string }[] = [
  { id: 'providers', labelKey: 'keys.tabProviders' },
  { id: 'quotaSignals', labelKey: 'keys.tabQuotaSignals' },
  { id: 'apiKey', labelKey: 'keys.tabApiKey' },
  { id: 'anthropic', labelKey: 'keys.tabAnthropic' },
  { id: 'agents', labelKey: 'keys.tabAgents' },
]

export default function KeysPage() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const [tab, setTab] = useState<KeysTab>('providers')
  // `/keys?add=<platform>` opens Add key preselected to that provider, so other
  // pages can send the user straight to the one key they need (e.g. the
  // Decision routing setup guide, #1354). Unknown values are ignored.
  const [searchParams, setSearchParams] = useSearchParams()
  const linkedPlatform = LISTED_PLATFORMS.find(p => p.value === searchParams.get('add'))?.value
  const [addOpen, setAddOpen] = useState(linkedPlatform !== undefined || ['provider','custom'].includes(searchParams.get('add') ?? ''))
  const [addPane, setAddPane] = useState<'provider'|'custom'>(searchParams.get('add') === 'custom' ? 'custom' : 'provider')
  const [directoryOpen, setDirectoryOpen] = useState<boolean | null>(null)
  // Provider the Add key dialog opens preselected to, when the add flow was
  // entered from a checklist chip (or a link) rather than the generic Add key button.
  const [addPlatform, setAddPlatform] = useState<Platform | ''>(linkedPlatform ?? '')
  // Drop the param once read, so closing the dialog and reloading does not reopen it.
  useEffect(() => {
    if (searchParams.has('add')) {
      const add = searchParams.get('add')
      const platform = LISTED_PLATFORMS.find(p => p.value === add)?.value
      if (platform || add === 'provider' || add === 'custom') { setTab('providers'); setAddPlatform(platform ?? ''); setAddPane(add === 'custom' ? 'custom' : 'provider'); setAddOpen(true) }
      setSearchParams(prev => { const next = new URLSearchParams(prev); next.delete('add'); return next }, { replace: true })
    }
  }, [searchParams, setSearchParams])
  const [exportOpen, setExportOpen] = useState(false)

  const openAddKey = (platform: Platform | '' = '', pane: 'provider'|'custom'='provider') => {
    setAddPane(pane)
    setAddPlatform(platform)
    setAddOpen(true)
  }

  // Kept at page level for the header's "Check all" gate; ProviderList runs the
  // same query (deduped by react-query) for the list itself.
  const { data: keys = [] } = useQuery<ApiKey[]>({
    queryKey: ['keys'],
    queryFn: () => apiFetch('/api/keys'),
  })
  const showDirectory = directoryOpen ?? keys.length === 0

  const { data: healthData } = useQuery<HealthData>({
    queryKey: ['health'],
    queryFn: () => apiFetch('/api/health'),
    refetchInterval: 30000,
  })

  const checkAll = useMutation({
    mutationFn: () => apiFetch('/api/health/check-all', { method: 'POST' }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['health'] })
      queryClient.invalidateQueries({ queryKey: ['keys'] })
      invalidateSearchQueries(queryClient)
    },
  })

  return (
    <div>
      <PageHeader
        title="Providers"
        description="Connect model providers, manage credentials and inspect their limits."
        actions={
          <>
            {(tab === 'providers' || tab === 'quotaSignals') && keys.length > 0 && (
              <Button variant="outline" size="sm" onClick={() => checkAll.mutate()} disabled={checkAll.isPending}>
                {checkAll.isPending ? t('keys.checking') : t('keys.checkAll')}
              </Button>
            )}
            {keys.length > 0 && (
              <Button variant="outline" size="sm" onClick={() => setExportOpen(true)}>
                <Download className="size-3.5" />
                {t('keys.export')}
              </Button>
            )}
            {tab === 'providers' && (
              <Button size="sm" onClick={() => openAddKey()}>
                <Plus className="size-3.5" />
                Add provider
              </Button>
            )}
            <SegmentedControl
              value={tab}
              onValueChange={setTab}
              options={KEYS_TABS.map(tb => ({ value: tb.id, label: t(tb.labelKey) }))}
              ariaLabel={t('keys.pageTitle')}
              className="w-full sm:w-auto"
            />
          </>
        }
      />

      <div className="space-y-8">
        {tab === 'apiKey' && (
          <>
            <UnifiedKeySection />
            <ClientProfilesSection />
            <ProxySettingsSection />
            <BackupsSection />
          </>
        )}

        {tab === 'anthropic' && <AnthropicSection />}
        {tab === 'agents' && <AgentCompatibilitySection />}

        {tab === 'quotaSignals' && (
          <QuotaSignalsSection states={healthData?.quotaStates ?? []} />
        )}

        {tab === 'providers' && (
          <>
            <PausedKeysBanner onAddProvider={platform => openAddKey(platform ?? '')} />
            <div className="router-panel p-4 flex flex-wrap items-center justify-between gap-3">
              <div><h2 className="text-sm font-semibold">Your connections</h2><p className="text-xs text-muted-foreground mt-1">{keys.length} saved keys · {keys.filter(k=>k.enabled).length} enabled</p></div>
              <div className="flex flex-wrap gap-2"><Button variant="outline" size="sm" onClick={()=>setDirectoryOpen(!showDirectory)}>{showDirectory?'Hide directory':'Browse providers'}</Button><Button variant="outline" size="sm" onClick={()=>openAddKey('','custom')}><Plus size={14}/> Custom API</Button></div>
            </div>
            {showDirectory&&<ProviderDirectory onConnect={platform=>openAddKey(platform)} />}
            <KeylessNotice />
            <ProviderList onAddKey={platform => openAddKey(platform ?? '')} />
          </>
        )}
      </div>

      <AddKeyDialog open={addOpen} onOpenChange={setAddOpen} initialPlatform={addPlatform || undefined} initialPane={addPane} />
      {/* Mounted only while open so the export flow always starts at step one
          and never retains a previously typed password. */}
      {exportOpen && <ExportKeysDialog open={exportOpen} onOpenChange={setExportOpen} />}
    </div>
  )
}
