// The selected stop's content: details, cards shown on arrival and completion, the challenge
// with its answers, and hints. All edits are the pure functions in ./content.
import { AssetField } from '../../assets/AssetField'
import { type Asset, upsertAsset } from '../../assets/manifest'
import type { Draft, Stop } from '../canvas/types'
import { Check, NumberField, Select, TextField } from '../fields'
import {
  type AnswerFormat,
  type Card,
  type CardList,
  type CardType,
  type Challenge,
  type ChallengeType,
  CHALLENGE_TYPES,
  MAX_CARDS,
  MAX_CHOICES,
  MAX_CLUES,
  MAX_HINTS,
  MIN_CHOICES,
  addCard,
  addChoice,
  addClue,
  addHint,
  cardsOf,
  challengeOf,
  hintsOf,
  localeOf,
  moveCard,
  onStop,
  parseAnswers,
  patchAnswer,
  patchChallenge,
  readText,
  removeCard,
  removeChoice,
  removeHint,
  setAnswerFormat,
  setAnswers,
  setChallengeType,
  setChoiceLabel,
  setClue,
  setCorrectChoice,
  setStopField,
  updateCard,
  updateHint,
  writeText,
} from './content'
import './stop.css'

type EditDoc = (f: (d: Draft) => Draft) => void

interface Ctx {
  doc: Draft
  stop: Stop
  mapId: string
  locale: string
  /** Applies an edit to this stop. */
  on: (f: (s: Stop) => Stop) => void
  /** Applies an edit to this stop after adding an uploaded asset to the manifest. */
  onWithAsset: (uploaded: Asset | undefined, f: (s: Stop) => Stop) => void
}

const CARD_NAMES: Record<CardType, string> = { text: 'Text', audio: 'Audio', image: 'Image' }
const TYPE_NAMES: Record<ChallengeType, string> = {
  question: 'Question',
  photo: 'Photo',
  clue_deduction: 'Clue deduction',
}

export function StopContent(props: { doc: Draft; stop: Stop; mapId: string; edit: EditDoc }) {
  const { doc, stop, mapId, edit } = props
  const locale = localeOf(doc)
  const ctx: Ctx = {
    doc,
    stop,
    mapId,
    locale,
    on: (f) => edit(onStop(stop.id, f)),
    onWithAsset: (uploaded, f) =>
      edit((d) => onStop(stop.id, f)(uploaded ? upsertAsset(d, uploaded) : d)),
  }
  const text = (key: string) => readText(locale, stop[key])
  const setText = (key: string) => (value: string) =>
    ctx.on((s) => setStopField(s, key, writeText(locale, s[key], value)))
  return (
    <>
      <details className="section" open>
        <summary>Details</summary>
        <TextField label="Title" value={text('title')} onChange={setText('title')} />
        <TextField
          label="Address"
          value={typeof stop.address === 'string' ? stop.address : ''}
          maxLength={200}
          onChange={(v) => ctx.on((s) => setStopField(s, 'address', v))}
        />
        <TextField
          label="Clue that leads here"
          multiline
          value={text('approach_clue')}
          onChange={setText('approach_clue')}
        />
        <Check
          label="Optional stop (not needed to finish)"
          checked={stop.optional === true}
          onChange={(v) =>
            ctx.on((s) =>
              setStopField(v ? s : setStopField(s, 'bonus_seconds', undefined), 'optional', v),
            )
          }
        />
        {stop.optional === true && (
          <NumberField
            label="Time bonus for completing it (s)"
            value={stop.bonus_seconds as number | undefined}
            fallback={0}
            min={0}
            max={86400}
            onChange={(v) => ctx.on((s) => setStopField(s, 'bonus_seconds', v))}
          />
        )}
      </details>
      <Cards ctx={ctx} list="arrival_cards" title="On arrival" />
      <ChallengeEditor ctx={ctx} />
      <Cards ctx={ctx} list="completion_cards" title="After the challenge" />
      <Hints ctx={ctx} />
    </>
  )
}

