import { expect, test } from '@playwright/test'
import { mockDashboardApi } from './dashboard-api-mock'

test.beforeEach(async ({ page }) => {
  await mockDashboardApi(page)
})

const email = 'student@example.test'
const attemptKey = 'examsim.mock.v1:' + encodeURIComponent(email)

test('unsigned visitors are sent to sign in with their intended destination', async ({
  page,
}) => {
  await page.route('**/api/me', (route) => route.fulfill({ status: 401 }))
  await page.goto('/exam')
  await expect(page).toHaveURL(/\/auth\?next=%2Fexam/)
  await expect(
    page.getByRole('heading', { name: 'Sign in', exact: true }),
  ).toBeVisible()
  expect(await page.evaluate(() => localStorage.length)).toBe(0)
})

test('signup explains the real flow and login redirects to the actual account', async ({
  page,
}) => {
  let signedIn = false
  await page.route('**/api/me', (route) =>
    route.fulfill(signedIn ? { json: { email } } : { status: 401 }),
  )
  await page.route('**/api/auth/signup', (route) =>
    route.fulfill({ status: 201 }),
  )
  await page.route('**/api/auth/verify-email', (route) => {
    expect(route.request().postDataJSON()).toMatchObject({ email, code: '123456' })
    return route.fulfill({ status: 204 })
  })
  await page.route('**/api/auth/login', (route) => {
    signedIn = true
    return route.fulfill({ status: 204 })
  })
  await page.goto('/auth')
  await page
    .getByRole('button', { name: 'Create an account', exact: true })
    .click()
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill('x'.repeat(20))
  await page
    .getByRole('button', { name: 'Create account', exact: true })
    .click()
  await expect(page.getByRole('status')).toHaveText('We sent a six-digit verification code.')
  await page.getByLabel('Verification code').fill('123456')
  await page.getByRole('button', { name: 'Verify email', exact: true }).click()
  await expect(page.getByRole('status')).toHaveText('Email verified. Sign in to continue.')
  await expect(
    page.getByRole('heading', { name: 'Sign in', exact: true }),
  ).toBeVisible()
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill('x'.repeat(20))
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).toHaveURL(/\/$/)
  await expect(page.locator('.dashboard-user')).toContainText(email)
  await expect(page.getByText('Alex Morgan', { exact: true })).toHaveCount(0)
})

test('invalid credentials show the API error without navigating', async ({
  page,
}) => {
  await page.route('**/api/auth/login', (route) =>
    route.fulfill({ status: 401, body: 'Invalid email or password' }),
  )
  await page.goto('/auth')
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill('x'.repeat(20))
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.getByRole('status')).toHaveText('Invalid email or password')
  await expect(page).toHaveURL(/\/auth$/)
})

test('throttled sign-in shows when the student can retry', async ({ page }) => {
  await page.route('**/api/auth/login', (route) =>
    route.fulfill({ status: 429, headers: { 'Retry-After': '42' }, body: 'Too many attempts.' }),
  )
  await page.goto('/auth')
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill('x'.repeat(20))
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.getByRole('status')).toHaveText('Too many attempts. Try again in 42 sec.')
  await expect(page).toHaveURL(/\/auth$/)
})

test('session expiry preserves pending responses and restores the same attempt after login', async ({
  page,
}) => {
  let signedIn = true
  // Keep the mock's outbox pending while allowing the browser to load the sign-in page.
  await page.addInitScript(() =>
    Object.defineProperty(navigator, 'onLine', { get: () => false }),
  )
  await page.route('**/api/me', (route) =>
    route.fulfill(signedIn ? { json: { email } } : { status: 401 }),
  )
  await page.route('**/api/auth/login', (route) => {
    signedIn = true
    return route.fulfill({ status: 204 })
  })
  await page.goto('/exam')
  await page.getByRole('radio').nth(1).check()
  const before = await page.evaluate(
    (key) => JSON.parse(localStorage.getItem(key)!),
    attemptKey,
  )
  expect(before.pending.q1.response.value).toBe('b')
  signedIn = false
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await expect(page).toHaveURL(/\/auth\?next=%2Fexam&expired=1/)
  await expect(page.getByRole('status')).toContainText('Your session expired')
  expect(
    await page.evaluate(
      (key) => JSON.parse(localStorage.getItem(key)!).pending.q1.response.value,
      attemptKey,
    ),
  ).toBe('b')
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill('x'.repeat(20))
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).toHaveURL(/\/exam$/)
  await expect(page.getByRole('radio').nth(1)).toBeChecked()
  const after = await page.evaluate(
    (key) => JSON.parse(localStorage.getItem(key)!),
    attemptKey,
  )
  expect(after.attempt.id).toBe(before.attempt.id)
  expect(after.attempt.deadlineAt).toBe(before.attempt.deadlineAt)
  expect(after.pending.q1.response.value).toBe('b')
})

test('signing out preserves this account’s data and a different account gets its own data', async ({
  page,
}) => {
  let account: string | null = email
  await page.addInitScript(() =>
    Object.defineProperty(navigator, 'onLine', { get: () => false }),
  )
  await page.route('**/api/me', (route) =>
    route.fulfill(account ? { json: { email: account } } : { status: 401 }),
  )
  await page.route('**/api/auth/logout', (route) => {
    account = null
    return route.fulfill({ status: 204 })
  })
  await page.route('**/api/auth/login', (route) => {
    account = route.request().postDataJSON().email
    return route.fulfill({ status: 204 })
  })
  await page.goto('/exam')
  await page.getByRole('radio').nth(1).check()
  await page.goto('/')
  await page.getByRole('button', { name: 'Sign out', exact: true }).click()
  await expect(page).toHaveURL(/\/auth$/)
  expect(
    await page.evaluate(
      (key) => JSON.parse(localStorage.getItem(key)!).pending.q1.response.value,
      attemptKey,
    ),
  ).toBe('b')
  await page.getByLabel('Email', { exact: true }).fill('other@example.test')
  await page.getByLabel('Password', { exact: true }).fill('x'.repeat(20))
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await page
    .getByRole('button', { name: 'Start assessment', exact: true })
    .click()
  await expect(page.getByRole('radio').nth(1)).not.toBeChecked()
  expect(
    await page.evaluate(
      (key) => JSON.parse(localStorage.getItem(key)!).pending.q1.response.value,
      attemptKey,
    ),
  ).toBe('b')
})

test('an unavailable API does not masquerade as an expired session', async ({
  page,
}) => {
  let available = true
  await page.route('**/api/me', (route) =>
    route.fulfill(available ? { json: { email } } : { status: 503 }),
  )
  await page.goto('/exam')
  await expect(
    page.getByRole('heading', { name: 'Question 1 of 10' }),
  ).toBeVisible()
  available = false
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await expect(page.getByRole('alert')).toContainText(
    'Your session could not be checked',
  )
  await expect(
    page.getByRole('heading', { name: 'Question 1 of 10' }),
  ).toBeVisible()
  await expect(page).toHaveURL(/\/exam$/)
})

test('login cannot redirect to an unrelated website', async ({ page }) => {
  await page.route('**/api/auth/login', (route) =>
    route.fulfill({ status: 204 }),
  )
  await page.route('**/api/me', (route) => route.fulfill({ json: { email } }))
  await page.goto('/auth?next=https://unrelated.example')
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill('x'.repeat(20))
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).toHaveURL('http://127.0.0.1:5173/')
})
