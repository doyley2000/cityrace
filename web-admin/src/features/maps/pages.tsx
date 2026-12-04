import { type FormEvent, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { problemMessage } from '../../api/client'
import { type MapSummary, useArchiveMap, useCreateMap, useMap, useMapList } from './api'

const SLUG = '^[a-z0-9]+(-[a-z0-9]+)*$'

export function MapsPage() {
  const [q, setQ] = useState('')
  const list = useMapList(q)
  const maps = list.data?.pages.flatMap((p) => p.items) ?? []

  return (
    <section>
      <h1>Maps</h1>
      <CreateMapForm />
      <input
        type="search"
        placeholder="Search by title or id"
        aria-label="Search maps"
        value={q}
        onChange={(e) => setQ(e.target.value)}
      />
      {list.isPending && <p>Loading maps…</p>}
      {list.isError && (
        <p role="alert" className="bad">
          {problemMessage(list.error)}
        </p>
      )}
      {list.isSuccess && maps.length === 0 && <p>No maps{q ? ` match “${q}”` : ' yet'}.</p>}
      {maps.length > 0 && (
        <table>
          <thead>
            <tr>
              <th>Title</th>
              <th>Status</th>
              <th>Live version</th>
              <th>Updated</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {maps.map((m) => (
              <MapRow key={m.map_id} map={m} />
            ))}
          </tbody>
        </table>
      )}
      {list.hasNextPage && (
        <button onClick={() => void list.fetchNextPage()} disabled={list.isFetchingNextPage}>
          Load more
        </button>
      )}
    </section>
  )
}

function MapRow({ map }: { map: MapSummary }) {
  const archive = useArchiveMap()
  const [confirming, setConfirming] = useState(false)
  return (
    <tr>
      <td>
        <Link to={`/maps/${map.map_id}`}>{map.title}</Link>
        <div className="muted">{map.map_id}</div>
      </td>
      <td>
        {map.status}
        {map.status !== 'archived' && map.draft_has_unpublished_changes && (
          <div className="muted">unpublished changes</div>
        )}
      </td>
      <td>{map.current_version ?? '—'}</td>
      <td>{new Date(map.updated_at).toLocaleString()}</td>
      <td>
        {map.status !== 'archived' &&
          (confirming ? (
            <>
              <button className="danger" onClick={() => archive.mutate(map.map_id)}>
                Confirm archive
              </button>{' '}
              <button onClick={() => setConfirming(false)}>Cancel</button>
            </>
          ) : (
            <button onClick={() => setConfirming(true)}>Archive</button>
          ))}
        {archive.isError && <div className="bad">{problemMessage(archive.error)}</div>}
      </td>
    </tr>
  )
}

function CreateMapForm() {
  const [id, setId] = useState('')
  const create = useCreateMap()
  const navigate = useNavigate()
  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate(id, { onSuccess: (m) => void navigate(`/maps/${m.map_id}`) })
  }
  return (
    <form onSubmit={submit} className="row">
      <label>
        New map id
        <input
          required
          pattern={SLUG}
          maxLength={64}
          placeholder="brooklyn-bridge-loop"
          title="lowercase letters, digits and single hyphens"
          value={id}
          onChange={(e) => setId(e.target.value)}
        />
      </label>
      <button type="submit" disabled={create.isPending}>
        Create map
      </button>
      {create.isError && (
        <span role="alert" className="bad">
          {problemMessage(create.error)}
        </span>
      )}
    </form>
  )
}

export function MapEditorPage() {
  const { mapId = '' } = useParams()
  const map = useMap(mapId)
  if (map.isPending) return <p>Loading…</p>
  if (map.isError) {
    return (
      <p role="alert" className="bad">
        {problemMessage(map.error)}
      </p>
    )
  }
  const issues = map.data.validation?.issues ?? []
  return (
    <section>
      <h1>{map.data.title}</h1>
      <p className="muted">
        {map.data.map_id} · {map.data.status}
        {map.data.current_version != null && ` · live version ${map.data.current_version}`}
      </p>
      <h2>Ready to publish?</h2>
      {issues.length === 0 ? (
        <p className="good">Yes, the draft passes validation.</p>
      ) : (
        <ul>
          {issues.map((i) => (
            <li key={`${i.path}:${i.message}`}>
              <code>{i.path || '/'}</code> {i.message}
            </li>
          ))}
        </ul>
      )}
      <p className="muted">The map editor arrives in W3.</p>
    </section>
  )
}
