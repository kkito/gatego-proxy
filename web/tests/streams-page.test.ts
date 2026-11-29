import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { StreamsPage } from '../src/components/streams-page.js'

const streamA = {
  id: 'a',
  name: 'trojan',
  domain: 'trojan.example.com',
  protocol: 'trojan',
  target: '127.0.0.1:443',
  enabled: true,
  createdAt: 1,
  updatedAt: 2,
}

function jsonResponse(data: unknown): Response {
  return new Response(JSON.stringify({ ok: true, data }), { status: 200, headers: { 'Content-Type': 'application/json' } })
}

async function flush(el: HTMLElement): Promise<void> {
  for (let i = 0; i < 3; i += 1) {
    await new Promise((resolve) => setTimeout(resolve, 0))
    if ('updateComplete' in el) await (el as { updateComplete: Promise<boolean> }).updateComplete
  }
}

describe('gp-streams', () => {
  beforeEach(() => {
    if (!customElements.get('gp-streams')) customElements.define('gp-streams', StreamsPage)
    vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => jsonResponse([streamA])))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('renders rules and fills the form on edit', async () => {
    const el = document.createElement('gp-streams') as StreamsPage
    document.body.appendChild(el)
    await flush(el)
    const text = el.shadowRoot?.textContent ?? ''
    expect(text).toContain('trojan.example.com')
    expect(text).toContain('Trojan')
    expect(text).toContain('127.0.0.1:443')
    const edit = el.shadowRoot?.querySelector<HTMLButtonElement>('button[data-action="edit"]')
    expect(edit).toBeTruthy()
    edit?.click()
    await flush(el)
    const domain = el.shadowRoot?.querySelector<HTMLInputElement>('input[name="domain"]')
    expect(domain?.value).toBe('trojan.example.com')
    el.remove()
  })
})
