// An in-memory stand-in for the admin API, served from inside the browser with page.route.
// It answers with the shapes of contracts/api.yaml (the generated types keep it honest) and
// is strict where the real API is: bearer token on every admin call, If-Match on saves,
// no publishing of a draft that is not valid.
import type { Page, Route } from '@playwright/test'
import type { components } from '../src/api/generated/schema'

type Schemas = components['schemas']
type Draft = Schemas['MapDraft']

interface StoredMap {
  id: string
  revision: number
  draft: Draft
  savedDraft: string
  publishedDraft: string | null
  versions: Schemas['MapVersion'][]
  updatedAt: string
}

const EDITOR = '01938c2e-7a10-7000-8000-00000000e2e0'
const TOKEN = 'e2e-access-token'

const json = (route: Route, status: number, body: unknown, headers: Record<string, string> = {}) =>
  route.fulfill({ status, contentType: 'application/json', headers, body: JSON.stringify(body) })

const problem = (route: Route, status: number, code: string, title: string) =>
  route.fulfill({
    status,
    contentType: 'application/problem+json',
    body: JSON.stringify({ type: 'about:blank', title, status, code } satisfies Schemas['Problem']),
  })

/** The checks the test's happy path passes through; the real API validates the whole schema. */
function validate(draft: Draft): Schemas['ValidationReport'] {
  const issues: Schemas['ValidationIssue'][] = []
  const rules = (draft.rules ?? {}) as Record<string, unknown>
  const missing = ['scoring', 'verification', 'team', 'movement'].filter((key) => !(key in rules))
  if (missing.length > 0) {
    const names = missing.map((key) => `'${key}'`).join(', ')
    issues.push({
      path: '/rules',
      message: `missing properties ${names}`,
      severity: 'error',
      rule: 'required',
    })
  }
  const stops = (draft.stops ?? []) as Record<string, unknown>[]
  if (stops.length === 0) {
    issues.push({
      path: '/stops',
      message: 'minItems: got 0, want 1',
      severity: 'error',
      rule: 'minItems',
    })
  }
  stops.forEach((stop, index) => {
    if (!stop.challenge) {
      issues.push({
        path: `/stops/${index}`,
        message: "missing property 'challenge'",
        severity: 'error',
        rule: 'required',
      })
    }
  })
  return { valid: issues.length === 0, issues }
}

export interface FakeApi {
  /** Every admin map the fake holds, by id. */
  maps: Map<string, StoredMap>
}

export async function fakeApi(page: Page): Promise<FakeApi> {
  const maps = new Map<string, StoredMap>()
  const now = () => new Date().toISOString()

  const summary = (map: StoredMap): Schemas['AdminMapSummary'] => {
    const current = map.versions.find((version) => version.status === 'current')
    return {
      map_id: map.id,
      title: map.id,
      city: 'New York City',
      status: map.versions.length > 0 ? 'published' : 'draft',
      current_version: current?.version ?? null,
      draft_has_unpublished_changes: map.savedDraft !== map.publishedDraft,
      updated_at: map.updatedAt,
      updated_by: EDITOR,
    }
  }
  const detail = (map: StoredMap): Schemas['AdminMap'] => ({
    ...summary(map),
    draft: map.draft,
    validation: validate(map.draft),
  })
  const etag = (map: StoredMap) => ({ ETag: `"r${map.revision}"` })

  await page.route('**/v1/**', async (route) => {
    const request = route.request()
    const method = request.method()
    const path = new URL(request.url()).pathname
    const body = () => (request.postDataJSON() ?? {}) as Record<string, unknown>

    if (method === 'POST' && path === '/v1/auth/dev') {
      const tokens: Schemas['AuthTokens'] = {
        access_token: TOKEN,
        access_token_expires_at: new Date(Date.now() + 15 * 60_000).toISOString(),
        refresh_token: 'e2e-refresh-token',
        user: {
          id: EDITOR,
          display_name: 'editor',
          email: String(body().email ?? 'editor@example.com'),
          roles: ['player', 'editor'],
          providers: [],
          created_at: now(),
        },
        is_new_user: false,
      }
      return json(route, 200, tokens)
    }
    if (request.headers().authorization !== `Bearer ${TOKEN}`) {
      return problem(route, 401, 'invalid_token', 'Unauthorized')
    }

    if (path === '/v1/admin/maps' && method === 'GET') {
      return json(route, 200, { items: [...maps.values()].map(summary) })
    }
    if (path === '/v1/admin/maps' && method === 'POST') {
      const id = String(body().map_id)
      if (maps.has(id)) return problem(route, 409, 'map_exists', 'Conflict')
      const draft: Draft = {
        schema_version: '1.0.0',
        map: {
          id,
          version: 0,
          kind: 'race',
          title: { 'en-US': id },
          city: 'New York City',
          timezone: 'America/New_York',
          default_locale: 'en-US',
        },
        route: { mode: 'linear' },
        rules: {},
        stops: [],
      }
      const map: StoredMap = {
        id,
        revision: 1,
        draft,
        savedDraft: JSON.stringify(draft),
        publishedDraft: null,
        versions: [],
        updatedAt: now(),
      }
      maps.set(id, map)
      return json(route, 201, detail(map), etag(map))
    }

    const [, id, action] = /^\/v1\/admin\/maps\/([^/]+)(?:\/([a-z]+))?$/.exec(path) ?? []
    const map = id ? maps.get(id) : undefined
    if (!map) return problem(route, 404, 'not_found', 'Not Found')

    if (!action && method === 'GET') return json(route, 200, detail(map), etag(map))
    if (action === 'draft' && method === 'PUT') {
      if (request.headers()['if-match'] !== `"r${map.revision}"`) {
        return problem(route, 412, 'precondition_failed', 'Precondition Failed')
      }
      map.draft = body()
      map.savedDraft = JSON.stringify(map.draft)
      map.revision += 1
      map.updatedAt = now()
      return json(
        route,
        200,
        { saved_at: map.updatedAt, validation: validate(map.draft) },
        etag(map),
      )
    }
    if (action === 'validate' && method === 'POST') return json(route, 200, validate(map.draft))
    if (action === 'versions' && method === 'GET') return json(route, 200, { items: map.versions })
    if (action === 'publish' && method === 'POST') {
      if (!validate(map.draft).valid)
        return problem(route, 422, 'validation_failed', 'Unprocessable Content')
      const makeCurrent = body().make_current !== false
      if (makeCurrent) {
        map.versions = map.versions.map((version) =>
          version.status === 'current' ? { ...version, status: 'published' } : version,
        )
      }
      const version: Schemas['MapVersion'] = {
        map_id: map.id,
        version: map.versions.length + 1,
        status: makeCurrent ? 'current' : 'published',
        schema_version: '1.0.0',
        published_at: now(),
        published_by: EDITOR,
        release_notes:
          typeof body().release_notes === 'string' ? String(body().release_notes) : undefined,
        document_sha256: 'e2e0'.repeat(16),
      }
      map.versions = [...map.versions, version]
      map.publishedDraft = map.savedDraft
      map.updatedAt = now()
      return json(route, 201, version)
    }
    return problem(route, 501, 'not_implemented', `The fake API has no ${method} ${path}`)
  })

  return { maps }
}
