// The one happy path an editor walks: sign in, create a map, put a stop on it, write its
// question, set the rules, save, publish, and see version 1 live.
import { expect, test } from '@playwright/test'
import { fakeApi } from './fake-api'

const real = process.env.E2E_API === 'real'

test('an editor builds a map and publishes version 1', async ({ page }) => {
  // The basemap is decoration here. A blank style keeps the test off the public tile server.
  await page.route('https://tiles.openfreemap.org/**', (route) =>
    route.fulfill({
      contentType: 'application/json',
      body: JSON.stringify({ version: 8, sources: {}, layers: [] }),
    }),
  )
  if (!real) await fakeApi(page)
  // A real API keeps what earlier runs created, so every run there needs its own id.
  const mapId = real ? `e2e-${Date.now().toString(36)}` : 'e2e-clock-walk'

  await page.goto('/sign-in')
  await page.getByRole('button', { name: 'Sign in as editor' }).click()
  await expect(page).toHaveURL(/\/maps$/)

  await page.getByPlaceholder('brooklyn-bridge-loop').fill(mapId)
  await page.getByRole('button', { name: 'Create map' }).click()
  await expect(page).toHaveURL(new RegExp(`/maps/${mapId}$`))
  await expect(page.getByRole('heading', { name: mapId })).toBeVisible()
  const readiness = page.getByRole('group').filter({ hasText: 'Ready to publish?' })
  await expect(readiness).toContainText('issues')

  // A stop goes where the editor clicks on the map.
  const canvas = page.getByRole('region', { name: 'Map' })
  await expect(canvas).toBeVisible()
  await page.getByRole('button', { name: 'Add stop' }).click()
  await canvas.click({ position: { x: 380, y: 290 } })
  await expect(page.getByRole('list', { name: 'Stop order' }).getByRole('listitem')).toHaveCount(1)

  const stop = page.getByRole('region', { name: 'Selected stop' })
  await stop.getByLabel('Title').fill('The Clock')
  await stop.getByLabel('Clue that leads here').fill('Meet where the four faces agree.')
  await stop.getByLabel('Type').selectOption({ label: 'Question' })
  await stop.getByLabel('Prompt').fill('How many faces does the clock have?')
  await stop.getByLabel('Accepted answers, one per line').fill('four\n4')

  await page.getByRole('tab', { name: 'Rules' }).click()
  await page.getByLabel('Time limit (minutes)').fill('120')
  await expect(readiness).toContainText('Yes')

  const saving = page.waitForRequest(
    (request) =>
      request.method() === 'PUT' && request.url().endsWith(`/v1/admin/maps/${mapId}/draft`),
  )
  await page.getByRole('button', { name: 'Save draft' }).click()
  const saved = (await saving).postDataJSON() as {
    rules: { scoring: { time_limit_seconds: number } }
    stops: {
      title: string
      location: { lat: number; lng: number }
      challenge: Record<string, unknown>
    }[]
  }
  expect(saved.rules.scoring.time_limit_seconds).toBe(7200)
  expect(saved.stops).toHaveLength(1)
  expect(saved.stops[0]).toMatchObject({
    title: 'The Clock',
    approach_clue: 'Meet where the four faces agree.',
    challenge: {
      type: 'question',
      prompt: 'How many faces does the clock have?',
      answer: { accepted_answers: ['four', '4'] },
    },
  })
  // The click landed on the map of New York, not at 0,0.
  expect(saved.stops[0]?.location.lat).toBeGreaterThan(40)
  expect(saved.stops[0]?.location.lng).toBeLessThan(-73)
  await expect(page.getByText('All changes saved')).toBeVisible()

  await page.getByRole('link', { name: 'Publish…' }).click()
  await expect(page.getByRole('heading', { name: `Publish ${mapId}` })).toBeVisible()
  const check = page.getByRole('region', { name: 'Draft check' })
  await expect(check.getByText('The draft is ready to publish.')).toBeVisible()
  await check.getByLabel('Release notes (optional)').fill('First release.')
  await check.getByRole('button', { name: 'Publish version 1' }).click()
  await check.getByRole('button', { name: 'Confirm publish' }).click()
  await expect(check.getByText('Published version 1. New races use it from now on.')).toBeVisible()

  const versions = page.getByRole('region', { name: 'Versions' })
  const row = versions.getByRole('row').filter({ hasText: 'First release.' })
  await expect(row).toHaveCount(1)
  await expect(row.getByRole('cell').nth(0)).toHaveText('1')
  await expect(row.getByRole('cell').nth(1)).toHaveText('Current')
  await expect(check.getByRole('button', { name: 'Publish version 2' })).toBeVisible()
})
