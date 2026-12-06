// The parts of a map draft the canvas edits. Drafts may be incomplete (MapDraft allows
// anything), so every field here is optional and unknown fields are carried through untouched.
// Shapes follow contracts/map-schema.json: Stop, Geofence, Route, LatLng.

export interface LatLng {
  lat: number
  lng: number
}

export type RouteMode = 'linear' | 'nonlinear'
export type Reveal = 'next_only' | 'all' | 'progressive'

export interface Route {
  mode?: RouteMode
  reveal?: Reveal
  required_stop_count?: number
  first_stop_id?: string
  last_stop_id?: string
  [key: string]: unknown
}

export interface Geofence {
  shape?: 'circle' | 'polygon'
  radius_m?: number
  /** Closed ring: first point equals last. */
  polygon?: LatLng[]
  [key: string]: unknown
}

export interface Stop {
  id: string
  title?: string | Record<string, string>
  location?: LatLng
  geofence?: Geofence
  reveal_after_stop_ids?: string[]
  [key: string]: unknown
}

export interface Draft {
  map?: {
    default_locale?: string
    bounds?: { sw: LatLng; ne: LatLng }
    [key: string]: unknown
  }
  route?: Route
  rules?: { verification?: { geofence_radius_m?: number; [key: string]: unknown } }
  stops?: Stop[]
  [key: string]: unknown
}

/** map-schema.json: Geofence.radius_m and VerificationDefaults.geofence_radius_m bounds. */
export const RADIUS_MIN = 20
export const RADIUS_MAX = 300
/** VerificationDefaults.geofence_radius_m default. */
export const DEFAULT_RADIUS = 60
/** Geofence.polygon allows 4..64 points including the closing point. */
export const POLYGON_MAX_POINTS = 64
export const MAX_STOPS = 100
