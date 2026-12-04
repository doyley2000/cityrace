// Typed API client generated from contracts/api.yaml (openapi-typescript + openapi-fetch).
// Paths, params and bodies are checked at compile time; regenerate with `npm run gen:api`.
import createClient from 'openapi-fetch'
import type { components, paths } from './generated/schema'
import { authFetch } from '../auth/session'

export type Problem = components['schemas']['Problem']

/** Same origin by default: in development Vite proxies /v1 and /healthz to the API (vite.config.ts). */
export const API_BASE_URL: string = import.meta.env.VITE_API_BASE_URL ?? window.location.origin

/** authFetch adds the bearer token and refreshes it once on 401 (src/auth/session.ts). */
export const api = createClient<paths>({ baseUrl: API_BASE_URL, fetch: authFetch })

/** Message for a failed call: the problem's detail, else its title. */
export function problemMessage(error: unknown): string {
  const p = error as Partial<Problem> | undefined
  return p?.detail ?? p?.title ?? 'Request failed'
}