function Cards({ ctx, list, title }: { ctx: Ctx; list: CardList; title: string }) {
  const { stop, on } = ctx
  const cards = cardsOf(stop, list)
  return (
    <details className="section" open={cards.length > 0}>
      <summary>
        {title} ({cards.length})
      </summary>
      <ol className="cards" aria-label={`${title} cards`}>
        {cards.map((card, i) => (
          <li key={i}>
            <div className="row">
              <strong>{card.type ? CARD_NAMES[card.type] : 'Card'}</strong>
              <span className="order">
                <button
                  aria-label={`Move card ${i + 1} up`}
                  disabled={i === 0}
                  onClick={() => on((s) => moveCard(s, list, i, i - 1))}
                >
                  ↑
                </button>
                <button
                  aria-label={`Move card ${i + 1} down`}
                  disabled={i === cards.length - 1}
                  onClick={() => on((s) => moveCard(s, list, i, i + 1))}
                >
                  ↓
                </button>
                <button
                  aria-label={`Remove card ${i + 1}`}
                  onClick={() => on((s) => removeCard(s, list, i))}
                >
                  ✕
                </button>
              </span>
            </div>
            <CardFields ctx={ctx} list={list} index={i} card={card} />
          </li>
        ))}
      </ol>
      {cards.length < MAX_CARDS && (
        <p>
          {(['text', 'audio', 'image'] as const).map((type) => (
            <button key={type} onClick={() => on((s) => addCard(s, list, type))}>
              Add {type}
            </button>
          ))}
        </p>
      )}
    </details>
  )
}

function CardFields(props: { ctx: Ctx; list: CardList; index: number; card: Card }) {
  const { ctx, list, index, card } = props
  const { locale, on } = ctx
  const set = (patch: Card) => on((s) => updateCard(s, list, index, patch))
  const textField = (key: 'heading' | 'body' | 'caption', label: string, multiline = false) => (
    <TextField
      label={label}
      multiline={multiline}
      value={readText(locale, card[key])}
      onChange={(v) => set({ [key]: writeText(locale, card[key], v) })}
    />
  )
  return (
    <>
      {textField('heading', 'Heading')}
      {card.type === 'text' && textField('body', 'Text', true)}
      {(card.type === 'audio' || card.type === 'image') && (
        <AssetField
          doc={ctx.doc}
          mapId={ctx.mapId}
          kind={card.type}
          label={card.type === 'audio' ? 'Audio' : 'Image'}
          assetId={card.asset_id}
          onChange={(id, uploaded) =>
            ctx.onWithAsset(uploaded, (s) => updateCard(s, list, index, { asset_id: id }))
          }
        />
      )}
      {card.type === 'audio' && (
        <Check
          label="Start playing on arrival"
          checked={card.autoplay === true}
          onChange={(v) => set({ autoplay: v || undefined })}
        />
      )}
      {card.type === 'image' && textField('caption', 'Caption')}
    </>
  )
}

const FORMATS: readonly (readonly [AnswerFormat, string])[] = [
  ['free_text', 'Typed text'],
  ['numeric', 'A number'],
  ['multiple_choice', 'Multiple choice'],
]

function ChallengeEditor({ ctx }: { ctx: Ctx }) {
  const { stop, locale, on } = ctx
  const ch = challengeOf(stop)
  const known = ch?.type === undefined || (CHALLENGE_TYPES as string[]).includes(ch.type)
  if (ch && !known) {
    return (
      <details className="section" open>
        <summary>Challenge</summary>
        <p className="muted">
          This stop has a “{ch.type}” challenge, which this editor cannot change. It is kept as it
          is.
        </p>
      </details>
    )
  }
  const set = (patch: Challenge) => on((s) => patchChallenge(s, patch))
  return (
    <details className="section" open>
      <summary>Challenge</summary>
      <label>
        Type{' '}
        <select
          value={ch?.type ?? ''}
          onChange={(e) => on((s) => setChallengeType(s, e.target.value as ChallengeType))}
        >
          {!ch?.type && <option value="">Choose…</option>}
          {CHALLENGE_TYPES.map((t) => (
            <option key={t} value={t}>
              {TYPE_NAMES[t]}
            </option>
          ))}
        </select>
      </label>
      {ch?.type && (
        <>
          <TextField
            label="Prompt"
            multiline
            value={readText(locale, ch.prompt)}
            onChange={(v) => set({ prompt: writeText(locale, ch.prompt, v) })}
          />
          {ch.type === 'question' && (
            <Select
              label="Answered with"
              value={ch.answer_format ?? 'free_text'}
              options={FORMATS}
              onChange={(f) => on((s) => setAnswerFormat(s, f))}
            />
          )}
          {ch.type === 'question' && ch.answer_format === 'multiple_choice' && (
            <Choices ctx={ctx} ch={ch} />
          )}
          {ch.type === 'clue_deduction' && <Clues ctx={ctx} ch={ch} />}
          {ch.type !== 'photo' && ch.answer_format !== 'multiple_choice' && (
            <Answers ctx={ctx} ch={ch} />
          )}
          {ch.type === 'photo' && <PhotoFields ctx={ctx} ch={ch} />}
          <NumberField
            label="Attempts allowed"
            value={ch.max_attempts}
            fallback={0}
            min={0}
            max={20}
            hint="0 means unlimited"
            onChange={(v) => set({ max_attempts: v })}
          />
          <NumberField
            label="Time limit (s)"
            value={ch.time_limit_seconds}
            min={0}
            max={3600}
            hint="blank means none"
            onChange={(v) => set({ time_limit_seconds: v })}
          />
        </>
      )}
    </details>
  )
}

