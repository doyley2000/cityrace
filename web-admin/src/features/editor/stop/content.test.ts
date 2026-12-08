import { validateMap } from '../../../lib/schema'
import seed from '../../../../../docs/seed-maps/nyc-midtown-to-the-park.json'
import type { Draft, Stop } from '../canvas/types'
import {
  type Challenge,
  addCard,
  addChoice,
  addClue,
  addHint,
  cardsOf,
  challengeOf,
  hintsOf,
  moveCard,
  onStop,
  parseAnswers,
  patchAnswer,
  patchChallenge,
  patched,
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

const stop = (extra: object = {}): Stop => ({ id: 'stop-1', title: 'Stop 1', ...extra })
const withChallenge = (challenge: Challenge) => stop({ challenge })

describe('localized text', () => {
  it('reads plain strings, the wanted locale, then any locale', () => {
    expect(readText('en-US', 'Hello')).toBe('Hello')
    expect(readText('en-US', { 'en-US': 'Hello', es: 'Hola' })).toBe('Hello')
    expect(readText('fr', { es: 'Hola' })).toBe('Hola')
    expect(readText('en-US', undefined)).toBe('')
    expect(readText('en-US', {})).toBe('')
  })

  it('writes plain strings as strings and keeps other locales of an object', () => {
    expect(writeText('en-US', undefined, 'Hi')).toBe('Hi')
    expect(writeText('en-US', 'Old', 'New')).toBe('New')
    expect(writeText('en-US', 'Old', '')).toBeUndefined()
    expect(writeText('en-US', { 'en-US': 'Old', es: 'Hola' }, 'New')).toEqual({
      'en-US': 'New',
      es: 'Hola',
    })
    expect(writeText('en-US', { 'en-US': 'Old', es: 'Hola' }, '')).toEqual({ es: 'Hola' })
    expect(writeText('en-US', { 'en-US': 'Old' }, '')).toBeUndefined()
  })
})

describe('patched', () => {
  it('removes keys set to undefined, empty text or an empty list', () => {
    expect(patched({ a: 1, b: 'x', c: [1], d: true }, { a: undefined, b: '', c: [] })).toEqual({
      d: true,
    })
    expect(patched(undefined as { a?: number } | undefined, { a: 0 })).toEqual({ a: 0 })
  })
})

describe('stop details', () => {
  it('sets and clears plain fields; unticking optional removes the key', () => {
    let s = setStopField(stop(), 'address', '89 E 42nd St')
    expect(s.address).toBe('89 E 42nd St')
    s = setStopField(s, 'address', '')
    expect('address' in s).toBe(false)
    s = setStopField(s, 'optional', true)
    expect(s.optional).toBe(true)
    expect('optional' in setStopField(s, 'optional', false)).toBe(false)
  })
})

describe('cards', () => {
  it('adds, edits, reorders and removes cards', () => {
    let s = addCard(stop(), 'arrival_cards', 'text')
    s = addCard(s, 'arrival_cards', 'audio')
    s = updateCard(s, 'arrival_cards', 0, { body: 'Welcome' })
    s = updateCard(s, 'arrival_cards', 1, { asset_id: 'audio-intro', autoplay: true })
    expect(cardsOf(s, 'arrival_cards')).toEqual([
      { type: 'text', body: 'Welcome' },
      { type: 'audio', asset_id: 'audio-intro', autoplay: true },
    ])
    s = moveCard(s, 'arrival_cards', 1, 0)
    expect(cardsOf(s, 'arrival_cards').map((c) => c.type)).toEqual(['audio', 'text'])
    s = updateCard(s, 'arrival_cards', 0, { autoplay: undefined })
    expect(cardsOf(s, 'arrival_cards')[0]).toEqual({ type: 'audio', asset_id: 'audio-intro' })
    s = removeCard(s, 'arrival_cards', 0)
    s = removeCard(s, 'arrival_cards', 0)
    expect('arrival_cards' in s).toBe(false)
    expect(cardsOf(s, 'completion_cards')).toEqual([])
  })

  it('ignores edits that point nowhere and stops at ten cards', () => {
    const s = addCard(stop(), 'completion_cards', 'text')
    expect(updateCard(s, 'completion_cards', 3, { body: 'x' })).toBe(s)
    expect(removeCard(s, 'completion_cards', 3)).toBe(s)
    expect(moveCard(s, 'completion_cards', 0, 5)).toBe(s)
    expect(moveCard(s, 'completion_cards', 4, 0)).toBe(s)
    let full = stop()
    for (let i = 0; i < 12; i++) full = addCard(full, 'arrival_cards', 'text')
    expect(cardsOf(full, 'arrival_cards')).toHaveLength(10)
  })
})

describe('challenge', () => {
  it('starts a question as typed text and keeps the prompt across type changes', () => {
    let s = setChallengeType(stop(), 'question')
    expect(challengeOf(s)).toEqual({ type: 'question', answer_format: 'free_text' })
    expect(setChallengeType(s, 'question')).toBe(s)
    s = patchChallenge(s, { prompt: 'Who?', max_attempts: 3 })
    s = setAnswers(s, ['croton', 'the croton aqueduct'])
    s = setChallengeType(s, 'clue_deduction')
    expect(challengeOf(s)).toEqual({
      type: 'clue_deduction',
      prompt: 'Who?',
      max_attempts: 3,
      answer: { accepted_answers: ['croton', 'the croton aqueduct'] },
    })
    s = setChallengeType(s, 'photo')
    expect(challengeOf(s)).toEqual({ type: 'photo', prompt: 'Who?', max_attempts: 3 })
  })

  it('does not carry a choice id over as a typed answer', () => {
    let s = setAnswerFormat(setChallengeType(stop(), 'question'), 'multiple_choice')
    s = setChallengeType(s, 'clue_deduction')
    expect(challengeOf(s)).toEqual({ type: 'clue_deduction' })
  })

  it('switches answer formats', () => {
    let s = setAnswers(setChallengeType(stop(), 'question'), ['4', 'four'])
    s = setAnswerFormat(s, 'numeric')
    s = patchAnswer(s, { numeric_tolerance: 0.5 })
    expect(challengeOf(s)?.answer).toEqual({
      accepted_answers: ['4', 'four'],
      numeric_tolerance: 0.5,
    })
    expect(setAnswerFormat(s, 'numeric')).toBe(s)
    s = setAnswerFormat(s, 'free_text')
    expect(challengeOf(s)?.answer).toEqual({ accepted_answers: ['4', 'four'] })

    s = setAnswerFormat(s, 'multiple_choice')
    expect(challengeOf(s)).toMatchObject({
      choices: [{ id: 'choice-1' }, { id: 'choice-2' }],
      answer: { accepted_answers: ['choice-1'] },
    })
    s = setAnswerFormat(s, 'free_text')
    expect(challengeOf(s)).toEqual({ type: 'question', answer_format: 'free_text' })
    // Only questions have an answer format.
    const photo = withChallenge({ type: 'photo' })
    expect(setAnswerFormat(photo, 'numeric')).toBe(photo)
  })

  it('edits choices and keeps one marked correct', () => {
    let s = setAnswerFormat(setChallengeType(stop(), 'question'), 'multiple_choice')
    s = addChoice(s)
    s = setChoiceLabel(s, 'choice-1', 'Patience and Fortitude')
    s = setChoiceLabel(s, 'choice-2', 'Truth and Beauty')
    s = setCorrectChoice(s, 'choice-3')
    expect(challengeOf(s)?.choices).toEqual([
      { id: 'choice-1', label: 'Patience and Fortitude' },
      { id: 'choice-2', label: 'Truth and Beauty' },
      { id: 'choice-3' },
    ])
    // Removing the correct choice hands "correct" to the first one left.
    s = removeChoice(s, 'choice-3')
    expect(challengeOf(s)?.answer).toEqual({ accepted_answers: ['choice-1'] })
    // Two is the minimum.
    expect(removeChoice(s, 'choice-1')).toBe(s)
    // A new id never reuses one that exists.
    s = addChoice(addChoice(s))
    s = removeChoice(s, 'choice-3')
    s = addChoice(s)
    expect(challengeOf(s)?.choices?.map((c) => c.id)).toEqual([
      'choice-1',
      'choice-2',
      'choice-4',
      'choice-5',
    ])
    for (let i = 0; i < 5; i++) s = addChoice(s)
    expect(challengeOf(s)?.choices).toHaveLength(6)
    // Removing a wrong choice leaves the correct one alone.
    s = setCorrectChoice(s, 'choice-2')
    s = removeChoice(s, 'choice-1')
    expect(challengeOf(s)?.answer).toEqual({ accepted_answers: ['choice-2'] })
    expect(removeChoice(s, 'nope')).toBe(s)
  })

  it('parses answers typed one per line', () => {
    expect(parseAnswers(' croton \n\nCroton Aqueduct\ncroton\n')).toEqual([
      'croton',
      'Croton Aqueduct',
    ])
    expect(parseAnswers(Array.from({ length: 30 }, (_, i) => `a${i}`).join('\n'))).toHaveLength(20)
    expect(parseAnswers('x'.repeat(300))[0]).toHaveLength(200)
  })

  it('clears the answer when no answers are left, and keeps its options otherwise', () => {
    let s = setAnswers(setChallengeType(stop(), 'question'), ['the plaza'])
    s = patchAnswer(s, { strip_articles: false })
    s = setAnswers(s, ['the plaza', 'plaza hotel'])
    expect(challengeOf(s)?.answer).toEqual({
      accepted_answers: ['the plaza', 'plaza hotel'],
      strip_articles: false,
    })
    s = setAnswers(s, [])
    expect('answer' in (challengeOf(s) ?? {})).toBe(false)
    expect(patchAnswer(s, { strip_articles: false })).toBe(s)
  })

  it('adds, edits and removes clues', () => {
    let s = setChallengeType(stop(), 'clue_deduction')
    s = addClue(addClue(s, 'First'), 'Second')
    s = setClue(s, 0, 'First, reworded')
    expect(challengeOf(s)?.clues).toEqual(['First, reworded', 'Second'])
    s = setClue(s, 0, undefined)
    expect(challengeOf(s)?.clues).toEqual(['Second'])
    expect(setClue(s, 7, 'x')).toBe(s)
    s = setClue(s, 0, undefined)
    expect('clues' in (challengeOf(s) ?? {})).toBe(false)
    for (let i = 0; i < 10; i++) s = addClue(s, `clue ${i}`)
    expect(challengeOf(s)?.clues).toHaveLength(8)
  })
})

describe('hints', () => {
  it('adds, edits and removes hints, at most five', () => {
    let s = addHint(stop())
    s = updateHint(s, 0, { text: 'Look up', penalty_seconds: 60, applies_to: 'navigation' })
    expect(hintsOf(s)).toEqual([{ text: 'Look up', penalty_seconds: 60, applies_to: 'navigation' }])
    s = updateHint(s, 0, { penalty_seconds: undefined })
    expect(hintsOf(s)[0]).toEqual({ text: 'Look up', applies_to: 'navigation' })
    expect(updateHint(s, 2, { text: 'x' })).toBe(s)
    expect(removeHint(s, 2)).toBe(s)
    for (let i = 0; i < 8; i++) s = addHint(s)
    expect(hintsOf(s)).toHaveLength(5)
    for (let i = 0; i < 5; i++) s = removeHint(s, 0)
    expect('hints' in s).toBe(false)
  })
})

describe('onStop', () => {
  const doc: Draft = { stops: [stop(), stop({ id: 'stop-2' })] }

  it('applies a stop edit inside the draft and leaves other stops alone', () => {
    const next = onStop('stop-2', (s) => setStopField(s, 'address', 'Here'))(doc)
    expect(next.stops?.[1]?.address).toBe('Here')
    expect(next.stops?.[0]).toBe(doc.stops?.[0])
  })

  it('returns the same draft when nothing changes or the stop is gone', () => {
    expect(onStop('stop-9', (s) => ({ ...s }))(doc)).toBe(doc)
    expect(onStop('stop-1', (s) => s)(doc)).toBe(doc)
    expect(onStop('stop-1', (s) => s)({})).toEqual({})
  })
})

describe('against the map schema', () => {
  it('builds a stop the schema accepts, starting from an empty one', () => {
    const base = seed as unknown as Draft
    let s: Stop = { id: 'new-stop', title: 'New stop', location: { lat: 40.75, lng: -73.98 } }
    s = setChallengeType(s, 'question')
    s = patchChallenge(s, { prompt: 'How many faces?' })
    s = setAnswerFormat(s, 'multiple_choice')
    s = setChoiceLabel(s, 'choice-1', 'Four')
    s = setChoiceLabel(s, 'choice-2', 'Two')
    s = updateCard(addCard(s, 'arrival_cards', 'text'), 'arrival_cards', 0, { body: 'Welcome' })
    s = updateHint(addHint(s), 0, { text: 'Walk around it' })
    const doc = { ...base, stops: [...(base.stops ?? []), s] }
    expect(validateMap(doc)).toEqual([])
    // Each challenge type the editor can produce is accepted too.
    for (const type of ['photo', 'clue_deduction'] as const) {
      let t = setChallengeType(s, type)
      if (type === 'clue_deduction') t = setAnswers(addClue(t, 'It rhymes'), ['croton'])
      expect(validateMap({ ...base, stops: [...(base.stops ?? []), t] })).toEqual([])
    }
  })
})
