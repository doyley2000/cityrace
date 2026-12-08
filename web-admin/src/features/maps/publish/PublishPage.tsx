// Check the saved draft, publish it as a new version, and manage which version players get.
import { useState } from 'react'
import { Link, useParams } from 'react-router'
import { problemMessage } from '../../../api/client'
import {
  type AdminMap,
  type MapVersion,
  type ValidationIssue,
  useMapForPublish,
  usePublish,
  useSetVersionStatus,
  useValidation,
  useVersions,
} from './api'
import { describePath, formatBytes, sortIssues, summary } from './issues'
import './publish.css'

export function PublishPage() {
  const { mapId = '' } = useParams()
  const q = useMapForPublish(mapId)
  if (q.isPending) return <p>Loading…</p>
  if (q.isError) {
    return (
      <p role="alert" className="bad">
        {problemMessage(q.error)}
      </p>
    )
  }
  const { map, etag } = q.data
  return (
    <section>
      <h1>Publish {map.title}</h1>
      <p className="muted">
        {map.map_id} · {map.status}
        {map.current_version != null && ` · players get version ${map.current_version}`} ·{' '}
        <Link to={`/maps/${map.map_id}`}>Back to the editor</Link>
      </p>
      <DraftCheck map={map} etag={etag} />
      <Versions map={map} />
    </section>
  )
}

function DraftCheck({ map, etag }: { map: AdminMap; etag: string }) {
  const check = useValidation(map.map_id, etag)
  const publish = usePublish(map.map_id)
  const [notes, setNotes] = useState('')
  const [makeCurrent, setMakeCurrent] = useState(true)
  const [confirming, setConfirming] = useState(false)
  const issues = check.data?.issues ?? []
  const nothingNew = !map.draft_has_unpublished_changes && map.current_version != null
  const refused = publish.error as {
    status?: number
    errors?: ValidationIssue[]
    detail?: string
  } | null
  // Version numbers only go up, so the next one follows the newest ever published.
  const versions = useVersions(map.map_id)
  const next = versions.data && Math.max(0, ...versions.data.map((v) => v.version)) + 1

  return (
    <section aria-label="Draft check">
      <h2>Draft</h2>
      {check.isPending && <p>Checking the draft…</p>}
      {check.isError && (
        <p role="alert" className="bad">
          {problemMessage(check.error)}
        </p>
      )}
      {check.data && (
        <>
          <p className={check.data.valid ? 'good' : 'bad'} role="status">
            {summary(issues)}
          </p>
          <IssueList issues={issues} draft={map.draft} />
        </>
      )}
      {nothingNew && (
        <p className="muted">The draft has no changes since the last published version.</p>
      )}

      {publish.isSuccess && (
        <p role="status" className="good">
          Published version {publish.data.version}.{' '}
          {publish.data.status === 'current'
            ? 'New races use it from now on.'
            : 'It is not offered to players until you make it current.'}
        </p>
      )}
      {refused && (
        <div role="alert" className="bad">
          <p>
            {refused.status === 412
              ? 'The draft was saved again after this check. It has been rechecked; review and publish again.'
              : problemMessage(refused)}
          </p>
          {refused.errors && <IssueList issues={refused.errors} draft={map.draft} />}
        </div>
      )}

      <form
        className="stack"
        onSubmit={(e) => {
          e.preventDefault()
          setConfirming(true)
        }}
      >
        <label>
          Release notes (optional)
          <textarea
            rows={3}
            maxLength={1000}
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
          />
        </label>
        <label className="check">
          <input
            type="checkbox"
            checked={makeCurrent}
            onChange={(e) => setMakeCurrent(e.target.checked)}
          />
          Offer this version to players straight away
        </label>
        {confirming ? (
          <p>
            Published versions cannot be edited or deleted.{' '}
            <button
              type="button"
              className="danger"
              disabled={publish.isPending}
              onClick={() => {
                setConfirming(false)
                publish.mutate(
                  { etag, releaseNotes: notes, makeCurrent },
                  { onSuccess: () => setNotes('') },
                )
              }}
            >
              Confirm publish
            </button>{' '}
            <button type="button" onClick={() => setConfirming(false)}>
              Cancel
            </button>
          </p>
        ) : (
          <div>
            <button type="submit" disabled={!check.data?.valid || publish.isPending}>
              {publish.isPending ? 'Publishing…' : next ? `Publish version ${next}` : 'Publish'}
            </button>
          </div>
        )}
      </form>
    </section>
  )
}

function IssueList({ issues, draft }: { issues: ValidationIssue[]; draft: unknown }) {
  if (issues.length === 0) return null
  return (
    <ul aria-label="Issues">
      {sortIssues(issues).map((i, n) => (
        <li key={n}>
          <strong className={i.severity === 'error' ? 'bad' : 'muted'}>
            {i.severity === 'error' ? 'Fix' : 'Warning'}
          </strong>{' '}
          {describePath(i.path, draft as Parameters<typeof describePath>[1])}: {i.message}
        </li>
      ))}
    </ul>
  )
}

const STATUS_NAMES: Record<MapVersion['status'], string> = {
  current: 'Current',
  published: 'Published, not offered',
  retired: 'Retired',
}

function Versions({ map }: { map: AdminMap }) {
  const versions = useVersions(map.map_id)
  const setStatus = useSetVersionStatus(map.map_id)
  const [retiring, setRetiring] = useState<number | null>(null)
  return (
    <section aria-label="Versions">
      <h2>Versions</h2>
      {versions.isPending && <p>Loading versions…</p>}
      {versions.isError && (
        <p role="alert" className="bad">
          {problemMessage(versions.error)}
        </p>
      )}
      {setStatus.isError && (
        <p role="alert" className="bad">
          {problemMessage(setStatus.error)}
        </p>
      )}
      {versions.data?.length === 0 && <p>Nothing published yet.</p>}
      {versions.data && versions.data.length > 0 && (
        <table>
          <thead>
            <tr>
              <th>Version</th>
              <th>Status</th>
              <th>Published</th>
              <th>Download size</th>
              <th>Notes</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {versions.data.map((v) => (
              <tr key={v.version}>
                <td>{v.version}</td>
                <td>{STATUS_NAMES[v.status]}</td>
                <td>{new Date(v.published_at).toLocaleString()}</td>
                <td>{formatBytes(v.bundle_bytes)}</td>
                <td>{v.release_notes ?? ''}</td>
                <td>
                  {v.status !== 'current' && (
                    <button
                      disabled={setStatus.isPending}
                      aria-label={`Make version ${v.version} current`}
                      onClick={() => setStatus.mutate({ version: v.version, status: 'current' })}
                    >
                      Make current
                    </button>
                  )}{' '}
                  {v.status !== 'retired' &&
                    (retiring === v.version ? (
                      <>
                        <button
                          className="danger"
                          disabled={setStatus.isPending}
                          onClick={() => {
                            setRetiring(null)
                            setStatus.mutate({ version: v.version, status: 'retired' })
                          }}
                        >
                          Confirm retire
                        </button>{' '}
                        <button onClick={() => setRetiring(null)}>Cancel</button>
                      </>
                    ) : (
                      <button
                        aria-label={`Retire version ${v.version}`}
                        onClick={() => setRetiring(v.version)}
                      >
                        Retire
                      </button>
                    ))}
                  {retiring === v.version && v.status === 'current' && (
                    <div className="muted">
                      Players will not be able to start this map until another version is current.
                      Races already running are not affected.
                    </div>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
