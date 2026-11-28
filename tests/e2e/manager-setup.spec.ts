import { expect, test } from '@playwright/test'

const managerPassword = process.env.QUEVO_E2E_MANAGER_PASSWORD!

test('branch manager configures queues, counters, and assignments', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 900 })
  await page.goto('/login')
  await page.waitForLoadState('networkidle')
  await page.getByLabel('Email').fill('manager@quevo.local')
  await page.getByLabel('Password').fill(managerPassword)
  await page.getByRole('button', { name: 'Sign in' }).click()

  await expect(page).toHaveURL(/\/manager$/)
  await expect(page.getByRole('heading', { name: 'Branch setup' })).toBeVisible()
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
  ).toBe(true)

  // Create and reload a counter. Counters are ordered by name, so the new
  // "E2E Counter" is the last counter editor in the branch.
  const newCounter = page.getByLabel('New counter name')
  const counterForm = newCounter.locator('..')
  await newCounter.fill('E2E Counter')
  await counterForm.getByRole('button', { name: 'Add' }).click()
  await expect(newCounter).toHaveValue('')
  await expect(page.getByRole('textbox', { name: 'Counter name' }).last()).toHaveValue(
    'E2E Counter',
  )

  // Create and reload a queue under an existing service.
  const newQueue = page.getByLabel('New queue for General Service')
  const queueForm = newQueue.locator('..')
  await newQueue.fill('E2E queue')
  await queueForm.getByRole('button', { name: /Add queue/ }).click()
  await expect(newQueue).toHaveValue('')
  const generalService = newQueue.locator('xpath=ancestor::article')
  await expect(generalService.getByRole('textbox', { name: 'Queue name' }).first()).toHaveValue(
    'E2E queue',
  )

  await page.reload()
  await expect(page.getByRole('textbox', { name: 'Counter name' }).last()).toHaveValue(
    'E2E Counter',
  )
  await expect(
    page
      .getByLabel('New queue for General Service')
      .locator('xpath=ancestor::article')
      .getByRole('textbox', { name: 'Queue name' })
      .first(),
  ).toHaveValue('E2E queue')

  // Assign the new queue and the demo operator to the counter.
  const counterArticle = page
    .getByRole('textbox', { name: 'Counter name' })
    .last()
    .locator('xpath=ancestor::article')
  await counterArticle.getByRole('checkbox', { name: /E2E queue/ }).check()
  await counterArticle.getByRole('checkbox', { name: 'Demo Operator' }).check()
  await counterArticle.getByRole('button', { name: /Save assignments/ }).click()
  await expect(page.getByText('Branch settings saved.')).toBeVisible()

  await page.reload()
  const reloadedCounter = page
    .getByRole('textbox', { name: 'Counter name' })
    .last()
    .locator('xpath=ancestor::article')
  await expect(reloadedCounter.getByRole('checkbox', { name: /E2E queue/ })).toBeChecked()
  await expect(reloadedCounter.getByRole('checkbox', { name: 'Demo Operator' })).toBeChecked()

  // Disable the queue and the counter without losing them.
  const queueRow = page
    .getByLabel('New queue for General Service')
    .locator('xpath=ancestor::article')
    .getByRole('textbox', { name: 'Queue name' })
    .first()
    .locator('..')
  await queueRow.getByRole('button', { name: 'Pause' }).click()
  await expect(queueRow.getByText('Paused')).toBeVisible()

  await reloadedCounter.getByRole('button', { name: 'Pause counter' }).click()
  await expect(
    page
      .getByRole('textbox', { name: 'Counter name' })
      .last()
      .locator('xpath=ancestor::article')
      .getByRole('button', { name: 'Activate counter' }),
  ).toBeVisible()
})
