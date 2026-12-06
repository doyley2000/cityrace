import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { setSession } from '../../../auth/session'
import { json, mockApi, problem, renderAt, tokens } from '../../../test/render'
import type { MapCanvasProps } from './MapCanvas'

// jsdom has no WebGL, so the MapLibre view is replaced by a stub that exposes its callbacks.
const canvas: { props?: MapCanvasProps } = {}
vi.mock('./MapCanvas', () => ({
  MapCanvas: (props: MapCanvasProps) => {
    canvas.props = props
    return <div data-testid="map-canvas" />
  },
}))

const A = { lat: 40.7527, lng: -73.9772 }
const B = { lat: 40.7536, lng: -73.9832 }
const C = { lat: 40.7587, lng: -73.9787 }

const map = (draft: object) => ({
  map_id: 'harlem-loop',
  title: 'Harlem Loop',
  city: 'New York City',
  status: 'draft',
  current_version: null,
  draft_has_unpublished_changes: true,
  updated_at: '2026-12-06T10:00:00Z',
  draft,
})

const withEtag = (body: unknown, etag: string) => {
  const r = json(body)
  r.headers.set('ETag', etag)
  return r
}

const clickMap = (at: { lat: number; lng: number }) => act(() => canvas.props?.onMapClick(at))

afterEach(() => {
  vi.unstubAllGlobals()
  setSession(null)
  canvas.props = undefined
})

describe('map editor canvas', () => {
  it('drops pins, reorders them, and saves the draft with If-Match', async () => {
    setSession(tokens())
    const calls = mockApi({
      'GET /v1/admin/maps/harlem-loop': () => withEtag(map({}), '"v1"'),
      'PUT /v1/admin/maps/harlem-loop/draft': () =>
        withEtag(
          { saved_at: '2026-12-06T10:01:00Z', validation: { valid: false, issues: [] } },
          '"v2"',
        ),
    })
    renderAt('/maps/harlem-loop')
    expect(await screen.findByRole('heading', { name: 'Harlem Loop' })).toBeInTheDocument()
    expect(screen.getByText('All changes saved')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Add stop' }))
    clickMap(A)
    fireEvent.click(screen.getByRole('button', { name: 'Add stop' }))
    clickMap(B)
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Stops (2)' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Move Stop 2 up' }))
    const list = within(screen.getByRole('list', { name: 'Stop order' }))
    expect(list.getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      expect.stringContaining('Stop 2'),
      expect.stringContaining('Stop 1'),
    ])

    fireEvent.click(screen.getByRole('button', { name: 'Save draft' }))
    expect(await screen.findByText('All changes saved')).toBeInTheDocument()
    const put = calls.find((c) => c.method === 'PUT') as Request
    expect(put.headers.get('If-Match')).toBe('"v1"')
    expect(await put.json()).toEqual({
      stops: [
        { id: 'stop-2', title: 'Stop 2', location: B },
        { id: 'stop-1', title: 'Stop 1', location: A },
      ],
    })

    // The next save sends the ETag the last save returned.
    act(() => canvas.props?.onStopDrag('stop-1', C))
    fireEvent.click(screen.getByRole('button', { name: 'Save draft' }))
    await waitFor(() => expect(calls.filter((c) => c.method === 'PUT')).toHaveLength(2))
    expect(calls.filter((c) => c.method === 'PUT')[1]?.headers.get('If-Match')).toBe('"v2"')
  })

  it('draws a polygon zone and edits a circle radius', async () => {
    setSession(tokens())
    mockApi({
      'GET /v1/admin/maps/harlem-loop': () =>
        withEtag(
          map({
            route: { mode: 'linear' },
            stops: [
              { id: 'a', title: 'Apollo', location: A },
              { id: 'b', title: 'Marcus Garvey Park', location: B },
            ],
          }),
          '"v1"',
        ),
    })
    renderAt('/maps/harlem-loop')
    fireEvent.click(await screen.findByRole('button', { name: 'Apollo' }))
    const panel = within(screen.getByRole('region', { name: 'Selected stop' }))
    fireEvent.click(panel.getByRole('checkbox', { name: /Use map default \(60 m\)/ }))
    fireEvent.change(panel.getByRole('spinbutton', { name: 'Radius (m)' }), {
      target: { value: '85' },
    })
    expect(canvas.props?.doc.stops?.[0]?.geofence).toEqual({ shape: 'circle', radius_m: 85 })

    act(() => canvas.props?.onStopClick('b'))
    fireEvent.click(screen.getByRole('button', { name: 'Draw zone' }))
    expect(screen.getByRole('button', { name: 'Finish zone' })).toBeDisabled()
    clickMap(A)
    clickMap(B)
    clickMap(C)
    expect(screen.getByText(/3 corners so far/)).toBeInTheDocument()
    act(() => canvas.props?.onMapDoubleClick())
    expect(canvas.props?.doc.stops?.[1]?.geofence).toEqual({
      shape: 'polygon',
      polygon: [A, B, C, A],
    })
    expect(screen.getByText(/3 corners\. Drag the corner handles/)).toBeInTheDocument()
  })

  it('switches to nonlinear and pins a first stop', async () => {
    setSession(tokens())
    mockApi({
      'GET /v1/admin/maps/harlem-loop': () =>
        withEtag(
          map({
            route: { mode: 'linear', reveal: 'next_only' },
            stops: [
              { id: 'a', title: 'Apollo', location: A },
              { id: 'b', title: 'Marcus Garvey Park', location: B },
            ],
          }),
          '"v1"',
        ),
    })
    renderAt('/maps/harlem-loop')
    fireEvent.click(await screen.findByRole('radio', { name: /Nonlinear/ }))
    expect(screen.queryByRole('button', { name: /Move .* up/ })).not.toBeInTheDocument()
    fireEvent.change(screen.getByRole('combobox', { name: 'Must start at' }), {
      target: { value: 'b' },
    })
    expect(canvas.props?.doc.route).toEqual({
      mode: 'nonlinear',
      reveal: 'all',
      first_stop_id: 'b',
    })
  })

  it('tells the editor when someone else saved first', async () => {
    setSession(tokens())
    mockApi({
      'GET /v1/admin/maps/harlem-loop': () => withEtag(map({}), '"v1"'),
      'PUT /v1/admin/maps/harlem-loop/draft': () => problem(412, 'precondition_failed'),
    })
    renderAt('/maps/harlem-loop')
    fireEvent.click(await screen.findByRole('button', { name: 'Add stop' }))
    clickMap(A)
    fireEvent.click(screen.getByRole('button', { name: 'Save draft' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Someone else saved this map')
    expect(screen.getByRole('button', { name: 'Save draft' })).toBeDisabled()
  })
})
