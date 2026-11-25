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

  it('returns data from a successful envelope', async () => {
    vi.mocked(fetch).mockImplementation(async () => jsonResponse({ ok: true, data: [route('a')] }))
    const res = await api<Route[]>('/api/routes')
    expect(res.ok).toBe(true)
    expect(res.data?.[0]?.domain).toBe('a.test')
    expect(fetch).toHaveBeenCalledWith('/api/routes', undefined)
  })

  it('throws the server error message on an error envelope', async () => {
    vi.mocked(fetch).mockResolvedValue(
      jsonResponse({ ok: false, error: { code: 'DUPLICATE_DOMAIN', message: 'duplicate domain' } }, 400),
    )
    await expect(api('/api/routes')).rejects.toThrow('duplicate domain')
  })

  it('throws an HTTP status fallback when the error message is missing', async () => {
    vi.mocked(fetch).mockResolvedValue(jsonResponse({ ok: false }, 503))
    await expect(api('/api/routes')).rejects.toThrow('HTTP 503')
  })

  it('posts a JSON body with the right method and headers', async () => {
    vi.mocked(fetch).mockResolvedValue(jsonResponse({ ok: true, data: route('a') }))
    const body = { name: 'new', domain: 'a.test' }
    await post('/api/routes', body)
    expect(fetch).toHaveBeenCalledWith('/api/routes', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
  })

  it('wraps all route operations with the correct methods and URLs', async () => {
    vi.mocked(fetch).mockImplementation(async () => jsonResponse({ ok: true, data: [route('a')] }))
    await fetchRoutes()
    expect(fetch).toHaveBeenLastCalledWith('/api/routes', undefined)

    await createRoute({ domain: 'a.test' })
    expect(fetch).toHaveBeenLastCalledWith('/api/routes', expect.objectContaining({ method: 'POST' }))

    await updateRoute('abc', { domain: 'b.test' })
    expect(fetch).toHaveBeenLastCalledWith('/api/routes/abc', expect.objectContaining({ method: 'PUT' }))

    await deleteRoute('abc')
    expect(fetch).toHaveBeenLastCalledWith('/api/routes/abc', expect.objectContaining({ method: 'DELETE' }))

    await setRouteEnabled('abc', true)
    expect(fetch).toHaveBeenLastCalledWith('/api/routes/abc/enable', expect.objectContaining({ method: 'POST' }))
    await setRouteEnabled('abc', false)
    expect(fetch).toHaveBeenLastCalledWith('/api/routes/abc/disable', expect.objectContaining({ method: 'POST' }))
  })
})
