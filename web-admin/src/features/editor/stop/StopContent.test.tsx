import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { setSession } from '../../../auth/session'
import { json, mockApi, problem, renderAt, tokens } from '../../../test/render'
import type { MapCanvasProps } from '../canvas/MapCanvas'

// jsdom has no WebGL, so the MapLibre view is replaced by a stub that exposes its callbacks.
const canvas: { props?: MapCanvasProps } = {}
vi.mock('../canvas/MapCanvas', () => ({
  MapCanvas: (props: MapCanvasProps) => {
    canvas.props = props
    return <div data-testid="map-canvas" />
  },
}))

const map = (draft: object) => ({
  map_id: 'harlem-loop',
  title: 'Harlem Loop',
  city: 'New York City',
  status: 'draft',
  current_version: null,
  draft_has_unpublished_changes: true,
  updated_at: '2026-12-06T10:00:00Z',
  draft,
})

const withEtag = (body: unknown, etag: string) => {
  const r = json(body)
  r.headers.set('ETag', etag)
  return r
}

const draft = {
  map: { default_locale: 'en-US' },
  stops: [
    { id: 'stop-1', title: { 'en-US': 'Apollo Theater' }, location: { lat: 40.81, lng: -73.95 } },
  ],
}

const saved = () =>
  withEtag({ saved_at: '2026-12-06T10:01:00Z', validation: { valid: false, issues: [] } }, '"v2"')

async function open(handlers: Parameters<typeof mockApi>[0] = {}) {
  setSession(tokens())
  const calls = mockApi({
    'GET /v1/admin/maps/harlem-loop': () => withEtag(map(draft), '"v1"'),
    'PUT /v1/admin/maps/harlem-loop/draft': saved,
    ...handlers,
  })
  renderAt('/maps/harlem-loop')
  await screen.findByRole('heading', { name: 'Harlem Loop' })
  return calls
}

async function savedDraft(calls: Request[]) {
  fireEvent.click(screen.getByRole('button', { name: 'Save draft' }))
  await screen.findByText('All changes saved')
  const put = calls.filter((c) => c.method === 'PUT' && c.url.endsWith('/draft')).pop()
  return (await put?.clone().json()) as { stops: Record<string, unknown>[]; assets?: unknown[] }
}

/** The "Add ..." buttons of a collapsible section, found by its summary text. */
function section(panel: ReturnType<typeof within>, summary: string) {
  const details = panel.getByText(summary).closest('details')
  if (!details) throw new Error(`no section ${summary}`)
  return within(details)
}

const type = (el: HTMLElement, value: string) => fireEvent.change(el, { target: { value } })

afterEach(() => {
  vi.unstubAllGlobals()
  setSession(null)
  canvas.props = undefined
})

