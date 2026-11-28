import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { SettingsPage } from '../src/components/settings-page.js'
import type { Settings } from '../src/api.js'

const settings: Settings = {
  listen: ':80', tlsListen: ':443',
  admin: { enabled: true, listen: ':81', tlsEnabled: false, certificateID: '' },
  auth: { enabled: false, username: '', realm: 'gatego-proxy', ha1: '' },
  acme: { enabled: true, email: '', directoryURL: '', challenge: 'http-01', cacheDir: '' },
  gzip: { enabled: true, minBytes: 1024 },
}

function jsonResponse(data: unknown): Response {
  return new Response(JSON.stringify({ ok: true, data }), {
    status: 200, headers: { 'Content-Type': 'application/json' },
  })
}

async function flush(element: HTMLElement, times = 3): Promise<void> {
  for (let i = 0; i < times; i += 1) {
    await new Promise((resolve) => setTimeout(resolve, 0))
    if ('updateComplete' in element) await (element as { updateComplete: Promise<boolean> }).updateComplete
  }
}

describe('gp-settings', () => {
  beforeEach(() => {
    if (!customElements.get('gp-settings')) customElements.define('gp-settings', SettingsPage)
    vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => jsonResponse(settings)))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('sends password on save and shows confirmation', async () => {
    const el = document.createElement('gp-settings') as SettingsPage
    document.body.appendChild(el)
    await flush(el)
    const root = el.shadowRoot!
    const authToggle = root.querySelector<HTMLInputElement>('[name="authEnabled"]')!
    authToggle.click()
    const pass = root.querySelector<HTMLInputElement>('[name="password"]')!
    pass.value = 'secret'
    pass.dispatchEvent(new Event('input', { bubbles: true }))
    root.querySelector<HTMLFormElement>('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await flush(el, 5)
    const call = vi.mocked(fetch).mock.calls.find(([, opts]) => (opts as RequestInit)?.method === 'PUT')
    expect(call).toBeDefined()
    const body = JSON.parse((call![1] as RequestInit).body as string)
    expect(body.auth.password).toBe('secret')
    expect(root.textContent).toContain('已保存')
    el.remove()
  })
})
