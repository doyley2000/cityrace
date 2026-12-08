import { useId, useState } from 'react'
import { problemMessage } from '../../api/client'
import type { Draft } from '../editor/canvas/types'
import { ACCEPT, type Asset, type AssetKind, assetsOf, formatBytes, newAssetId } from './manifest'
import { refusal, uploadAsset } from './upload'

/**
 * Picks the asset a card or challenge plays: one already in the map's manifest, or a new
 * upload. `onChange` gets the chosen id and, after an upload, the new manifest entry to add.
 */
export function AssetField(props: {
  doc: Draft
  mapId: string
  kind: AssetKind
  label: string
  assetId: string | undefined
  onChange: (assetId: string | undefined, uploaded?: Asset) => void
}) {
  const { doc, mapId, kind, label, assetId, onChange } = props
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const fileId = useId()
  const options = assetsOf(doc).filter((a) => a.kind === kind)
  const current = assetsOf(doc).find((a) => a.id === assetId)
  const missing = assetId !== undefined && !current

  async function upload(file: File) {
    const no = refusal(kind, file)
    setError(no)
    if (no) return
    setBusy(true)
    try {
      const asset = await uploadAsset({
        mapId,
        assetId: newAssetId(doc, kind, file.name),
        kind,
        file,
      })
      onChange(asset.id, asset)
    } catch (e) {
      setError(problemMessage(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="asset-field">
      <label>
        {label}{' '}
        <select value={assetId ?? ''} onChange={(e) => onChange(e.target.value || undefined)}>
          <option value="">None</option>
          {missing && <option value={assetId}>{assetId} (missing)</option>}
          {options.map((a) => (
            <option key={a.id} value={a.id}>
              {a.id}
            </option>
          ))}
        </select>
      </label>
      {current && (
        <p className="muted">
          {current.mime_type}
          {current.bytes != null && ` · ${formatBytes(current.bytes)}`}
          {current.duration_seconds != null && ` · ${Math.round(current.duration_seconds)} s`}
        </p>
      )}
      {missing && <p className="bad">This file is not in the map's assets. Upload it again.</p>}
      <label htmlFor={fileId}>Upload {kind === 'audio' ? 'an audio file' : 'an image'}</label>
      <input
        id={fileId}
        type="file"
        accept={ACCEPT[kind].join(',')}
        disabled={busy}
        onChange={(e) => {
          const file = e.target.files?.[0]
          e.target.value = ''
          if (file) void upload(file)
        }}
      />
      {busy && <p aria-live="polite">Uploading…</p>}
      {error && (
        <p role="alert" className="bad">
          {error}
        </p>
      )}
    </div>
  )
}
