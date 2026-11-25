export interface ApiEnvelope<T = unknown> {
  ok: boolean
  data?: T
  error?: { code?: string; message?: string }
}

/** Error thrown for a failed API envelope, preserving the server error code. */
export class ApiError extends Error {
  code?: string

  constructor(message: string, code?: string) {
    super(message)
    this.name = 'ApiError'
    this.code = code
  }
}

/** Route shape matching config.Route in the Go API. */
export interface Route {
  id: string
  name: string
  domain: string
  target: string
  scheme: string
  enabled: boolean
  preserveHost: boolean
  createdAt: number
  updatedAt: number
}

/** Payload accepted by POST/PUT /api/routes. */
export type RouteInput = Partial<Route>

/** Performs an API call, validates the envelope and returns its data. */
export async function api<T = unknown>(path: string, opts?: RequestInit): Promise<T> {
  const res = await fetch(path, opts)
  const body = (await res.json()) as ApiEnvelope<T>
  if (!body.ok) throw new ApiError(body.error?.message || `HTTP ${res.status}`, body.error?.code)
  return body.data as T
}

/** Sends a JSON POST and returns the unwrapped response data. */
export function post<T = unknown>(path: string, body: unknown): Promise<T> {
  return api<T>(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

function jsonRequest<T>(method: string, path: string, body?: unknown): Promise<T> {
  return api<T>(path, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
}

export function fetchRoutes(): Promise<Route[]> {
  return api<Route[]>('/api/routes')
}

export function createRoute(input: RouteInput): Promise<Route> {
  return post<Route>('/api/routes', input)
}

export function updateRoute(id: string, input: RouteInput): Promise<Route> {
  return jsonRequest<Route>('PUT', `/api/routes/${encodeURIComponent(id)}`, input)
}

export function deleteRoute(id: string): Promise<Route> {
  return jsonRequest<Route>('DELETE', `/api/routes/${encodeURIComponent(id)}`)
}

export function setRouteEnabled(id: string, enabled: boolean): Promise<Route> {
  const suffix = enabled ? 'enable' : 'disable'
  return jsonRequest<Route>('POST', `/api/routes/${encodeURIComponent(id)}/${suffix}`)
}
