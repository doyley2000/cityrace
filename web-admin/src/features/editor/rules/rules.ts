// Pure edits of a draft's `rules`: scoring, check-in verification, teams and movement policy.
// Defaults and bounds mirror contracts/map-schema.json (ScoringRules, VerificationDefaults,
// ManualCheckinPolicy, TeamRules, MovementPolicy, MovementRule).
import type { Draft } from '../canvas/types'
import { patched } from '../stop/content'

export type TieBreaker = 'fewest_penalties' | 'earliest_finish'
export interface Scoring {
  time_limit_seconds?: number
  hint_penalty_seconds?: number
  wrong_answer_penalty_seconds?: number
  skip_penalty_seconds?: number
  manual_checkin_penalty_seconds?: number
  allow_skip?: boolean
  max_skips?: number
  leaderboard?: {
    enabled?: boolean
    separate_solo_and_team?: boolean
    tie_breaker?: TieBreaker
  }
}
export interface ManualCheckin {
  enabled?: boolean
  max_distance_m?: number
  lookback_seconds?: number
  require_photo?: boolean
}
export interface Verification {
  geofence_radius_m?: number
  accuracy_slack_factor?: number
  max_accuracy_slack_m?: number
  dwell_seconds?: number
  manual_checkin?: ManualCheckin
}
export type CheckinRule = 'all_active_members' | 'any_member' | 'quorum'
export interface Team {
  allow_solo?: boolean
  min_size?: number
  max_size?: number
  checkin_rule?: CheckinRule
  proximity_radius_m?: number
  quorum_fraction?: number
  active_member_timeout_seconds?: number
  challenge_answered_by?: 'any_member' | 'each_member'
  live_pins?: { enabled?: boolean; min_interval_seconds?: number }
}
export const ACTIVITIES = [
  'walking',
  'running',
  'cycling',
  'automotive',
  'transit',
  'stationary',
  'unknown',
] as const
export type Activity = (typeof ACTIVITIES)[number]
export type MovementAction = 'allow' | 'warn' | 'time_penalty' | 'disqualify_leaderboard'
export type Escalation = 'time_penalty' | 'disqualify_leaderboard'
export interface MovementRule {
  activity?: Activity
  action?: MovementAction
  min_confidence?: 'low' | 'medium' | 'high'
  min_duration_seconds?: number
  min_speed_mps?: number
  penalty_seconds?: number
  max_occurrences_before_escalation?: number
  escalate_to?: Escalation
}
export interface Movement {
  public_transit_allowed?: boolean
  rules?: MovementRule[]
}
export interface Rules {
  allow_remote_start?: boolean
  scoring?: Scoring
  verification?: Verification
  team?: Team
  movement?: Movement
  [key: string]: unknown
}

/** Schema defaults: what the apps use when the draft leaves a field out. */
export const DEFAULTS = {
  scoring: {
    /** No schema default: new maps start at two hours. */
    time_limit_seconds: 7200,
    hint_penalty_seconds: 120,
    wrong_answer_penalty_seconds: 30,
    skip_penalty_seconds: 600,
    manual_checkin_penalty_seconds: 0,
    allow_skip: true,
    max_skips: 1,
    leaderboard: {
      enabled: true,
      separate_solo_and_team: true,
      tie_breaker: 'fewest_penalties' as TieBreaker,
    },
  },
  verification: {
    geofence_radius_m: 60,
    accuracy_slack_factor: 0.5,
    max_accuracy_slack_m: 40,
    dwell_seconds: 5,
    manual_checkin: {
      enabled: true,
      max_distance_m: 300,
      lookback_seconds: 120,
      require_photo: false,
    },
  },
  team: {
    allow_solo: true,
    min_size: 1,
    max_size: 6,
    checkin_rule: 'all_active_members' as CheckinRule,
    proximity_radius_m: 100,
    quorum_fraction: 0.5,
    active_member_timeout_seconds: 600,
    challenge_answered_by: 'any_member' as const,
    live_pins: { enabled: true, min_interval_seconds: 5 },
  },
  movement: { public_transit_allowed: true },
  rule: { min_confidence: 'medium' as const, min_duration_seconds: 60, penalty_seconds: 120 },
}
export const MAX_MOVEMENT_RULES = 10
export const TEAM_SIZE_MAX = 10

