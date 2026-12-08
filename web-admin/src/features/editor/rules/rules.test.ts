import { validateMap } from '../../../lib/schema'
import seed from '../../../../../docs/seed-maps/nyc-midtown-to-the-park.json'
import type { Draft } from '../canvas/types'
import {
  DEFAULTS,
  addMovementRule,
  describeRule,
  patchLeaderboard,
  patchLivePins,
  patchManualCheckin,
  patchMovement,
  patchMovementRule,
  patchRules,
  patchScoring,
  patchTeam,
  patchVerification,
  removeMovementRule,
  rulesOf,
  withRequiredRules,
} from './rules'

const empty: Draft = {}

describe('required rules', () => {
  it('fills the four required sections and never overwrites what is there', () => {
    expect(rulesOf(withRequiredRules(empty))).toEqual({
      scoring: { time_limit_seconds: 7200 },
      verification: { geofence_radius_m: 60 },
      team: { checkin_rule: 'all_active_members' },
      movement: { rules: [] },
    })
    const doc = {
      rules: { scoring: { time_limit_seconds: 900 }, verification: { geofence_radius_m: 45 } },
    } as Draft
    expect(rulesOf(withRequiredRules(doc)).scoring).toEqual({ time_limit_seconds: 900 })
    expect(rulesOf(withRequiredRules(doc)).verification).toEqual({ geofence_radius_m: 45 })
  })

  it('makes the seed map minus its rules valid again', () => {
    const rest = Object.fromEntries(Object.entries(seed).filter(([k]) => k !== 'rules')) as Draft
    expect(validateMap(rest).length).toBeGreaterThan(0)
    expect(validateMap(withRequiredRules(rest))).toEqual([])
  })
})

describe('scoring', () => {
  it('sets and clears fields; the first edit creates the required sections', () => {
    let d = patchScoring(empty, { wrong_answer_penalty_seconds: 45, time_limit_seconds: 5400.4 })
    expect(rulesOf(d).scoring).toEqual({
      time_limit_seconds: 5400,
      wrong_answer_penalty_seconds: 45,
    })
    expect(rulesOf(d).movement).toEqual({ rules: [] })
    d = patchScoring(d, { wrong_answer_penalty_seconds: undefined, allow_skip: false })
    expect(rulesOf(d).scoring).toEqual({ time_limit_seconds: 5400, allow_skip: false })
  })

  it('edits the leaderboard options together', () => {
    let d = patchLeaderboard(empty, { tie_breaker: 'earliest_finish' })
    d = patchLeaderboard(d, { enabled: false })
    expect(rulesOf(d).scoring?.leaderboard).toEqual({
      tie_breaker: 'earliest_finish',
      enabled: false,
    })
  })
})

describe('check-in', () => {
  it('edits verification, manual check-in and remote start', () => {
    let d = patchVerification(empty, { geofence_radius_m: 80, dwell_seconds: 10 })
    d = patchManualCheckin(d, { enabled: true, max_distance_m: 500 })
    d = patchManualCheckin(d, { require_photo: true })
    d = patchRules(d, { allow_remote_start: true })
    expect(rulesOf(d).verification).toEqual({
      geofence_radius_m: 80,
      dwell_seconds: 10,
      manual_checkin: { enabled: true, max_distance_m: 500, require_photo: true },
    })
    expect(rulesOf(d).allow_remote_start).toBe(true)
    d = patchRules(d, { allow_remote_start: undefined })
    expect('allow_remote_start' in rulesOf(d)).toBe(false)
  })
})

describe('teams', () => {
  it('keeps the smallest team at or below the largest', () => {
    let d = patchTeam(empty, { max_size: 4 })
    d = patchTeam(d, { min_size: 5 })
    expect(rulesOf(d).team).toMatchObject({ min_size: 5, max_size: 5, allow_solo: false })
    d = patchTeam(d, { max_size: 2 })
    expect(rulesOf(d).team).toMatchObject({ min_size: 2, max_size: 2 })
    d = patchTeam(d, { max_size: 40 })
    expect(rulesOf(d).team?.max_size).toBe(10)
    d = patchTeam(d, { min_size: 0 })
    expect(rulesOf(d).team?.min_size).toBe(1)
  })

  it('gives quorum a share and drops it for the other rules', () => {
    let d = patchTeam(empty, { checkin_rule: 'quorum' })
    expect(rulesOf(d).team).toEqual({ checkin_rule: 'quorum', quorum_fraction: 0.5 })
    d = patchTeam(d, { quorum_fraction: 0.75 })
    d = patchTeam(d, { checkin_rule: 'quorum' })
    expect(rulesOf(d).team?.quorum_fraction).toBe(0.75)
    d = patchTeam(d, { checkin_rule: 'any_member' })
    expect(rulesOf(d).team).toEqual({ checkin_rule: 'any_member' })
  })

  it('edits live pins', () => {
    const d = patchLivePins(patchLivePins(empty, { enabled: false }), { min_interval_seconds: 10 })
    expect(rulesOf(d).team?.live_pins).toEqual({ enabled: false, min_interval_seconds: 10 })
  })
})

