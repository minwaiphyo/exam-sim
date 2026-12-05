import { expect, test, type Page } from '@playwright/test'

async function openSettings(page: Page) {
  await page.getByRole('button', { name: 'Exam Controls' }).click()
  await page.getByRole('button', { name: 'New demo attempt' }).click()
}
async function storedAttempt(page: Page) {
  return page.evaluate(() =>
    JSON.parse(
      localStorage.getItem(
        'examsim.mock.v1:' + encodeURIComponent('student@example.test'),
      )!,
    ),
  )
}
test.beforeEach(async ({ page }) => {
  await page.route('**/api/me', (route) =>
    route.fulfill({ json: { email: 'student@example.test' } }),
  )
  await page.goto('/exam')
})

test('matches the exam shell and navigates without losing a selected answer', async ({
  page,
}) => {
  await expect(
    page.getByRole('heading', { name: 'Question 1 of 10' }),
  ).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Previous', exact: true }),
  ).toBeDisabled()
  await expect(
    page
      .getByRole('navigation', { name: 'Question navigation' })
      .getByRole('button', { name: /^Question/ }),
  ).toHaveCount(10)
  await page.getByRole('radio').nth(1).check()
  await page.getByRole('button', { name: 'Next', exact: true }).click()
  await page
    .getByLabel('Your response', { exact: true })
    .fill('Each comparison can discard half of the sorted search space.')
  await page.getByRole('button', { name: 'Previous', exact: true }).click()
  await expect(page.getByRole('radio').nth(1)).toBeChecked()
})

test('restores committed responses and the original deadline after reload', async ({
  page,
}) => {
  await page.getByRole('radio').nth(1).check()
  await expect(page.getByRole('status')).toContainText('Saved to demo')
  const before = await storedAttempt(page)
  await page.reload()
  await expect(page.getByRole('radio').nth(1)).toBeChecked()
  expect((await storedAttempt(page)).attempt.deadlineAt).toBe(
    before.attempt.deadlineAt,
  )
})

test('flags, filters, eliminates, and clears choices', async ({ page }) => {
  await page.getByRole('button', { name: 'Flag question', exact: true }).click()
  await page.getByRole('button', { name: 'Eliminate option A' }).click()
  await expect(
    page.getByRole('button', { name: 'Restore option A' }),
  ).toHaveAttribute('aria-pressed', 'true')
  await page.getByRole('radio').first().check()
  await expect(
    page.getByRole('button', { name: 'Restore option A' }),
  ).toHaveCount(0)
  await page.getByRole('button', { name: 'Clear selection' }).click()
  await expect(page.getByRole('radio').first()).not.toBeChecked()
  await page.getByRole('button', { name: 'Filter questions' }).click()
  await page
    .getByRole('navigation')
    .getByRole('button', { name: 'Flagged', exact: true })
    .click()
  await expect(
    page.getByRole('navigation').getByRole('button', { name: /^Question/ }),
  ).toHaveCount(1)
})

test('basic calculator computes and handles division by zero', async ({
  page,
}) => {
  await page.getByRole('tab', { name: 'Calculator', exact: true }).click()
  const calculator = page.getByLabel('Basic calculator', { exact: true })
  for (const name of ['1', '2', '+', '3', '='])
    await calculator.getByRole('button', { name, exact: true }).click()
  await expect(page.getByLabel('Calculator result')).toHaveText('15')
  for (const name of ['÷', '0', '='])
    await calculator.getByRole('button', { name, exact: true }).click()
  await expect(page.getByLabel('Calculator result')).toHaveText('Error')
})

test('reference sheet opens as a PDF and the timer keeps running', async ({
  page,
}) => {
  await page.clock.install()
  const before = await page.getByTestId('exam-timer').textContent()
  await page.getByRole('button', { name: /Reference sheet CS101/ }).click()
  await expect(
    page.getByRole('dialog', { name: 'Exam attachment' }),
  ).toBeVisible()
  await expect(
    page.getByRole('img', { name: 'Reference sheet page 1' }),
  ).toBeVisible()
  await expect(page.getByText('Text version of this page')).toBeVisible()
  await page.getByRole('button', { name: 'Zoom in', exact: true }).click()
  await expect(page.getByLabel('PDF zoom')).toHaveText('120%')
  const pdf = await page.request.get('/mock/cs101-reference.pdf')
  expect(pdf.headers()['content-type']).toContain('application/pdf')
  await page.clock.fastForward(5000)
  await expect(page.getByTestId('exam-timer')).not.toHaveText(before!)
  await page.getByRole('button', { name: 'Close Exam attachment' }).click()
  await expect(
    page.getByRole('heading', { name: 'Question 1 of 10' }),
  ).toBeVisible()
})