function Choices({ ctx, ch }: { ctx: Ctx; ch: Challenge }) {
  const { locale, on, stop } = ctx
  const choices = ch.choices ?? []
  const correct = ch.answer?.accepted_answers?.[0]
  return (
    <fieldset>
      <legend>Choices (mark the correct one)</legend>
      {choices.map((c, i) => (
        <div className="row" key={c.id}>
          <input
            type="radio"
            name={`correct-${stop.id}`}
            aria-label={`Choice ${i + 1} is correct`}
            checked={c.id === correct}
            onChange={() => on((s) => setCorrectChoice(s, c.id))}
          />
          <input
            type="text"
            aria-label={`Choice ${i + 1}`}
            value={readText(locale, c.label)}
            onChange={(e) =>
              on((s) => setChoiceLabel(s, c.id, writeText(locale, c.label, e.target.value)))
            }
          />
          <button
            aria-label={`Remove choice ${i + 1}`}
            disabled={choices.length <= MIN_CHOICES}
            onClick={() => on((s) => removeChoice(s, c.id))}
          >
            ✕
          </button>
        </div>
      ))}
      {choices.length < MAX_CHOICES && <button onClick={() => on(addChoice)}>Add choice</button>}
    </fieldset>
  )
}

function Answers({ ctx, ch }: { ctx: Ctx; ch: Challenge }) {
  const { on } = ctx
  const numeric = ch.answer_format === 'numeric'
  const answers = ch.answer?.accepted_answers ?? []
  return (
    <fieldset>
      <legend>Accepted answers</legend>
      <label>
        One per line
        <textarea
          rows={Math.max(2, answers.length + 1)}
          aria-label="Accepted answers, one per line"
          // The draft keeps the parsed list; a trailing blank line while typing is preserved
          // here by re-reading what was typed only on blur.
          defaultValue={answers.join('\n')}
          key={answers.join('\n')}
          onBlur={(e) => on((s) => setAnswers(s, parseAnswers(e.target.value)))}
        />
      </label>
      <p className="muted">
        Capitals, punctuation and extra spaces are ignored when grading. Players never receive these
        answers, only scrambled versions.
      </p>
      {numeric ? (
        <NumberField
          label="Accept numbers within"
          value={ch.answer?.numeric_tolerance}
          fallback={0}
          min={0}
          step={0.1}
          hint="of an accepted answer"
          onChange={(v) => on((s) => patchAnswer(s, { numeric_tolerance: v }))}
        />
      ) : (
        <Check
          label="Ignore a leading “a”, “an” or “the”"
          checked={ch.answer?.strip_articles !== false}
          onChange={(v) => on((s) => patchAnswer(s, { strip_articles: v ? undefined : false }))}
        />
      )}
    </fieldset>
  )
}

