// Uploading an asset: ask the API for a presigned slot, PUT the bytes straight to object
// storage, then ask the API to verify and finalize. The result is the manifest entry for the
// draft's `assets` array (api.yaml: adminCreateAssetUpload, adminCompleteAssetUpload).
import { useMutation } from '@tanstack/react-query'
import { api } from '../../api/client'
import { ACCEPT, MAX_BYTES, type Asset, type AssetKind, formatBytes, mimeOf } from './manifest'

export async function sha256Hex(file: Blob): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', await file.arrayBuffer())
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, '0')).join('')
}

/** Why a file cannot be uploaded as this kind, or null when it can. Checked before any call. */
export function refusal(kind: AssetKind, file: File): string | null {
  const mime = mimeOf(file)
  if (!ACCEPT[kind].includes(mime)) {
    const want = kind === 'audio' ? 'an M4A or MP3 file' : 'a JPEG, PNG or WebP image'
    return `Choose ${want}.`
  }
  if (file.size === 0) return 'That file is empty.'
  if (file.size > MAX_BYTES[kind]) {
    return `That file is ${formatBytes(file.size)}; the limit is ${formatBytes(MAX_BYTES[kind])}.`
  }
  return null
}

export interface UploadInput {
  mapId: string
  assetId: string
  kind: AssetKind
  file: File
}

export async function uploadAsset({ mapId, assetId, kind, file }: UploadInput): Promise<Asset> {
  const sha256 = await sha256Hex(file)
  const slot = await api.POST('/v1/admin/assets/uploads', {
    body: {
      map_id: mapId,
      asset_id: assetId,
      kind,
      mime_type: mimeOf(file),
      bytes: file.size,
      sha256,
    },
  })
  if (slot.error) throw slot.error
  // Straight to object storage with the headers the slot names; no API token on this request.
  const put = await fetch(slot.data.url, {
    method: slot.data.method,
    headers: slot.data.headers,
    body: file,
  })
  if (!put.ok) throw { title: `Upload to storage failed (${put.status}).` }
  const done = await api.POST('/v1/admin/assets/uploads/{uploadId}/complete', {
    params: { path: { uploadId: slot.data.upload_id } },
  })
  if (done.error) throw done.error
  return done.data
}

export function useUploadAsset() {
  return useMutation({ mutationFn: uploadAsset })
}
