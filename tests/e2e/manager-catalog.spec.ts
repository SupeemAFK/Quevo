import { expect, test } from '@playwright/test'
import { chooseOption } from './select-option'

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

test('customers join the selected queue and operators finish assigned work after revocation', async ({
  browser,
  page,
}) => {
  test.setTimeout(90_000)
  const serviceName = `E2E Multi Queue ${Date.now()}`
  const queueName = `E2E Priority ${Date.now()}`

  await signIn(page, 'manager@quevo.local', managerPassword)
  await page.goto('/manager')
  await expect(page.getByRole('heading', { name: 'Branch setup' })).toBeVisible()
  await page.getByLabel('New service name').fill(serviceName)
  await page.getByRole('button', { name: 'Add service' }).click()

  const queueRegion = page.getByRole('region', { name: `Queues for ${serviceName}` })
  await expect(queueRegion).toBeVisible()
  await queueRegion.getByLabel(`New queue name for ${serviceName}`).fill(queueName)
  await queueRegion.getByRole('button', { name: 'Add queue' }).click()
  const queueRow = queueRegion.locator('li', { hasText: queueName })
  await expect(queueRow).toBeVisible()
  await queueRow.getByRole('button', { name: /Operators \(/ }).click()
  await queueRow.getByRole('checkbox', { name: 'Demo Operator' }).check()
  await queueRow.getByRole('button', { name: 'Save operators' }).click()

  const customerPage = await browser.newPage()
  await signIn(customerPage, 'customer@quevo.local', customerPassword)
  await customerPage.goto('/customer')
  await customerPage.getByRole('radio', { name: serviceName }).check()
  const selectedQueue = customerPage.getByRole('radio', { name: new RegExp(queueName) })
  await expect(selectedQueue).toBeVisible()
  await selectedQueue.check()
  await expect(selectedQueue).toBeChecked()
  await customerPage.getByRole('button', { name: 'Join queue' }).click()
  await expect(customerPage.getByTestId('ticket-number')).toHaveText('1')

  const operatorPage = await browser.newPage()
  await signIn(operatorPage, 'operator@quevo.local', process.env.QUEVO_E2E_OPERATOR_PASSWORD!)
  await operatorPage.goto('/operator')
  const assignedQueues = operatorPage.getByRole('navigation', { name: 'Assigned queues' })
  await expect(assignedQueues).toBeVisible()
  const assignedQueue = assignedQueues.getByRole('button', {
    name: new RegExp(`${serviceName} · ${queueName}`),
  })
  await assignedQueue.click()
  await expect(operatorPage.getByText('Ticket 1', { exact: true })).toBeVisible()
  await operatorPage.getByRole('button', { name: 'Call next' }).click()
  await expect(operatorPage.getByTestId('operator-current-ticket')).toHaveText('1')

  await page.goto('/manager')
  const revokedRow = page
    .getByRole('region', { name: `Queues for ${serviceName}` })
    .locator('li', { hasText: queueName })
  await revokedRow.getByRole('button', { name: /Operators \(1\)/ }).click()
  await revokedRow.getByRole('checkbox', { name: 'Demo Operator' }).uncheck()
  await revokedRow.getByRole('button', { name: 'Save operators' }).click()

  await operatorPage.reload()
  await operatorPage
    .getByRole('navigation', { name: 'Assigned queues' })
    .getByRole('button', { name: new RegExp(`${serviceName} · ${queueName}`) })
    .click()
  await expect(operatorPage.getByTestId('operator-current-ticket')).toHaveText('1')
  await expect(operatorPage.getByRole('button', { name: 'Call next' })).toHaveCount(0)
  await expect(operatorPage.getByRole('heading', { name: 'Waiting list' })).toHaveCount(0)
  await operatorPage.getByRole('button', { name: 'Start service' }).click()
  await expect(operatorPage.getByText('In service', { exact: true })).toBeVisible()
  await operatorPage.getByRole('button', { name: 'Complete service' }).click()
  await expect(operatorPage.getByText('Service completed.')).toBeVisible()

  await customerPage.close()
  await operatorPage.close()
})

test('manager can filter a service summary by UTC date', async ({ page }) => {
  await signIn(page, 'manager@quevo.local', managerPassword)
  await page.goto('/manager')
  const summary = page.getByRole('region', { name: 'Service summary' })
  await chooseOption(page, summary.getByLabel('Summary service'), 'General Service')
  await summary.getByLabel('Start date (UTC)').fill('2000-01-01')
  await summary.getByLabel('End date (UTC)').fill('2000-01-02')
  await expect(summary.getByText('No queue activity for this range.')).toBeVisible()
  await expect(summary.getByText('Average wait')).toBeVisible()
  await summary.getByLabel('End date (UTC)').fill('1999-12-31')
  await expect(summary.getByText('Enter a start date on or before the end date.')).toBeVisible()
})

test('manager configures scoped questions and assigned staff can read submitted answers', async ({
  browser,
  page,
}) => {
  test.setTimeout(90_000)
  const serviceName = `E2E Request Forms ${Date.now()}`
  const queueName = 'Request form desk'

  await signIn(page, 'manager@quevo.local', managerPassword)
  await page.goto('/manager')
  await page.getByLabel('New service name').fill(serviceName)
  await page.getByRole('button', { name: 'Add service' }).click()

  const queues = page.getByRole('region', { name: `Queues for ${serviceName}` })
  await queues.getByLabel(`New queue name for ${serviceName}`).fill(queueName)
  await queues.getByRole('button', { name: 'Add queue' }).click()
  const row = queues.locator('li', { hasText: queueName })
  await row.getByRole('button', { name: /Operators \(/ }).click()
  await row.getByRole('checkbox', { name: 'Handoff Operator' }).check()
  await row.getByRole('button', { name: 'Save operators' }).click()

  await page.getByText('Service request forms', { exact: true }).click()
  await chooseOption(page, page.getByLabel('Request form service'), serviceName)
  await page.getByRole('button', { name: 'Add question' }).click()
  const first = page.getByRole('group', { name: 'Question 1' })
  await first.getByLabel('Question label').fill('Visit reason')
  await first.getByLabel('Choices (one per line)').fill('Open\nUpdate')
  await first.getByLabel('Required').check()
  await page.getByRole('button', { name: 'Add question' }).click()
  const second = page.getByRole('group', { name: 'Question 2' })
  await second.getByLabel('Question label').fill('Short note')
  await chooseOption(page, second.getByLabel('Answer type'), 'Short text')
  await second.getByRole('button', { name: 'Move up' }).click()
  await expect(first.getByLabel('Question label')).toHaveValue('Short note')
  await page.getByRole('button', { name: 'Add question' }).click()
  const third = page.getByRole('group', { name: 'Question 3' })
  await third.getByLabel('Question label').fill('Visit details')
  await chooseOption(page, third.getByLabel('Answer type'), 'Long answer')
  await page.getByRole('button', { name: 'Save request form' }).click()
  await expect(page.getByText('Request form saved.')).toBeVisible()

  const customer = await browser.newPage()
  const operator = await browser.newPage()
  try {
    await signIn(customer, 'customer@quevo.local', customerPassword)
    await customer.goto('/customer')
    await customer.getByRole('radio', { name: serviceName }).check()
    const requestDesk = customer.getByRole('radio', { name: new RegExp(queueName) })
    await requestDesk.check()
    await expect(requestDesk).toBeChecked()
    const reason = customer.getByLabel('Visit reason (required)')
    await expect(reason).toBeVisible()
    await customer.getByRole('button', { name: 'Join queue' }).click()
    await expect(reason).toBeFocused()
    await expect(customer.getByText('Answer this question to continue.')).toBeVisible()
    await customer.getByLabel('Short note (optional)').fill('Please review the address.')
    await chooseOption(customer, reason, 'Update')
    const details = customer.getByLabel('Visit details (optional)')
    await details.fill('x'.repeat(1001))
    await customer.getByRole('button', { name: 'Join queue' }).click()
    await expect(customer.getByText('Use 1,000 characters or fewer.')).toBeVisible()
    await expect(details).toBeFocused()
    await details.fill('First line of visit details.\nSecond line of visit details.')
    await customer.getByRole('button', { name: 'Join queue' }).click()
    await expect(customer.getByRole('heading', { name: 'Request answers' })).toBeVisible()
    await expect(customer.getByText('Please review the address.')).toBeVisible()
    await expect(customer.getByText(/Second line of visit details/)).toBeVisible()

    await signIn(operator, 'handoff-operator@quevo.local', process.env.QUEVO_E2E_OPERATOR_PASSWORD!)
    await operator.goto('/operator')
    const assignedQueues = operator.getByRole('navigation', { name: 'Assigned queues' })
    const queueOption = assignedQueues.getByRole('button', { name: new RegExp(`${serviceName} · ${queueName}`) })
    const generalQueue = assignedQueues.getByRole('button', { name: /General Service/ })
    await generalQueue.click()
    await expect(queueOption).toHaveAttribute('aria-pressed', 'false')
    await expect(queueOption.getByText('1 waiting')).toBeVisible()
    await queueOption.click()
    await expect(operator.getByText('Please review the address.')).toHaveCount(0)
    await operator.getByRole('button', { name: 'Call next' }).click()
    await expect(operator.getByRole('heading', { name: 'Request answers' })).toBeVisible()
    await expect(operator.getByText('Please review the address.')).toBeVisible()
    await expect(operator.getByText(/Second line of visit details/)).toBeVisible()
    const currentTicket = operator.getByRole('region', { name: 'Current ticket' })
    await expect(currentTicket.getByRole('button', { name: 'Transfer ticket' })).toBeVisible()
    await expect(queueOption.getByText('0 waiting')).toBeVisible()
    await expect(queueOption.getByText('Current ticket', { exact: true })).toBeVisible()
    await generalQueue.click()
    await expect(currentTicket.getByText('Your current ticket is in another queue')).toBeVisible()
    await expect(currentTicket.getByText(`${serviceName} · ${queueName}`, { exact: false })).toBeVisible()
    await expect(currentTicket.getByRole('button', { name: 'Call next' })).toHaveCount(0)
    await currentTicket.getByRole('button', { name: 'Go to current ticket' }).click()
    await expect(queueOption).toHaveAttribute('aria-pressed', 'true')
    await expect(currentTicket.getByRole('button', { name: 'Start service' })).toBeVisible()
    for (const width of [1388, 320]) {
      await operator.setViewportSize({ width, height: 900 })
      await expect
        .poll(() =>
          currentTicket.evaluate((panel) => {
            const bounds = panel.getBoundingClientRect()
            return Array.from(panel.querySelectorAll('button')).every((button) => {
              const action = button.getBoundingClientRect()
              return action.left >= bounds.left && action.right <= bounds.right
            })
          }),
        )
        .toBe(true)
    }
    const mobileQueueSelector = operator.getByRole('combobox', { name: 'Service' })
    await expect(mobileQueueSelector).toContainText(/0 waiting.*Request form desk/)
    await operator.getByRole('button', { name: 'Skip ticket' }).click()
    await expect(operator.getByText('Ticket skipped.')).toBeVisible()
    await expect(mobileQueueSelector).toContainText(/0 waiting.*Request form desk/)
  } finally {
    await customer.close()
    await operator.close()
  }
})

test('branch manager pauses and resumes new joins', async ({ browser, page }) => {
  const serviceName = `E2E Pausable ${Date.now()}`
  await signIn(page, 'manager@quevo.local', managerPassword)
  await page.goto('/manager')
  await page.getByLabel('New service name').fill(serviceName)
  await page.getByRole('button', { name: 'Add service' }).click()
  const queues = page.getByRole('region', { name: `Queues for ${serviceName}` })
  await queues.locator('summary').filter({ hasText: 'Pause new joins' }).click()
  await queues.getByLabel('Reason shown to customers').fill('Staff break')
  await queues.getByRole('button', { name: 'Pause new joins' }).click()
  await expect(queues.getByText('New joins paused')).toBeVisible()

  const customer = await browser.newPage()
  try {
    await signIn(customer, 'customer@quevo.local', customerPassword)
    await customer.goto('/customer')
    await customer.getByRole('radio', { name: serviceName }).check()
    await expect(customer.getByText('Main queue is paused for new tickets. Staff break')).toBeVisible()
    await expect(customer.getByRole('button', { name: 'Join queue' })).toBeDisabled()

    await queues.getByRole('button', { name: 'Resume new joins' }).click()
    await expect(queues.locator('summary').filter({ hasText: 'Pause new joins' })).toBeVisible()
    await customer.reload()
    await customer.getByRole('radio', { name: serviceName }).check()
    await expect(customer.getByRole('button', { name: 'Join queue' })).toBeEnabled()
  } finally {
    await customer.close()
  }
})

test('branch manager can refresh operations and configure a wait alert', async ({ page }) => {
  await signIn(page, 'manager@quevo.local', managerPassword)
  await page.goto('/manager')
  const operations = page.getByRole('region', { name: 'Live operations' })
  await expect(operations.getByText('Enabled counters')).toBeVisible()
  await operations.getByRole('button', { name: 'Refresh operations' }).click()
  const queue = operations.getByRole('article', { name: 'General Service · Main queue' })
  await expect(queue.getByText('Longest wait')).toBeVisible()
  await queue.getByLabel('Wait alert threshold').fill('17')
  await queue.getByRole('button', { name: 'Save threshold' }).click()
  await expect(queue.getByText('Wait threshold saved.')).toBeVisible()
  await page.reload()
  await expect(queue.getByLabel('Wait alert threshold')).toHaveValue('17')
})
