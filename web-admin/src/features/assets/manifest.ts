// Pure edits of a draft's `assets` manifest (map-schema.json Asset). The bundle downloads
// exactly this list, so entries nothing points at are worth removing before publishing.
import type { Draft } from '../editor/canvas/types'

export type AssetKind = 'audio' | 'image'
export interface Asset {
  id: string
  kind?: string
  mime_type?: string
  bytes?: number
  sha256?: string
  duration_seconds?: number
  storage_key?: string
  [key: string]: unknown
}

export const assetsOf = (doc: Draft): Asset[] => (doc.assets as Asset[] | undefined) ?? []

/** Files the API accepts per kind (backend/internal/assets/media.go). */
export const ACCEPT: Record<AssetKind, string[]> = {
  audio: ['audio/mp4', 'audio/mpeg'],
  image: ['image/jpeg', 'image/png', 'image/webp'],
}
/** Upload size limits per kind, in bytes (same file). */
export const MAX_BYTES: Record<AssetKind, number> = {
  audio: 50 * 1024 * 1024,
  image: 10 * 1024 * 1024,
}

/** Browsers report .m4a files under several names; the API knows them as audio/mp4. */
export function mimeOf(file: { type: string; name: string }): string {
  const t = file.type.toLowerCase()
  if (t === 'audio/x-m4a' || t === 'audio/m4a') return 'audio/mp4'
  if (t === 'audio/mp3') return 'audio/mpeg'
  if (t === 'image/jpg') return 'image/jpeg'
  if (t) return t
  const ext = file.name.toLowerCase().split('.').pop() ?? ''
  const byExt: Record<string, string> = {
    m4a: 'audio/mp4',
    mp3: 'audio/mpeg',
    jpg: 'image/jpeg',
    jpeg: 'image/jpeg',
    png: 'image/png',
    webp: 'image/webp',
  }
  return byExt[ext] ?? ''
}

/** Kebab-case slug of a file name without its extension (the schema's Id pattern). */
export function slug(name: string): string {
  return name
    .replace(/\.[^.]*$/, '')
    .normalize('NFKD')
    .replace(/\p{M}/gu, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 40)
    .replace(/-+$/, '')
}

/** Asset id for a new upload: `<kind>-<file name>`, numbered if that is taken. */
export function newAssetId(doc: Draft, kind: AssetKind, fileName: string): string {
  const ids = new Set(assetsOf(doc).map((a) => a.id))
  const base = `${kind}-${slug(fileName) || 'file'}`
  if (!ids.has(base)) return base
  let n = 2
  while (ids.has(`${base}-${n}`)) n++
  return `${base}-${n}`
}

/** Adds the asset to the manifest, replacing an entry with the same id. */
export function upsertAsset(doc: Draft, asset: Asset): Draft {
  const assets = assetsOf(doc)
  const next = assets.some((a) => a.id === asset.id)
    ? assets.map((a) => (a.id === asset.id ? asset : a))
    : [...assets, asset]
  return { ...doc, assets: next }
}

export function removeAsset(doc: Draft, id: string): Draft {
  const assets = assetsOf(doc)
  if (!assets.some((a) => a.id === id)) return doc
  return { ...doc, assets: assets.filter((a) => a.id !== id) }
}

/** Every asset id the draft points at: any `asset_id`, `*_asset_id` or `*_asset_ids` value. */
export function usedAssetIds(doc: Draft): Set<string> {
  const used = new Set<string>()
  const walk = (v: unknown, key: string) => {
    if (typeof v === 'string') {
      if (/(^|_)asset_id$/.test(key)) used.add(v)
    } else if (Array.isArray(v)) {
      for (const x of v) walk(x, /(^|_)asset_ids$/.test(key) ? 'asset_id' : key)
    } else if (v && typeof v === 'object') {
      for (const [k, x] of Object.entries(v)) walk(x, k)
    }
  }
  for (const [k, v] of Object.entries(doc)) if (k !== 'assets') walk(v, k)
  return used
}

export const unusedAssets = (doc: Draft): Asset[] => {
  const used = usedAssetIds(doc)
  return assetsOf(doc).filter((a) => !used.has(a.id))
}

/** Ids the draft points at that are missing from the manifest. */
export function missingAssetIds(doc: Draft): string[] {
  const have = new Set(assetsOf(doc).map((a) => a.id))
  return [...usedAssetIds(doc)].filter((id) => !have.has(id))
}

export function formatBytes(n: number | undefined): string {
  if (n == null) return ''
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}
