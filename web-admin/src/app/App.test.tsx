import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { makeQueryClient } from './queryClient'
import { routes } from './routes'

function renderAt(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  return render(
    <QueryClientProvider client={makeQueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': status < 400 ? 'application/json' : 'application/problem+json' },
  })

afterEach(() => vi.unstubAllGlobals())

describe('App', () => {
  it('shows API status from /healthz', async () => {
    const fetch = vi.fn(async () =>
      json({ status: 'ok', version: 'test', checks: { database: 'ok' } }),
    )
    vi.stubGlobal('fetch', fetch)
    renderAt('/')
    expect(await screen.findByText(/API is up \(version test\), database ok/)).toBeInTheDocument()
    expect((fetch.mock.calls[0] as unknown as [Request])[0].url).toMatch(/\/healthz$/)
  })

  it('explains when the API is down', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        json(
          {
            type: 'about:blank',
            title: 'Service Unavailable',
            status: 503,
            code: 'dependency_down',
            detail: 'database unreachable',
          },
          503,
        ),
      ),
    )
    renderAt('/')
    expect(await screen.findByRole('alert', {}, { timeout: 3000 })).toHaveTextContent(
      'database unreachable',
    )
  })

  it('routes to the map editor placeholder and to not-found', () => {
    renderAt('/maps/nyc-midtown-to-the-park')
    expect(screen.getByRole('heading', { name: 'nyc-midtown-to-the-park' })).toBeInTheDocument()
  })

  it('renders not found for unknown paths', () => {
    renderAt('/nowhere')
    expect(screen.getByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
  })
})
