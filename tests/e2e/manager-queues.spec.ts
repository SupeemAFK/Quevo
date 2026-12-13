import { expect, test } from '@playwright/test'

const managerPassword = process.env.QUEVO_E2E_MANAGER_PASSWORD!

async function signIn(page: import('@playwright/test').Page, email: string, password: string) {
  await page.goto('/login')
  await page.waitForLoadState('networkidle')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await page.waitForURL((url) => url.pathname === '/')
}

test('branch manager configures queues, counters, and assignments', async ({ page }) => {
  test.setTimeout(90_000)
  const queueName = `E2E Queue ${Date.now()}`
  const counterName = `E2E Counter ${Date.now()}`

  // Responsive: small viewport first.
  await page.setViewportSize({ width: 390, height: 844 })
  await signIn(page, 'manager@quevo.local', managerPassword)
  await page.goto('/manager')
  await expect(page.getByRole('heading', { name: 'Branch setup' })).toBeVisible()

  // Create a queue under the seeded service.
  await page.getByLabel('New queue name for General Service').fill(queueName)
  await page.getByRole('button', { name: 'Add queue' }).first().click()
  const queueInput = page.getByLabel(`Queue name for ${queueName}`)
  await expect(queueInput).toBeVisible()

  // Rename the queue.
  const renamed = `${queueName} renamed`
  await queueInput.fill(renamed)
  await queueInput
    .locator('xpath=ancestor::li')
    .getByRole('button', { name: 'Rename' })
    .click()
  await expect(page.getByLabel(`Queue name for ${renamed}`)).toBeVisible()

  // Disable then re-enable the queue configuration.
  const queueSection = page
    .getByRole('region', { name: 'Queues for General Service' })
    .locator('li', { hasText: renamed })
  await queueSection.getByRole('button', { name: 'Disable queue' }).click()
  await expect(queueSection.getByText('Disabled', { exact: true })).toBeVisible()
  await queueSection.getByRole('button', { name: 'Enable queue' }).click()
  await expect(queueSection.getByText('Enabled', { exact: true })).toBeVisible()

  // Create a counter and assign it to the queue.
  await page.getByLabel('New counter name').fill(counterName)
  await page.getByRole('button', { name: 'Add counter' }).click()
  const counterRow = page.locator('li', { hasText: counterName })
  await expect(counterRow).toBeVisible()
  await counterRow.getByRole('button', { name: 'Assignments' }).click()
  await counterRow.getByRole('checkbox', { name: renamed }).check()
  await counterRow.getByRole('button', { name: 'Save assignments' }).click()
  await expect(page.getByText('Queue and counter configuration saved.')).toBeVisible()

  // Rename + pause counter.
  await counterRow.getByRole('button', { name: 'Pause counter' }).click()
  await expect(counterRow.getByText('Paused')).toBeVisible()
})
