// Map-wide rules: scoring, check-in, teams and movement policy. Unset fields show the value
// the apps will use as a placeholder; edits are the pure functions in ./rules.
import type { Draft } from '../canvas/types'
import { Check, NumberField, Select } from '../fields'
import {
  type Activity,
  type CheckinRule,
  type Escalation,
  type MovementAction,
  type MovementRule,
  type TieBreaker,
  ACTIVITIES,
  DEFAULTS,
  MAX_MOVEMENT_RULES,
  TEAM_SIZE_MAX,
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
} from './rules'

type EditDoc = (f: (d: Draft) => Draft) => void

const TIE_BREAKERS: readonly (readonly [TieBreaker, string])[] = [
  ['fewest_penalties', 'Fewest penalties'],
  ['earliest_finish', 'Earliest finish'],
]
const CHECKIN_RULES: readonly (readonly [CheckinRule, string])[] = [
  ['all_active_members', 'Every active teammate is nearby'],
  ['any_member', 'Any one teammate arrives'],
  ['quorum', 'A share of the team is nearby'],
]
const ANSWERED_BY = [
  ['any_member', 'One answer counts for the team'],
  ['each_member', 'Every teammate answers'],
] as const
const ACTIVITY_NAMES: Record<Activity, string> = {
  walking: 'Walking',
  running: 'Running',
  cycling: 'Cycling',
  automotive: 'In a car',
  transit: 'On public transit',
  stationary: 'Standing still',
  unknown: 'Unknown movement',
}
const ACTIONS: readonly (readonly [MovementAction, string])[] = [
  ['allow', 'Allow'],
  ['warn', 'Warn the racer'],
  ['time_penalty', 'Add a time penalty'],
  ['disqualify_leaderboard', 'Remove from the leaderboard'],
]
const CONFIDENCE = [
  ['low', 'Low'],
  ['medium', 'Medium'],
  ['high', 'High'],
] as const
const ESCALATIONS: readonly (readonly [Escalation | '', string])[] = [
  ['', 'Nothing more'],
  ['time_penalty', 'A time penalty'],
  ['disqualify_leaderboard', 'Removal from the leaderboard'],
]

