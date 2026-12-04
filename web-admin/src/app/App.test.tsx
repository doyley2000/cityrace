import { screen } from '@testing-library/react'
import { json, mockApi, problem, renderAt } from '../test/render'

afterEach(() => vi.unstubAllGlobals())

describe('App', () => {
  it('shows API status from /healthz', async () => {
    mockApi({
      'GET /healthz': () => json({ status: 'ok', version: 'test', checks: { database: 'ok' } }),
    })
    renderAt('/')
    expect(await screen.findByText(/API is up \(version test\), database ok/)).toBeInTheDocument()
  })

  it('explains when the API is down', async () => {
    mockApi({ 'GET /healthz': () => problem(503, 'dependency_down', 'database unreachable') })
    renderAt('/')
    expect(await screen.findByRole('alert', {}, { timeout: 3000 })).toHaveTextContent(
      'database unreachable',
    )
  })

  it('renders not found for unknown paths', () => {
    renderAt('/nowhere')
    expect(screen.getByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
  })
})
