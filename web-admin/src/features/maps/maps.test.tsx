import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { setSession } from '../../auth/session'
import { json, mockApi, problem, renderAt, tokens } from '../../test/render'

const seed = {
  map_id: 'nyc-midtown-to-the-park',
  title: 'Midtown to the Park',
  city: 'New York City',
  status: 'published',
  current_version: 1,
  draft_has_unpublished_changes: false,
  updated_at: '2026-12-04T15:00:00Z',
}

afterEach(() => {
  vi.unstubAllGlobals()
  setSession(null)
})

describe('maps', () => {
  it('sends signed-out users to sign in, and dev login lands on the map list', async () => {
    const calls = mockApi({
      'POST /v1/auth/dev': () => json(tokens()),
      'GET /v1/admin/maps': () => json({ items: [seed] }),
    })
    renderAt('/maps')
    fireEvent.click(await screen.findByRole('button', { name: 'Sign in as editor' }))
    expect(await screen.findByRole('link', { name: 'Midtown to the Park' })).toBeInTheDocument()
    const dev = calls.find((c) => c.url.endsWith('/v1/auth/dev'))
    expect(await dev?.json()).toEqual({ email: 'editor@example.com', roles: ['editor'] })
  })

  it('tells a signed-in player they lack the editor role', async () => {
    setSession(tokens(['player']))
    renderAt('/maps')
    expect(screen.getByRole('heading', { name: 'No access' })).toBeInTheDocument()
  })

  it('creates a map and opens it', async () => {
    setSession(tokens())
    const calls = mockApi({
      'GET /v1/admin/maps': () => json({ items: [] }),
      'POST /v1/admin/maps': () =>
        json(
          { ...seed, map_id: 'harlem-loop', title: 'harlem-loop', status: 'draft', draft: {} },
          201,
        ),
      'GET /v1/admin/maps/harlem-loop': () =>
        json({
          ...seed,
          map_id: 'harlem-loop',
          title: 'harlem-loop',
          status: 'draft',
          current_version: null,
          draft: {},
          validation: {
            valid: false,
            issues: [{ path: '/stops', message: 'minItems: got 0, want 1', severity: 'error' }],
          },
        }),
    })
    const router = renderAt('/maps')
    expect(await screen.findByText('No maps yet.')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('New map id'), { target: { value: 'harlem-loop' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create map' }))
    expect(await screen.findByText('minItems: got 0, want 1')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/maps/harlem-loop')
    const create = calls.find((c) => c.method === 'POST')
    expect(await create?.json()).toEqual({ map_id: 'harlem-loop' })
  })

  it('shows a conflict when the id is taken', async () => {
    setSession(tokens())
    mockApi({
      'GET /v1/admin/maps': () => json({ items: [seed] }),
      'POST /v1/admin/maps': () => problem(409, 'map_exists', 'a map with this id already exists'),
    })
    renderAt('/maps')
    fireEvent.change(await screen.findByLabelText('New map id'), { target: { value: seed.map_id } })
    fireEvent.click(screen.getByRole('button', { name: 'Create map' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('already exists')
  })

  it('archives only after confirming', async () => {
    setSession(tokens())
    let archived = false
    mockApi({
      'GET /v1/admin/maps': () =>
        json({ items: [{ ...seed, status: archived ? 'archived' : 'published' }] }),
      'DELETE /v1/admin/maps/nyc-midtown-to-the-park': () => {
        archived = true
        return json(null, 204)
      },
    })
    renderAt('/maps')
    const link = await screen.findByRole('link', { name: 'Midtown to the Park' })
    const row = link.closest('tr') as HTMLElement
    fireEvent.click(within(row).getByRole('button', { name: 'Archive' }))
    expect(archived).toBe(false)
    fireEvent.click(within(row).getByRole('button', { name: 'Confirm archive' }))
    await waitFor(() => expect(within(row).getByText('archived')).toBeInTheDocument())
    expect(within(row).queryByRole('button', { name: 'Archive' })).toBeNull()
  })
})