export function RulesPanel({ doc, edit }: { doc: Draft; edit: EditDoc }) {
  const rules = rulesOf(doc)
  const s = rules.scoring ?? {}
  const v = rules.verification ?? {}
  const m = v.manual_checkin ?? {}
  const t = rules.team ?? {}
  const mv = rules.movement ?? {}
  const D = DEFAULTS
  const minutes = s.time_limit_seconds == null ? undefined : s.time_limit_seconds / 60
  const skips = s.allow_skip ?? D.scoring.allow_skip
  const manual = m.enabled ?? D.verification.manual_checkin.enabled
  const pins = t.live_pins?.enabled ?? D.team.live_pins.enabled
  const board = s.leaderboard?.enabled ?? D.scoring.leaderboard.enabled
  const list = mv.rules ?? []
  return (
    <>
      <fieldset className="panel">
        <legend>Scoring</legend>
        <NumberField
          label="Time limit (minutes)"
          value={minutes}
          min={5}
          max={1440}
          onChange={(x) =>
            edit((d) => patchScoring(d, { time_limit_seconds: x == null ? undefined : x * 60 }))
          }
        />
        <NumberField
          label="Penalty for a wrong answer (s)"
          value={s.wrong_answer_penalty_seconds}
          fallback={D.scoring.wrong_answer_penalty_seconds}
          min={0}
          onChange={(x) => edit((d) => patchScoring(d, { wrong_answer_penalty_seconds: x }))}
        />
        <NumberField
          label="Penalty for a hint (s)"
          value={s.hint_penalty_seconds}
          fallback={D.scoring.hint_penalty_seconds}
          min={0}
          onChange={(x) => edit((d) => patchScoring(d, { hint_penalty_seconds: x }))}
        />
        <Check
          label="Racers may skip a stop"
          checked={skips}
          onChange={(x) => edit((d) => patchScoring(d, { allow_skip: x }))}
        />
        {skips && (
          <>
            <NumberField
              label="Skips allowed"
              value={s.max_skips}
              fallback={D.scoring.max_skips}
              min={0}
              onChange={(x) => edit((d) => patchScoring(d, { max_skips: x }))}
            />
            <NumberField
              label="Penalty for a skip (s)"
              value={s.skip_penalty_seconds}
              fallback={D.scoring.skip_penalty_seconds}
              min={0}
              onChange={(x) => edit((d) => patchScoring(d, { skip_penalty_seconds: x }))}
            />
          </>
        )}
        <Check
          label="Show a leaderboard"
          checked={board}
          onChange={(x) => edit((d) => patchLeaderboard(d, { enabled: x }))}
        />
        {board && (
          <>
            <Check
              label="Separate boards for solo racers and teams"
              checked={s.leaderboard?.separate_solo_and_team ?? true}
              onChange={(x) => edit((d) => patchLeaderboard(d, { separate_solo_and_team: x }))}
            />
            <Select
              label="Ties go to"
              value={s.leaderboard?.tie_breaker ?? D.scoring.leaderboard.tie_breaker}
              options={TIE_BREAKERS}
              onChange={(x) => edit((d) => patchLeaderboard(d, { tie_breaker: x }))}
            />
          </>
        )}
      </fieldset>

      <fieldset className="panel">
        <legend>Check-in</legend>
        <NumberField
          label="Default unlock radius (m)"
          value={v.geofence_radius_m}
          fallback={D.verification.geofence_radius_m}
          min={20}
          max={300}
          onChange={(x) => edit((d) => patchVerification(d, { geofence_radius_m: x }))}
        />
        <NumberField
          label="Seconds to stay inside"
          value={v.dwell_seconds}
          fallback={D.verification.dwell_seconds}
          min={0}
          max={120}
          onChange={(x) => edit((d) => patchVerification(d, { dwell_seconds: x }))}
        />
        <Check
          label="Racers may start away from the start point"
          checked={rules.allow_remote_start === true}
          onChange={(x) => edit((d) => patchRules(d, { allow_remote_start: x || undefined }))}
        />
        <Check
          label="Allow “I'm here” when GPS fails"
          checked={manual}
          onChange={(x) => edit((d) => patchManualCheckin(d, { enabled: x }))}
        />
        {manual && (
          <>
            <NumberField
              label="Only within (m)"
              value={m.max_distance_m}
              fallback={D.verification.manual_checkin.max_distance_m}
              min={50}
              max={2000}
              onChange={(x) => edit((d) => patchManualCheckin(d, { max_distance_m: x }))}
            />
            <NumberField
              label="Penalty for using it (s)"
              value={s.manual_checkin_penalty_seconds}
              fallback={D.scoring.manual_checkin_penalty_seconds}
              min={0}
              onChange={(x) => edit((d) => patchScoring(d, { manual_checkin_penalty_seconds: x }))}
            />
            <Check
              label="Require a photo"
              checked={m.require_photo === true}
              onChange={(x) => edit((d) => patchManualCheckin(d, { require_photo: x }))}
            />
          </>
        )}
      </fieldset>

      <fieldset className="panel">
        <legend>Teams</legend>
        <NumberField
          label="Smallest team"
          value={t.min_size}
          fallback={D.team.min_size}
          min={1}
          max={TEAM_SIZE_MAX}
          onChange={(x) => edit((d) => patchTeam(d, { min_size: x }))}
        />
        <NumberField
          label="Largest team"
          value={t.max_size}
          fallback={D.team.max_size}
          min={1}
          max={TEAM_SIZE_MAX}
          onChange={(x) => edit((d) => patchTeam(d, { max_size: x }))}
        />
        <Check
          label="Solo racers allowed"
          checked={t.allow_solo ?? D.team.allow_solo}
          onChange={(x) => edit((d) => patchTeam(d, { allow_solo: x }))}
        />
        <Select
          label="A stop unlocks when"
          value={t.checkin_rule ?? D.team.checkin_rule}
          options={CHECKIN_RULES}
          onChange={(x) => edit((d) => patchTeam(d, { checkin_rule: x }))}
        />
        {t.checkin_rule === 'quorum' && (
          <NumberField
            label="Share of the team needed (%)"
            value={t.quorum_fraction == null ? undefined : Math.round(t.quorum_fraction * 100)}
            fallback={50}
            min={1}
            max={100}
            onChange={(x) =>
              edit((d) => patchTeam(d, { quorum_fraction: x == null ? undefined : x / 100 }))
            }
          />
        )}
        {t.checkin_rule !== 'any_member' && (
          <NumberField
            label="Nearby means within (m)"
            value={t.proximity_radius_m}
            fallback={D.team.proximity_radius_m}
            min={10}
            max={500}
            onChange={(x) => edit((d) => patchTeam(d, { proximity_radius_m: x }))}
          />
        )}
        <Select
          label="Challenges"
          value={t.challenge_answered_by ?? D.team.challenge_answered_by}
          options={ANSWERED_BY}
          onChange={(x) => edit((d) => patchTeam(d, { challenge_answered_by: x }))}
        />
        <Check
          label="Teammates see each other on the map"
          checked={pins}
          onChange={(x) => edit((d) => patchLivePins(d, { enabled: x }))}
        />
      </fieldset>

      <fieldset className="panel">
        <legend>Movement</legend>
        <Check
          label="Public transit is allowed"
          checked={mv.public_transit_allowed ?? D.movement.public_transit_allowed}
          onChange={(x) => edit((d) => patchMovement(d, { public_transit_allowed: x }))}
        />
        {list.length === 0 && (
          <p className="muted">No movement rules: racers may travel any way they like.</p>
        )}
        {list.map((r, i) => (
          <MovementRuleEditor key={i} rule={r} index={i} edit={edit} />
        ))}
        {list.length < MAX_MOVEMENT_RULES && (
          <button onClick={() => edit(addMovementRule)}>Add movement rule</button>
        )}
      </fieldset>
    </>
  )
}

