import { effectiveRadius, initialBounds, pinLabel, routeLine, titleText, zoneFeatures } from './geo'
import type { Draft, Stop } from './types'

const A = { lat: 40.7527, lng: -73.9772 }
const B = { lat: 40.7536, lng: -73.9832 }
const C = { lat: 40.7587, lng: -73.9787 }

/** Rough metres between two points at NYC latitude (fine for a 60 m check). */
function metres(a: [number, number], b: [number, number]) {
  const dy = (a[1] - b[1]) * 111_320
  const dx = (a[0] - b[0]) * 111_320 * Math.cos((a[1] * Math.PI) / 180)
  return Math.hypot(dx, dy)
}

describe('geo', () => {
  const doc: Draft = {
    map: { default_locale: 'es-US' },
    route: { mode: 'linear' },
    rules: { verification: { geofence_radius_m: 60 } },
    stops: [
      { id: 'a', title: { 'en-US': 'Grand Central', 'es-US': 'Gran Central' }, location: A },
      { id: 'b', location: B, geofence: { radius_m: 120 } },
      { id: 'c', location: C, geofence: { shape: 'polygon', polygon: [A, B, C, A] } },
      { id: 'd', title: 'Unplaced' },
    ],
  }

  it('draws circles at the effective radius and polygons as given', () => {
    const zones = zoneFeatures(doc, 'b')
    expect(zones.features.map((f) => f.properties)).toEqual([
      { stop_id: 'a', selected: false, shape: 'circle' },
      { stop_id: 'b', selected: true, shape: 'circle' },
      { stop_id: 'c', selected: false, shape: 'polygon' },
    ])
    const ring = zones.features[0]?.geometry.coordinates[0] ?? []
    expect(metres(ring[0] as [number, number], [A.lng, A.lat])).toBeCloseTo(60, 0)
    const ring2 = zones.features[1]?.geometry.coordinates[0] ?? []
    expect(metres(ring2[0] as [number, number], [B.lng, B.lat])).toBeCloseTo(120, 0)
    expect(zones.features[2]?.geometry.coordinates[0]).toHaveLength(4)
  })

  it('falls back to the schema default radius', () => {
    expect(effectiveRadius({}, { id: 'x' })).toBe(60)
    expect(
      effectiveRadius({ rules: { verification: { geofence_radius_m: 45 } } }, { id: 'x' }),
    ).toBe(45)
  })

  it('draws the route line only for linear maps', () => {
    expect(routeLine(doc).features[0]?.geometry.coordinates).toEqual([
      [A.lng, A.lat],
      [B.lng, B.lat],
      [C.lng, C.lat],
    ])
    expect(routeLine({ ...doc, route: { mode: 'nonlinear' } }).features).toEqual([])
  })

  it('labels pins by order, or F and L on nonlinear maps', () => {
    expect(pinLabel(doc, 1, 'b')).toBe('2')
    const nl: Draft = { route: { mode: 'nonlinear', first_stop_id: 'a', last_stop_id: 'c' } }
    expect([pinLabel(nl, 0, 'a'), pinLabel(nl, 1, 'b'), pinLabel(nl, 2, 'c')]).toEqual([
      'F',
      '•',
      'L',
    ])
  })

  it('shows titles in the default locale, else the first one, else the id', () => {
    const [a, b, , d] = doc.stops as [Stop, Stop, Stop, Stop]
    expect(titleText(doc, a)).toBe('Gran Central')
    expect(titleText({}, a)).toBe('Grand Central')
    expect(titleText(doc, b)).toBe('b')
    expect(titleText(doc, d)).toBe('Unplaced')
  })

  it('opens on the placed stops, else map bounds', () => {
    expect(initialBounds(doc)).toEqual([
      [B.lng, A.lat],
      [A.lng, C.lat],
    ])
    expect(initialBounds({ map: { bounds: { sw: A, ne: C } } })).toEqual([
      [A.lng, A.lat],
      [C.lng, C.lat],
    ])
    expect(initialBounds({})).toBeNull()
  })
})
