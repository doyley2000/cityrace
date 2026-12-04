// Typed API client generated from contracts/api.yaml (openapi-typescript + openapi-fetch).
// Paths, params and bodies are checked at compile time; regenerate with `npm run gen:api`.
import createClient, { type Middleware } from 'openapi-fetch'
import type { paths } from './generated/schema'

/** Same origin by default: in development Vite proxies /v1 and /healthz to the API (vite.config.ts). */
export const API_BASE_URL: string = import.meta.env.VITE_API_BASE_URL ?? window.location.origin

let accessToken: string | null = null

/** Set by the auth module (W2) after sign-in; null signs out. */
export function setAccessToken(token: string | null): void {
  accessToken = token
}

const auth: Middleware = {
  onRequest({ request }) {
    if (accessToken) request.headers.set('Authorization', `Bearer ${accessToken}`)
    return request
  },
}

// fetch is looked up per call (not captured at import) so tests can stub it.
export const api = createClient<paths>({
  baseUrl: API_BASE_URL,
  fetch: (request) => globalThis.fetch(request),
})
api.use(auth)
