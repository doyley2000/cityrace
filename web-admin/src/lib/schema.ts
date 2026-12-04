// Client-side map validation against contracts/map-schema.json (imported directly,
// never copied). The server's internal/mapdef is the authority on publish; this gives
// editors the same schema feedback instantly while they type.
import Ajv2020, { type ErrorObject } from 'ajv/dist/2020'
import addFormats from 'ajv-formats'
import mapSchema from '../../../contracts/map-schema.json'
import type { components } from '../api/generated/schema'

export type MapDocument = components['schemas']['MapDefinition']

export interface SchemaIssue {
  /** JSON Pointer into the document, e.g. /stops/1/challenge. Same shape as the API's ValidationIssue.path. */
  path: string
  message: string
  /** Schema keyword that failed, e.g. "required". */
  rule: string
}

const ajv = new Ajv2020({ allErrors: true, strict: false })
addFormats(ajv)
const validate = ajv.compile(mapSchema)

// Keywords that only say "a sub-schema failed"; the specific cause is reported alongside.
const WRAPPERS = new Set(['oneOf', 'anyOf', 'allOf', 'if', 'then', 'else', '$ref'])

function message(e: ErrorObject): string {
  if (e.keyword === 'false schema') return 'property is not allowed here'
  if (e.keyword === 'additionalProperties') {
    return `unknown property '${String((e.params as { additionalProperty: string }).additionalProperty)}'`
  }
  return e.message ?? e.keyword
}

/** Validates a map document; returns no issues when it conforms. */
export function validateMap(doc: unknown): SchemaIssue[] {
  if (validate(doc)) return []
  const errors = validate.errors ?? []
  const specific = errors.filter((e) => !WRAPPERS.has(e.keyword))
  const seen = new Set<string>()
  const out: SchemaIssue[] = []
  for (const e of specific.length > 0 ? specific : errors) {
    const issue = { path: e.instancePath, message: message(e), rule: e.keyword }
    const key = `${issue.path}\u0000${issue.message}`
    if (!seen.has(key)) {
      seen.add(key)
      out.push(issue)
    }
  }
  return out
}