describe('stop content editor', () => {
  it('edits details, a multiple-choice challenge, cards and hints, and saves them', async () => {
    const calls = await open()
    act(() => canvas.props?.onStopClick('stop-1'))
    const panel = within(screen.getByRole('region', { name: 'Selected stop' }))

    type(panel.getByLabelText('Title'), 'The Apollo')
    type(panel.getByLabelText('Address'), '253 W 125th St')
    type(panel.getByLabelText('Clue that leads here'), 'Where stars are born.')
    fireEvent.click(panel.getByLabelText('Optional stop (not needed to finish)'))
    type(panel.getByLabelText(/Time bonus/), '120')

    type(panel.getByLabelText('Type'), 'question')
    type(panel.getByLabelText('Prompt'), 'What do performers rub for luck?')
    type(panel.getByLabelText('Answered with'), 'multiple_choice')
    type(panel.getByLabelText('Choice 1'), 'A brass plaque')
    type(panel.getByLabelText('Choice 2'), 'The Tree of Hope')
    fireEvent.click(panel.getByLabelText('Choice 2 is correct'))
    type(panel.getByLabelText(/Attempts allowed/), '2')

    fireEvent.click(section(panel, 'On arrival (0)').getByText('Add text'))
    const arrival = within(panel.getByRole('list', { name: 'On arrival cards' }))
    type(arrival.getByLabelText('Heading'), 'Welcome')
    type(arrival.getByLabelText('Text'), 'Open since 1914.')

    fireEvent.click(panel.getByRole('button', { name: 'Add hint' }))
    const hints = within(panel.getByRole('list', { name: 'Hints' }))
    type(hints.getByLabelText('Text'), 'It is on stage right.')
    type(hints.getByLabelText(/Time penalty/), '45')

    const body = await savedDraft(calls)
    expect(body.stops[0]).toEqual({
      id: 'stop-1',
      title: { 'en-US': 'The Apollo' },
      location: { lat: 40.81, lng: -73.95 },
      address: '253 W 125th St',
      approach_clue: 'Where stars are born.',
      optional: true,
      bonus_seconds: 120,
      challenge: {
        type: 'question',
        prompt: 'What do performers rub for luck?',
        answer_format: 'multiple_choice',
        choices: [
          { id: 'choice-1', label: 'A brass plaque' },
          { id: 'choice-2', label: 'The Tree of Hope' },
        ],
        answer: { accepted_answers: ['choice-2'] },
        max_attempts: 2,
      },
      arrival_cards: [{ type: 'text', heading: 'Welcome', body: 'Open since 1914.' }],
      hints: [{ text: 'It is on stage right.', penalty_seconds: 45 }],
    })
  })

  it('takes typed answers one per line and clue lists', async () => {
    const calls = await open()
    act(() => canvas.props?.onStopClick('stop-1'))
    const panel = within(screen.getByRole('region', { name: 'Selected stop' }))
    type(panel.getByLabelText('Type'), 'clue_deduction')
    type(panel.getByLabelText('Prompt'), 'Name the tree.')
    const add = panel.getByLabelText('Add a clue') as HTMLInputElement
    add.value = 'Performers touch it.'
    fireEvent.keyDown(add, { key: 'Enter' })
    expect(panel.getByLabelText('Clue 1')).toHaveValue('Performers touch it.')
    const answers = panel.getByLabelText('Accepted answers, one per line')
    type(answers, 'Tree of Hope\n the tree of hope \n')
    fireEvent.blur(answers)
    fireEvent.click(panel.getByLabelText(/Ignore a leading/))

    const body = await savedDraft(calls)
    expect(body.stops[0]?.challenge).toEqual({
      type: 'clue_deduction',
      prompt: 'Name the tree.',
      clues: ['Performers touch it.'],
      answer: { accepted_answers: ['Tree of Hope', 'the tree of hope'], strip_articles: false },
    })
  })

  it('uploads audio for a card and adds it to the map assets', async () => {
    const uploads: { create?: unknown; put?: Request } = {}
    const calls = await open({
      'POST /v1/admin/assets/uploads': async (req) => {
        uploads.create = await req.json()
        return json(
          {
            upload_id: '0190a000-0000-7000-8000-0000000000aa',
            method: 'PUT',
            url: 'https://storage.test/bucket/key?sig=1',
            headers: { 'Content-Type': 'audio/mp4', 'x-amz-checksum-sha256': 'abc=' },
            expires_at: '2026-12-06T10:15:00Z',
          },
          201,
        )
      },
      'PUT /bucket/key': (req) => {
        uploads.put = req
        return new Response(null, { status: 200 })
      },
      'POST /v1/admin/assets/uploads/0190a000-0000-7000-8000-0000000000aa/complete': () =>
        json({
          id: 'audio-apollo-intro',
          kind: 'audio',
          mime_type: 'audio/mp4',
          storage_key: 'maps/harlem-loop/audio-apollo-intro/x.m4a',
          bytes: 5,
          sha256: 'a'.repeat(64),
          duration_seconds: 42,
        }),
    })
    act(() => canvas.props?.onStopClick('stop-1'))
    const panel = within(screen.getByRole('region', { name: 'Selected stop' }))
    fireEvent.click(section(panel, 'On arrival (0)').getByText('Add audio'))
    const file = new File(['hello'], 'Apollo Intro.m4a', { type: 'audio/x-m4a' })
    fireEvent.change(panel.getByLabelText('Upload an audio file'), { target: { files: [file] } })

    await waitFor(() => expect(panel.getByLabelText('Audio')).toHaveValue('audio-apollo-intro'))
    expect(panel.getByText('audio/mp4 · 5 B · 42 s')).toBeInTheDocument()
    expect(uploads.create).toEqual({
      map_id: 'harlem-loop',
      asset_id: 'audio-apollo-intro',
      kind: 'audio',
      mime_type: 'audio/mp4',
      bytes: 5,
      sha256: '2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824',
    })
    expect(uploads.put?.headers.get('x-amz-checksum-sha256')).toBe('abc=')
    // The storage request carries no API token.
    expect(uploads.put?.headers.get('Authorization')).toBeNull()

    const body = await savedDraft(calls)
    expect(body.assets).toEqual([
      {
        id: 'audio-apollo-intro',
        kind: 'audio',
        mime_type: 'audio/mp4',
        storage_key: 'maps/harlem-loop/audio-apollo-intro/x.m4a',
        bytes: 5,
        sha256: 'a'.repeat(64),
        duration_seconds: 42,
      },
    ])
    expect(body.stops[0]?.arrival_cards).toEqual([
      { type: 'audio', asset_id: 'audio-apollo-intro' },
    ])

    // Removing the card leaves the file unused; the Assets tab offers to drop it.
    fireEvent.click(panel.getByRole('button', { name: 'Remove card 1' }))
    fireEvent.click(screen.getByRole('tab', { name: 'Assets' }))
    const assets = within(screen.getByRole('region', { name: 'Assets' }))
    expect(assets.getByText('Unused')).toBeInTheDocument()
    fireEvent.click(assets.getByRole('button', { name: 'Remove audio-apollo-intro' }))
    expect((await savedDraft(calls)).assets).toEqual([])
  })

  it('explains a refused file and a failed upload without changing the draft', async () => {
    await open({
      'POST /v1/admin/assets/uploads': () =>
        problem(415, 'unsupported_media_type', 'audio/mp4 is not accepted for kind audio'),
    })
    act(() => canvas.props?.onStopClick('stop-1'))
    const panel = within(screen.getByRole('region', { name: 'Selected stop' }))
    fireEvent.click(section(panel, 'On arrival (0)').getByText('Add audio'))
    const input = panel.getByLabelText('Upload an audio file')
    fireEvent.change(input, {
      target: { files: [new File(['x'], 'talk.wav', { type: 'audio/wav' })] },
    })
    expect(await panel.findByRole('alert')).toHaveTextContent('Choose an M4A or MP3 file.')
    fireEvent.change(input, {
      target: { files: [new File(['x'], 'talk.m4a', { type: 'audio/mp4' })] },
    })
    expect(await panel.findByText('audio/mp4 is not accepted for kind audio')).toBeInTheDocument()
    expect(panel.getByLabelText('Audio')).toHaveValue('')
  })

  it('leaves a challenge type it does not know untouched', async () => {
    setSession(tokens())
    const future = {
      type: 'ar_hunt',
      prompt: 'Find the ghost.',
      fallback_challenge: { type: 'photo', prompt: 'Photograph the marquee.' },
    }
    mockApi({
      'GET /v1/admin/maps/harlem-loop': () =>
        withEtag(map({ stops: [{ id: 'stop-1', title: 'Apollo', challenge: future }] }), '"v1"'),
    })
    renderAt('/maps/harlem-loop')
    await screen.findByRole('heading', { name: 'Harlem Loop' })
    fireEvent.click(screen.getByRole('button', { name: /^Apollo/ }))
    expect(screen.getByText(/which this editor cannot change/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Prompt')).not.toBeInTheDocument()
  })
})
