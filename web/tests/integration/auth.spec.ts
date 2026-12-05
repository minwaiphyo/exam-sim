import { expect, test } from '@playwright/test'

test('real PostgreSQL signup, cookie login, reload, and logout', async ({
  page,
}) => {
  const email = `browser-${crypto.randomUUID()}@example.test`
  const passphrase = crypto.randomUUID()
  await page.goto('/auth')
  await page
    .getByRole('button', { name: 'Create an account', exact: true })
    .click()
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill(passphrase)
  await page
    .getByRole('button', { name: 'Create account', exact: true })
    .click()
  await expect(page.getByRole('status')).toHaveText(
    'Account created. Sign in to continue.',
  )
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill(passphrase)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.locator('.dashboard-user')).toContainText(email)
  const cookie = (await page.context().cookies()).find(
    (cookie) => cookie.name === 'examsim_session',
  )
  expect(cookie?.httpOnly).toBe(true)
  expect(cookie?.sameSite).toBe('Lax')
  expect(await page.evaluate(() => document.cookie)).not.toContain(
    'examsim_session',
  )
  const me = await page.request.get('/api/me')
  expect(me.status()).toBe(200)
  expect(await me.json()).toEqual({ email })
  await page.reload()
  await expect(page.locator('.dashboard-user')).toContainText(email)
  await page.getByRole('button', { name: 'Sign out', exact: true }).click()
  await expect(page).toHaveURL(/\/auth$/)
  expect((await page.request.get('/api/me')).status()).toBe(401)
  expect(
    (await page.context().cookies()).find(
      (cookie) => cookie.name === 'examsim_session',
    ),
  ).toBeUndefined()
  await page.goto('/exam')
  await expect(page).toHaveURL(/\/auth\?next=%2Fexam/)
})
