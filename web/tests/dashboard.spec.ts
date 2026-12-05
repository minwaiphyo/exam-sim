import { expect, test } from '@playwright/test'
import path from 'node:path'

test.beforeEach(async ({ page }) => {
  await page.route('**/api/me', (route) =>
    route.fulfill({ json: { email: 'student@example.test' } }),
  )
  await page.goto('/')
})

test('preserves access to the existing sign-in and sign-up screen', async ({
  page,
}) => {
  await page.getByRole('link', { name: 'Open sign in', exact: true }).click()
  await expect(page).toHaveURL(/\/auth$/)
  await expect(
    page.getByRole('heading', { name: 'Sign in', exact: true }),
  ).toBeVisible()
  await expect(page.getByLabel('Email', { exact: true })).toBeVisible()
  await page
    .getByRole('button', { name: 'Create an account', exact: true })
    .click()
  await expect(
    page.getByRole('heading', { name: 'Create account', exact: true }),
  ).toBeVisible()
  await page
    .getByRole('link', { name: 'Back to paper dashboard', exact: true })
    .click()
  await expect(
    page.getByRole('heading', { name: 'My papers 4', exact: true }),
  ).toBeVisible()
})

test('shows uploaded papers on the left and selected exam details on the right', async ({
  page,
}) => {
  await expect(page.getByRole('heading', { name: 'My papers 4' })).toBeVisible()
  await expect(
    page.getByRole('navigation', { name: 'Paper library' }).getByRole('button'),
  ).toHaveCount(4)
  await expect(
    page.getByRole('main').getByRole('heading', {
      name: 'Introduction to Computer Science',
      exact: true,
    }),
  ).toBeVisible()
  await expect(
    page.getByRole('heading', { name: 'Exam settings', exact: true }),
  ).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Start assessment', exact: true }),
  ).toBeVisible()
  expect(
    await page.evaluate(() =>
      localStorage.getItem(
        'examsim.mock.v1:' + encodeURIComponent('student@example.test'),
      ),
    ),
  ).toBeNull()
})

test('searches and filters papers and recovers from no results', async ({
  page,
}) => {
  await page
    .getByRole('searchbox', { name: 'Search papers' })
    .fill('not-a-paper')
  await expect(page.getByText('No papers found')).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await page
    .getByRole('combobox', { name: 'Filter papers' })
    .selectOption('failed')
  const library = page.getByRole('navigation', { name: 'Paper library' })
  await expect(library.getByRole('button')).toHaveCount(1)
  await expect(library.getByRole('button')).toContainText('Calculus II')
})

test('never previews another paper’s source when the selected sample has no PDF', async ({
  page,
}) => {
  await page
    .getByRole('navigation', { name: 'Paper library' })
    .getByRole('button', { name: /Discrete Mathematics/ })
    .click()
  await expect(
    page.getByRole('button', { name: 'View PDF', exact: true }),
  ).toBeDisabled()
  await expect(page.getByRole('main')).toContainText(
    'No source PDF is attached.',
  )
})

test('starts a sample only on request and resumes its original attempt from the dashboard', async ({
  page,
}) => {
  await page
    .getByRole('button', { name: 'Start assessment', exact: true })
    .click()
  await expect(page).toHaveURL(/\/exam$/)
  await page.getByRole('radio').nth(1).check()
  const deadline = await page.evaluate(
    () =>
      JSON.parse(
        localStorage.getItem(
          'examsim.mock.v1:' + encodeURIComponent('student@example.test'),
        )!,
      ).attempt.deadlineAt,
  )
  await page.getByRole('button', { name: 'Exam Controls', exact: true }).click()
  await page.getByRole('link', { name: 'Return to dashboard' }).click()
  await expect(page).toHaveURL(/\/$/)
  await page
    .getByRole('button', { name: 'Resume assessment', exact: true })
    .click()
  await expect(page.getByRole('radio').nth(1)).toBeChecked()
  expect(
    await page.evaluate(
      () =>
        JSON.parse(
          localStorage.getItem(
            'examsim.mock.v1:' + encodeURIComponent('student@example.test'),
          )!,
        ).attempt.deadlineAt,
    ),
  ).toBe(deadline)
})

test('configures the sample and applies permitted tools to the started attempt', async ({
  page,
}) => {
  await page.getByRole('button', { name: 'Configure', exact: true }).click()
  await page.getByLabel('Exam duration').selectOption('30')
  await page.getByLabel('Enable basic calculator').uncheck()
  await page.getByRole('button', { name: 'Save settings', exact: true }).click()
  await expect(
    page.getByRole('dialog', { name: 'Assessment settings' }),
  ).not.toBeVisible()
  await page.reload()
  await expect(page.getByText('30 minutes', { exact: true })).toBeVisible()
  await page
    .getByRole('button', { name: 'Start assessment', exact: true })
    .click()
  await expect(
    page.getByRole('tab', { name: 'Calculator', exact: true }),
  ).toHaveCount(0)
  expect(
    await page.evaluate(
      () =>
        JSON.parse(
          localStorage.getItem(
            'examsim.mock.v1:' + encodeURIComponent('student@example.test'),
          )!,
        ).attempt.settings.durationMinutes,
    ),
  ).toBe(30)
})