export const rulesOf = (doc: Draft): Rules => (doc.rules as Rules | undefined) ?? {}

/**
 * The four required rule sections with their required fields, for a draft that has none yet.
 * Existing values always win.
 */
export function withRequiredRules(doc: Draft): Draft {
  const r = rulesOf(doc)
  const rules: Rules = {
    ...r,
    scoring: { time_limit_seconds: DEFAULTS.scoring.time_limit_seconds, ...r.scoring },
    verification: {
      geofence_radius_m: DEFAULTS.verification.geofence_radius_m,
      ...r.verification,
    },
    team: { checkin_rule: DEFAULTS.team.checkin_rule, ...r.team },
    movement: { ...r.movement, rules: r.movement?.rules ?? [] },
  }
  return { ...doc, rules } as Draft
}

const clamp = (x: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, x))

function setRules(doc: Draft, rules: Rules): Draft {
  return { ...withRequiredRules(doc), rules } as Draft
}

function section<K extends 'scoring' | 'verification' | 'team' | 'movement'>(
  doc: Draft,
  key: K,
  patch: Partial<NonNullable<Rules[K]>>,
): Draft {
  const rules = rulesOf(withRequiredRules(doc))
  return setRules(doc, { ...rules, [key]: patched(rules[key], patch) })
}

export function patchRules(doc: Draft, patch: Pick<Rules, 'allow_remote_start'>): Draft {
  return setRules(doc, patched(rulesOf(withRequiredRules(doc)), patch))
}

export function patchScoring(doc: Draft, patch: Scoring): Draft {
  const p = { ...patch }
  if (p.time_limit_seconds !== undefined) p.time_limit_seconds = Math.round(p.time_limit_seconds)
  return section(doc, 'scoring', p)
}

export function patchLeaderboard(doc: Draft, patch: NonNullable<Scoring['leaderboard']>): Draft {
  const old = rulesOf(doc).scoring?.leaderboard
  return section(doc, 'scoring', { leaderboard: patched(old, patch) })
}

export function patchVerification(doc: Draft, patch: Verification): Draft {
  return section(doc, 'verification', patch)
}

export function patchManualCheckin(doc: Draft, patch: ManualCheckin): Draft {
  const old = rulesOf(doc).verification?.manual_checkin
  return section(doc, 'verification', { manual_checkin: patched(old, patch) })
}

/**
 * Team edits keep the pair of sizes consistent (min never above max) and drop the quorum
 * fraction when the check-in rule is not quorum.
 */
export function patchTeam(doc: Draft, patch: Team): Draft {
  const old = rulesOf(doc).team ?? {}
  const p = { ...patch }
  const min = p.min_size ?? old.min_size ?? DEFAULTS.team.min_size
  const max = p.max_size ?? old.max_size ?? DEFAULTS.team.max_size
  if (p.min_size !== undefined) {
    p.min_size = clamp(Math.round(p.min_size), 1, TEAM_SIZE_MAX)
    if (p.min_size > max) p.max_size = p.min_size
  }
  if (p.max_size !== undefined && patch.max_size !== undefined) {
    p.max_size = clamp(Math.round(p.max_size), 1, TEAM_SIZE_MAX)
    if (p.max_size < min) p.min_size = p.max_size
  }
  if ((p.min_size ?? min) > 1) p.allow_solo = false
  const rule = p.checkin_rule ?? old.checkin_rule
  if (p.checkin_rule && rule !== 'quorum') p.quorum_fraction = undefined
  if (p.checkin_rule === 'quorum' && old.quorum_fraction === undefined) {
    p.quorum_fraction = DEFAULTS.team.quorum_fraction
  }
  return section(doc, 'team', p)
}

