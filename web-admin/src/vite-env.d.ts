/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_API_BASE_URL?: string
  readonly VITE_GOOGLE_CLIENT_ID?: string
  readonly VITE_DEV_LOGIN?: string
  /** MapLibre style for the editor canvas (src/features/editor/canvas/MapCanvas.tsx). */
  readonly VITE_MAP_STYLE_URL?: string
}