describe('movement', () => {
  it('adds a rule for the next activity without one', () => {
    let d = addMovementRule(empty)
    d = addMovementRule(d)
    expect(rulesOf(d).movement?.rules).toEqual([
      { activity: 'running', action: 'warn' },
      { activity: 'cycling', action: 'warn' },
    ])
    for (let i = 0; i < 12; i++) d = addMovementRule(d)
    expect(rulesOf(d).movement?.rules).toHaveLength(10)
  })

  it('fills penalty seconds when a time penalty needs them and drops them otherwise', () => {
    let d = addMovementRule(empty)
    d = patchMovementRule(d, 0, { action: 'time_penalty' })
    expect(rulesOf(d).movement?.rules?.[0]).toEqual({
      activity: 'running',
      action: 'time_penalty',
      penalty_seconds: DEFAULTS.rule.penalty_seconds,
    })
    d = patchMovementRule(d, 0, { penalty_seconds: 300 })
    d = patchMovementRule(d, 0, { action: 'warn' })
    expect(rulesOf(d).movement?.rules?.[0]).toEqual({ activity: 'running', action: 'warn' })
  })

  it('pairs escalation with a count, and drops both where they make no sense', () => {
    let d = addMovementRule(empty)
    d = patchMovementRule(d, 0, { escalate_to: 'time_penalty' })
    expect(rulesOf(d).movement?.rules?.[0]).toEqual({
      activity: 'running',
      action: 'warn',
      escalate_to: 'time_penalty',
      max_occurrences_before_escalation: 3,
      penalty_seconds: 120,
    })
    d = patchMovementRule(d, 0, { max_occurrences_before_escalation: 5 })
    d = patchMovementRule(d, 0, { escalate_to: 'disqualify_leaderboard' })
    expect(rulesOf(d).movement?.rules?.[0]).toEqual({
      activity: 'running',
      action: 'warn',
      escalate_to: 'disqualify_leaderboard',
      max_occurrences_before_escalation: 5,
    })
    d = patchMovementRule(d, 0, { action: 'disqualify_leaderboard' })
    expect(rulesOf(d).movement?.rules?.[0]).toEqual({
      activity: 'running',
      action: 'disqualify_leaderboard',
    })
    d = patchMovementRule(d, 0, { action: 'warn', escalate_to: 'time_penalty' })
    d = patchMovementRule(d, 0, { escalate_to: undefined })
    expect(rulesOf(d).movement?.rules?.[0]).toEqual({ activity: 'running', action: 'warn' })
    expect(patchMovementRule(d, 4, { action: 'allow' })).toBe(d)
  })

  it('removes rules but keeps the required empty list', () => {
    let d = patchMovement(addMovementRule(empty), { public_transit_allowed: false })
    expect(removeMovementRule(d, 3)).toBe(d)
    d = removeMovementRule(d, 0)
    expect(rulesOf(d).movement).toEqual({ public_transit_allowed: false, rules: [] })
  })

  it('describes a rule in plain words', () => {
    expect(describeRule({ activity: 'cycling', action: 'disqualify_leaderboard' })).toBe(
      'Cycling for 60 s or more removes the race from the leaderboard.',
    )
    expect(
      describeRule({
        activity: 'running',
        action: 'time_penalty',
        min_duration_seconds: 45,
        min_speed_mps: 2.8,
        penalty_seconds: 120,
        max_occurrences_before_escalation: 5,
        escalate_to: 'disqualify_leaderboard',
      }),
    ).toBe(
      'Running faster than 2.8 m/s for 45 s or more adds 120 s; after 5 times it removes the race from the leaderboard.',
    )
    expect(
      describeRule({
        action: 'warn',
        escalate_to: 'time_penalty',
        max_occurrences_before_escalation: 2,
        penalty_seconds: 30,
      }),
    ).toBe('Movement for 60 s or more shows a warning; after 2 times it adds 30 s.')
    expect(describeRule({ activity: 'transit', action: 'allow' })).toBe(
      'Transit for 60 s or more is allowed.',
    )
    expect(describeRule({ activity: 'walking' })).toBe('Walking for 60 s or more shows a warning.')
    expect(describeRule({ activity: 'running', action: 'time_penalty' })).toBe(
      'Running for 60 s or more adds 0 s.',
    )
  })

  it('every edit of the seed rules still passes the schema', () => {
    let d = seed as unknown as Draft
    d = patchScoring(d, { skip_penalty_seconds: 300 })
    d = patchTeam(d, { checkin_rule: 'quorum' })
    d = patchMovementRule(addMovementRule(d), 3, { action: 'time_penalty' })
    d = patchMovementRule(d, 2, { escalate_to: 'time_penalty' })
    expect(validateMap(d)).toEqual([])
  })
})
