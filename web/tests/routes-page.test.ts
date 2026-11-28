import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { RoutesPage } from '../src/components/routes-page.js'
import type { Route } from '../src/api.js'

const routeA: Route = {
  id: 'a',
  name: 'alpha',
  domain: 'a.test',
  target: '127.0.0.1:8080',
  scheme: 'http',
  enabled: true,
  preserveHost: false,
  createdAt: 1,
  updatedAt: 2,
}

const routeB: Route = { ...routeA, id: 'b', name: 'beta', domain: 'b.test', enabled: false }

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

function query<T extends Element>(element: Element, selector: string): T {
  const found = element.shadowRoot?.querySelector<T>(selector)
  if (!found) throw new Error(`missing ${selector}`)
  return found
}

describe('gp-routes', () => {
  beforeEach(() => {
    if (!customElements.get('gp-routes')) customElements.define('gp-routes', RoutesPage)
    vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => jsonResponse([routeA, routeB])))
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('loads and renders the route list on connect', async () => {
    const el = document.createElement('gp-routes')
    document.body.appendChild(el)
    await flush(el)
    expect(fetch).toHaveBeenCalledWith('/api/routes', undefined)
    expect(el.shadowRoot?.textContent).toContain('alpha')
    expect(el.shadowRoot?.textContent).toContain('beta')
  })

  it('disables, enables and deletes routes then refreshes the list', async () => {
    const el = document.createElement('gp-routes') as RoutesPage
    document.body.appendChild(el)
    await flush(el)

    query<HTMLButtonElement>(el, '[data-action="disable"][data-id="a"]').click()
    await flush(el)
    expect(fetch).toHaveBeenCalledWith('/api/routes/a/disable', expect.objectContaining({ method: 'POST' }))
    expect(fetch).toHaveBeenLastCalledWith('/api/routes', undefined)

    vi.mocked(fetch).mockImplementation(async () => jsonResponse([routeA, routeB]))
    query<HTMLButtonElement>(el, '[data-action="enable"][data-id="b"]').click()
    await flush(el)
    expect(fetch).toHaveBeenCalledWith('/api/routes/b/enable', expect.objectContaining({ method: 'POST' }))

    vi.mocked(fetch).mockImplementation(async () => jsonResponse([routeA, routeB]))
    query<HTMLButtonElement>(el, '[data-action="delete"][data-id="b"]').click()
    await flush(el)
    expect(fetch).toHaveBeenCalledWith('/api/routes/b', expect.objectContaining({ method: 'DELETE' }))
  })

  it('creates a route from the form then refreshes', async () => {
    const el = document.createElement('gp-routes') as RoutesPage
    document.body.appendChild(el)
    await flush(el)

    const form = query<HTMLFormElement>(el, 'form')
    for (const [name, value] of Object.entries({
      name: 'gamma',
      domain: 'g.test',
      target: '127.0.0.1:9000',
      scheme: 'https',
    })) {
      const input = form.querySelector<HTMLInputElement>(`[name="${name}"]`)
      if (!input) throw new Error(`missing input ${name}`)
      input.value = value
      input.dispatchEvent(new Event('input', { bubbles: true }))
    }
    const preserve = form.querySelector<HTMLInputElement>('[name="preserveHost"]')
    if (preserve) {
      preserve.checked = true
      preserve.dispatchEvent(new Event('change', { bubbles: true }))
    }
    form.dispatchEvent(new Event('submit', { bubbles: true, composed: true, cancelable: true }))
    await flush(el)

    expect(fetch).toHaveBeenCalledWith('/api/routes', expect.objectContaining({ method: 'POST' }))
    const call = vi.mocked(fetch).mock.calls.find(([, opts]) => opts?.method === 'POST')
    const body = JSON.parse(String(call?.[1]?.body)) as Record<string, unknown>
    expect(body).toMatchObject({ name: 'gamma', domain: 'g.test', target: '127.0.0.1:9000', scheme: 'https' })
  })

  it('edits a route with PUT and shows API errors', async () => {
    const el = document.createElement('gp-routes') as RoutesPage
    document.body.appendChild(el)
    await flush(el)

    query<HTMLButtonElement>(el, '[data-action="edit"][data-id="a"]').click()
    await flush(el)
    const form = query<HTMLFormElement>(el, 'form')
    expect(form.querySelector<HTMLInputElement>('[name="name"]')?.value).toBe('alpha')
    form.querySelector<HTMLInputElement>('[name="name"]')!.value = 'alpha updated'
    form.querySelector<HTMLInputElement>('[name="name"]')!.dispatchEvent(new Event('input', { bubbles: true }))
    form.dispatchEvent(new Event('submit', { bubbles: true, composed: true, cancelable: true }))
    await flush(el)
    expect(fetch).toHaveBeenCalledWith('/api/routes/a', expect.objectContaining({ method: 'PUT' }))

    vi.mocked(fetch).mockImplementation(async () => jsonResponse(null, false))
    query<HTMLButtonElement>(el, '[data-action="delete"][data-id="a"]').click()
    await flush(el)
    expect(el.shadowRoot?.textContent).toContain('failed')
  })
})

describe('gp-routes extended fields', () => {
  beforeEach(() => {
    if (!customElements.get('gp-routes')) customElements.define('gp-routes', RoutesPage)
    vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => jsonResponse([routeA])))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('renders host header, certificate select and basic auth controls', async () => {
    const el = document.createElement('gp-routes') as RoutesPage
    document.body.appendChild(el)
    await flush(el)
    const root = el.shadowRoot!
    expect(root.querySelector('[name="hostHeader"]')).not.toBeNull()
    expect(root.querySelector('[name="certificateID"]')).not.toBeNull()
    expect(root.querySelector('[name="basicAuthEnabled"]')).not.toBeNull()
    el.remove()
  })

  it('submits hostHeader and basicAuth password', async () => {
    const el = document.createElement('gp-routes') as RoutesPage
    document.body.appendChild(el)
    await flush(el)
    const root = el.shadowRoot!
    const setInput = (name: string, value: string): void => {
      const input = root.querySelector<HTMLInputElement>(`[name="${name}"]`)!
      input.value = value
      input.dispatchEvent(new Event('input', { bubbles: true }))
    }
    setInput('name', '站点')
    setInput('domain', 'new.test')
    setInput('target', '127.0.0.1:9000')
    setInput('hostHeader', 'custom.example')
    setInput('basicAuthUsername', 'u')
    setInput('basicAuthPassword', 'p')
    root.querySelector<HTMLInputElement>('[name="basicAuthEnabled"]')!.click()
    root.querySelector<HTMLFormElement>('form')!.dispatchEvent(new Event('submit', { cancelable: true }))
    await flush(el, 5)
    const call = vi.mocked(fetch).mock.calls.find(([, opts]) => (opts as RequestInit)?.method === 'POST')
    expect(call).toBeDefined()
    const body = JSON.parse((call![1] as RequestInit).body as string)
    expect(body.hostHeader).toBe('custom.example')
    expect(body.basicAuth.password).toBe('p')
    expect(body.basicAuth.enabled).toBe(true)
    el.remove()
  })
})
