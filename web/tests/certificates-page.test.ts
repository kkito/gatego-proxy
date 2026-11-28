import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { CertificatesPage } from '../src/components/certificates-page.js'
import type { Certificate } from '../src/api.js'

const cert: Certificate = {
  id: 'c1', name: 'example', domains: ['a.test'], provider: 'letsencrypt',
  certPath: '', keyPath: '', status: 'active', notBefore: 0,
  notAfter: Math.floor(Date.now() / 1000) + 10 * 86400, renewAt: 0,
  lastError: '', createdAt: 1, updatedAt: 2,
}

function jsonResponse(data: unknown, ok = true): Response {
  return new Response(JSON.stringify({ ok, data, error: ok ? undefined : { message: 'failed' } }), {
    status: ok ? 200 : 400,
    headers: { 'Content-Type': 'application/json' },
  })
}

async function flush(element: HTMLElement, times = 3): Promise<void> {
  for (let i = 0; i < times; i += 1) {
    await new Promise((resolve) => setTimeout(resolve, 0))
    if ('updateComplete' in element) await (element as { updateComplete: Promise<boolean> }).updateComplete
  }
}

describe('gp-certificates', () => {
  beforeEach(() => {
    if (!customElements.get('gp-certificates')) customElements.define('gp-certificates', CertificatesPage)
    vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => jsonResponse([cert])))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('renders domains, status and remaining days', async () => {
    const el = document.createElement('gp-certificates') as CertificatesPage
    document.body.appendChild(el)
    await flush(el)
    const text = el.shadowRoot?.textContent ?? ''
    expect(text).toContain('a.test')
    expect(text).toContain('10 天')
    el.remove()
  })

  it('renews and deletes certificates', async () => {
    const el = document.createElement('gp-certificates') as CertificatesPage
    document.body.appendChild(el)
    await flush(el)
    const root = el.shadowRoot!
    root.querySelector<HTMLButtonElement>('[data-action="renew"]')!.click()
    root.querySelector<HTMLButtonElement>('[data-action="delete"]')!.click()
    await flush(el, 5)
    const paths = vi.mocked(fetch).mock.calls.map(([p]) => String(p))
    expect(paths).toContain('/api/certificates/c1/renew')
    expect(paths).toContain('/api/certificates/c1')
    el.remove()
  })
})
