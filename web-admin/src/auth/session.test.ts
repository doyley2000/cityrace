import { authFetch, getSession, setSession } from './session'
import { json, mockApi, problem, tokens } from '../test/render'

afterEach(() => {
  vi.unstubAllGlobals()
  setSession(null)
})

const req = () => new Request('http://localhost/v1/admin/maps')

describe('authFetch', () => {
  it('sends the bearer token', async () => {
    setSession(tokens())
    const calls = mockApi({ 'GET /v1/admin/maps': () => json({ items: [] }) })
    await authFetch(req())
    expect(calls[0]?.headers.get('Authorization')).toBe('Bearer access-1')
  })

  it('refreshes once on 401 for concurrent requests, then retries with the new token', async () => {
    setSession(tokens())
    let refreshes = 0
    const calls = mockApi({
      'GET /v1/admin/maps': (r) =>
        r.headers.get('Authorization') === 'Bearer access-2'
          ? json({ items: [] })
          : problem(401, 'unauthorized'),
      'POST /v1/auth/refresh': async (r) => {
        refreshes++
        expect(await r.json()).toEqual({ refresh_token: 'refresh-for-access-1' })
        return json(tokens(undefined, 'access-2'))
      },
    })
    const [a, b] = await Promise.all([authFetch(req()), authFetch(req())])
    expect([a.status, b.status]).toEqual([200, 200])
    expect(refreshes).toBe(1)
    expect(getSession()?.access_token).toBe('access-2')
    expect(calls.filter((c) => c.url.endsWith('/v1/admin/maps'))).toHaveLength(4)
  })

  it('signs out when the refresh token is rejected', async () => {
    setSession(tokens())
    mockApi({
      'GET /v1/admin/maps': () => problem(401, 'unauthorized'),
      'POST /v1/auth/refresh': () => problem(401, 'invalid_refresh_token'),
    })
    expect((await authFetch(req())).status).toBe(401)
    expect(getSession()).toBeNull()
  })
})
