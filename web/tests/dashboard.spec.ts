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

test('lets a student choose several options and marks them all-or-nothing', async ({ page }) => {
  await mockDashboardApi(page, undefined, ['a', 'c'])
  await page.goto('/')
  await page.getByRole('button', { name: 'Start assessment' }).click()
  await expect(page.getByText('Select all that apply.')).toBeVisible()
  await expect(page.getByText('Multiple choice · select all that apply')).toBeVisible()
  await expect(page.getByRole('radio')).toHaveCount(0)
  const options = page.getByRole('checkbox')
  let saved = page.waitForResponse((response) => response.url().includes('/answers/') && response.ok())
  await options.nth(2).check()
  expect((await saved).request().postDataJSON().response.value).toBe('c')
  saved = page.waitForResponse((response) => response.url().includes('/answers/') && response.ok())
  await options.nth(0).check()
  expect((await saved).request().postDataJSON().response.value).toBe('a,c')
  await expect(options.nth(0)).toBeChecked()
  await expect(options.nth(2)).toBeChecked()
  await page.getByRole('button', { name: 'Exam Controls' }).click()
  await page.getByRole('button', { name: 'Submit exam', exact: true }).click()
  await page.getByRole('button', { name: 'Submit assessment', exact: true }).click()
  await expect(page.getByText(/MCQ score 1\//)).toBeVisible()
  await expect(page.getByText('CORRECT ANSWERS: A, C')).toBeVisible()
  await expect(page.locator('.answer-option.is-correct')).toHaveCount(2)
  await expect(page.locator('.answer-option.is-missed')).toHaveCount(0)
})

test('keeps publication blocked until the full source region is resolved', async ({ page }) => {
  const api = await mockDashboardApi(page, [
    { id: 'draft-q1', type: 'short_answer', prompt: 'First question', modelAnswer: '', choices: null, sourcePages: [1] },
    { id: 'draft-q2', type: 'short_answer', prompt: 'Second question', modelAnswer: '', choices: null, sourcePages: [1] },
  ])
  const resolved = new Set<string>()
  await page.route('**/api/imports/*/issues', (route) => route.fulfill({
    json: [
      { id: 'problem', page: 1, severity: 'critical', reason: 'Question region could not be read.', resolved: resolved.has('problem'),
        evidence: { Source: 'tesseract', Original: 'raw OCR text', Box: { Left: 0, Top: 0, Right: 595, Bottom: 842 } } },
      { id: 'second', page: 2, severity: 'critical', reason: 'This image-only page needs review for missing questions, choices, figures, or values.', resolved: resolved.has('second') },
      { id: 'correction', page: 2, severity: 'info', reason: 'Automatic spelling correction.', resolved: false },
      { id: 'warning', page: 3, severity: 'warning', reason: 'Nonblocking OCR warning.', resolved: false },
    ],
  }))
  await page.route('**/api/imports/*/issues/*/resolve', (route) => {
    const issueId = new URL(route.request().url()).pathname.split('/').at(-2)!
    if (route.request().postDataJSON().regionComplete) resolved.add(issueId)
    return route.fulfill({ json: { id: 'question' } })
  })
  await page.goto('/')
  await page.getByRole('button', { name: 'Upload paper', exact: true }).click()
  await page.locator('#paper-file').setInputFiles(path.resolve('public/mock/cs101-reference.pdf'))
  await page.getByRole('button', { name: 'Upload & convert' }).click()
  await expect(page.getByRole('progressbar', { name: 'PDF conversion progress' })).toBeVisible()
  api.finishImport()
  await page.getByRole('button', { name: 'Review conversion' }).click()

  const editor = page.getByRole('dialog', { name: 'Review conversion' })
  const publish = editor.getByRole('button', { name: 'Publish for practice' })
  const resolve = editor.getByRole('button', { name: 'Resolve issues' })
  await expect(publish).toBeDisabled()
  await expect(resolve).toBeVisible()
  await expect(editor.getByText('Question region could not be read.')).toHaveCount(0)
  expect((await resolve.boundingBox())!.x).toBeLessThan((await publish.boundingBox())!.x)
  await resolve.click()

  const issues = page.getByRole('dialog', { name: 'Resolve issues' })
  await expect(issues).toBeVisible()
  const firstPage = issues.getByRole('region', { name: 'Page 1' })
  const secondPage = issues.getByRole('region', { name: 'Page 2' })
  await expect(firstPage).toBeVisible()
  await expect(secondPage).toBeVisible()
  await expect(secondPage.getByText('This page needs review for missing questions, choices, figures, or values.')).toBeVisible()
  await expect(issues.getByText(/tesseract|raw OCR text/)).toHaveCount(0)
  await expect(issues.getByText('Automatic spelling correction.')).toHaveCount(0)
  await expect(issues.getByText('Nonblocking OCR warning.')).toHaveCount(0)
  await firstPage.getByRole('button', { name: 'Repair region' }).click()
  await expect(issues.getByRole('combobox')).toHaveCount(0)
  await expect(issues.getByText(/tesseract|raw OCR text/)).toHaveCount(0)
  const firstQuestion = firstPage.getByRole('group', { name: 'Question 1' })
  const secondQuestion = firstPage.getByRole('group', { name: 'Question 2' })
  await expect(firstQuestion).toBeVisible()
  await expect(secondQuestion).toBeVisible()
  const prompt = firstQuestion.getByRole('textbox', { name: 'Question/Prompt', exact: true })
  await firstQuestion.getByRole('textbox', { name: 'Answer choices', exact: true }).focus()
  await expect(firstQuestion.getByRole('textbox', { name: 'Answer choices' })).toHaveAttribute('placeholder', /Red\nBlue\nGreen/)
  await prompt.fill('First verified question')
  await expect(prompt).toHaveCSS('outline-offset', '-2px')
  await expect(secondQuestion.getByRole('checkbox')).toBeDisabled()
  await firstQuestion.getByRole('button', { name: 'Save correction', exact: true }).click()
  await expect(issues.getByText('Source correction saved.')).toBeVisible()
  await secondQuestion.getByRole('checkbox').check()
  await secondQuestion.getByRole('button', { name: 'Save and resolve region' }).click()
  await expect(firstPage).toHaveCount(0)
  await issues.getByRole('button', { name: 'Back to draft' }).click()
  await expect(publish).toBeDisabled()
  await resolve.click()

  await secondPage.getByRole('button', { name: 'Repair region' }).click()
  await secondPage.getByRole('textbox', { name: 'Question/Prompt', exact: true }).fill('Missing question')
  await secondPage.getByRole('checkbox').check()
  await secondPage.getByRole('button', { name: 'Save and resolve region' }).click()
  await expect(issues).toHaveCount(0)
  await expect(resolve).toHaveCount(0)
  await expect(publish).toBeEnabled()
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

test('lets a reviewer allow several correct options before publishing', async ({ page }) => {
  const api = await mockDashboardApi(page, [{
    id: 'draft-q1', type: 'multiple_choice', prompt: 'Which statements are true?', modelAnswer: '',
    choices: [
      { id: 'c1', label: 'A', text: 'One', correct: true },
      { id: 'c2', label: 'B', text: 'Two', correct: false },
      { id: 'c3', label: 'C', text: 'Three', correct: false },
    ],
  }])
  await page.goto('/')
  await page.getByRole('button', { name: 'Upload paper', exact: true }).click()
  await page.locator('#paper-file').setInputFiles(path.resolve('public/mock/cs101-reference.pdf'))
  await page.getByRole('button', { name: 'Upload & convert' }).click()
  api.finishImport()
  await page.getByRole('button', { name: 'Review conversion' }).click()
  const editor = page.getByRole('dialog', { name: 'Review conversion' })
  const correct = editor.getByLabel('Correct')
  // One answer: marking C moves the mark from A.
  await correct.nth(2).check()
  await expect(correct.nth(0)).not.toBeChecked()
  // Several answers: A and C stay marked together.
  await editor.getByLabel('Students can select several options').check()
  await correct.nth(0).check()
  await expect(correct.nth(2)).toBeChecked()
  const saved = page.waitForRequest((request) => request.method() === 'PUT' && request.url().endsWith('/draft'))
  await editor.getByRole('button', { name: 'Publish for practice' }).click()
  const [question] = (await saved).postDataJSON()
  expect(question.selection).toBe('multiple')
  expect(question.choices.map((choice: { correct: boolean }) => choice.correct)).toEqual([true, false, true])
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

test('confirms deletion of an uploaded paper and keeps the CS101 sample in the library', async ({ page }) => {
  const api = await mockDashboardApi(page)
  api.failImport()
  await page.goto('/')
  const library = page.getByRole('navigation', { name: 'Paper library' })
  const paper = library.getByRole('button', { name: /Uploaded practice paper/ })
  await paper.click()
  const actions = page.locator('.source-paper-actions')
  await expect(actions.getByRole('button', { name: 'View PDF' })).toBeVisible()
  await actions.getByRole('button', { name: 'Delete', exact: true }).click()
  const confirmation = page.getByRole('dialog', { name: 'Delete uploaded paper?' })
  await expect(confirmation).toContainText('saved attempts')
  await confirmation.getByRole('button', { name: 'Cancel' }).click()
  await expect(paper).toBeVisible()

  await actions.getByRole('button', { name: 'Delete', exact: true }).click()
  const deleted = page.waitForResponse((response) => response.request().method() === 'DELETE')
  await confirmation.getByRole('button', { name: 'Delete paper' }).click()
  expect((await deleted).status()).toBe(204)
  await expect(confirmation).not.toBeVisible()
  await expect(paper).toHaveCount(0)
  await expect(library.getByRole('button', { name: /Introduction to Computer Science/ })).toBeVisible()
  await expect(actions.getByRole('button', { name: 'Delete', exact: true })).toHaveCount(0)

  await page.reload()
  await expect(library.getByRole('button', { name: /Introduction to Computer Science/ })).toBeVisible()
  await expect(paper).toHaveCount(0)
})

test('displays the renamed CS101 sample without a Delete button', async ({ page }) => {
  await mockDashboardApi(page)
  await page.goto('/')
  await expect(page.getByRole('heading', { name: '[Sample Paper] Introduction to Computer Science', exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Start assessment' })).toBeEnabled()
  await expect(page.getByRole('button', { name: 'View PDF' })).toBeEnabled()
  await expect(page.getByRole('button', { name: 'Delete', exact: true })).toHaveCount(0)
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