function Clues({ ctx, ch }: { ctx: Ctx; ch: Challenge }) {
  const { locale, on } = ctx
  const clues = ch.clues ?? []
  return (
    <fieldset>
      <legend>Clues</legend>
      {clues.map((clue, i) => (
        <div className="row" key={i}>
          <input
            type="text"
            aria-label={`Clue ${i + 1}`}
            value={readText(locale, clue)}
            onChange={(e) => on((s) => setClue(s, i, writeText(locale, clue, e.target.value)))}
          />
          <button
            aria-label={`Remove clue ${i + 1}`}
            onClick={() => on((s) => setClue(s, i, undefined))}
          >
            ✕
          </button>
        </div>
      ))}
      {clues.length < MAX_CLUES && (
        <NewLine label="Add a clue" onAdd={(text) => on((s) => addClue(s, text))} />
      )}
    </fieldset>
  )
}

/** A text box that adds its content as a new item on Enter or blur, then clears. */
function NewLine({ label, onAdd }: { label: string; onAdd: (text: string) => void }) {
  const commit = (el: HTMLInputElement) => {
    const text = el.value.trim()
    if (!text) return
    el.value = ''
    onAdd(text)
  }
  return (
    <input
      type="text"
      aria-label={label}
      placeholder={label}
      onBlur={(e) => commit(e.target)}
      onKeyDown={(e) => {
        if (e.key === 'Enter') commit(e.currentTarget)
      }}
    />
  )
}

const CAMERAS = [
  ['back', 'Back camera'],
  ['front', 'Front camera'],
  ['either', 'Either camera'],
] as const
const REVIEWS = [
  ['auto_accept', 'Accept every photo'],
  ['post_race_review', 'Accept, and flag for review after the race'],
] as const

function PhotoFields({ ctx, ch }: { ctx: Ctx; ch: Challenge }) {
  const { on } = ctx
  const set = (patch: Challenge) => on((s) => patchChallenge(s, patch))
  const review = ch.review === 'post_race_review' ? 'post_race_review' : 'auto_accept'
  return (
    <>
      <Select
        label="Camera"
        value={ch.camera ?? 'back'}
        options={CAMERAS}
        onChange={(camera) => set({ camera })}
      />
      <Check
        label="Whole team must be in the photo"
        checked={ch.require_team_in_frame === true}
        onChange={(v) => set({ require_team_in_frame: v || undefined })}
      />
      <Select
        label="Checking"
        value={review}
        options={REVIEWS}
        onChange={(r) => set({ review: r })}
      />
      <AssetField
        doc={ctx.doc}
        mapId={ctx.mapId}
        kind="image"
        label="Example photo"
        assetId={ch.reference_asset_id}
        onChange={(id, uploaded) =>
          ctx.onWithAsset(uploaded, (s) => patchChallenge(s, { reference_asset_id: id }))
        }
      />
    </>
  )
}

const APPLIES = [
  ['challenge', 'The challenge'],
  ['navigation', 'Finding the stop'],
] as const

function Hints({ ctx }: { ctx: Ctx }) {
  const { stop, locale, on, doc } = ctx
  const hints = hintsOf(stop)
  const scoring = (doc.rules as { scoring?: { hint_penalty_seconds?: number } } | undefined)
    ?.scoring
  return (
    <details className="section" open={hints.length > 0}>
      <summary>Hints ({hints.length})</summary>
      <ol className="cards" aria-label="Hints">
        {hints.map((h, i) => (
          <li key={i}>
            <div className="row">
              <strong>Hint {i + 1}</strong>
              <button
                aria-label={`Remove hint ${i + 1}`}
                onClick={() => on((s) => removeHint(s, i))}
              >
                ✕
              </button>
            </div>
            <TextField
              label="Text"
              multiline
              value={readText(locale, h.text)}
              onChange={(v) => on((s) => updateHint(s, i, { text: writeText(locale, h.text, v) }))}
            />
            <Select
              label="Helps with"
              value={h.applies_to ?? 'challenge'}
              options={APPLIES}
              onChange={(applies_to) => on((s) => updateHint(s, i, { applies_to }))}
            />
            <NumberField
              label="Time penalty (s)"
              value={h.penalty_seconds}
              fallback={scoring?.hint_penalty_seconds ?? 120}
              min={0}
              max={86400}
              hint="blank uses the map's hint penalty"
              onChange={(v) => on((s) => updateHint(s, i, { penalty_seconds: v }))}
            />
          </li>
        ))}
      </ol>
      {hints.length < MAX_HINTS && <button onClick={() => on(addHint)}>Add hint</button>}
    </details>
  )
}