export function patchLivePins(doc: Draft, patch: NonNullable<Team['live_pins']>): Draft {
  const old = rulesOf(doc).team?.live_pins
  return section(doc, 'team', { live_pins: patched(old, patch) })
}

export function patchMovement(doc: Draft, patch: Pick<Movement, 'public_transit_allowed'>): Draft {
  return section(doc, 'movement', patch)
}

const movementRules = (doc: Draft): MovementRule[] => rulesOf(doc).movement?.rules ?? []

function setMovementRules(doc: Draft, list: MovementRule[]): Draft {
  const rules = rulesOf(withRequiredRules(doc))
  // Not patched(): an empty rules array is required, not removed.
  return setRules(doc, { ...rules, movement: { ...rules.movement, rules: list } })
}

/** Adds a rule for the first activity that has none yet (running first: the usual ask). */
export function addMovementRule(doc: Draft): Draft {
  const list = movementRules(doc)
  if (list.length >= MAX_MOVEMENT_RULES) return doc
  const taken = new Set(list.map((r) => r.activity))
  const order: Activity[] = ['running', 'cycling', 'automotive', 'transit', 'walking']
  const activity = order.find((a) => !taken.has(a)) ?? 'running'
  return setMovementRules(doc, [...list, { activity, action: 'warn' }])
}

/**
 * Edits one movement rule and keeps it valid: a time penalty (now or on escalation) needs its
 * seconds, so they are filled with the default and dropped when nothing uses them; escalation
 * needs a count; allowed movement and outright disqualification have nothing to escalate.
 */
export function patchMovementRule(doc: Draft, index: number, patch: MovementRule): Draft {
  const list = movementRules(doc)
  const old = list[index]
  if (!old) return doc
  const r: MovementRule = patched(old, patch)
  if (r.action === 'allow' || r.action === 'disqualify_leaderboard') delete r.escalate_to
  if (!r.escalate_to) delete r.max_occurrences_before_escalation
  else r.max_occurrences_before_escalation ??= 3
  if (r.action === 'time_penalty' || r.escalate_to === 'time_penalty') {
    r.penalty_seconds ??= DEFAULTS.rule.penalty_seconds
  } else {
    delete r.penalty_seconds
  }
  return setMovementRules(
    doc,
    list.map((x, i) => (i === index ? r : x)),
  )
}

export function removeMovementRule(doc: Draft, index: number): Draft {
  const list = movementRules(doc)
  if (!list[index]) return doc
  return setMovementRules(
    doc,
    list.filter((_, i) => i !== index),
  )
}

/** One-line plain-English reading of a movement rule, shown under each rule. */
export function describeRule(r: MovementRule): string {
  const secs = r.min_duration_seconds ?? DEFAULTS.rule.min_duration_seconds
  const speed = r.min_speed_mps != null ? ` faster than ${r.min_speed_mps} m/s` : ''
  const what = `${r.activity ?? 'movement'}${speed} for ${secs} s or more`
  const penalty = `adds ${r.penalty_seconds ?? 0} s`
  const outcome: Record<MovementAction, string> = {
    allow: 'is allowed',
    warn: 'shows a warning',
    time_penalty: penalty,
    disqualify_leaderboard: 'removes the race from the leaderboard',
  }
  let text = `${what[0]?.toUpperCase()}${what.slice(1)} ${outcome[r.action ?? 'warn']}`
  if (r.escalate_to && r.max_occurrences_before_escalation) {
    const then = r.escalate_to === 'time_penalty' ? penalty : outcome.disqualify_leaderboard
    text += `; after ${r.max_occurrences_before_escalation} times it ${then}`
  }
  return `${text}.`
}