test('retries a completed assessment from the dashboard only after confirmation', async ({
  page,
}) => {
  await page
    .getByRole('button', { name: 'Start assessment', exact: true })
    .click()
  await page.getByRole('radio').nth(1).check()
  const oldId = await page.evaluate(
    () =>
      JSON.parse(
        localStorage.getItem(
          'examsim.mock.v1:' + encodeURIComponent('student@example.test'),
        )!,
      ).attempt.id,
  )
  await page.getByRole('button', { name: 'Exam Controls', exact: true }).click()
  await page.getByRole('button', { name: 'Submit exam', exact: true }).click()
  await page
    .getByRole('button', { name: 'Submit assessment', exact: true })
    .click()
  await page
    .getByRole('heading', {
      name: 'Your practice attempt is complete.',
      exact: true,
    })
    .waitFor()
  await page.getByRole('button', { name: 'Exam Controls', exact: true }).click()
  await page.getByRole('link', { name: 'Return to dashboard' }).click()
  await expect(
    page.getByRole('button', { name: 'Review attempt', exact: true }),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Try again', exact: true }).click()
  await expect(page.getByRole('dialog')).toContainText(
    'replaces your previous attempt',
  )
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  expect(
    await page.evaluate(
      () =>
        JSON.parse(
          localStorage.getItem(
            'examsim.mock.v1:' + encodeURIComponent('student@example.test'),
          )!,
        ).attempt.id,
    ),
  ).toBe(oldId)
  await page.getByRole('button', { name: 'Try again', exact: true }).click()
  await page
    .getByRole('button', { name: 'Start new attempt', exact: true })
    .click()
  await expect(page).toHaveURL(/\/exam$/)
  await expect(
    page.getByRole('heading', { name: 'Question 1 of 10', exact: true }),
  ).toBeVisible()
  const restarted = await page.evaluate(
    () =>
      JSON.parse(
        localStorage.getItem(
          'examsim.mock.v1:' + encodeURIComponent('student@example.test'),
        )!,
      ).attempt,
  )
  expect(restarted.id).not.toBe(oldId)
  expect(restarted.status).toBe('in_progress')
  expect(restarted.answers).toEqual({})
  await expect(page.getByRole('radio').nth(1)).not.toBeChecked()
})

test('uploads and persists the real PDF while clearly simulating conversion', async ({
  page,
}) => {
  await page.getByRole('button', { name: 'Upload paper', exact: true }).click()
  await page
    .getByLabel('Drop your PDF here')
    .setInputFiles(path.resolve('public/mock/cs101-reference.pdf'))
  await page
    .getByRole('button', { name: 'Upload & convert', exact: true })
    .click()
  await expect(
    page
      .getByRole('main')
      .getByRole('heading', { name: 'cs101 reference', exact: true }),
  ).toBeVisible()
  await expect(
    page.getByRole('progressbar', { name: 'PDF conversion progress' }),
  ).toBeVisible()
  await expect(page.getByRole('main')).toContainText(
    'Progress is simulated in this demo.',
  )
  await page.clock.install()
  await page.clock.fastForward(14000)
  await expect(
    page.getByRole('button', { name: 'Review conversion', exact: true }),
  ).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Start assessment', exact: true }),
  ).toHaveCount(0)
  await page.getByRole('button', { name: 'View PDF', exact: true }).click()
  await expect(page.getByText('Text version of this page')).toBeVisible()
  await page.getByRole('button', { name: 'Close Original paper' }).click()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'My papers 5' })).toBeVisible()
  await page
    .getByRole('navigation', { name: 'Paper library' })
    .getByRole('button', { name: /cs101 reference/ })
    .click()
  await page.getByRole('button', { name: 'View PDF', exact: true }).click()
  await expect(page.getByText('Text version of this page')).toBeVisible()
})

test('rejects a renamed non-PDF and leaves the library unchanged', async ({
  page,
}) => {
  await page.getByRole('button', { name: 'Upload paper', exact: true }).click()
  await page.locator('#paper-file').setInputFiles({
    name: 'invalid.pdf',
    mimeType: 'application/pdf',
    buffer: Buffer.from('This is not a PDF.'),
  })
  await page
    .getByRole('button', { name: 'Upload & convert', exact: true })
    .click()
  await expect(page.getByRole('alert')).toContainText(
    'does not appear to be a valid PDF',
  )
  await expect(page.getByRole('heading', { name: 'My papers 4' })).toBeVisible()
})

test('retries a failed conversion and opens an honest review-stage explanation', async ({
  page,
}) => {
  await page
    .getByRole('navigation', { name: 'Paper library' })
    .getByRole('button', { name: /Calculus II/ })
    .click()
  await page
    .getByRole('button', { name: 'Retry conversion', exact: true })
    .click()
  await expect(page.getByRole('progressbar')).toBeVisible()
  await page.clock.install()
  await page.clock.fastForward(14000)
  await page
    .getByRole('button', { name: 'Review conversion', exact: true })
    .click()
  await expect(
    page.getByRole('dialog', { name: 'Review conversion' }),
  ).toContainText('No editable questions have been generated')
})

test('keeps the dashboard usable without horizontal overflow on a phone', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(page.getByRole('heading', { name: 'My papers 4' })).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Start assessment', exact: true }),
  ).toBeVisible()
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth > innerWidth,
    ),
  ).toBe(false)
})
