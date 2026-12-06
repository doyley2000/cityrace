// GeoJSON for the canvas layers. Circles are drawn as polygons with turf (CLAUDE.md §5).
import circle from '@turf/circle'
import type { Feature, FeatureCollection, LineString, Polygon } from 'geojson'
import { type Draft, type LatLng, type Stop, DEFAULT_RADIUS } from './types'
import { modeOf, stopsOf } from './reducer'

export type ZoneProps = { stop_id: string; selected: boolean; shape: 'circle' | 'polygon' }

const lngLat = (p: LatLng): [number, number] => [p.lng, p.lat]

/** Map-wide default radius, else the schema default. */
export const defaultRadius = (doc: Draft): number =>
  doc.rules?.verification?.geofence_radius_m ?? DEFAULT_RADIUS

/** Radius a circle geofence unlocks at: the stop's override, else the map default. */
export function effectiveRadius(doc: Draft, stop: Stop): number {
  return stop.geofence?.radius_m ?? defaultRadius(doc)
}

export const isPolygon = (stop: Stop): boolean =>
  stop.geofence?.shape === 'polygon' && (stop.geofence.polygon?.length ?? 0) >= 4

/** One zone per placed stop: its polygon, or its circle approximated with 64 steps. */
export function zoneFeatures(
  doc: Draft,
  selectedId: string | null,
): FeatureCollection<Polygon, ZoneProps> {
  const features: Feature<Polygon, ZoneProps>[] = []
  for (const s of stopsOf(doc)) {
    if (!s.location) continue
    const selected = s.id === selectedId
    const ring = isPolygon(s) ? s.geofence?.polygon : undefined
    if (ring) {
      features.push({
        type: 'Feature',
        properties: { stop_id: s.id, selected, shape: 'polygon' },
        geometry: { type: 'Polygon', coordinates: [ring.map(lngLat)] },
      })
    } else {
      const c = circle(lngLat(s.location), effectiveRadius(doc, s), {
        steps: 64,
        units: 'meters',
      })
      features.push({ ...c, properties: { stop_id: s.id, selected, shape: 'circle' } })
    }
  }
  return { type: 'FeatureCollection', features }
}

/** The path a linear route asks players to follow, in stop order. Nonlinear maps have none. */
export function routeLine(doc: Draft): FeatureCollection<LineString> {
  const coords = stopsOf(doc).flatMap((s) => (s.location ? [lngLat(s.location)] : []))
  const features: Feature<LineString>[] =
    modeOf(doc) === 'linear' && coords.length >= 2
      ? [{ type: 'Feature', properties: {}, geometry: { type: 'LineString', coordinates: coords } }]
      : []
  return { type: 'FeatureCollection', features }
}

/** The zone being drawn, as an open line through its vertices. */
export function drawingLine(drawing: LatLng[]): FeatureCollection<LineString> {
  return {
    type: 'FeatureCollection',
    features:
      drawing.length >= 2
        ? [
            {
              type: 'Feature',
              properties: {},
              geometry: { type: 'LineString', coordinates: drawing.map(lngLat) },
            },
          ]
        : [],
  }
}

/** Text on a stop's pin: its position for linear routes, F/L for pinned nonlinear ends. */
export function pinLabel(doc: Draft, index: number, stopId: string): string {
  if (modeOf(doc) === 'linear') return String(index + 1)
  if (doc.route?.first_stop_id === stopId) return 'F'
  if (doc.route?.last_stop_id === stopId) return 'L'
  return '•'
}

/** Display text for a LocalizedText title. */
export function titleText(doc: Draft, stop: Stop): string {
  const t = stop.title
  if (typeof t === 'string' && t) return t
  if (t && typeof t === 'object') {
    const locale = doc.map?.default_locale
    return (locale && t[locale]) || Object.values(t)[0] || stop.id
  }
  return stop.id
}

/** Bounds to open the map on: placed stops, else map.bounds, else null. */
export function initialBounds(doc: Draft): [[number, number], [number, number]] | null {
  const pts = stopsOf(doc).flatMap((s) => (s.location ? [s.location] : []))
  if (pts.length === 0) {
    const b = doc.map?.bounds
    return b ? [lngLat(b.sw), lngLat(b.ne)] : null
  }
  const lats = pts.map((p) => p.lat)
  const lngs = pts.map((p) => p.lng)
  return [
    [Math.min(...lngs), Math.min(...lats)],
    [Math.max(...lngs), Math.max(...lats)],
  ]
}
