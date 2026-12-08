// Turning validation issues into something an editor can act on: where in the map each one
// is, in words, with errors before warnings.
import type { ValidationIssue } from './api'

interface DraftLike {
  stops?: { id?: string; title?: unknown }[]
  map?: { default_locale?: string }
}

const WORDS: Record<string, string> = {
  map: 'Map details',
  route: 'Route',
  rules: 'Rules',
  scoring: 'scoring',
  verification: 'check-in',
  team: 'teams',
  movement: 'movement',
  assets: 'Assets',
  start: 'Start point',
  finish: 'Finish point',
  challenge: 'challenge',
  answer: 'answer',
  accepted_answers: 'accepted answers',
  choices: 'choices',
  clues: 'clues',
  hints: 'hints',
  arrival_cards: 'arrival cards',
  completion_cards: 'completion cards',
  geofence: 'unlock zone',
  location: 'location',
  title: 'title',
  prompt: 'prompt',
}

function titleOf(draft: DraftLike, index: number): string {
  const stop = draft.stops?.[index]
  const t = stop?.title
  const locale = draft.map?.default_locale ?? 'en-US'
  const text =
    typeof t === 'string'
      ? t
      : t && typeof t === 'object'
        ? ((t as Record<string, string>)[locale] ?? Object.values(t as Record<string, string>)[0])
        : undefined
  return text ?? stop?.id ?? ''
}

const unescape = (part: string) => part.replace(/~1/g, '/').replace(/~0/g, '~')

/**
 * A JSON Pointer as a place in the editor: "/stops/1/challenge/answer" becomes
 * "Stop 2 (The Library Lions) › challenge › answer". Numbers after a list are 1-based.
 */
export function describePath(path: string, draft: DraftLike = {}): string {
  const parts = path.split('/').slice(1).map(unescape)
  if (parts.length === 0 || parts[0] === '') return 'Whole map'
  const out: string[] = []
  for (let i = 0; i < parts.length; i++) {
    const part = parts[i] ?? ''
    const next = parts[i + 1]
    if (i === 0 && part === 'stops') {
      if (next !== undefined && /^\d+$/.test(next)) {
        const n = Number(next)
        const title = titleOf(draft, n)
        out.push(title ? `Stop ${n + 1} (${title})` : `Stop ${n + 1}`)
        i++
      } else {
        out.push('Stops')
      }
    } else if (/^\d+$/.test(part)) {
      out[out.length - 1] = `${out[out.length - 1] ?? ''} ${Number(part) + 1}`.trim()
    } else {
      const word = WORDS[part] ?? part.replace(/_/g, ' ')
      out.push(i === 0 ? word : word.toLowerCase())
    }
  }
  return out.join(' › ')
}

/** Errors first, then warnings; within each, in document order as the server sent them. */
export function sortIssues(issues: ValidationIssue[]): ValidationIssue[] {
  const rank = (i: ValidationIssue) => (i.severity === 'error' ? 0 : 1)
  return issues
    .map((issue, n) => ({ issue, n }))
    .sort((a, b) => rank(a.issue) - rank(b.issue) || a.n - b.n)
    .map((x) => x.issue)
}

export function counts(issues: ValidationIssue[]): { errors: number; warnings: number } {
  const errors = issues.filter((i) => i.severity === 'error').length
  return { errors, warnings: issues.length - errors }
}

const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`

/** One line for the top of the check: what stands between the draft and publishing. */
export function summary(issues: ValidationIssue[]): string {
  const { errors, warnings } = counts(issues)
  if (errors === 0 && warnings === 0) return 'The draft is ready to publish.'
  if (errors === 0) return `The draft can be published. ${plural(warnings, 'warning')} to look at.`
  const also = warnings > 0 ? ` and ${plural(warnings, 'warning')}` : ''
  return `${plural(errors, 'problem')} to fix before publishing${also}.`
}

export function formatBytes(n: number | undefined): string {
  if (n == null) return '—'
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}
