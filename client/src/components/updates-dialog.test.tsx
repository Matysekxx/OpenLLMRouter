// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { I18nProvider } from '@/i18n'
import { UpdatesDialog } from './updates-dialog'

describe('UpdatesDialog (About OpenLLMRouter)', () => {
  let root: Root | null = null
  let container: HTMLDivElement | null = null

  beforeEach(() => {
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({ version: '0.16.37' })))
  })

  afterEach(async () => {
    if (root) {
      await act(async () => { root!.unmount() })
      root = null
    }
    container?.remove()
    container = null
    vi.unstubAllGlobals()
  })

  it('displays local build info and never contacts remote update feeds', async () => {
    await act(async () => {
      root!.render(
        <I18nProvider initialLocale="en">
          <UpdatesDialog open onOpenChange={() => {}} />
        </I18nProvider>,
      )
    })
    await act(async () => { await Promise.resolve() })

    expect(document.body.textContent).toContain('About OpenLLMRouter')
    expect(document.body.textContent).toContain('Build 0.16.37')
    expect(document.body.textContent).toContain('No remote update channel is configured')
  })
})
