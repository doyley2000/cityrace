import { type ReactNode, useCallback, useEffect, useMemo, useReducer, useState } from 'react'
import { Link } from 'react-router'
import { problemMessage } from '../../../api/client'
import { validateMap } from '../../../lib/schema'
import { AssetsPanel } from '../../assets/AssetsPanel'
import { RulesPanel } from '../rules/RulesPanel'
import { StopContent } from '../stop/StopContent'
import { type AdminMap, type ValidationReport, useEditableMap, useSaveDraft } from './api'
import { defaultRadius, effectiveRadius, isPolygon, pinLabel, titleText } from './geo'
import { MapCanvas } from './MapCanvas'
import {
  type EditorAction,
  type EditorState,
  editorReducer,
  initialState,
  modeOf,
  revealOptions,
  stopsOf,
} from './reducer'
import { type Draft, type Reveal, type Stop, RADIUS_MAX, RADIUS_MIN } from './types'
import './canvas.css'

const REVEAL_LABELS: Record<Reveal, string> = {
  next_only: 'Next stop only',
  all: 'All stops',
  progressive: 'Progressively',
}

/** Loads a map's draft and opens it in the canvas editor. */
export function MapEditor({ mapId }: { mapId: string }) {
  const q = useEditableMap(mapId)
  if (q.isPending) return <p>Loading…</p>
  if (q.isError) {
    return (
      <p role="alert" className="bad">
        {problemMessage(q.error)}
      </p>
    )
  }
  return <Editor key={q.data.etag} map={q.data.map} etag={q.data.etag} onReload={q.refetch} />
}

