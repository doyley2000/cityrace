// MapLibre view of the draft. It holds no editor state: it draws what it is given and reports
// pointer events as callbacks. Tests replace this module, since jsdom has no WebGL.
import { useEffect, useRef, useState } from 'react'
import {
  type GeoJSONSource,
  Map as MapLibre,
  Marker,
  NavigationControl,
  setWorkerUrl,
} from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
// MapLibre finds its worker next to its own module, which Vite's dependency bundling moves.
// Pointing at the file explicitly works in dev and in the production build.
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?url'
import { drawingLine, initialBounds, pinLabel, routeLine, titleText, zoneFeatures } from './geo'
import type { Tool } from './reducer'
import type { Draft, LatLng } from './types'

/** Any MapLibre style URL. The default needs no API key; set VITE_MAP_STYLE_URL to change it. */
const STYLE_URL =
  import.meta.env.VITE_MAP_STYLE_URL ?? 'https://tiles.openfreemap.org/styles/liberty'
setWorkerUrl(workerUrl)

/** Midtown Manhattan, for maps with no stops or bounds yet. */
const NYC: [number, number] = [-73.9855, 40.758]

export interface MapCanvasProps {
  doc: Draft
  selectedId: string | null
  tool: Tool
  drawing: LatLng[]
  onMapClick: (at: LatLng) => void
  onMapDoubleClick: () => void
  onStopClick: (id: string) => void
  onStopDrag: (id: string, at: LatLng) => void
  onVertexDrag: (id: string, index: number, at: LatLng) => void
}

const EMPTY = { type: 'FeatureCollection' as const, features: [] }

export function MapCanvas(props: MapCanvasProps) {
  const container = useRef<HTMLDivElement>(null)
  const mapRef = useRef<MapLibre | null>(null)
  const ready = useRef(false)
  const pins = useRef(new Map<string, Marker>())
  const vertices = useRef<Marker[]>([])
  // Event handlers registered once read the latest props through this ref.
  const latest = useRef(props)
  latest.current = props
  // MapLibre 6 needs WebGL2. Without it, say so and keep the side panel usable.
  const [noWebGL] = useState(() => !document.createElement('canvas').getContext('webgl2'))

  useEffect(() => {
    const bounds = initialBounds(latest.current.doc)
    if (!container.current || noWebGL) return
    const map = new MapLibre({
      container: container.current,
      style: STYLE_URL,
      center: NYC,
      zoom: 14,
      ...(bounds ? { bounds, fitBoundsOptions: { padding: 80, maxZoom: 16 } } : {}),
    })
    map.addControl(new NavigationControl({ showCompass: false }), 'top-right')
    map.on('load', () => {
      map.addSource('zones', { type: 'geojson', data: EMPTY })
      map.addSource('route', { type: 'geojson', data: EMPTY })
      map.addSource('drawing', { type: 'geojson', data: EMPTY })
      map.addLayer({
        id: 'route',
        type: 'line',
        source: 'route',
        paint: { 'line-color': '#14213d', 'line-width': 3, 'line-dasharray': [2, 1.5] },
      })
      map.addLayer({
        id: 'zones-fill',
        type: 'fill',
        source: 'zones',
        paint: {
          'fill-color': ['case', ['get', 'selected'], '#fca311', '#3a6ea5'],
          'fill-opacity': 0.2,
        },
      })
      map.addLayer({
        id: 'zones-line',
        type: 'line',
        source: 'zones',
        paint: {
          'line-color': ['case', ['get', 'selected'], '#e07a00', '#3a6ea5'],
          'line-width': 2,
        },
      })
      map.addLayer({
        id: 'drawing',
        type: 'line',
        source: 'drawing',
        paint: { 'line-color': '#e07a00', 'line-width': 2, 'line-dasharray': [1, 1] },
      })
      ready.current = true
      draw(map)
    })
    map.on('click', (e) => latest.current.onMapClick({ lat: e.lngLat.lat, lng: e.lngLat.lng }))
    map.on('dblclick', (e) => {
      if (latest.current.tool === 'draw-zone') {
        e.preventDefault()
        latest.current.onMapDoubleClick()
      }
    })
    mapRef.current = map
    const markers = pins.current
    return () => {
      ready.current = false
      markers.clear()
      vertices.current = []
      map.remove()
      mapRef.current = null
    }
  }, [noWebGL])

  function draw(map: MapLibre) {
    const { doc, selectedId, drawing } = latest.current
    ;(map.getSource('zones') as GeoJSONSource).setData(zoneFeatures(doc, selectedId))
    ;(map.getSource('route') as GeoJSONSource).setData(routeLine(doc))
    ;(map.getSource('drawing') as GeoJSONSource).setData(drawingLine(drawing))
  }

  // Redraw layers and sync markers whenever the draft or selection changes.
  useEffect(() => {
    const map = mapRef.current
    if (!map) return
    if (ready.current) draw(map)

    const { doc, selectedId, tool } = props
    const stops = doc.stops ?? []
    const seen = new Set<string>()
    stops.forEach((s, i) => {
      if (!s.location) return
      seen.add(s.id)
      let m = pins.current.get(s.id)
      if (!m) {
        const el = document.createElement('button')
        el.type = 'button'
        el.className = 'pin'
        el.addEventListener('click', (e) => {
          e.stopPropagation()
          latest.current.onStopClick(s.id)
        })
        const pin = new Marker({ element: el, draggable: true })
          .setLngLat([s.location.lng, s.location.lat])
          .addTo(map)
        pin.on('dragend', () => {
          const p = pin.getLngLat()
          latest.current.onStopDrag(s.id, { lat: p.lat, lng: p.lng })
        })
        pins.current.set(s.id, pin)
        m = pin
      }
      m.setLngLat([s.location.lng, s.location.lat])
      const el = m.getElement()
      el.textContent = pinLabel(doc, i, s.id)
      el.title = titleText(doc, s)
      el.setAttribute('aria-label', `Stop ${titleText(doc, s)}`)
      el.classList.toggle('selected', s.id === selectedId)
    })
    for (const [id, m] of pins.current) {
      if (!seen.has(id)) {
        m.remove()
        pins.current.delete(id)
      }
    }

    // Draggable corners for the selected stop's polygon zone (closing point omitted).
    vertices.current.forEach((m) => m.remove())
    vertices.current = []
    const sel = stops.find((s) => s.id === selectedId)
    const ring = sel?.geofence?.shape === 'polygon' ? (sel.geofence.polygon ?? []) : []
    if (sel && tool === 'select') {
      ring.slice(0, -1).forEach((v, index) => {
        const el = document.createElement('div')
        el.className = 'vertex'
        const m = new Marker({ element: el, draggable: true }).setLngLat([v.lng, v.lat]).addTo(map)
        m.on('dragend', () => {
          const p = m.getLngLat()
          latest.current.onVertexDrag(sel.id, index, { lat: p.lat, lng: p.lng })
        })
        vertices.current.push(m)
      })
    }

    map.getCanvas().style.cursor = tool === 'select' ? '' : 'crosshair'
    if (tool === 'draw-zone') map.doubleClickZoom.disable()
    else map.doubleClickZoom.enable()
  })

  return (
    <div ref={container} className="map-canvas" data-testid="map-canvas">
      {noWebGL && (
        <p role="alert" className="bad">
          This browser cannot show the map because WebGL2 is turned off or unsupported.
        </p>
      )}
    </div>
  )
}
