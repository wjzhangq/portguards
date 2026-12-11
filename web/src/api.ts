// Thin fetch wrapper for /api/web. Mutating requests carry the session's
// CSRF token; error bodies have the shape {"error":{"code","message"}}.

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message)
  }
}

let csrfToken = ''
let onUnauthenticated: (() => void) | null = null

export function setCsrfToken(t: string) {
  csrfToken = t
}

export function setUnauthenticatedHandler(fn: () => void) {
  onUnauthenticated = fn
}

export type Query = Record<string, string | number | boolean | undefined | null>

export function withQuery(path: string, q?: Query): string {
  if (!q) return path
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(q)) {
    if (v !== undefined && v !== null && v !== '') p.set(k, String(v))
  }
  const s = p.toString()
  return s ? `${path}?${s}` : path
}

async function request<T>(method: string, path: string, body?: unknown, quiet401 = false): Promise<T> {
  const payload = body === undefined ? undefined : JSON.stringify(body)
  return send<T>(method, path, payload, body !== undefined, quiet401)
}

/** POST multipart. The browser sets the multipart boundary. */
export function postForm<T>(path: string, form: FormData): Promise<T> {
  return send<T>('POST', path, form, false, false)
}

async function send<T>(method: string, path: string, body: BodyInit | undefined, json: boolean, quiet401: boolean): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (json) headers['Content-Type'] = 'application/json'
  if (method !== 'GET' && method !== 'HEAD' && csrfToken) headers['X-CSRF-Token'] = csrfToken
  let res: Response
  try {
    res = await fetch('/api/web' + path, { method, headers, credentials: 'same-origin', body })
  } catch {
    throw new ApiError(0, 'network', '网络错误，请检查连接')
  }
  const text = await res.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }
  if (!res.ok) {
    const err = (data as { error?: { code?: string; message?: string } } | null)?.error
    const e = new ApiError(res.status, err?.code ?? 'http_' + res.status, err?.message ?? `请求失败（${res.status}）`)
    if (res.status === 401 && !quiet401) onUnauthenticated?.()
    throw e
  }
  return data as T
}

export const api = {
  get: <T>(path: string, q?: Query) => request<T>('GET', withQuery(path, q)),
  post: <T>(path: string, body?: unknown) => request<T>('POST', path, body ?? {}),
  put: <T>(path: string, body?: unknown) => request<T>('PUT', path, body ?? {}),
  patch: <T>(path: string, body?: unknown) => request<T>('PATCH', path, body ?? {}),
  del: <T>(path: string) => request<T>('DELETE', path),
  /** GET that does not trigger the global 401 redirect. */
  probe: <T>(path: string) => request<T>('GET', path, undefined, true),
}

export function errMsg(e: unknown): string {
  if (e instanceof ApiError) return e.message
  if (e instanceof Error) return e.message
  return String(e)
}