test('forward-only settings lock earlier questions and hide disabled tools', async ({
  page,
}) => {
  await openSettings(page)
  await page.getByLabel('Allow backward navigation').uncheck()
  await page.getByLabel('Enable basic calculator').uncheck()
  await page.getByLabel('Include reference sheet').uncheck()
  await page
    .getByRole('button', { name: 'Start new attempt', exact: true })
    .click()
  await expect(page.getByRole('tab', { name: 'Calculator' })).toHaveCount(0)
  await expect(
    page.getByRole('button', { name: /Reference sheet CS101/ }),
  ).toHaveCount(0)
  await expect(
    page.getByRole('button', { name: 'Question 2, unanswered', exact: true }),
  ).toBeDisabled()
  await page.getByRole('button', { name: 'Next', exact: true }).click()
  await expect(page.getByRole('dialog')).toContainText(
    'You have not answered this question.',
  )
  await page.getByRole('button', { name: 'Continue', exact: true }).click()
  await expect(
    page.getByRole('heading', { name: 'Question 2 of 10' }),
  ).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Question 1, unanswered', exact: true }),
  ).toBeDisabled()
  await expect(
    page.getByRole('button', { name: 'Previous', exact: true }),
  ).toBeDisabled()
  await page.reload()
  await expect(
    page.getByRole('heading', { name: 'Question 2 of 10' }),
  ).toBeVisible()
})

test('submits pending responses and restores read-only review', async ({
  page,
}) => {
  await page.getByRole('radio').nth(1).check()
  await page.getByRole('button', { name: 'Exam Controls' }).click()
  await page.getByRole('button', { name: 'Submit exam', exact: true }).click()
  await page
    .getByRole('button', { name: 'Submit assessment', exact: true })
    .click()
  await expect(
    page.getByRole('heading', { name: 'Your practice attempt is complete.' }),
  ).toBeVisible()
  await expect(page.getByText(/MCQ score 1\/6/)).toBeVisible()
  await expect(page.getByRole('radio').nth(1)).toBeDisabled()
  await page.reload()
  await expect(
    page.getByRole('heading', { name: 'Your practice attempt is complete.' }),
  ).toBeVisible()
  await expect(page.getByRole('region', { name: 'Solution' })).toContainText(
    'O(log n)',
  )
})

test('keeps offline responses through reload and syncs on reconnect', async ({
  page,
  context,
}) => {
  await context.setOffline(true)
  await page.getByRole('radio').nth(1).check()
  await expect(page.getByRole('contentinfo')).toContainText(
    'Saved on this device · waiting to sync',
  )
  let stored = await storedAttempt(page)
  expect(stored.attempt.answers.q1).toBeUndefined()
  expect(stored.pending.q1.response.value).toBe('b')
  await context.setOffline(false)
  await expect(page.getByRole('contentinfo')).toContainText('Saved to demo')
  stored = await storedAttempt(page)
  expect(stored.attempt.answers.q1.value).toBe('b')
  expect(Object.keys(stored.pending)).toHaveLength(0)
  await page.reload()
  await expect(page.getByRole('radio').nth(1)).toBeChecked()
})

test('expiry excludes unsynced answers and prevents late reconnect from changing results', async ({
  page,
  context,
}) => {
  await openSettings(page)
  await page.getByLabel('Exam duration').selectOption('1')
  await page
    .getByRole('button', { name: 'Start new attempt', exact: true })
    .click()
  await page.getByRole('radio').first().check()
  await expect(page.getByRole('contentinfo')).toContainText('Saved to demo')
  await page.clock.install()
  await context.setOffline(true)
  await page.getByRole('radio').nth(1).check()
  await page.clock.fastForward(65_000)
  await expect(
    page.getByRole('heading', { name: 'Time is up. Your attempt has ended.' }),
  ).toBeVisible()
  await expect(page.getByRole('radio').first()).toBeChecked()
  await expect(page.getByRole('radio').nth(1)).not.toBeChecked()
  await context.setOffline(false)
  await page.reload()
  await expect(page.getByRole('radio').first()).toBeChecked()
  expect((await storedAttempt(page)).attempt.submissionReason).toBe('timeout')
})

test('stays within a narrow viewport and supports closing the toolkit', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page
    .getByRole('button', { name: 'Close Tool Kit', exact: true })
    .click()
  await expect(
    page.getByRole('heading', { name: 'Question 1 of 10' }),
  ).toBeVisible()
  const overflows = await page.evaluate(
    () => document.documentElement.scrollWidth > innerWidth,
  )
  expect(overflows).toBe(false)
})
