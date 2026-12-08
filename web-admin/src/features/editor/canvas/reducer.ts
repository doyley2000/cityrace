// Pure editor state for the map canvas. Every edit goes through here so it can be unit-tested
// without MapLibre; the canvas component only turns pointer events into actions.
import {
  type Draft,
  type LatLng,
  type Reveal,
  type RouteMode,
  type Stop,
  MAX_STOPS,
  POLYGON_MAX_POINTS,
  RADIUS_MAX,
  RADIUS_MIN,
} from './types'

export type Tool = 'select' | 'add-stop' | 'draw-zone'

export interface EditorState {
  doc: Draft
  selectedId: string | null
  tool: Tool
  /** Vertices of the zone being drawn for the selected stop (open ring). */
  drawing: LatLng[]
  /** True when the draft has edits that are not saved yet. */
  dirty: boolean
}

export type EditorAction =
  | { type: 'load'; doc: Draft }
  | { type: 'saved' }
  | { type: 'set-tool'; tool: Tool }
  | { type: 'select'; id: string | null }
  | { type: 'add-stop'; at: LatLng }
  | { type: 'move-stop'; id: string; at: LatLng }
  | { type: 'remove-stop'; id: string }
  | { type: 'reorder'; id: string; to: number }
  | { type: 'set-mode'; mode: RouteMode }
  | { type: 'set-reveal'; reveal: Reveal }
  | { type: 'pin-stop'; end: 'first' | 'last'; id: string | null }
  | { type: 'set-radius'; id: string; radius: number | null }
  | { type: 'use-circle'; id: string }
  | { type: 'add-vertex'; at: LatLng }
  | { type: 'finish-zone' }
  | { type: 'cancel-zone' }
  | { type: 'move-vertex'; id: string; index: number; at: LatLng }
  /** Content and rules edits: a pure function of the draft (features/editor/{stop,rules}). */
  | { type: 'edit'; edit: (doc: Draft) => Draft }

export function initialState(doc: Draft): EditorState {
  return { doc, selectedId: null, tool: 'select', drawing: [], dirty: false }
}

export const stopsOf = (doc: Draft): Stop[] => doc.stops ?? []
export const modeOf = (doc: Draft): RouteMode => doc.route?.mode ?? 'linear'

/** Reveal options the schema allows for a mode (Route.reveal description + linear `if`). */
export function revealOptions(mode: RouteMode): Reveal[] {
  return mode === 'linear' ? ['next_only', 'all'] : ['all', 'progressive']
}

/** Next free `stop-N` id. */
export function nextStopId(stops: Stop[]): string {
  const ids = new Set(stops.map((s) => s.id))
  let n = stops.length + 1
  while (ids.has(`stop-${n}`)) n++
  return `stop-${n}`
}

const round = (x: number) => Math.round(x * 1e6) / 1e6
const pt = (p: LatLng): LatLng => ({ lat: round(p.lat), lng: round(p.lng) })
const same = (a: LatLng, b: LatLng) => a.lat === b.lat && a.lng === b.lng

function withStops(state: EditorState, stops: Stop[], extra: Partial<EditorState> = {}) {
  return { ...state, ...extra, doc: { ...state.doc, stops }, dirty: true }
}

function updateStop(state: EditorState, id: string, f: (s: Stop) => Stop): EditorState {
  const stops = stopsOf(state.doc)
  if (!stops.some((s) => s.id === id)) return state
  return withStops(
    state,
    stops.map((s) => (s.id === id ? f(s) : s)),
  )
}

function withoutKeys<T extends object>(o: T, ...keys: string[]): T {
  return Object.fromEntries(Object.entries(o).filter(([k]) => !keys.includes(k))) as T
}

