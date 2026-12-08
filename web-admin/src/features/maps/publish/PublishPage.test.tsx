import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { setSession } from '../../../auth/session'
import { json, mockApi, problem, renderAt, tokens } from '../../../test/render'

const withEtag = (body: unknown, etag: string) => {
  const r = json(body)
  r.headers.set('ETag', etag)
  return r
}

const map = (extra: object = {}) => ({
  map_id: 'harlem-loop',
  title: 'Harlem Loop',
  city: 'New York City',
  status: 'published',
  current_version: 2,
  draft_has_unpublished_changes: true,
  updated_at: '2026-12-06T10:00:00Z',
  draft: { stops: [{ id: 'apollo', title: 'Apollo Theater' }] },
  ...extra,
})

const version = (n: number, status: string, extra: object = {}) => ({
  map_id: 'harlem-loop',
  version: n,
  status,
  published_at: `2026-12-0${n}T10:00:00Z`,
  document_sha256: 'a'.repeat(64),
  bundle_bytes: 2 * 1024 * 1024,
  ...extra,
})

const ok = { valid: true, issues: [] }

afterEach(() => {
  vi.unstubAllGlobals()
  setSession(null)
})

describe('publish page', () => {
  it('shows what blocks publishing and keeps the button off', async () => {
    setSession(tokens())
    mockApi({
      'GET /v1/admin/maps/harlem-loop': () => withEtag(map(), '"v7"'),
      'POST /v1/admin/maps/harlem-loop/validate': () =>
        json({
          valid: false,
          issues: [
            { path: '/assets/0', message: 'file is never used', severity: 'warning' },
            {
              path: '/stops/0/challenge',
              message: 'a stop needs a challenge',
              severity: 'error',
              rule: 'required',
            },
          ],
        }),
      'GET /v1/admin/maps/harlem-loop/versions': () => json({ items: [] }),
    })
    renderAt('/maps/harlem-loop/publish')
    expect(
      await screen.findByText('1 problem to fix before publishing and 1 warning.'),
    ).toBeVisible()
    const items = within(screen.getByRole('list', { name: 'Issues' })).getAllByRole('listitem')
    expect(items.map((li) => li.textContent)).toEqual([
      'Fix Stop 1 (Apollo Theater) › challenge: a stop needs a challenge',
      'Warning Assets 1: file is never used',
    ])
    expect(await screen.findByRole('button', { name: 'Publish version 1' })).toBeDisabled()
    expect(screen.getByText('Nothing published yet.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to the editor' })).toHaveAttribute(
      'href',
      '/maps/harlem-loop',
    )
  })

  it('publishes after a confirmation, with If-Match, notes and make_current', async () => {
    setSession(tokens())
    let published = false
    const calls = mockApi({
      'GET /v1/admin/maps/harlem-loop': () =>
        published
          ? withEtag(map({ current_version: 3, draft_has_unpublished_changes: false }), '"v8"')
          : withEtag(map(), '"v7"'),
      'POST /v1/admin/maps/harlem-loop/validate': () => json(ok),
      'GET /v1/admin/maps/harlem-loop/versions': () =>
        json({
          items: published
            ? [version(3, 'published'), version(2, 'current'), version(1, 'retired')]
            : [version(2, 'current'), version(1, 'retired')],
        }),
      'POST /v1/admin/maps/harlem-loop/publish': () => {
        published = true
        return json(version(3, 'published'), 201)
      },
    })
    renderAt('/maps/harlem-loop/publish')
    expect(await screen.findByText('The draft is ready to publish.')).toBeVisible()
    fireEvent.change(screen.getByLabelText('Release notes (optional)'), {
      target: { value: '  Fixed the Apollo clue.  ' },
    })
    fireEvent.click(screen.getByLabelText('Offer this version to players straight away'))
    fireEvent.click(await screen.findByRole('button', { name: 'Publish version 3' }))
    // Nothing is sent until the editor confirms.
    expect(calls.some((c) => c.url.endsWith('/publish') && c.method === 'POST')).toBe(false)
    expect(screen.getByText(/cannot be edited or deleted/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Confirm publish' }))

    expect(await screen.findByText(/Published version 3\./)).toHaveTextContent(
      'It is not offered to players until you make it current.',
    )
    const post = calls.find((c) => c.url.endsWith('/publish') && c.method === 'POST')
    expect(post?.headers.get('If-Match')).toBe('"v7"')
    expect(await post?.clone().json()).toEqual({
      make_current: false,
      release_notes: 'Fixed the Apollo clue.',
    })
    // The page reloads the map and the history.
    expect(
      await screen.findByText('The draft has no changes since the last published version.'),
    ).toBeInTheDocument()
    const rows = within(screen.getByRole('region', { name: 'Versions' })).getAllByRole('row')
    expect(rows).toHaveLength(4)
    expect(rows[1]).toHaveTextContent('Published, not offered')
    expect(await screen.findByRole('button', { name: 'Publish version 4' })).toBeInTheDocument()
  })

  it('explains a draft that changed and a publish the server refuses', async () => {
    setSession(tokens())
    let attempt = 0
    mockApi({
      'GET /v1/admin/maps/harlem-loop': () => withEtag(map(), attempt === 0 ? '"v7"' : '"v8"'),
      'POST /v1/admin/maps/harlem-loop/validate': () => json(ok),
      'GET /v1/admin/maps/harlem-loop/versions': () => json({ items: [version(2, 'current')] }),
      'POST /v1/admin/maps/harlem-loop/publish': () => {
        attempt++
        if (attempt === 1) return problem(412, 'precondition_failed', 'etag mismatch')
        return json(
          {
            type: 'about:blank',
            title: 'Unprocessable',
            status: 422,
            code: 'asset_not_uploaded',
            detail: 'Some assets have not been uploaded.',
            errors: [
              { path: '/assets/0', message: 'audio-intro has no uploaded file', severity: 'error' },
            ],
          },
          422,
        )
      },
    })
    renderAt('/maps/harlem-loop/publish')
    fireEvent.click(await screen.findByRole('button', { name: 'Publish version 3' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirm publish' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'The draft was saved again after this check.',
    )
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Publish version 3' })).toBeEnabled(),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Publish version 3' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirm publish' }))
    const alert = await screen.findByText('Some assets have not been uploaded.')
    expect(alert.closest('[role=alert]')).toHaveTextContent(
      'Fix Assets 1: audio-intro has no uploaded file',
    )
  })

  it('makes a version current and retires one after a confirmation', async () => {
    setSession(tokens())
    const items = [version(2, 'current', { release_notes: 'Second' }), version(1, 'retired')]
    const sent: unknown[] = []
    const calls = mockApi({
      'GET /v1/admin/maps/harlem-loop': () => withEtag(map(), '"v7"'),
      'POST /v1/admin/maps/harlem-loop/validate': () => json(ok),
      'GET /v1/admin/maps/harlem-loop/versions': () => json({ items }),
      'PATCH /v1/admin/maps/harlem-loop/versions/1': async (req) => {
        const { status } = (await req.json()) as { status: string }
        sent.push({ status })
        items[0] = version(2, 'published', { release_notes: 'Second' })
        items[1] = version(1, status)
        return json(items[1])
      },
      'PATCH /v1/admin/maps/harlem-loop/versions/2': () =>
        problem(409, 'conflict', 'Races are running on this version.'),
    })
    renderAt('/maps/harlem-loop/publish')
    const table = within(await screen.findByRole('table'))
    expect(table.getByText('Second')).toBeInTheDocument()
    expect(table.getByText('2.0 MB', { selector: 'tr:nth-child(1) td' })).toBeInTheDocument()
    expect(table.queryByRole('button', { name: 'Make version 2 current' })).not.toBeInTheDocument()
    expect(table.queryByRole('button', { name: 'Retire version 1' })).not.toBeInTheDocument()

    fireEvent.click(table.getByRole('button', { name: 'Make version 1 current' }))
    await waitFor(() => expect(table.getAllByRole('row')[2]).toHaveTextContent('Current'))
    expect(table.getAllByRole('row')[1]).toHaveTextContent('Published, not offered')
    expect(sent).toEqual([{ status: 'current' }])

    // Retiring asks first, and can be cancelled.
    fireEvent.click(table.getByRole('button', { name: 'Retire version 2' }))
    fireEvent.click(table.getByRole('button', { name: 'Cancel' }))
    expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(1)
    fireEvent.click(table.getByRole('button', { name: 'Retire version 2' }))
    fireEvent.click(table.getByRole('button', { name: 'Confirm retire' }))
    expect(await screen.findByText('Races are running on this version.')).toBeInTheDocument()

    // Retiring the current version warns that the map leaves the catalogue.
    fireEvent.click(table.getByRole('button', { name: 'Retire version 1' }))
    expect(table.getByText(/Players will not be able to start this map/)).toBeInTheDocument()
  })

  it('reports a map that cannot be loaded', async () => {
    setSession(tokens())
    mockApi({
      'GET /v1/admin/maps/nope': () => problem(404, 'not_found', 'No such map.'),
    })
    renderAt('/maps/nope/publish')
    expect(await screen.findByRole('alert')).toHaveTextContent('No such map.')
  })
})
