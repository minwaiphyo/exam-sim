import { expect, test } from '@playwright/test'
import path from 'node:path'
import { exam } from '../src/exam/fixtures'
import { demoSummary, mockDashboardApi } from './dashboard-api-mock'

test.beforeEach(async ({ page }) => {
  await page.route('**/api/me', (route) => route.fulfill({ json: { email: 'student@example.test' } }))
})

test('shows the server paper and keeps the dashboard usable on a phone', async ({ page }) => {
  await mockDashboardApi(page)
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'My papers 1' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Start assessment' })).toBeEnabled()
  expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false)
  await page.getByRole('searchbox', { name: 'Search papers' }).fill('not-a-paper')
  await expect(page.getByText('No papers found')).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(page.getByRole('navigation', { name: 'Paper library' }).getByRole('button')).toHaveCount(1)
})

test('uses the API to configure, start, save, resume, submit and review an attempt', async ({ page }) => {
  await mockDashboardApi(page)
  await page.goto('/')
  await page.getByRole('button', { name: 'Configure', exact: true }).click()
  await page.getByLabel('Exam duration').selectOption('30')
  const preferences = page.waitForRequest((request) =>
    request.method() === 'PUT' && request.url().endsWith(`/api/me/exams/${exam.backendId}/settings`),
  )
  await page.getByRole('button', { name: 'Save settings', exact: true }).click()
  expect((await preferences).postDataJSON().durationMinutes).toBe(30)
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await page.getByRole('button', { name: 'Start assessment' }).click()
  await expect(page).toHaveURL(/\/exam\?attempt=[a-f0-9-]{36}$/)
  const originalURL = page.url()
  await expect(page.getByTestId('exam-timer')).toHaveText(/^00:(30:00|29:5[0-9])$/)
  const saved = page.waitForResponse((response) => response.url().includes('/answers/') && response.ok())
  await page.getByRole('radio').nth(1).check()
  expect((await saved).request().postDataJSON()).toMatchObject({ expectedRevision: 0, response: { value: 'b' } })
  await page.getByRole('button', { name: 'Exam Controls' }).click()
  await page.getByRole('link', { name: 'Return to dashboard' }).click()
  await page.getByRole('button', { name: 'Resume assessment' }).click()
  await expect(page).toHaveURL(originalURL)
  await expect(page.getByRole('radio').nth(1)).toBeChecked()
  await page.getByRole('button', { name: 'Exam Controls' }).click()
  await page.getByRole('button', { name: 'Submit exam', exact: true }).click()
  await page.getByRole('button', { name: 'Submit assessment', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Your practice attempt is complete.' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Solution' })).toBeVisible()
  await page.goto('/')
  await page.getByRole('button', { name: 'Attempt history' }).click()
  await expect(page.getByRole('link', { name: /Review attempt from/ })).toBeVisible()
})

test('uploads a PDF, displays backend progress and publishes corrected questions', async ({ page }) => {
  const api = await mockDashboardApi(page)
  await page.goto('/')
  await page.getByRole('button', { name: 'Upload paper', exact: true }).click()
  await page.locator('#paper-file').setInputFiles(path.resolve('public/mock/cs101-reference.pdf'))
  const uploaded = page.waitForRequest((request) => request.method() === 'POST' && request.url().endsWith('/api/imports'))
  await page.getByRole('button', { name: 'Upload & convert' }).click()
  expect((await uploaded).postData()).toContain('name="question_paper"')
  await expect(page.getByRole('progressbar', { name: 'PDF conversion progress' })).toHaveAttribute('value', '25')
  api.finishImport()
  await page.getByRole('button', { name: 'Review conversion' }).click()
  const editor = page.getByRole('dialog', { name: 'Review conversion' })
  await expect(editor.getByRole('link', { name: 'Open original PDF' })).toBeVisible()
  await editor.getByLabel('Prompt').fill('Corrected prompt')
  const saved = page.waitForRequest((request) => request.method() === 'PUT' && request.url().endsWith('/draft'))
  await editor.getByRole('button', { name: 'Publish for practice' }).click()
  expect((await saved).postDataJSON()[0].prompt).toBe('Corrected prompt')
  await expect(editor).not.toBeVisible()
  await expect(page.getByRole('main').getByRole('heading', { name: 'Uploaded practice paper' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Start assessment' })).toBeEnabled()
})

test('retries a failed server conversion and rejects an invalid PDF', async ({ page }) => {
  const api = await mockDashboardApi(page)
  api.failImport()
  await page.goto('/')
  await page.getByRole('navigation', { name: 'Paper library' }).getByRole('button', { name: /Uploaded practice paper/ }).click()
  await page.getByRole('button', { name: 'Retry conversion' }).click()
  await expect(page.getByRole('progressbar')).toHaveAttribute('value', '25')
  await page.getByRole('button', { name: 'Upload paper', exact: true }).click()
  await page.locator('#paper-file').setInputFiles({ name: 'invalid.pdf', mimeType: 'application/pdf', buffer: Buffer.from('invalid') })
  await page.getByRole('button', { name: 'Upload & convert' }).click()
  await expect(page.getByRole('alert')).toContainText('Choose a readable PDF')
})

test('reports and retries a published-exam list failure', async ({ page }) => {
  await mockDashboardApi(page)
  let serveError = true
  await page.route('**/api/exams', (route) => serveError
    ? route.fulfill({ status: 500, json: { error: { message: 'Could not load exams.' } } })
    : route.fulfill({ json: { exams: [demoSummary] } }))
  await page.goto('/')
  await expect(page.getByRole('alert')).toContainText('Could not load exams.')
  serveError = false
  await page.getByRole('button', { name: 'Try again', exact: true }).click()
  await expect(page.getByRole('navigation', { name: 'Paper library' }).getByRole('button', { name: /Introduction to Computer Science/ })).toBeVisible()
})