function MovementRuleEditor(props: { rule: MovementRule; index: number; edit: EditDoc }) {
  const { rule: r, index: i, edit } = props
  const set = (patch: MovementRule) => edit((d) => patchMovementRule(d, i, patch))
  const escalates = r.action === 'warn' || r.action === 'time_penalty'
  const needsSeconds = r.action === 'time_penalty' || r.escalate_to === 'time_penalty'
  return (
    <div className="rule" role="group" aria-label={`Movement rule ${i + 1}`}>
      <Select
        label="When racers are"
        value={r.activity ?? 'running'}
        options={ACTIVITIES.map((a) => [a, ACTIVITY_NAMES[a]] as const)}
        onChange={(activity) => set({ activity })}
      />
      <Select
        label="Then"
        value={r.action ?? 'warn'}
        options={ACTIONS}
        onChange={(action) => set({ action })}
      />
      {r.action !== 'allow' && (
        <>
          <NumberField
            label="For at least (s)"
            value={r.min_duration_seconds}
            fallback={DEFAULTS.rule.min_duration_seconds}
            min={0}
            max={3600}
            onChange={(x) => set({ min_duration_seconds: x })}
          />
          <NumberField
            label="Faster than (m/s)"
            value={r.min_speed_mps}
            min={0}
            max={70}
            step={0.1}
            hint="blank means any speed"
            onChange={(x) => set({ min_speed_mps: x })}
          />
          <Select
            label="Detection confidence"
            value={r.min_confidence ?? DEFAULTS.rule.min_confidence}
            options={CONFIDENCE}
            onChange={(min_confidence) => set({ min_confidence })}
          />
        </>
      )}
      {escalates && (
        <Select
          label="If it keeps happening"
          value={r.escalate_to ?? ''}
          options={ESCALATIONS}
          onChange={(x) => set({ escalate_to: x || undefined })}
        />
      )}
      {escalates && r.escalate_to && (
        <NumberField
          label="After this many times"
          value={r.max_occurrences_before_escalation}
          min={1}
          onChange={(x) => set({ max_occurrences_before_escalation: x })}
        />
      )}
      {needsSeconds && (
        <NumberField
          label="Penalty (s)"
          value={r.penalty_seconds}
          min={0}
          max={86400}
          onChange={(x) => set({ penalty_seconds: x })}
        />
      )}
      <p className="muted">{describeRule(r)}</p>
      <button
        aria-label={`Remove movement rule ${i + 1}`}
        onClick={() => edit((d) => removeMovementRule(d, i))}
      >
        Remove rule
      </button>
    </div>
  )
}
