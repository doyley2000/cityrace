import type { ValidationIssue } from './api'
import { counts, describePath, formatBytes, sortIssues, summary } from './issues'

const draft = {
  map: { default_locale: 'en-US' },
  stops: [
    { id: 'clock', title: 'The Clock' },
    { id: 'lions', title: { 'en-US': 'The Library Lions', es: 'Los Leones' } },
    { id: 'atlas' },
    {},
    { id: 'angel', title: { es: 'El Ángel' } },
  ],
}

const issue = (severity: 'error' | 'warning', path = '/'): ValidationIssue => ({
  path,
  message: 'm',
  severity,
})

describe('describePath', () => {
  it('names stops by number and title', () => {
    expect(describePath('/stops/1/challenge/answer', draft)).toBe(
      'Stop 2 (The Library Lions) › challenge › answer',
    )
    expect(describePath('/stops/0', draft)).toBe('Stop 1 (The Clock)')
    expect(describePath('/stops/2/location', draft)).toBe('Stop 3 (atlas) › location')
    expect(describePath('/stops/3/title', draft)).toBe('Stop 4 › title')
    expect(describePath('/stops/4', draft)).toBe('Stop 5 (El Ángel)')
    expect(describePath('/stops/9/hints/1/text')).toBe('Stop 10 › hints 2 › text')
    expect(describePath('/stops', draft)).toBe('Stops')
  })

  it('names the other parts of the map', () => {
    expect(describePath('')).toBe('Whole map')
    expect(describePath('/')).toBe('Whole map')
    expect(describePath('/rules/scoring/time_limit_seconds')).toBe(
      'Rules › scoring › time limit seconds',
    )
    expect(describePath('/rules/movement/rules/0/penalty_seconds')).toBe(
      'Rules › movement › rules 1 › penalty seconds',
    )
    expect(describePath('/assets/2')).toBe('Assets 3')
    expect(describePath('/map/title')).toBe('Map details › title')
    expect(describePath('/extensions/a~1b~0c')).toBe('extensions › a/b~c')
  })
})

describe('issue lists', () => {
  it('puts errors first and keeps the server order otherwise', () => {
    const list = [
      issue('warning', '/a'),
      issue('error', '/b'),
      issue('warning', '/c'),
      issue('error', '/d'),
    ]
    expect(sortIssues(list).map((i) => i.path)).toEqual(['/b', '/d', '/a', '/c'])
    expect(counts(list)).toEqual({ errors: 2, warnings: 2 })
  })

  it('sums the check up in one line', () => {
    expect(summary([])).toBe('The draft is ready to publish.')
    expect(summary([issue('warning')])).toBe('The draft can be published. 1 warning to look at.')
    expect(summary([issue('error')])).toBe('1 problem to fix before publishing.')
    expect(summary([issue('error'), issue('error'), issue('warning'), issue('warning')])).toBe(
      '2 problems to fix before publishing and 2 warnings.',
    )
  })

  it('formats download sizes', () => {
    expect(formatBytes(undefined)).toBe('—')
    expect(formatBytes(900)).toBe('900 B')
    expect(formatBytes(4096)).toBe('4 KB')
    expect(formatBytes(3 * 1024 * 1024)).toBe('3.0 MB')
  })
})
