// Pure edits of one stop's content: details, cards, challenge and hints. Each function takes a
// stop and returns a new one, so the editor reducer applies them and tests need no DOM.
// Shapes follow contracts/map-schema.json: Stop, ContentCard, Challenge, AnswerSpec, Hint.
import type { Draft, Stop } from '../canvas/types'

export type Text = string | Record<string, string>

export type CardType = 'text' | 'audio' | 'image'
export interface Card {
  type?: CardType
  heading?: Text
  body?: Text
  asset_id?: string
  autoplay?: boolean
  caption?: Text
  [key: string]: unknown
}
export type CardList = 'arrival_cards' | 'completion_cards'

export type ChallengeType = 'question' | 'photo' | 'clue_deduction'
export type AnswerFormat = 'multiple_choice' | 'free_text' | 'numeric'
export interface Choice {
  id: string
  label?: Text
}
export interface Answer {
  accepted_answers?: string[]
  strip_articles?: boolean
  numeric_tolerance?: number
  [key: string]: unknown
}
export interface Challenge {
  type?: string
  prompt?: Text
  max_attempts?: number
  time_limit_seconds?: number
  answer_format?: AnswerFormat
  choices?: Choice[]
  answer?: Answer
  clues?: Text[]
  subject?: string
  reference_asset_id?: string
  camera?: 'back' | 'front' | 'either'
  require_team_in_frame?: boolean
  review?: 'auto_accept' | 'post_race_review' | 'vision'
  [key: string]: unknown
}
export interface Hint {
  text?: Text
  penalty_seconds?: number
  applies_to?: 'navigation' | 'challenge'
}

/** map-schema.json limits. */
export const MAX_CARDS = 10
export const MAX_HINTS = 5
export const MAX_CHOICES = 6
export const MIN_CHOICES = 2
export const MAX_ANSWERS = 20
export const MAX_CLUES = 8

export const CHALLENGE_TYPES: ChallengeType[] = ['question', 'photo', 'clue_deduction']

export const localeOf = (doc: Draft): string => doc.map?.default_locale ?? 'en-US'

/** Text shown for a LocalizedText: the given locale, else any, else empty. */
export function readText(locale: string, t: unknown): string {
  if (typeof t === 'string') return t
  if (t && typeof t === 'object') {
    const byLocale = t as Record<string, string>
    return byLocale[locale] ?? Object.values(byLocale)[0] ?? ''
  }
  return ''
}

/**
 * New LocalizedText after typing `value`: per-locale objects keep their other locales, plain
 * strings stay plain. Empty text is `undefined` because the schema forbids empty strings.
 */
export function writeText(locale: string, old: unknown, value: string): Text | undefined {
  if (old && typeof old === 'object') {
    const rest = Object.fromEntries(
      Object.entries(old as Record<string, string>).filter(([k]) => k !== locale),
    )
    if (value !== '') return { ...rest, [locale]: value }
    return Object.keys(rest).length > 0 ? rest : undefined
  }
  return value === '' ? undefined : value
}

/** Copy of `o` with `patch` applied; keys patched to undefined, '' or [] are removed. */
export function patched<T extends object>(o: T | undefined, patch: Partial<T>): T {
  const gone = (v: unknown) => v === undefined || v === '' || (Array.isArray(v) && v.length === 0)
  const merged = { ...o, ...patch }
  return Object.fromEntries(Object.entries(merged).filter(([, v]) => !gone(v))) as T
}

const cardsOf = (stop: Stop, list: CardList): Card[] => (stop[list] as Card[] | undefined) ?? []
export const challengeOf = (stop: Stop): Challenge | undefined =>
  stop.challenge as Challenge | undefined
export const hintsOf = (stop: Stop): Hint[] => (stop.hints as Hint[] | undefined) ?? []
export { cardsOf }

function clamp(i: number, n: number) {
  return Math.max(0, Math.min(n - 1, i))
}

