import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  api,
  createRoute,
  deleteRoute,
  fetchRoutes,
  post,
  setRouteEnabled,
  updateRoute,
} from '../src/api.js'
import type { Route } from '../src/api.js'

const route = (id: string): Route => ({
  id,
  name: 'route ' + id,
  domain: id + '.test',
  target: '127.0.0.1:8080',
  scheme: 'http',
  enabled: true,
  preserveHost: false,
  createdAt: 1,
  updatedAt: 2,
})

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('api', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn())
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('unwraps data from a successful envelope', async () => {
    vi.mocked(fetch).mockImplementation(async () => jsonResponse({ ok: true, data: [route('a')] }))
    const data = await api<Route[]>('/api/routes')
    expect(Array.isArray(data)).toBe(true)
    expect(data[0]?.domain).toBe('a.test')
    expect(fetch).toHaveBeenCalledWith('/api/routes', undefined)
  })

  it('throws the server error message and code on an error envelope', async () => {
    vi.mocked(fetch).mockResolvedValue(
      jsonResponse({ ok: false, error: { code: 'DUPLICATE_DOMAIN', message: 'duplicate domain' } }, 400),
    )
    let caught: (Error & { code?: string }) | undefined
    try {
      await api('/api/routes')
    } catch (err) {
      caught = err as Error & { code?: string }
    }
    expect(caught?.message).toBe('duplicate domain')
    expect(caught?.code).toBe('DUPLICATE_DOMAIN')
  })

  it('throws an HTTP status fallback when the error message is missing', async () => {
    vi.mocked(fetch).mockResolvedValue(jsonResponse({ ok: false }, 503))
    await expect(api('/api/routes')).rejects.toThrow('HTTP 503')
  })

  it('posts a JSON body with the right method and headers and returns data', async () => {
    vi.mocked(fetch).mockImplementation(async () => jsonResponse({ ok: true, data: route('a') }))
    const body = { name: 'new', domain: 'a.test' }
    const created = await post<Route>('/api/routes', body)
    expect(created.id).toBe('a')
    expect(fetch).toHaveBeenCalledWith('/api/routes', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
  })

  it('route operations return unwrapped routes or arrays', async () => {
    vi.mocked(fetch).mockImplementation(async (_input, opts) =>
      jsonResponse({ ok: true, data: opts?.method ? route('a') : [route('a')] }),
    )
    const list = await fetchRoutes()
    expect(Array.isArray(list)).toBe(true)
    expect(fetch).toHaveBeenLastCalledWith('/api/routes', undefined)

    const created = await createRoute({ domain: 'a.test' })
    expect(created).toMatchObject({ id: 'a' })
    expect(fetch).toHaveBeenLastCalledWith('/api/routes', expect.objectContaining({ method: 'POST' }))

    const updated = await updateRoute('abc', { domain: 'b.test' })
    expect(updated).toMatchObject({ id: 'a' })
    expect(fetch).toHaveBeenLastCalledWith('/api/routes/abc', expect.objectContaining({ method: 'PUT' }))

    const deleted = await deleteRoute('abc')
    expect(deleted).toMatchObject({ id: 'a' })
    expect(fetch).toHaveBeenLastCalledWith('/api/routes/abc', expect.objectContaining({ method: 'DELETE' }))

    const enabled = await setRouteEnabled('abc', true)
    expect(enabled).toMatchObject({ id: 'a' })
    expect(fetch).toHaveBeenLastCalledWith('/api/routes/abc/enable', expect.objectContaining({ method: 'POST' }))
    await setRouteEnabled('abc', false)
    expect(fetch).toHaveBeenLastCalledWith('/api/routes/abc/disable', expect.objectContaining({ method: 'POST' }))
  })
})

describe('extended api', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn())
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('fetchSettings calls /api/settings', async () => {
    vi.mocked(fetch).mockImplementation(async () => jsonResponse({ ok: true, data: { listen: ':80' } }))
    const { fetchSettings } = await import('../src/api.js')
    const data = await fetchSettings()
    expect(fetch).toHaveBeenCalledWith('/api/settings', undefined)
    expect(data.listen).toBe(':80')
  })

  it('fetchCertificates unwraps arrays', async () => {
    vi.mocked(fetch).mockImplementation(async () => jsonResponse({ ok: true, data: [{ id: 'c1', domains: ['a.test'] }] }))
    const { fetchCertificates } = await import('../src/api.js')
    const data = await fetchCertificates()
    expect(data[0]?.id).toBe('c1')
  })

  it('createCertificate posts to /api/certificates', async () => {
    vi.mocked(fetch).mockImplementation(async () => jsonResponse({ ok: true, data: { id: 'c2' } }))
    const { createCertificate } = await import('../src/api.js')
    await createCertificate({ name: 'c', domains: ['x.test'], provider: 'letsencrypt' })
    const [path, opts] = vi.mocked(fetch).mock.calls[0]
    expect(path).toBe('/api/certificates')
    expect((opts as RequestInit).method).toBe('POST')
  })

  it('renewCertificate posts to the renew endpoint', async () => {
    vi.mocked(fetch).mockImplementation(async () => jsonResponse({ ok: true, data: { id: 'c1' } }))
    const { renewCertificate } = await import('../src/api.js')
    await renewCertificate('c1')
    const [path, opts] = vi.mocked(fetch).mock.calls[0]
    expect(path).toBe('/api/certificates/c1/renew')
    expect((opts as RequestInit).method).toBe('POST')
  })

  it('deleteCertificate calls DELETE', async () => {
    vi.mocked(fetch).mockImplementation(async () => jsonResponse({ ok: true, data: { id: 'c1' } }))
    const { deleteCertificate } = await import('../src/api.js')
    await deleteCertificate('c1')
    expect((vi.mocked(fetch).mock.calls[0][1] as RequestInit).method).toBe('DELETE')
  })

  it('fetchAuthStatus unwraps flags', async () => {
    vi.mocked(fetch).mockImplementation(async () => jsonResponse({ ok: true, data: { enabled: false, authenticated: true } }))
    const { fetchAuthStatus } = await import('../src/api.js')
    const data = await fetchAuthStatus()
    expect(data.authenticated).toBe(true)
  })
})
