import { Suspense, lazy, useEffect, useState, type ReactNode } from 'react'
import { BrowserRouter, Routes, Route, Navigate, NavLink, Link, useLocation } from 'react-router-dom'
import { MutationCache, QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { Activity, AudioLines, Bot, ChevronDown, Database, GitBranch, Image, KeyRound, Layers, List, LogOut, Menu, MessageSquare, MoreHorizontal, Network, Plus, RefreshCw, Search, Settings, SlidersHorizontal, Video, Workflow, X } from 'lucide-react'
import { RouterBrand } from '@/components/router-brand'
import { buttonVariants } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { AuthGate, ChangeCredentialsModal, type AuthStatus } from '@/components/auth-gate'
import { CommandPalette } from '@/components/command-palette'
import { openCommandPalette } from '@/components/command-palette-state'
import { ErrorBoundary } from '@/components/error-boundary'
import { SettingsDialog } from '@/components/settings-dialog'
import { UpdatesDialog } from '@/components/updates-dialog'
import { OPEN_UPDATES_EVENT } from '@/lib/updates'
import { Toaster } from '@/components/toaster'
import { I18nProvider, useI18n } from '@/i18n'
import { apiFetch, logout } from '@/lib/api'
import { toast } from '@/lib/toast'
import { ThemeProvider } from '@/theme'

// Route pages are code-split: each loads on first navigation instead of
// shipping in the entry chunk. Shell, navbar and auth gate stay eager.
const KeysPage = lazy(() => import('@/pages/KeysPage'))
const PlaygroundPage = lazy(() => import('@/pages/PlaygroundPage'))
const FallbackPage = lazy(() => import('@/pages/FallbackPage'))
const CatalogPage = lazy(() => import('@/pages/CatalogPage'))
const EndpointsPage = lazy(() => import('@/pages/EndpointsPage'))
const ModelDetailPage = lazy(() => import('@/pages/ModelDetailPage'))
const FusionPage = lazy(() => import('@/pages/FusionPage'))
const EmbeddingsPage = lazy(() => import('@/pages/EmbeddingsPage'))
const ImagePage = lazy(() => import('@/pages/ImagePage'))
const VideoPage = lazy(() => import('@/pages/VideoPage'))
const AudioPage = lazy(() => import('@/pages/AudioPage'))
const SearchPage = lazy(() => import('@/pages/SearchPage'))
const DecisionPage = lazy(() => import('@/pages/DecisionPage'))
const MediaDetailPage = lazy(() => import('@/pages/MediaDetailPage'))
const EmbeddingDetailPage = lazy(() => import('@/pages/EmbeddingDetailPage'))
const AnalyticsPage = lazy(() => import('@/pages/AnalyticsPage'))
const LogsPage = lazy(() => import('@/pages/LogsPage'))
const NotFoundPage = lazy(() => import('@/pages/NotFoundPage'))
const AgentsPage = lazy(() => import('@/pages/AgentsPage'))
const ConnectAgentPage = lazy(() => import('@/pages/ConnectAgentPage'))

// Every failed mutation surfaces as an error toast, so no action fails
// silently. A page that already shows the failure inline can opt out with
// `meta: { silenceToast: true }` on the mutation.
const queryClient = new QueryClient({
  // staleTime dedupes the mount storm (#1047) and keeps page-to-page
  // navigation off the network: the Models page alone mounts ~13 queries,
  // several of them the same endpoint from different components, and
  // staleTime 0 refetched every one of them on every navigation and window
  // focus. Cached data renders immediately either way; this only decides
  // whether a background refetch follows. Thirty seconds is shorter than any
  // poller here (refetchInterval still fires on its own clock), and mutations
  // invalidate explicitly, so nothing user-visible goes stale.
  defaultOptions: { queries: { staleTime: 30_000 } },
  mutationCache: new MutationCache({
    onError: (error, _variables, _context, mutation) => {
      if (mutation.meta?.silenceToast) return
      toast.error(error instanceof Error ? error.message : String(error))
    },
  }),
})

const mainLinks = [
  { to: '/models/chat', label: 'Model catalog', icon: Layers },
  { to: '/keys', label: 'Providers', icon: KeyRound },
  { to: '/endpoints', label: 'Endpoints', icon: GitBranch },
  { to: '/playground', label: 'Playground', icon: MessageSquare },
]
const monitorLinks = [
  { to: '/analytics', label: 'Analytics', icon: Activity },
  { to: '/logs', label: 'Request logs', icon: List },
  { to: '/agents', label: 'Clients & agents', icon: Bot },
]
const advancedLinks = [
  { to: '/models/routing', label: 'Advanced routing', icon: SlidersHorizontal },
  { to: '/models/fusion', label: 'Fusion', icon: Workflow },
  { to: '/models/embeddings', label: 'Embeddings', icon: Database },
  { to: '/models/image', label: 'Images', icon: Image },
  { to: '/models/video', label: 'Video', icon: Video },
  { to: '/models/audio', label: 'Audio', icon: AudioLines },
  { to: '/models/search', label: 'Web search', icon: Search },
  { to: '/models/decision', label: 'Decisions', icon: Network },
]
const isMac = typeof navigator !== 'undefined' && /mac/i.test(navigator.platform)

function WorkspaceLink({ item, onNavigate }: { item: typeof mainLinks[number]; onNavigate: () => void }) {
  const Icon = item.icon
  return <NavLink to={item.to} onClick={onNavigate} className={({ isActive }) => 'router-nav-link' + (isActive ? ' router-nav-active' : '')}>
    <Icon size={18} strokeWidth={1.8} /><span>{item.label}</span>
  </NavLink>
}

// True when the dashboard runs inside the desktop shell (Electron preload
// sets this). The navbar then doubles as the window title bar: draggable,
// padded for the macOS traffic lights, and without the web-only Sign out.
const isDesktopApp = typeof window !== 'undefined'
  && (window as Window & { __FREEAPI_DESKTOP__?: boolean }).__FREEAPI_DESKTOP__ === true

const desktopPlatform = typeof window !== 'undefined'
  ? (window as Window & { __FREEAPI_PLATFORM__?: string }).__FREEAPI_PLATFORM__
  : undefined

const isMacDesktop = isDesktopApp && (
  desktopPlatform ? desktopPlatform === 'darwin' : (typeof navigator !== 'undefined' && /Macintosh|Mac OS X/.test(navigator.userAgent))
)

// The preload's own early classList.add can be lost (it may run before this
// document exists), so the client claims the class itself at module load —
// before the first React paint — keeping html.desktop CSS (transparent body,
// glass backdrop on macOS) reliable.
if (isDesktopApp) {
  document.documentElement.classList.add('desktop')
  if (isMacDesktop) {
    document.documentElement.classList.add('desktop-mac')
  }
}

function AccountMenuItems({
  showLocalCredentials,
  settingsLabel,
  updatesLabel,
  signOutLabel,
  changeEmailLabel,
  changePasswordLabel,
  onOpenSettings,
  onOpenUpdates,
  onChangeEmail,
  onChangePassword,
}: {
  showLocalCredentials: boolean
  settingsLabel: string
  updatesLabel: string
  signOutLabel: string
  changeEmailLabel: string
  changePasswordLabel: string
  onOpenSettings: () => void
  onOpenUpdates: () => void
  onChangeEmail: () => void
  onChangePassword: () => void
}) {
  return (
    <>
      <DropdownMenuItem onClick={onOpenSettings}>
        <Settings />
        {settingsLabel}
      </DropdownMenuItem>
      <DropdownMenuItem onClick={onOpenUpdates}>
        <RefreshCw />
        {updatesLabel}
      </DropdownMenuItem>
      {/* Desktop signs in with a hidden local account, so it has no credentials
          to change and no session to end. */}
      {!isDesktopApp && (
        <>
          <DropdownMenuSeparator />
          {showLocalCredentials && (
            <>
              <DropdownMenuItem onClick={onChangeEmail}>
                <span className="flex size-4 items-center justify-center font-serif text-xs font-bold">@</span>
                {changeEmailLabel}
              </DropdownMenuItem>
              <DropdownMenuItem onClick={onChangePassword}>
                <KeyRound />
                {changePasswordLabel}
              </DropdownMenuItem>
            </>
          )}
          <DropdownMenuItem onClick={() => logout()}>
            <LogOut />
            {signOutLabel}
          </DropdownMenuItem>
        </>
      )}
    </>
  )
}

function Navbar() {
  const { t } = useI18n()
  const location = useLocation()
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [updatesOpen, setUpdatesOpen] = useState(false)
  const [credentialsMode, setCredentialsMode] = useState<'password' | 'email' | null>(null)
  const { data: authStatus } = useQuery<AuthStatus>({ queryKey: ['auth-status'], queryFn: () => apiFetch('/api/auth/status'), staleTime: 30_000 })
  useEffect(() => {
    const open = () => setUpdatesOpen(true)
    window.addEventListener(OPEN_UPDATES_EVENT, open)
    return () => window.removeEventListener(OPEN_UPDATES_EVENT, open)
  }, [])
  useEffect(() => { setSidebarOpen(false) }, [location.pathname])
  const links = [...mainLinks, ...monitorLinks, ...advancedLinks]
  const current = links.find(item => location.pathname === item.to || location.pathname.startsWith(item.to + '/'))?.label ?? 'Workspace'
  const isAdvanced = advancedLinks.some(item => location.pathname.startsWith(item.to))
  const closeNav = () => setSidebarOpen(false)
  return <>
    {sidebarOpen && <button className="router-mobile-backdrop lg:hidden" aria-label="Close navigation" onClick={closeNav} />}
    <aside className={'router-sidebar ' + (sidebarOpen ? 'router-sidebar-open' : '')} aria-label="Workspace navigation">
      <div className={'router-sidebar-brand ' + (isMacDesktop ? 'router-mac-brand' : '')}>
        <RouterBrand /><button className="router-sidebar-close lg:hidden" aria-label="Close navigation" onClick={closeNav}><X size={20}/></button>
      </div>
      <nav className="router-sidebar-nav">
        <div className="router-nav-caption">Workspace</div>
        {mainLinks.map(item => <WorkspaceLink key={item.to} item={item} onNavigate={closeNav} />)}
        <div className="router-nav-caption router-nav-section">Monitor & connect</div>
        {monitorLinks.map(item => <WorkspaceLink key={item.to} item={item} onNavigate={closeNav} />)}
        <details className="router-advanced" open={isAdvanced || undefined}>
          <summary className="router-nav-link"><SlidersHorizontal size={18}/><span>Advanced tools</span><ChevronDown size={15} className="router-advanced-chevron" /></summary>
          <div className="router-advanced-list">{advancedLinks.map(item => <WorkspaceLink key={item.to} item={item} onNavigate={closeNav} />)}</div>
        </details>
      </nav>
      <div className="router-sidebar-footer">
        <button className="router-nav-link w-full text-left" onClick={() => {closeNav();setSettingsOpen(true)}}><Settings size={18}/><span>Settings</span></button>
        <div className="router-local-label"><span className="router-local-dot"/> Local workspace</div>
      </div>
    </aside>
    <header className={'router-topbar ' + (isMacDesktop ? 'router-topbar-mac' : '')} style={isDesktopApp ? ({ WebkitAppRegion: 'drag' } as React.CSSProperties) : undefined}>
      <div className="flex min-w-0 items-center gap-3" style={isDesktopApp ? ({ WebkitAppRegion: 'no-drag' } as React.CSSProperties) : undefined}>
        <button className="router-icon-button lg:hidden" aria-label="Open navigation" onClick={() => setSidebarOpen(true)}><Menu size={21}/></button>
        <span className="router-breadcrumb">Workspace <span>/</span> <strong>{current}</strong></span>
      </div>
      <div className="flex items-center gap-2 shrink-0" style={isDesktopApp ? ({ WebkitAppRegion: 'no-drag' } as React.CSSProperties) : undefined}>
        <button onClick={openCommandPalette} aria-label={t('palette.title')} className="router-search-command"><Search size={16}/><span className="hidden sm:inline">Quick search</span><kbd className="hidden xl:inline">{isMac ? '⌘ K' : 'Ctrl K'}</kbd></button>
        <Link to="/keys?add=provider" className={buttonVariants({ variant: 'default', size: 'sm' })}><Plus size={16}/><span className="hidden sm:inline">Provider</span><span className="sr-only sm:hidden">Add provider</span></Link>
        <DropdownMenu>
          <DropdownMenuTrigger className="router-icon-button" aria-label={t('nav.openMenu')}><MoreHorizontal size={20}/></DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-52">
            <AccountMenuItems showLocalCredentials={authStatus?.hasLocalPassword !== false} settingsLabel={t('nav.settings')} updatesLabel="About" signOutLabel={t('nav.signOut')} changeEmailLabel={t('auth.changeEmail')} changePasswordLabel={t('auth.changePassword')} onOpenSettings={() => setSettingsOpen(true)} onOpenUpdates={() => setUpdatesOpen(true)} onChangeEmail={() => setCredentialsMode('email')} onChangePassword={() => setCredentialsMode('password')} />
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </header>
    <SettingsDialog open={settingsOpen} onOpenChange={setSettingsOpen} />
    <UpdatesDialog open={updatesOpen} onOpenChange={setUpdatesOpen} />
    {credentialsMode && <ChangeCredentialsModal mode={credentialsMode} onClose={() => setCredentialsMode(null)} />}
  </>
}

// Neutral placeholder while a lazily loaded route chunk arrives.
function RouteFallback() {
  const { t } = useI18n()
  return <div className="min-h-[40vh]" role="status" aria-busy="true" aria-label={t('common.loading')} />
}

// Keyed by pathname so navigating away from a crashed page resets the boundary.
function PageBoundary({ children }: { children: ReactNode }) {
  const location = useLocation()
  return <ErrorBoundary key={location.pathname}>{children}</ErrorBoundary>
}

// Routes that own the whole viewport instead of sitting in the shell's centred,
// padded column. Only the Playground so far: its three columns run edge to edge
// and the transcript scrolls inside its own pane, so the page must be exactly
// as tall as what is left under the navbar — not a centred card with margins.
const FULL_BLEED_ROUTES = new Set(['/playground'])

// The shell's content container. A full-bleed route drops the max-width and the
// padding and becomes a flex child that fills the rest of the screen; every
// other route gets a centred column that is always exactly max-w-6xl wide.
//
// `w-full` is load-bearing, not decoration. This <main> is an item of a COLUMN
// flex container, so its cross axis is the horizontal one — and flexbox only
// stretches an item across the cross axis when neither cross-axis margin is
// auto (CSS Flexbox §9.6). `mx-auto` sets both, so without an explicit width
// the column shrink-to-fits its content instead: the page is only ever as wide
// as the widest thing that has finished rendering. On a page that fills in from
// several independent queries — Analytics fires ten — that turns every arriving
// response into a visible horizontal jump as the column re-fits, and pages
// whose content never reaches 72rem (Analytics) settle narrower than
// they were designed to be. A definite width makes the column 72rem from the
// first paint, and `mx-auto` goes back to only centring it.
function PageContainer({ children }: { children: ReactNode }) {
  const location = useLocation()
  const fullBleed = FULL_BLEED_ROUTES.has(location.pathname)
  return (
    <main className={fullBleed ? 'flex min-h-0 flex-1 flex-col' : 'router-page mx-auto w-full min-w-0 px-4 py-6 sm:px-7 lg:px-9'}>
      {children}
    </main>
  )
}

// The shell column. Padded routes keep `min-h-screen` and scroll as a document;
// a full-bleed route pins the shell to the dynamic viewport instead, because
// min-height alone is a floor, not a ceiling: with an indefinite shell height
// every flex-1 container below grows with its content and the document scrolls
// rather than the one pane (the Playground transcript) that means to.
function AppShell({ children }: { children: ReactNode }) {
  const location = useLocation()
  const fullBleed = FULL_BLEED_ROUTES.has(location.pathname)
  return (
    <div className={`router-shell flex flex-col ${fullBleed ? 'h-dvh overflow-hidden' : 'min-h-screen'} ${isMacDesktop ? 'desktop-backdrop' : 'bg-background'}`}>
      {children}
    </div>
  )
}

function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <I18nProvider lockedLocale="en">
          <BrowserRouter basename={import.meta.env.BASE_URL}>
            <AuthGate>
              {/* Column, so a full-bleed route can claim the height the navbar
                  leaves without anyone having to know how tall the navbar is.
                  Fixed-position children (toaster, palette, reminder) are out of
                  flow, and a padded route stretches to nothing it can show. */}
              <AppShell>
                <Navbar />
                <PageContainer>
                  <PageBoundary>
                    <Suspense fallback={<RouteFallback />}>
                    <Routes>
                      <Route path="/" element={<Navigate to="/models/chat" replace />} />
                      <Route path="/models" element={<Navigate to="/models/chat" replace />} />
                      <Route path="/models/chat" element={<CatalogPage />} />
                      <Route path="/models/routing" element={<FallbackPage />} />
                      <Route path="/models/chat/:id" element={<ModelDetailPage />} />
                      <Route path="/models/fusion" element={<FusionPage />} />
                      <Route path="/models/embeddings" element={<EmbeddingsPage />} />
                      <Route path="/models/embeddings/:id" element={<EmbeddingDetailPage />} />
                      <Route path="/models/image" element={<ImagePage />} />
                      <Route path="/models/image/:id" element={<MediaDetailPage modality="image" />} />
                      <Route path="/models/video" element={<VideoPage />} />
                      <Route path="/models/video/:id" element={<MediaDetailPage modality="video" />} />
                      <Route path="/models/audio" element={<AudioPage />} />
                      <Route path="/models/audio/:id" element={<MediaDetailPage modality="audio" />} />
                      <Route path="/models/transcription/:id" element={<MediaDetailPage modality="transcription" />} />
                      <Route path="/models/search" element={<SearchPage />} />
                      <Route path="/models/decision" element={<DecisionPage />} />
                      <Route path="/playground" element={<PlaygroundPage />} />
                      <Route path="/keys" element={<KeysPage />} />
                      <Route path="/endpoints" element={<EndpointsPage />} />
                      <Route path="/agents" element={<AgentsPage />} />
                      <Route path="/connect" element={<ConnectAgentPage />} />
                      <Route path="/fallback" element={<Navigate to="/models/routing" replace />} />
                      <Route path="/analytics" element={<AnalyticsPage />} />
                      <Route path="/logs" element={<LogsPage />} />
                      <Route path="/test" element={<Navigate to="/playground" replace />} />
                      <Route path="/health" element={<Navigate to="/keys" replace />} />
                      <Route path="*" element={<NotFoundPage />} />
                    </Routes>
                    </Suspense>
                  </PageBoundary>
                </PageContainer>
                <Toaster />
                <CommandPalette />
              </AppShell>
            </AuthGate>
          </BrowserRouter>
        </I18nProvider>
      </ThemeProvider>
    </QueryClientProvider>
  )
}

export default App
