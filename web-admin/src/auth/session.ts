// Session tokens for the admin. Access tokens live 15 minutes; refresh tokens rotate
// on every use (server-side reuse detection), so a refresh must never run twice at once.
// Stored in sessionStorage: closing the tab signs out, and nothing outlives the browser session.
import type { components } from '../api/generated/schema'

export type AuthTokens = components['schemas']['AuthTokens']
export type User = components['schemas']['User']

const KEY = 'cityrace.session'
type Listener = (tokens: AuthTokens | null) => void

let current: AuthTokens | null = load()
const listeners = new Set<Listener>()

function load(): AuthTokens | null {
  try {
    const raw = sessionStorage.getItem(KEY)
    return raw ? (JSON.parse(raw) as AuthTokens) : null
  } catch {
    return null
  }
}

export function getSession(): AuthTokens | null {
  return current
}

export function setSession(tokens: AuthTokens | null): void {
  current = tokens
  try {
    if (tokens) sessionStorage.setItem(KEY, JSON.stringify(tokens))
    else sessionStorage.removeItem(KEY)
  } catch {
    // Storage blocked (private mode): the session still works in memory.
  }
  listeners.forEach((l) => l(tokens))
}

export function onSessionChange(l: Listener): () => void {
  listeners.add(l)
  return () => listeners.delete(l)
}

let refreshing: Promise<boolean> | null = null

/** Exchanges the refresh token once, shared by every request that hit 401 meanwhile. */
function refresh(): Promise<boolean> {
  refreshing ??= (async () => {
    const token = current?.refresh_token
    if (!token) return false
    const res = await globalThis.fetch(
      new URL('/v1/auth/refresh', import.meta.env.VITE_API_BASE_URL ?? window.location.origin),
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ refresh_token: token }),
      },
    )
    if (!res.ok) {
      setSession(null)
      return false
    }
    setSession((await res.json()) as AuthTokens)
    return true
  })().finally(() => {
    refreshing = null
  })
  return refreshing
}

/** fetch for the API client: adds the bearer token, refreshes once on 401 and retries. */
export async function authFetch(request: Request): Promise<Response> {
  const retry = request.clone()
  const send = (r: Request) => {
    if (current) r.headers.set('Authorization', `Bearer ${current.access_token}`)
    return globalThis.fetch(r)
  }
  const res = await send(request)
  const isAuthCall = new URL(request.url).pathname.startsWith('/v1/auth/')
  if (res.status !== 401 || isAuthCall || !current) return res
  return (await refresh()) ? send(retry) : res
}
