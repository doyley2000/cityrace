import { readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'
import { validateMap } from './schema'

const repo = join(__dirname, '../../..')
const json = (p: string): unknown => JSON.parse(readFileSync(join(repo, p), 'utf8'))

// The same fixtures `make contracts` and backend/internal/mapdef check.
describe('validateMap', () => {
  it('accepts the seed maps', () => {
    for (const f of readdirSync(join(repo, 'docs/seed-maps'))) {
      expect(validateMap(json(`docs/seed-maps/${f}`))).toEqual([])
    }
  })

  it('accepts the bundle-form example', () => {
    expect(validateMap(json('contracts/examples/nyc-midtown-to-the-park.bundle.json'))).toEqual([])
  })

  const invalid = readdirSync(join(repo, 'contracts/examples/invalid')).filter((f) =>
    f.startsWith('map-'),
  )
  it.each(invalid)('rejects %s', (f) => {
    expect(validateMap(json(`contracts/examples/invalid/${f}`))).not.toEqual([])
  })

  it('reports a JSON Pointer and the failing keyword', () => {
    const doc = json('docs/seed-maps/nyc-midtown-to-the-park.json') as { map: { title?: unknown } }
    delete doc.map.title
    expect(validateMap(doc)).toContainEqual({
      path: '/map',
      rule: 'required',
      message: "must have required property 'title'",
    })
  })

  it('names a disallowed property', () => {
    const issues = validateMap(
      json('contracts/examples/invalid/map-linear-with-required-count.json'),
    )
    expect(issues).toContainEqual(
      expect.objectContaining({ path: '/route/required_stop_count', rule: 'false schema' }),
    )
  })
})
