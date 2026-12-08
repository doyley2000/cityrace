import { fireEvent, screen, within } from '@testing-library/react'
import { setSession } from '../../../auth/session'
import { json, mockApi, renderAt, tokens } from '../../../test/render'

vi.mock('../canvas/MapCanvas', () => ({ MapCanvas: () => <div data-testid="map-canvas" /> }))

const withEtag = (body: unknown, etag: string) => {
  const r = json(body)
  r.headers.set('ETag', etag)
  return r
}

const type = (el: HTMLElement, value: string) => fireEvent.change(el, { target: { value } })

afterEach(() => {
  vi.unstubAllGlobals()
  setSession(null)
})

describe('rules panel', () => {
  it('edits scoring, check-in, team and movement rules and saves them', async () => {
    setSession(tokens())
    const calls = mockApi({
      'GET /v1/admin/maps/harlem-loop': () =>
        withEtag(
          {
            map_id: 'harlem-loop',
            title: 'Harlem Loop',
            city: 'New York City',
            status: 'draft',
            current_version: null,
            draft_has_unpublished_changes: true,
            updated_at: '2026-12-06T10:00:00Z',
            draft: {},
          },
          '"v1"',
        ),
      'PUT /v1/admin/maps/harlem-loop/draft': () =>
        withEtag(
          { saved_at: '2026-12-06T10:01:00Z', validation: { valid: false, issues: [] } },
          '"v2"',
        ),
    })
    renderAt('/maps/harlem-loop')
    await screen.findByRole('heading', { name: 'Harlem Loop' })
    fireEvent.click(screen.getByRole('tab', { name: 'Rules' }))

    const scoring = within(screen.getByRole('group', { name: 'Scoring' }))
    type(scoring.getByLabelText('Time limit (minutes)'), '90')
    type(scoring.getByLabelText(/Penalty for a wrong answer/), '45')
    fireEvent.click(scoring.getByLabelText('Racers may skip a stop'))
    expect(scoring.queryByLabelText('Skips allowed')).not.toBeInTheDocument()
    type(scoring.getByLabelText('Ties go to'), 'earliest_finish')

    const checkin = within(screen.getByRole('group', { name: 'Check-in' }))
    type(checkin.getByLabelText(/Default unlock radius/), '80')
    fireEvent.click(checkin.getByLabelText('Require a photo'))

    const teams = within(screen.getByRole('group', { name: 'Teams' }))
    type(teams.getByLabelText('Smallest team'), '2')
    expect(teams.getByLabelText('Solo racers allowed')).not.toBeChecked()
    type(teams.getByLabelText('A stop unlocks when'), 'quorum')
    type(teams.getByLabelText(/Share of the team needed/), '75')

    const movement = within(screen.getByRole('group', { name: 'Movement' }))
    expect(movement.getByText(/racers may travel any way they like/)).toBeInTheDocument()
    fireEvent.click(movement.getByRole('button', { name: 'Add movement rule' }))
    const rule = within(movement.getByRole('group', { name: 'Movement rule 1' }))
    type(rule.getByLabelText('Then'), 'time_penalty')
    type(rule.getByLabelText(/Penalty/), '90')
    type(rule.getByLabelText(/Faster than/), '2.8')
    expect(
      rule.getByText('Running faster than 2.8 m/s for 60 s or more adds 90 s.'),
    ).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Save draft' }))
    await screen.findByText('All changes saved')
    const put = calls.find((c) => c.method === 'PUT')
    expect(((await put?.clone().json()) as { rules: unknown }).rules).toEqual({
      scoring: {
        time_limit_seconds: 5400,
        wrong_answer_penalty_seconds: 45,
        allow_skip: false,
        leaderboard: { tie_breaker: 'earliest_finish' },
      },
      verification: { geofence_radius_m: 80, manual_checkin: { require_photo: true } },
      team: { checkin_rule: 'quorum', min_size: 2, allow_solo: false, quorum_fraction: 0.75 },
      movement: {
        rules: [
          { activity: 'running', action: 'time_penalty', penalty_seconds: 90, min_speed_mps: 2.8 },
        ],
      },
    })

    fireEvent.click(rule.getByRole('button', { name: 'Remove movement rule 1' }))
    expect(movement.queryByRole('group', { name: 'Movement rule 1' })).not.toBeInTheDocument()
  })
})