function moved<T>(items: T[], from: number, to: number): T[] {
  const out = [...items]
  const target = clamp(to, out.length)
  if (from < 0 || from >= out.length || from === target) return items
  out.splice(target, 0, ...out.splice(from, 1))
  return out
}

/** Sets or clears a plain stop field (address, optional, bonus_seconds, ...). */
export function setStopField(stop: Stop, key: string, value: unknown): Stop {
  return patched(stop, { [key]: value === false ? undefined : value } as Partial<Stop>)
}

// ---------------------------------------------------------------- cards

export function addCard(stop: Stop, list: CardList, type: CardType): Stop {
  const cards = cardsOf(stop, list)
  if (cards.length >= MAX_CARDS) return stop
  return { ...stop, [list]: [...cards, { type }] }
}

export function updateCard(stop: Stop, list: CardList, index: number, patch: Card): Stop {
  const cards = cardsOf(stop, list)
  if (!cards[index]) return stop
  return { ...stop, [list]: cards.map((c, i) => (i === index ? patched(c, patch) : c)) }
}

export function removeCard(stop: Stop, list: CardList, index: number): Stop {
  const cards = cardsOf(stop, list)
  if (!cards[index]) return stop
  return patched(stop, { [list]: cards.filter((_, i) => i !== index) } as Partial<Stop>)
}

export function moveCard(stop: Stop, list: CardList, index: number, to: number): Stop {
  const cards = cardsOf(stop, list)
  const next = moved(cards, index, to)
  return next === cards ? stop : { ...stop, [list]: next }
}

// ---------------------------------------------------------------- challenge

const COMMON = ['prompt', 'max_attempts', 'time_limit_seconds'] as const

function common(ch: Challenge | undefined): Challenge {
  const out: Challenge = {}
  for (const k of COMMON) if (ch?.[k] !== undefined) out[k] = ch[k] as never
  return out
}

/**
 * Switches the challenge type. The prompt and attempt limits carry over; fields that only the
 * old type allows are dropped (each type forbids unknown properties). Answers carry between
 * the two typed-answer types.
 */
export function setChallengeType(stop: Stop, type: ChallengeType): Stop {
  const old = challengeOf(stop)
  if (old?.type === type) return stop
  const typed = old?.answer_format !== 'multiple_choice' ? old?.answer : undefined
  let challenge: Challenge = { type, ...common(old) }
  if (type === 'question') challenge = { ...challenge, answer_format: 'free_text' }
  if (type !== 'photo' && typed) challenge = { ...challenge, answer: withoutTolerance(typed) }
  return { ...stop, challenge }
}

function withoutTolerance(a: Answer): Answer {
  return patched(a, { numeric_tolerance: undefined })
}

export function patchChallenge(stop: Stop, patch: Challenge): Stop {
  return { ...stop, challenge: patched(challengeOf(stop), patch) }
}

/** Next free `choice-N` id. */
function nextChoiceId(choices: Choice[]): string {
  const ids = new Set(choices.map((c) => c.id))
  let n = choices.length + 1
  while (ids.has(`choice-${n}`)) n++
  return `choice-${n}`
}

/**
 * Switches how a question is answered. Multiple choice starts with two empty choices and the
 * first marked correct; leaving it drops the choices and the choice-id answer.
 */
export function setAnswerFormat(stop: Stop, format: AnswerFormat): Stop {
  const ch = challengeOf(stop)
  if (ch?.type !== 'question' || ch.answer_format === format) return stop
  if (format === 'multiple_choice') {
    const choices: Choice[] = [{ id: 'choice-1' }, { id: 'choice-2' }]
    return patchChallenge(stop, {
      answer_format: format,
      choices,
      answer: { accepted_answers: ['choice-1'] },
    })
  }
  const answer =
    ch.answer_format === 'multiple_choice' ? undefined : ch.answer && withoutTolerance(ch.answer)
  return patchChallenge(stop, { answer_format: format, choices: undefined, answer })
}

