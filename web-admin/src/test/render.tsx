import { render } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { AuthProvider } from '../auth/AuthProvider'
import { makeQueryClient } from '../app/queryClient'
import { routes } from '../app/routes'
import type { AuthTokens, User } from '../auth/session'

/** Renders the whole app at a path, with fresh query cache and auth state. */
export function renderAt(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  const client = makeQueryClient()
  client.setDefaultOptions({ queries: { retry: false } })
  render(
    <QueryClientProvider client={client}>
      <AuthProvider>
        <RouterProvider router={router} />
      </AuthProvider>
    </QueryClientProvider>,
  )
  return router
}

export const json = (body: unknown, status = 200) =>
  new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status < 400 ? 'application/json' : 'application/problem+json' },
  })

export const problem = (status: number, code: string, detail = '') =>
  json({ type: 'about:blank', title: 'Error', status, code, detail }, status)

type Handler = (req: Request) => Response | Promise<Response>

/** Stubs fetch with "METHOD /path" handlers; records every request. */
export function mockApi(handlers: Record<string, Handler>) {
  const calls: Request[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | URL | string, init?: RequestInit) => {
      const req = input instanceof Request ? input : new Request(input, init)
      calls.push(req)
      const h = handlers[`${req.method} ${new URL(req.url).pathname}`]
      return h ? h(req) : problem(404, 'not_found', `no mock for ${req.method} ${req.url}`)
    }),
  )
  return calls
}

export function tokens(
  roles: User['roles'] = ['player', 'editor'],
  access = 'access-1',
): AuthTokens {
  return {
    access_token: access,
    access_token_expires_at: '2030-01-01T00:00:00Z',
    refresh_token: `refresh-for-${access}`,
    user: {
      id: '0190a000-0000-7000-8000-000000000001',
      display_name: 'editor',
      roles,
      created_at: '2026-12-01T00:00:00Z',
    },
  }
}