function Editor(props: { map: AdminMap; etag: string; onReload: () => unknown }) {
  const { map } = props
  const [state, dispatch] = useReducer(editorReducer, map.draft as Draft, initialState)
  const [etag, setEtag] = useState(props.etag)
  const [report, setReport] = useState<ValidationReport | undefined>(map.validation)
  const [tab, setTab] = useState<Tab>('stops')
  const save = useSaveDraft(map.map_id)
  const edit = useCallback((f: (d: Draft) => Draft) => dispatch({ type: 'edit', edit: f }), [])
  const { doc, dirty, tool, drawing, selectedId } = state
  const stops = stopsOf(doc)
  const selected = stops.find((s) => s.id === selectedId)
  const stale = save.isError && (save.error as { status?: number }).status === 412

  useEffect(() => {
    if (!dirty) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (tool !== 'draw-zone') return
      if (e.key === 'Escape') dispatch({ type: 'cancel-zone' })
      if (e.key === 'Enter') dispatch({ type: 'finish-zone' })
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [tool])

  const doSave = () =>
    save.mutate(
      { draft: doc, etag },
      {
        onSuccess: (r) => {
          setEtag(r.etag)
          setReport(r.validation)
          dispatch({ type: 'saved' })
        },
      },
    )

  return (
    <section className="editor">
      <header className="editor-head">
        <div>
          <h1>{map.title}</h1>
          <p className="muted">
            {map.map_id} · {map.status}
            {map.current_version != null && ` · live version ${map.current_version}`}
          </p>
        </div>
        <div className="save">
          <span className="muted" aria-live="polite">
            {save.isPending ? 'Saving…' : dirty ? 'Unsaved changes' : 'All changes saved'}
          </span>
          <button onClick={doSave} disabled={!dirty || save.isPending || stale}>
            Save draft
          </button>
          {dirty ? (
            <span className="muted">Save to publish</span>
          ) : (
            <Link to={`/maps/${map.map_id}/publish`}>Publish…</Link>
          )}
        </div>
      </header>
      {save.isError && (
        <p role="alert" className="bad">
          {stale ? (
            <>
              Someone else saved this map since you opened it.{' '}
              <button onClick={() => void props.onReload()}>Reload their version</button> (your
              unsaved edits will be lost)
            </>
          ) : (
            problemMessage(save.error)
          )}
        </p>
      )}

      <div className="editor-body">
        <aside className="editor-side">
          <div className="editor-tabs" role="tablist" aria-label="Editor sections">
            {TABS.map(([id, name]) => (
              <button key={id} role="tab" aria-selected={tab === id} onClick={() => setTab(id)}>
                {name}
              </button>
            ))}
          </div>
          {tab === 'stops' && (
            <>
              <Toolbar state={state} dispatch={dispatch} />
              <RoutePanel doc={doc} dispatch={dispatch} />
              <StopList state={state} dispatch={dispatch} />
              {selected && (
                <StopPanel doc={doc} stop={selected} tool={tool} dispatch={dispatch}>
                  <StopContent doc={doc} stop={selected} mapId={map.map_id} edit={edit} />
                </StopPanel>
              )}
            </>
          )}
          {tab === 'rules' && <RulesPanel doc={doc} edit={edit} />}
          {tab === 'assets' && <AssetsPanel doc={doc} edit={edit} />}
          <Readiness doc={doc} report={dirty ? undefined : report} />
        </aside>
        <MapCanvas
          doc={doc}
          selectedId={selectedId}
          tool={tool}
          drawing={drawing}
          onMapClick={(at) => {
            if (tool === 'add-stop') dispatch({ type: 'add-stop', at })
            else if (tool === 'draw-zone') dispatch({ type: 'add-vertex', at })
            else dispatch({ type: 'select', id: null })
          }}
          onMapDoubleClick={() => dispatch({ type: 'finish-zone' })}
          onStopClick={(id) => dispatch({ type: 'select', id })}
          onStopDrag={(id, at) => dispatch({ type: 'move-stop', id, at })}
          onVertexDrag={(id, index, at) => dispatch({ type: 'move-vertex', id, index, at })}
        />
      </div>
    </section>
  )
}

type Dispatch = (a: EditorAction) => void

type Tab = 'stops' | 'rules' | 'assets'
const TABS: readonly (readonly [Tab, string])[] = [
  ['stops', 'Stops'],
  ['rules', 'Rules'],
  ['assets', 'Assets'],
]

function Toolbar({ state, dispatch }: { state: EditorState; dispatch: Dispatch }) {
  const { tool, drawing, selectedId } = state
  if (tool === 'draw-zone') {
    return (
      <div className="panel" role="toolbar" aria-label="Drawing">
        <p>
          Click the map to add corners. Double-click the last corner, press Enter or use Finish.{' '}
          {drawing.length} {drawing.length === 1 ? 'corner' : 'corners'} so far.
        </p>
        <button onClick={() => dispatch({ type: 'finish-zone' })} disabled={drawing.length < 3}>
          Finish zone
        </button>{' '}
        <button onClick={() => dispatch({ type: 'cancel-zone' })}>Cancel</button>
      </div>
    )
  }
  return (
    <div className="panel" role="toolbar" aria-label="Tools">
      <button
        aria-pressed={tool === 'select'}
        onClick={() => dispatch({ type: 'set-tool', tool: 'select' })}
      >
        Select
      </button>{' '}
      <button
        aria-pressed={tool === 'add-stop'}
        onClick={() => dispatch({ type: 'set-tool', tool: 'add-stop' })}
      >
        Add stop
      </button>{' '}
      <button
        disabled={!selectedId}
        onClick={() => dispatch({ type: 'set-tool', tool: 'draw-zone' })}
      >
        Draw zone
      </button>
      {tool === 'add-stop' && <p className="muted">Click the map where the stop should go.</p>}
    </div>
  )
}

function RoutePanel({ doc, dispatch }: { doc: Draft; dispatch: Dispatch }) {
  const mode = modeOf(doc)
  const reveal = doc.route?.reveal ?? 'all'
  const stops = stopsOf(doc)
  const pin = (end: 'first' | 'last', value: string | undefined) => (
    <label>
      {end === 'first' ? 'Must start at' : 'Must finish at'}{' '}
      <select
        value={value ?? ''}
        onChange={(e) => dispatch({ type: 'pin-stop', end, id: e.target.value || null })}
      >
        <option value="">Any stop</option>
        {stops.map((s) => (
          <option key={s.id} value={s.id}>
            {titleText(doc, s)}
          </option>
        ))}
      </select>
    </label>
  )
  return (
    <fieldset className="panel">
      <legend>Route</legend>
      <label>
        <input
          type="radio"
          name="mode"
          checked={mode === 'linear'}
          onChange={() => dispatch({ type: 'set-mode', mode: 'linear' })}
        />{' '}
        Linear: stops in this order
      </label>
      <label>
        <input
          type="radio"
          name="mode"
          checked={mode === 'nonlinear'}
          onChange={() => dispatch({ type: 'set-mode', mode: 'nonlinear' })}
        />{' '}
        Nonlinear: any order
      </label>
      <label>
        Players see{' '}
        <select
          value={reveal}
          onChange={(e) => dispatch({ type: 'set-reveal', reveal: e.target.value as Reveal })}
        >
          {revealOptions(mode).map((r) => (
            <option key={r} value={r}>
              {REVEAL_LABELS[r]}
            </option>
          ))}
        </select>
      </label>
      {mode === 'nonlinear' && (
        <>
          {pin('first', doc.route?.first_stop_id)}
          {pin('last', doc.route?.last_stop_id)}
        </>
      )}
    </fieldset>
  )
}

function StopList({ state, dispatch }: { state: EditorState; dispatch: Dispatch }) {
  const { doc, selectedId } = state
  const stops = stopsOf(doc)
  const linear = modeOf(doc) === 'linear'
  return (
    <section className="panel">
      <h2>Stops ({stops.length})</h2>
      {stops.length === 0 && (
        <p className="muted">No stops yet. Use Add stop, then click the map.</p>
      )}
      <ol className="stop-list" aria-label="Stop order">
        {stops.map((s, i) => {
          const name = titleText(doc, s)
          return (
            <li key={s.id} className={s.id === selectedId ? 'selected' : undefined}>
              <span className="badge">{pinLabel(doc, i, s.id)}</span>
              <button className="plain" onClick={() => dispatch({ type: 'select', id: s.id })}>
                {name}
                {!s.location && <span className="bad"> (not placed)</span>}
              </button>
              {linear && (
                <span className="order">
                  <button
                    aria-label={`Move ${name} up`}
                    disabled={i === 0}
                    onClick={() => dispatch({ type: 'reorder', id: s.id, to: i - 1 })}
                  >
                    ↑
                  </button>
                  <button
                    aria-label={`Move ${name} down`}
                    disabled={i === stops.length - 1}
                    onClick={() => dispatch({ type: 'reorder', id: s.id, to: i + 1 })}
                  >
                    ↓
                  </button>
                </span>
              )}
            </li>
          )
        })}
      </ol>
      {!linear && stops.length > 0 && (
        <p className="muted">Players choose their own order. Pin a start or finish above.</p>
      )}
    </section>
  )
}

function StopPanel(props: {
  doc: Draft
  stop: Stop
  tool: string
  dispatch: Dispatch
  children?: ReactNode
}) {
  const { doc, stop, dispatch } = props
  const polygon = isPolygon(stop)
  const inherits = stop.geofence?.radius_m == null
  const radius = effectiveRadius(doc, stop)
  const corners = (stop.geofence?.polygon?.length ?? 1) - 1
  return (
    <section className="panel" aria-label="Selected stop">
      <h2>{titleText(doc, stop)}</h2>
      <p className="muted">
        {stop.id}
        {stop.location && ` · ${stop.location.lat.toFixed(5)}, ${stop.location.lng.toFixed(5)}`}
      </p>
      <fieldset>
        <legend>Unlock zone</legend>
        <label>
          <input
            type="radio"
            name="shape"
            checked={!polygon}
            onChange={() => dispatch({ type: 'use-circle', id: stop.id })}
          />{' '}
          Circle
        </label>
        <label>
          <input
            type="radio"
            name="shape"
            checked={polygon}
            onChange={() => dispatch({ type: 'set-tool', tool: 'draw-zone' })}
          />{' '}
          Polygon
        </label>
        {polygon ? (
          <p>
            {corners} corners. Drag the corner handles on the map to adjust, or{' '}
            <button onClick={() => dispatch({ type: 'set-tool', tool: 'draw-zone' })}>
              redraw
            </button>
            .
          </p>
        ) : (
          <>
            <label>
              <input
                type="checkbox"
                checked={inherits}
                onChange={(e) =>
                  dispatch({
                    type: 'set-radius',
                    id: stop.id,
                    radius: e.target.checked ? null : radius,
                  })
                }
              />{' '}
              Use map default ({defaultRadius(doc)} m)
            </label>
            <label>
              Radius (m){' '}
              <input
                type="number"
                min={RADIUS_MIN}
                max={RADIUS_MAX}
                step={5}
                value={radius}
                onChange={(e) => {
                  const v = e.target.valueAsNumber
                  if (!Number.isNaN(v)) dispatch({ type: 'set-radius', id: stop.id, radius: v })
                }}
              />
            </label>
            <input
              type="range"
              aria-label="Radius slider"
              min={RADIUS_MIN}
              max={RADIUS_MAX}
              step={5}
              value={radius}
              onChange={(e) =>
                dispatch({ type: 'set-radius', id: stop.id, radius: e.target.valueAsNumber })
              }
            />
          </>
        )}
      </fieldset>
      {props.children}
      <button className="danger" onClick={() => dispatch({ type: 'remove-stop', id: stop.id })}>
        Delete stop
      </button>
    </section>
  )
}

/** Live schema check of the draft; after a save, the server's report too. */
function Readiness({ doc, report }: { doc: Draft; report: ValidationReport | undefined }) {
  const issues = useMemo(() => validateMap(doc), [doc])
  const all = [
    ...new Map(
      [...issues, ...(report?.issues ?? [])].map((i) => [`${i.path}:${i.message}`, i]),
    ).entries(),
  ]
  return (
    <details className="panel">
      <summary>
        Ready to publish?{' '}
        {all.length === 0 ? (
          <span className="good">Yes</span>
        ) : (
          <span className="bad">
            {all.length} {all.length === 1 ? 'issue' : 'issues'}
          </span>
        )}
      </summary>
      <ul>
        {all.map(([key, i]) => (
          <li key={key}>
            <code>{i.path || '/'}</code> {i.message}
          </li>
        ))}
      </ul>
    </details>
  )
}