export function addChoice(stop: Stop): Stop {
  const choices = challengeOf(stop)?.choices ?? []
  if (choices.length >= MAX_CHOICES) return stop
  return patchChallenge(stop, { choices: [...choices, { id: nextChoiceId(choices) }] })
}

export function setChoiceLabel(stop: Stop, id: string, label: Text | undefined): Stop {
  const choices = challengeOf(stop)?.choices ?? []
  return patchChallenge(stop, {
    choices: choices.map((c) => (c.id === id ? patched(c, { label }) : c)),
  })
}

/** Removes a choice; if it was the correct one, the first remaining choice becomes correct. */
export function removeChoice(stop: Stop, id: string): Stop {
  const ch = challengeOf(stop)
  const choices = ch?.choices ?? []
  if (choices.length <= MIN_CHOICES || !choices.some((c) => c.id === id)) return stop
  const kept = choices.filter((c) => c.id !== id)
  const correct = ch?.answer?.accepted_answers?.[0]
  const next = patchChallenge(stop, { choices: kept })
  return correct === id && kept[0] ? setCorrectChoice(next, kept[0].id) : next
}

export function setCorrectChoice(stop: Stop, id: string): Stop {
  return patchChallenge(stop, { answer: { accepted_answers: [id] } })
}

/** Accepted answers typed one per line: trimmed, blanks and repeats dropped, at most 20. */
export function parseAnswers(text: string): string[] {
  const seen = new Set<string>()
  for (const line of text.split('\n')) {
    const a = line.trim().slice(0, 200)
    if (a) seen.add(a)
  }
  return [...seen].slice(0, MAX_ANSWERS)
}

export function setAnswers(stop: Stop, answers: string[]): Stop {
  const ch = challengeOf(stop)
  return patchChallenge(stop, {
    answer: answers.length > 0 ? { ...ch?.answer, accepted_answers: answers } : undefined,
  })
}

export function patchAnswer(stop: Stop, patch: Answer): Stop {
  const answer = challengeOf(stop)?.answer
  if (!answer) return stop
  return patchChallenge(stop, { answer: patched(answer, patch) })
}

export function addClue(stop: Stop, clue: Text): Stop {
  const clues = challengeOf(stop)?.clues ?? []
  if (clues.length >= MAX_CLUES) return stop
  return patchChallenge(stop, { clues: [...clues, clue] })
}

/** Sets a clue's text; an emptied clue is removed, since clues cannot be blank. */
export function setClue(stop: Stop, index: number, clue: Text | undefined): Stop {
  const clues = challengeOf(stop)?.clues ?? []
  if (index < 0 || index >= clues.length) return stop
  const next = clue === undefined ? clues.filter((_, i) => i !== index) : [...clues]
  if (clue !== undefined) next[index] = clue
  return patchChallenge(stop, { clues: next })
}

// ---------------------------------------------------------------- hints

export function addHint(stop: Stop): Stop {
  const hints = hintsOf(stop)
  if (hints.length >= MAX_HINTS) return stop
  return { ...stop, hints: [...hints, {}] }
}

export function updateHint(stop: Stop, index: number, patch: Hint): Stop {
  const hints = hintsOf(stop)
  if (!hints[index]) return stop
  return { ...stop, hints: hints.map((h, i) => (i === index ? patched(h, patch) : h)) }
}

export function removeHint(stop: Stop, index: number): Stop {
  const hints = hintsOf(stop)
  if (!hints[index]) return stop
  return patched(stop, { hints: hints.filter((_, i) => i !== index) } as Partial<Stop>)
}

// ---------------------------------------------------------------- applying to a draft

/** Lifts a stop edit to an edit of the whole draft. */
export function onStop(id: string, edit: (s: Stop) => Stop): (doc: Draft) => Draft {
  return (doc) => {
    const stops = doc.stops ?? []
    const i = stops.findIndex((s) => s.id === id)
    const old = stops[i]
    if (!old) return doc
    const next = edit(old)
    if (next === old) return doc
    return { ...doc, stops: stops.map((s, j) => (j === i ? next : s)) }
  }
}
