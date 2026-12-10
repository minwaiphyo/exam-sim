import { expect, test, type APIRequestContext } from '@playwright/test'

test('real signup, verification, login, password recovery, and logout', async ({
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
  await expect(page.getByRole('status')).toHaveText('We sent a six-digit verification code.')
  const verification = await readEmail(page.request, email, 'Verify your ExamSim email')
  const code = /verification code is ([0-9]{6})/.exec(verification)?.[1]
  expect(code).toBeDefined()
  await page.getByLabel('Verification code').fill(code!)
  await page.getByRole('button', { name: 'Verify email', exact: true }).click()
  await expect(page.getByRole('status')).toHaveText('Email verified. Sign in to continue.')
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

  await page.goto('/auth')
  await page.getByRole('button', { name: 'Forgot password?' }).click()
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByRole('button', { name: 'Send reset link' }).click()
  await expect(page.getByRole('status')).toContainText('If an account exists for that email')
  const recovery = await readEmail(page.request, email, 'Reset your ExamSim password')
  const link = /^https?:\/\/[^\s]+\/auth#reset=[0-9A-Za-z_-]+$/m.exec(recovery)?.[0]
  expect(link).toBeDefined()
  await page.goto(link!)
  await expect(page.getByRole('heading', { name: 'Reset password' })).toBeVisible()
  await expect(page).toHaveURL(/\/auth$/)
  const newPassword = crypto.randomUUID()
  await page.getByLabel('New password', { exact: true }).fill(newPassword)
  await page.getByLabel('Confirm new password').fill(newPassword)
  await page.getByRole('button', { name: 'Set new password' }).click()
  await expect(page.getByRole('status')).toHaveText('Password reset. Sign in with your new password.')
  expect((await page.request.get('/api/me')).status()).toBe(401)
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill(newPassword)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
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

async function readEmail(request: APIRequestContext, email: string, subject: string) {
  const inbox = process.env.EXAMSIM_TEST_MAILPIT_URL ?? 'http://127.0.0.1:8025'
  let text = ''
  await expect.poll(async () => {
    const list = await request.get(`${inbox}/api/v1/messages`)
    expect(list.ok()).toBe(true)
    const { messages } = await list.json()
    const mail = messages.find((message: { To: Array<{ Address: string }>; Subject: string }) =>
      message.Subject === subject && message.To.some((recipient) => recipient.Address === email),
    )
    if (mail) {
      const message = await request.get(`${inbox}/api/v1/message/${mail.ID}`)
      expect(message.ok()).toBe(true)
      const { Text } = await message.json()
      text = Text
    }
    return text
  }).not.toBe('')
  return text
}
