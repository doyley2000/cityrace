import type { Draft } from '../editor/canvas/types'
import { assetsOf, formatBytes, missingAssetIds, removeAsset, usedAssetIds } from './manifest'

/** The map's asset manifest: what players download, and which entries nothing uses. */
export function AssetsPanel(props: { doc: Draft; edit: (f: (d: Draft) => Draft) => void }) {
  const { doc, edit } = props
  const assets = assetsOf(doc)
  const used = usedAssetIds(doc)
  const missing = missingAssetIds(doc)
  return (
    <section className="panel" aria-label="Assets">
      <h2>Assets ({assets.length})</h2>
      <p className="muted">
        Files players download with the map. Add audio and images from a stop's cards.
      </p>
      {missing.length > 0 && (
        <p className="bad" role="alert">
          Used but not uploaded: {missing.join(', ')}
        </p>
      )}
      <ul className="asset-list">
        {assets.map((a) => (
          <li key={a.id}>
            <strong>{a.id}</strong>
            <span className="muted">
              {' '}
              {a.kind}
              {a.bytes != null && ` · ${formatBytes(a.bytes)}`}
            </span>
            {!used.has(a.id) && (
              <>
                {' '}
                <span className="bad">Unused</span>{' '}
                <button
                  aria-label={`Remove ${a.id}`}
                  onClick={() => edit((d) => removeAsset(d, a.id))}
                >
                  Remove
                </button>
              </>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}
