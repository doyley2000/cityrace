import {
  type EditorAction,
  type EditorState,
  editorReducer,
  initialState,
  nextStopId,
} from './reducer'
import type { Draft, Geofence } from './types'
import { validateMap } from '../../../lib/schema'
import seed from '../../../../../docs/seed-maps/nyc-midtown-to-the-park.json'

const A = { lat: 40.7527, lng: -73.9772 }
const B = { lat: 40.7536, lng: -73.9832 }
const C = { lat: 40.7587, lng: -73.9787 }

const run = (doc: Draft, ...actions: EditorAction[]): EditorState =>
  actions.reduce(editorReducer, initialState(doc))

const threeStops = (): Draft => ({
  route: { mode: 'linear' },
  stops: [
    { id: 'a', title: 'A', location: A },
    { id: 'b', title: 'B', location: B },
    { id: 'c', title: 'C', location: C },
  ],
})

/** threeStops() with geofences set on the first stops. */
const fenced = (...g: Geofence[]): Draft => {
  const d = threeStops()
  d.stops = d.stops?.map((s, i) => (g[i] ? { ...s, geofence: g[i] } : s))
  return d
}

const ids = (s: EditorState) => (s.doc.stops ?? []).map((x) => x.id)

describe('editorReducer', () => {
  it('adds a stop where the map was clicked, selects it and marks the draft dirty', () => {
    const s = run({}, { type: 'set-tool', tool: 'add-stop' }, { type: 'add-stop', at: A })
    expect(s.doc.stops).toEqual([{ id: 'stop-1', title: 'Stop 1', location: A }])
    expect(s.selectedId).toBe('stop-1')
    expect(s.tool).toBe('select')
    expect(s.dirty).toBe(true)
  })

  it('rounds coordinates to 6 decimals (about 10 cm)', () => {
    const s = run({}, { type: 'add-stop', at: { lat: 40.123456789, lng: -73.987654321 } })
    expect(s.doc.stops?.[0]?.location).toEqual({ lat: 40.123457, lng: -73.987654 })
  })

  it('picks a free id when stop-N is taken', () => {
    expect(nextStopId([{ id: 'stop-2' }, { id: 'x' }])).toBe('stop-3')
    expect(nextStopId([{ id: 'stop-1' }])).toBe('stop-2')
  })

  it('keeps fields the canvas does not know about', () => {
    const doc = { ...threeStops(), rules: { verification: { geofence_radius_m: 50 } }, extra: 1 }
    const s = run(doc, { type: 'move-stop', id: 'a', at: B })
    expect(s.doc.extra).toBe(1)
    expect(s.doc.rules).toEqual(doc.rules)
  })

  it('drags a pin to a new location', () => {
    const s = run(threeStops(), { type: 'move-stop', id: 'b', at: C })
    expect(s.doc.stops?.[1]?.location).toEqual(C)
  })

  it('reorders stops and clamps the target index', () => {
    expect(ids(run(threeStops(), { type: 'reorder', id: 'c', to: 0 }))).toEqual(['c', 'a', 'b'])
    expect(ids(run(threeStops(), { type: 'reorder', id: 'a', to: 99 }))).toEqual(['b', 'c', 'a'])
    expect(run(threeStops(), { type: 'reorder', id: 'a', to: 0 }).dirty).toBe(false)
  })

  it('removes a stop and every reference to it', () => {
    const doc: Draft = {
      route: { mode: 'nonlinear', first_stop_id: 'a', last_stop_id: 'c' },
      stops: [
        { id: 'a', location: A },
        { id: 'b', location: B, reveal_after_stop_ids: ['a'] },
        { id: 'c', location: C },
      ],
    }
    const s = run(doc, { type: 'select', id: 'a' }, { type: 'remove-stop', id: 'a' })
    expect(ids(s)).toEqual(['b', 'c'])
    expect(s.doc.stops?.[0]?.reveal_after_stop_ids).toEqual([])
    expect(s.doc.route).toEqual({ mode: 'nonlinear', last_stop_id: 'c' })
    expect(s.selectedId).toBeNull()
  })

  describe('route mode', () => {
    it('switching to linear drops nonlinear-only fields and progressive reveal', () => {
      const doc: Draft = {
        route: {
          mode: 'nonlinear',
          reveal: 'progressive',
          required_stop_count: 2,
          first_stop_id: 'a',
        },
      }
      expect(run(doc, { type: 'set-mode', mode: 'linear' }).doc.route).toEqual({
        mode: 'linear',
        reveal: 'all',
      })
    })

    it('switching to nonlinear turns next_only into all', () => {
      const doc: Draft = { route: { mode: 'linear', reveal: 'next_only' } }
      expect(run(doc, { type: 'set-mode', mode: 'nonlinear' }).doc.route).toEqual({
        mode: 'nonlinear',
        reveal: 'all',
      })
    })

    it('creates the route on an empty draft', () => {
      expect(run({}, { type: 'set-mode', mode: 'nonlinear' }).doc.route).toEqual({
        mode: 'nonlinear',
      })
    })

    it('rejects a reveal the mode does not allow', () => {
      const s = run(threeStops(), { type: 'set-reveal', reveal: 'progressive' })
      expect(s.doc.route).toEqual({ mode: 'linear' })
      expect(s.dirty).toBe(false)
    })

    it('pins first and last stops only on nonlinear routes', () => {
      expect(run(threeStops(), { type: 'pin-stop', end: 'first', id: 'a' }).doc.route).toEqual({
        mode: 'linear',
      })
      const s = run(
        threeStops(),
        { type: 'set-mode', mode: 'nonlinear' },
        { type: 'pin-stop', end: 'first', id: 'a' },
        { type: 'pin-stop', end: 'last', id: 'c' },
        { type: 'pin-stop', end: 'first', id: null },
      )
      expect(s.doc.route).toEqual({ mode: 'nonlinear', last_stop_id: 'c' })
    })
  })

  describe('geofences', () => {
    it('sets, clamps and clears a circle radius override', () => {
      const big = run(threeStops(), { type: 'set-radius', id: 'a', radius: 1000 })
      expect(big.doc.stops?.[0]?.geofence).toEqual({ shape: 'circle', radius_m: 300 })
      const small = run(threeStops(), { type: 'set-radius', id: 'a', radius: 3 })
      expect(small.doc.stops?.[0]?.geofence?.radius_m).toBe(20)
      const cleared = editorReducer(big, { type: 'set-radius', id: 'a', radius: null })
      expect(cleared.doc.stops?.[0]?.geofence).toEqual({ shape: 'circle' })
    })

    it('draws a polygon zone as a closed ring, ignoring repeated clicks', () => {
      const s = run(
        threeStops(),
        { type: 'select', id: 'a' },
        { type: 'set-tool', tool: 'draw-zone' },
        { type: 'add-vertex', at: A },
        { type: 'add-vertex', at: B },
        { type: 'add-vertex', at: B },
        { type: 'add-vertex', at: C },
        { type: 'finish-zone' },
      )
      expect(s.doc.stops?.[0]?.geofence).toEqual({ shape: 'polygon', polygon: [A, B, C, A] })
      expect(s.tool).toBe('select')
      expect(s.drawing).toEqual([])
    })

    it('needs a selected stop and three corners', () => {
      expect(run(threeStops(), { type: 'set-tool', tool: 'draw-zone' }).tool).toBe('select')
      const two = run(
        threeStops(),
        { type: 'select', id: 'a' },
        { type: 'set-tool', tool: 'draw-zone' },
        { type: 'add-vertex', at: A },
        { type: 'add-vertex', at: B },
        { type: 'finish-zone' },
      )
      expect(two.tool).toBe('draw-zone')
      expect(two.doc.stops?.[0]?.geofence).toBeUndefined()
    })

    it('ignores map clicks as corners unless drawing', () => {
      expect(run(threeStops(), { type: 'add-vertex', at: A }).drawing).toEqual([])
    })

    it('cancelling a zone keeps the old geofence', () => {
      const doc = fenced({ radius_m: 80 })
      const s = run(
        doc,
        { type: 'select', id: 'a' },
        { type: 'set-tool', tool: 'draw-zone' },
        { type: 'add-vertex', at: A },
        { type: 'cancel-zone' },
      )
      expect(s.doc.stops?.[0]?.geofence).toEqual({ radius_m: 80 })
      expect(s.drawing).toEqual([])
    })

    it('moving the first corner also moves the closing point', () => {
      const doc = fenced({ shape: 'polygon', polygon: [A, B, C, A], dwell_seconds: 5 })
      const P = { lat: 40.75, lng: -73.97 }
      const s = run(doc, { type: 'move-vertex', id: 'a', index: 0, at: P })
      expect(s.doc.stops?.[0]?.geofence).toEqual({
        shape: 'polygon',
        polygon: [P, B, C, P],
        dwell_seconds: 5,
      })
    })

    it('back to circle drops the polygon but keeps other overrides', () => {
      const doc = fenced(
        { shape: 'polygon', polygon: [A, B, C, A], dwell_seconds: 5 },
        { shape: 'polygon', polygon: [A, B, C, A] },
      )
      const s = run(doc, { type: 'use-circle', id: 'a' }, { type: 'use-circle', id: 'b' })
      expect(s.doc.stops?.[0]?.geofence).toEqual({ dwell_seconds: 5 })
      expect(s.doc.stops?.[1]).not.toHaveProperty('geofence')
    })
  })

  it('every edit of the seed map keeps it valid against map-schema.json', () => {
    const doc = structuredClone(seed) as Draft
    const [s0, s1, s2] = (doc.stops ?? []).map((s) => s.id) as [string, string, string]
    const s = run(
      doc,
      { type: 'set-mode', mode: 'nonlinear' },
      { type: 'set-reveal', reveal: 'progressive' },
      { type: 'pin-stop', end: 'first', id: s0 },
      { type: 'set-mode', mode: 'linear' },
      { type: 'reorder', id: s0, to: 2 },
      { type: 'move-stop', id: s1, at: A },
      { type: 'set-radius', id: s1, radius: 90 },
      { type: 'select', id: s2 },
      { type: 'set-tool', tool: 'draw-zone' },
      { type: 'add-vertex', at: A },
      { type: 'add-vertex', at: B },
      { type: 'add-vertex', at: C },
      { type: 'finish-zone' },
    )
    expect(validateMap(s.doc)).toEqual([])
  })
})

describe('content edits', () => {
  it('applies a draft edit and marks the draft unsaved only when it changes something', () => {
    const start = initialState({ stops: [{ id: 'stop-1' }] })
    const same = editorReducer(start, { type: 'edit', edit: (d) => d })
    expect(same).toBe(start)
    const next = editorReducer(start, { type: 'edit', edit: (d) => ({ ...d, assets: [] }) })
    expect(next.doc.assets).toEqual([])
    expect(next.dirty).toBe(true)
  })
})
