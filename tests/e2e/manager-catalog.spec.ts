import { expect, test } from '@playwright/test'

const customerPassword = process.env.QUEVO_E2E_CUSTOMER_PASSWORD!
const managerPassword = process.env.QUEVO_E2E_MANAGER_PASSWORD!

async function signIn(page: import('@playwright/test').Page, email: string, password: string) {
  await page.goto('/login')
  await page.waitForLoadState('networkidle')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await page.waitForURL((url) => url.pathname === '/')
}

test('branch manager curates the catalog while customers only see active services', async ({
  browser,
  page,
}) => {
  test.setTimeout(90_000)
  const serviceName = `E2E Savings ${Date.now()}`

  await page.setViewportSize({ width: 390, height: 844 })
  await signIn(page, 'manager@quevo.local', managerPassword)
  await page.getByRole('button', { name: 'Open navigation menu' }).focus()
  await page.keyboard.press('Enter')
  const branchSetup = page.getByRole('link', { name: 'Open branch setup' })
  await expect(branchSetup).toHaveAttribute('href', '/manager')
  await branchSetup.focus()
  await page.keyboard.press('Enter')

  await expect(page.getByRole('heading', { name: 'Branch setup' })).toBeVisible()
  await expect(page.getByText('Quevo Demo Branch', { exact: true })).toBeVisible()

  await page.getByLabel('New service name').fill(serviceName)
  await page.getByRole('button', { name: 'Add service' }).click()
  const serviceRow = page.locator('li', { hasText: serviceName })
  await expect(serviceRow.getByText('Active')).toBeVisible()
  await expect(serviceRow.getByRole('button', { name: 'Pause service' })).toBeVisible()

  const customerContext = await browser.newContext()
  const customerPage = await customerContext.newPage()
  try {
    await signIn(customerPage, 'customer@quevo.local', customerPassword)
    await customerPage.goto('/customer')
    await expect(customerPage.getByRole('heading', { name: 'Select a service' })).toBeVisible()
    await expect(customerPage.getByText(serviceName, { exact: true })).toBeVisible()

    await expect(serviceRow.getByText('Active')).toBeVisible()
    await serviceRow.getByRole('button', { name: 'Pause service' }).click()
    await expect(serviceRow.getByText('Paused')).toBeVisible()

    await customerPage.reload()
    await expect(customerPage.getByText('General Service', { exact: true }).first()).toBeVisible()
    await expect(customerPage.getByText(serviceName, { exact: true })).toHaveCount(0)

    await serviceRow.getByRole('button', { name: 'Activate service' }).click()
    await expect(serviceRow.getByText('Active')).toBeVisible()
    await customerPage.reload()
    await expect(customerPage.getByText(serviceName, { exact: true })).toBeVisible()
  } finally {
    await customerContext.close()
  }
})

test('a customer cannot reach the branch manager workspace', async ({ page }) => {
  await signIn(page, 'customer@quevo.local', customerPassword)
  await page.waitForLoadState('networkidle')
  await page.goto('/manager')
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByRole('heading', { name: 'Branch setup' })).toHaveCount(0)
})
