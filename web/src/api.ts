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

export interface BasicAuth {
  enabled: boolean
  username: string
  realm: string
  ha1: string
  password?: string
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
  hostHeader?: string
  certificateID?: string
  basicAuth?: BasicAuth
  createdAt: number
  updatedAt: number
}

/** Payload accepted by POST/PUT /api/routes. */
export type RouteInput = Partial<Route>

/** Performs an API call, validates the envelope and returns its data. */
export async function api<T = unknown>(path: string, opts?: RequestInit): Promise<T> {
  const res = await fetch(path, opts)
  const body = (await res.json()) as ApiEnvelope<T>
  if (res.status === 401) {
    throw new ApiError('管理口已启用登录，请输入用户名和密码', 'UNAUTHORIZED')
  }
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

/** Certificate record managed by the ACME/store subsystem. */
export interface Certificate {
  id: string
  name: string
  domains: string[]
  provider: string
  certPath: string
  keyPath: string
  status: string
  notBefore: number
  notAfter: number
  renewAt: number
  lastError: string
  createdAt: number
  updatedAt: number
}

/** Global settings; passwords are write-only and never returned. */
export interface Settings {
  listen: string
  tlsListen: string
  admin: { enabled: boolean; listen: string; tlsEnabled: boolean; certificateID: string }
  auth: { enabled: boolean; username: string; realm: string; ha1: string }
  acme: { enabled: boolean; email: string; directoryURL: string; challenge: string; cacheDir: string }
  gzip: { enabled: boolean; minBytes: number }
}

export interface AuthStatus {
  enabled: boolean
  authenticated: boolean
}

export function fetchSettings(): Promise<Settings> {
  return api<Settings>('/api/settings')
}

export function updateSettings(input: Partial<Settings> & { password?: string }): Promise<Settings> {
  return jsonRequest<Settings>('PUT', '/api/settings', input)
}

export function fetchCertificates(): Promise<Certificate[]> {
  return api<Certificate[]>('/api/certificates')
}

export function createCertificate(input: {
  name: string
  domains: string[]
  provider: string
  email?: string
  certPath?: string
  keyPath?: string
}): Promise<Certificate> {
  return post<Certificate>('/api/certificates', input)
}

export function renewCertificate(id: string): Promise<Certificate> {
  return jsonRequest<Certificate>('POST', `/api/certificates/${encodeURIComponent(id)}/renew`)
}

export function deleteCertificate(id: string): Promise<Certificate> {
  return jsonRequest<Certificate>('DELETE', `/api/certificates/${encodeURIComponent(id)}`)
}

export function fetchAuthStatus(): Promise<AuthStatus> {
  return api<AuthStatus>('/api/auth/status')
}


/** Stream passthrough rule managed by the admin API. */
export interface StreamRule {
  id: string
  name: string
  domain: string
  protocol: 'trojan' | 'hy2' | 'vless-reality'
  target: string
  enabled: boolean
  createdAt: number
  updatedAt: number
}

export type StreamInput = Partial<StreamRule>

export function fetchStreams(): Promise<StreamRule[]> {
  return api<StreamRule[]>('/api/streams')
}

export function createStream(input: StreamInput): Promise<StreamRule> {
  return post<StreamRule>('/api/streams', input)
}

export function updateStream(id: string, input: StreamInput): Promise<StreamRule> {
  return jsonRequest<StreamRule>('PUT', `/api/streams/${encodeURIComponent(id)}`, input)
}

export function deleteStream(id: string): Promise<StreamRule> {
  return jsonRequest<StreamRule>('DELETE', `/api/streams/${encodeURIComponent(id)}`)
}

export function setStreamEnabled(id: string, enabled: boolean): Promise<StreamRule> {
  const suffix = enabled ? 'enable' : 'disable'
  return jsonRequest<StreamRule>('POST', `/api/streams/${encodeURIComponent(id)}/${suffix}`)
}