export function editorReducer(state: EditorState, action: EditorAction): EditorState {
  switch (action.type) {
    case 'load':
      return initialState(action.doc)

    case 'saved':
      return { ...state, dirty: false }

    case 'set-tool':
      if (action.tool === 'draw-zone' && !state.selectedId) return state
      return { ...state, tool: action.tool, drawing: [] }

    case 'select':
      return { ...state, selectedId: action.id, tool: 'select', drawing: [] }

    case 'add-stop': {
      const stops = stopsOf(state.doc)
      if (stops.length >= MAX_STOPS) return state
      const id = nextStopId(stops)
      const stop: Stop = { id, title: `Stop ${stops.length + 1}`, location: pt(action.at) }
      return withStops(state, [...stops, stop], { selectedId: id, tool: 'select' })
    }

    case 'move-stop':
      return updateStop(state, action.id, (s) => ({ ...s, location: pt(action.at) }))

    case 'remove-stop': {
      const stops = stopsOf(state.doc)
      if (!stops.some((s) => s.id === action.id)) return state
      const kept = stops
        .filter((s) => s.id !== action.id)
        .map((s) =>
          s.reveal_after_stop_ids?.includes(action.id)
            ? {
                ...s,
                reveal_after_stop_ids: s.reveal_after_stop_ids.filter((x) => x !== action.id),
              }
            : s,
        )
      let route = state.doc.route
      if (route?.first_stop_id === action.id) route = withoutKeys(route, 'first_stop_id')
      if (route?.last_stop_id === action.id) route = withoutKeys(route, 'last_stop_id')
      const next = withStops(state, kept, {
        selectedId: state.selectedId === action.id ? null : state.selectedId,
        tool: 'select',
        drawing: [],
      })
      return route ? { ...next, doc: { ...next.doc, route } } : next
    }

    case 'reorder': {
      const stops = [...stopsOf(state.doc)]
      const from = stops.findIndex((s) => s.id === action.id)
      const to = Math.max(0, Math.min(stops.length - 1, action.to))
      if (from < 0 || from === to) return state
      stops.splice(to, 0, ...stops.splice(from, 1))
      return withStops(state, stops)
    }

    case 'set-mode': {
      const route = { ...state.doc.route, mode: action.mode }
      // Linear routes forbid the nonlinear-only fields (map-schema.json Route allOf).
      const cleaned =
        action.mode === 'linear'
          ? withoutKeys(route, 'required_stop_count', 'first_stop_id', 'last_stop_id')
          : route
      if (cleaned.reveal && !revealOptions(action.mode).includes(cleaned.reveal)) {
        cleaned.reveal = 'all'
      }
      return { ...state, doc: { ...state.doc, route: cleaned }, dirty: true }
    }

    case 'set-reveal': {
      const mode = modeOf(state.doc)
      if (!revealOptions(mode).includes(action.reveal)) return state
      const route = { ...state.doc.route, mode, reveal: action.reveal }
      return { ...state, doc: { ...state.doc, route }, dirty: true }
    }

    case 'pin-stop': {
      if (modeOf(state.doc) !== 'nonlinear') return state
      const key = action.end === 'first' ? 'first_stop_id' : 'last_stop_id'
      const route = withoutKeys({ ...state.doc.route, mode: 'nonlinear' as const }, key)
      if (action.id) route[key] = action.id
      return { ...state, doc: { ...state.doc, route }, dirty: true }
    }

    case 'set-radius':
      return updateStop(state, action.id, (s) => {
        const g = withoutKeys({ ...s.geofence }, 'polygon', 'radius_m')
        g.shape = 'circle'
        if (action.radius != null) {
          g.radius_m = Math.round(Math.max(RADIUS_MIN, Math.min(RADIUS_MAX, action.radius)))
        }
        return { ...s, geofence: g }
      })

    case 'use-circle':
      return updateStop(state, action.id, (s) => {
        if (!s.geofence) return s
        const g = withoutKeys(s.geofence, 'polygon', 'shape')
        return Object.keys(g).length ? { ...s, geofence: g } : withoutKeys(s, 'geofence')
      })

    case 'add-vertex': {
      if (state.tool !== 'draw-zone') return state
      const p = pt(action.at)
      const last = state.drawing[state.drawing.length - 1]
      // A double-click finishes the zone and also fires two clicks at the same point.
      if (last && same(last, p)) return state
      if (state.drawing.length >= POLYGON_MAX_POINTS - 1) return state
      return { ...state, drawing: [...state.drawing, p] }
    }

    case 'finish-zone': {
      const id = state.selectedId
      if (state.tool !== 'draw-zone' || !id || state.drawing.length < 3) return state
      const [first] = state.drawing
      if (!first) return state
      const ring = [...state.drawing, first]
      const next = updateStop(state, id, (s) => ({
        ...s,
        geofence: {
          ...withoutKeys({ ...s.geofence }, 'radius_m'),
          shape: 'polygon',
          polygon: ring,
        },
      }))
      return { ...next, tool: 'select', drawing: [] }
    }

    case 'cancel-zone':
      return { ...state, tool: 'select', drawing: [] }

    case 'edit': {
      const doc = action.edit(state.doc)
      return doc === state.doc ? state : { ...state, doc, dirty: true }
    }

    case 'move-vertex':
      return updateStop(state, action.id, (s) => {
        const ring = s.geofence?.polygon
        if (!ring || action.index < 0 || action.index >= ring.length) return s
        const p = pt(action.at)
        const last = ring.length - 1
        const polygon = ring.map((v, i) =>
          i === action.index ||
          (action.index === 0 && i === last) ||
          (action.index === last && i === 0)
            ? p
            : v,
        )
        return { ...s, geofence: { ...s.geofence, polygon } }
      })
  }
}
