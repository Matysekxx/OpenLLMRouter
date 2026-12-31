// @vitest-environment jsdom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { apiFetch } from '@/lib/api'
import { CatalogInventory } from './catalog-inventory'

vi.mock('@/lib/api', () => ({ apiFetch: vi.fn() }))

it('shows unsupported providers, the last scan and excluded models, and pages by 50', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const container = document.createElement('div')
  const root = createRoot(container)
  vi.mocked(apiFetch).mockResolvedValue({
    providers: [
      { platform: 'groq', name: 'Groq', listing: true, keys: [{ keyId: 1, enabled: 1, syncedMs: 1000, models: 51 }] },
      { platform: 'tavily', name: 'Tavily', listing: false, keys: [] },
    ],
    models: [{ platform: 'groq', modelId: 'example/model', keyId: 1, kind: 'chat', pricing: 'paid', reason: 'retired' }],
    total: 51,
  })
  try {
    await act(async () => root.render(<QueryClientProvider client={client}>
      <CatalogInventory provider="groq" onProvider={vi.fn()} />
    </QueryClientProvider>))
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)) })
    for (const text of ['Tavily · Local only','Last success','example/model','paid','retired'])
      expect(container.textContent).toContain(text)
    act(() => container.querySelector<HTMLButtonElement>('[aria-label="Next listings"]')!.click())
    expect(apiFetch).toHaveBeenLastCalledWith(expect.stringContaining('offset=50'))
    const price = container.querySelector<HTMLSelectElement>('[aria-label="Model pricing"]')!
    act(() => { price.value = 'paid'; price.dispatchEvent(new Event('change', { bubbles: true })) })
    expect(apiFetch).toHaveBeenLastCalledWith(expect.stringMatching(/offset=0.*platform=groq.*pricing=paid/))
  } finally {
    act(() => root.unmount())
    client.clear()
    vi.unstubAllGlobals()
  }
})
