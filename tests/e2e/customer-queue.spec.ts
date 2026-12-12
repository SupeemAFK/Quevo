import { mkdir } from 'node:fs/promises'
import { expect, test, type Locator, type Page } from '@playwright/test'
import { chooseOption } from './select-option'

const customerPassword = process.env.QUEVO_E2E_CUSTOMER_PASSWORD!

async function activateWithKeyboard(page: Page, target: Locator, key = 'Enter') {
  await target.focus()
  await page.keyboard.press(key)
}

async function expectNoHorizontalOverflow(page: Page) {
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
  ).toBe(true)
}

async function expectMinimumTouchTarget(target: Locator) {
  const height = await target.evaluate((element) => element.getBoundingClientRect().height)
  expect(height).toBeGreaterThanOrEqual(44)
}

async function captureQueueEvidence(page: Page, name: string) {
  const directory = process.env.QUEVO_E2E_EVIDENCE_DIR
  if (!directory) return
  await mkdir(directory, { recursive: true })
  await page.screenshot({ path: `${directory}/${name}.png`, fullPage: true })
}

async function selectGeneralService(page: Page) {
  const generalService = page.getByRole('radio', { name: /General Service/ })
  if ((await generalService.count()) > 0) {
    await generalService.check()
  }
}

test('customer joins and recovers a ticket; operator serves, skips, and hands off tickets', async ({ browser, page }) => {
  test.setTimeout(90_000)

  await page.setViewportSize({ width: 320, height: 780 })
  await page.emulateMedia({ reducedMotion: 'reduce' })

  const manager = await browser.newPage({ viewport: { width: 1440, height: 1000 } })
  await manager.emulateMedia({ reducedMotion: 'reduce' })
  await manager.goto('/login')
  await manager.waitForLoadState('networkidle')
  await manager.getByLabel('Email').fill('manager@quevo.local')
  await manager.getByLabel('Password').fill(process.env.QUEVO_E2E_MANAGER_PASSWORD!)
  await manager.getByRole('button', { name: 'Sign in' }).click()
  await manager.waitForURL((url) => url.pathname === '/')
  const managerEventStreamStatus = await manager.evaluate(async () => {
    const response = await fetch('/api/events/queue')
    return response.status
  })
  expect(managerEventStreamStatus).toBe(403)
  await manager.goto('/manager')
  await expect(manager.getByRole('heading', { name: 'Branch setup' })).toBeVisible()
  await expect(manager.getByRole('heading', { name: 'Service catalog' })).toBeVisible()
  await expect(manager.getByRole('heading', { name: 'Queues' })).toBeVisible()
  await expect(manager.getByRole('heading', { name: 'Counters' })).toBeVisible()
  await captureQueueEvidence(manager, 's2-manager-service-catalog-and-queue-assignments')

  await page.goto('/login')
  await page.waitForLoadState('networkidle')
  await page.getByLabel('Email').fill('customer@quevo.local')
  await page.getByLabel('Password').fill(customerPassword)
  await page.getByRole('button', { name: 'Sign in' }).click()

  await activateWithKeyboard(
    page,
    page.getByRole('button', { name: 'Open navigation menu' }),
  )
  const openCustomerQueue = page.getByRole('link', { name: 'Open customer queue' })
  await expect(openCustomerQueue).toBeVisible()
  await activateWithKeyboard(page, openCustomerQueue)
  await expect(page.getByRole('heading', { name: 'Select a service' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Select a service' })).toBeFocused()
  await expectNoHorizontalOverflow(page)

  const secondDevice = await browser.newPage({ viewport: { width: 390, height: 844 } })
  await secondDevice.emulateMedia({ colorScheme: 'light', reducedMotion: 'reduce' })
  await secondDevice.goto('/login')
  await secondDevice.waitForLoadState('networkidle')
  await secondDevice.getByLabel('Email').fill('customer@quevo.local')
  await secondDevice.getByLabel('Password').fill(customerPassword)
  await secondDevice.getByRole('button', { name: 'Sign in' }).click()
  await secondDevice.getByRole('link', { name: 'Open your queue' }).click()
  await expect(
    secondDevice.getByRole('group', { name: 'Active service' }).getByText('General Service'),
  ).toBeVisible()
  await selectGeneralService(secondDevice)
  await expect(secondDevice.getByRole('button', { name: 'Join queue' })).toBeEnabled()
  const customerUpdateStream = secondDevice.waitForResponse(
    (response) => response.url().endsWith('/api/events/queue') && response.status() === 200,
  )
  await secondDevice.getByRole('button', { name: 'Join queue' }).click()
  await customerUpdateStream
  await expect(secondDevice.getByRole('heading', { name: 'Your ticket' })).toBeVisible()
  await expect(secondDevice.getByTestId('ticket-number')).toHaveText('1')
  const ticket = secondDevice.getByRole('region', { name: 'Your ticket number' })
  await expect(ticket.locator('.queue-ticket-perforation')).toHaveCount(2)
  await expect(ticket.getByText('Current status')).toBeVisible()
  await expect(ticket).toHaveCSS('background-color', 'rgb(250, 250, 250)')
  await expect(ticket).toHaveCSS('background-image', /^linear-gradient/)
  await expect(ticket).toHaveCSS('mask-image', /^radial-gradient/)
  await expect(ticket).toHaveCSS('box-shadow', 'none')
  await secondDevice.emulateMedia({ colorScheme: 'dark' })
  await expect(ticket).toHaveCSS('background-color', 'rgb(28, 29, 30)')
  await expect(ticket).toHaveCSS('mask-image', 'none')
  await secondDevice.emulateMedia({ colorScheme: 'light' })
  const reflection = () => ticket.evaluate((element) => getComputedStyle(element, '::after').opacity)
  await ticket.hover({ position: { x: 55, y: 80 } })
  await expect.poll(reflection).toBe('0')
  await secondDevice.emulateMedia({ reducedMotion: 'no-preference' })
  await ticket.hover({ position: { x: 100, y: 80 } })
  await expect.poll(reflection).toBe('1')
  const highlightPosition = () =>
    ticket.evaluate((element) => getComputedStyle(element, '::after').backgroundImage)
  const firstPosition = await highlightPosition()
  await ticket.hover({ position: { x: 200, y: 110 } })
  expect(await highlightPosition()).not.toBe(firstPosition)
  await captureQueueEvidence(secondDevice, 'customer-ticket-metal-hover')
  await secondDevice.mouse.move(0, 0)
  await expect.poll(reflection).toBe('0')
  await secondDevice.emulateMedia({ reducedMotion: 'reduce' })
  await expect(secondDevice.getByText('Waiting', { exact: true })).toBeVisible()
  await secondDevice.reload()
  await expect(secondDevice.getByTestId('ticket-number')).toHaveText('1')
  await expect(secondDevice.getByText('Waiting', { exact: true })).toBeVisible()
  await secondDevice.getByRole('button', { name: 'Refresh status' }).click()
  await expect(secondDevice.getByRole('status')).toHaveText('Ticket status updated.')
  await secondDevice.getByRole('navigation', { name: 'Application' }).getByRole('link', {
    name: 'Choose a service',
  }).click()
  await expect(secondDevice.getByRole('heading', { name: 'Select a service' })).toBeVisible()

  await secondDevice.goto('/customer')
  const activeTicketLink = secondDevice.getByRole('link', {
    name: /View ticket 1 \(General Service at Quevo Demo Branch\)/,
  })
  await expect(activeTicketLink).toBeVisible()
  await activeTicketLink.click()
  await expect(secondDevice.getByTestId('ticket-number')).toHaveText('1')
  await expect(secondDevice.getByText('Next to be called')).toBeVisible()
  await expect(secondDevice.getByText('Unavailable', { exact: true })).toBeVisible()
  const backToServices = secondDevice.getByRole('link', { name: 'Back to services' })
  await expect(backToServices).toHaveAttribute('href', '/customer')
  await backToServices.click()
  await expect(secondDevice.getByRole('heading', { name: 'Select a service' })).toBeVisible()
  await secondDevice.goto('/customer')
  await secondDevice.getByRole('link', {
    name: /View ticket 1 \(General Service at Quevo Demo Branch\)/,
  }).click()
  await expect(secondDevice.getByTestId('ticket-number')).toHaveText('1')
  await expect(secondDevice.getByText('Waiting', { exact: true })).toBeVisible()
  await captureQueueEvidence(secondDevice, 's3-customer-ticket-waiting')

  await expect(
    page.getByRole('group', { name: 'Active service' }).getByText('General Service'),
  ).toBeVisible()
  await selectGeneralService(page)
  await activateWithKeyboard(page, page.getByRole('button', { name: 'Join queue' }))
  await expectMinimumTouchTarget(page.getByRole('button', { name: 'Join queue' }))
  await expect(page.getByRole('alert')).toHaveText(
    'You already have an active ticket for this service today.',
  )
  const recoveredTicketLink = page.getByRole('link', {
    name: /View ticket 1 \(General Service at Quevo Demo Branch\)/,
  })
  await expect(recoveredTicketLink).toBeVisible()
  await activateWithKeyboard(page, recoveredTicketLink)
  await expect(page.getByTestId('ticket-number')).toHaveText('1')
  await expect(page.getByRole('heading', { name: 'Your ticket' })).toBeFocused()
  await expectNoHorizontalOverflow(page)
  await expectMinimumTouchTarget(page.getByRole('button', { name: 'Refresh status' }))
  await activateWithKeyboard(page, page.getByRole('button', { name: 'Refresh status' }))
  await expect(page.getByRole('status')).toHaveText('Ticket status updated.')

  const operator = await browser.newPage({ viewport: { width: 320, height: 780 } })
  await operator.emulateMedia({ reducedMotion: 'reduce' })
  await operator.goto('/login')
  await operator.waitForLoadState('networkidle')
  await operator.getByLabel('Email').fill('operator@quevo.local')
  await operator.getByLabel('Password').fill(process.env.QUEVO_E2E_OPERATOR_PASSWORD!)
  await operator.getByRole('button', { name: 'Sign in' }).click()
  await activateWithKeyboard(
    operator,
    operator.getByRole('button', { name: 'Open navigation menu' }),
  )
  const openOperatorQueue = operator.getByRole('link', { name: 'Open operator queue' })
  await expect(openOperatorQueue).toBeVisible()
  await activateWithKeyboard(operator, openOperatorQueue)
  await operator.waitForResponse(
    (response) => response.url().endsWith('/api/events/queue') && response.status() === 200,
  )
  await expect(operator.getByRole('navigation', { name: 'Application' })).toBeVisible()
  await expect(operator.getByRole('link', { name: 'Operator queue' })).toHaveAttribute(
    'aria-current',
    'page',
  )
  await expect(operator.getByRole('heading', { name: 'Operator queue' })).toBeVisible()
  await expect(operator.getByRole('heading', { name: 'Operator queue' })).toBeFocused()
  await expectNoHorizontalOverflow(operator)
  await expectMinimumTouchTarget(operator.getByRole('button', { name: 'Refresh queue' }))
  await expect(operator.getByRole('navigation', { name: 'Assigned queues' })).toHaveCount(0)
  await expect(operator.getByText('General Service')).toBeVisible()
  await expect(operator.getByText('Quevo Demo Branch')).toBeVisible()
  await expect(operator.getByText('1 ticket', { exact: true })).toBeVisible()
  await expect(operator.getByText('Ticket 1', { exact: true })).toBeVisible()
  await expectMinimumTouchTarget(operator.getByRole('button', { name: 'Call next' }))
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Call next' }))
  await expect(operator.getByTestId('operator-current-ticket')).toHaveText('1')
  await expect(operator.getByRole('status')).toHaveText('Ticket 1 called.')
  await expect(secondDevice.getByText('Called', { exact: true })).toBeVisible({ timeout: 5_000 })
  await expect(secondDevice.getByRole('alert').getByText('Ticket 1 called')).toBeVisible()
  await secondDevice.getByRole('button', { name: 'Dismiss call alert' }).click()
  await expect(secondDevice.getByText('Ticket 1 called', { exact: true })).toHaveCount(0)
  await captureQueueEvidence(secondDevice, 's3-customer-ticket-called')
  await captureQueueEvidence(operator, 's3-operator-ticket-called')
  await expect(operator.getByRole('button', { name: 'Start service' })).toBeFocused()
  await operator.getByText('Ticket status history', { exact: true }).click()
  await expect(operator.getByText('Joined · Waiting')).toBeVisible()
  await expect(operator.getByText('Waiting → Called')).toBeVisible()
  await operator.getByText('Ticket status history', { exact: true }).click()
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Start service' }))
  await expect(operator.getByText('In service', { exact: true })).toBeVisible()
  await expect(secondDevice.getByText('In service', { exact: true })).toBeVisible({ timeout: 5_000 })
  await captureQueueEvidence(secondDevice, 's3-customer-ticket-in-service')
  await expect(operator.getByRole('status')).toHaveText('Service started.')
  await expect(operator.getByRole('button', { name: 'Complete service' })).toBeFocused()
  await activateWithKeyboard(
    operator,
    operator.getByRole('button', { name: 'Complete service' }),
  )
  await expect(operator.getByText('Service completed.')).toBeVisible()
  await expect(secondDevice.getByText('Completed', { exact: true })).toBeVisible({ timeout: 5_000 })
  await captureQueueEvidence(secondDevice, 's3-customer-ticket-completed')
  await expect(operator.getByText('No customers are waiting.')).toBeVisible()
  await expect(operator.getByText('No customers are waiting.')).toBeFocused()
  const feedback = secondDevice.getByRole('region', { name: 'Rate your visit' })
  await feedback.getByRole('radio', { name: '5' }).check()
  await feedback.getByLabel('Comment (optional)').fill('Helpful service at the desk.')
  await feedback.getByRole('button', { name: 'Submit feedback' }).click()
  await expect(feedback.getByText('Thanks for sharing your feedback.')).toBeVisible()
  await secondDevice.reload()
  await expect(feedback.getByText('Thanks for sharing your feedback.')).toBeVisible()
  await expect(feedback.getByRole('button', { name: 'Submit feedback' })).toHaveCount(0)
  await secondDevice.close()

  await manager.reload()
  const report = manager.getByRole('region', { name: 'Service feedback' })
  await expect(report.getByText('5.0 / 5')).toBeVisible()
  await expect(report.getByText('Helpful service at the desk.')).toBeVisible()
  await manager.close()

  await activateWithKeyboard(
    page,
    page.getByRole('navigation', { name: 'Application' }).getByRole('link', {
      name: 'Choose a service',
    }),
  )
  await selectGeneralService(page)
  await activateWithKeyboard(page, page.getByRole('button', { name: 'Join queue' }))
  await expect(page.getByTestId('ticket-number')).toHaveText('2')
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Refresh queue' }))
  await expect(operator.getByText('Ticket 2', { exact: true })).toBeVisible()
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Call next' }))
  await expect(
    operator.getByTestId('operator-current-ticket').filter({ hasText: /^2$/ }),
  ).toBeVisible()
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Skip ticket' }))
  await expect(operator.getByText('Ticket skipped.')).toBeVisible()
  await expect(operator.getByText('No customers are waiting.')).toBeFocused()

  await operator.emulateMedia({ reducedMotion: 'reduce' })
  expect(
    await operator.evaluate(() => window.matchMedia('(prefers-reduced-motion: reduce)').matches),
  ).toBe(true)
  await activateWithKeyboard(
    page,
    page.getByRole('navigation', { name: 'Application' }).getByRole('link', {
      name: 'Choose a service',
    }),
  )
  await selectGeneralService(page)
  await activateWithKeyboard(page, page.getByRole('button', { name: 'Join queue' }))
  await expect(page.getByTestId('ticket-number')).toHaveText('3')
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Refresh queue' }))
  await expect(operator.getByText('Ticket 3', { exact: true })).toBeVisible()
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Call next' }))
  await expect(operator.getByTestId('operator-current-ticket')).toHaveText('3')
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Start service' }))
  await expect(operator.getByText('In service', { exact: true })).toBeVisible()
  await activateWithKeyboard(
    operator,
    operator.getByRole('button', { name: 'Complete service' }),
  )
  await expect(operator.getByText('Service completed.')).toBeVisible()

  await activateWithKeyboard(
    page,
    page.getByRole('navigation', { name: 'Application' }).getByRole('link', {
      name: 'Choose a service',
    }),
  )
  await selectGeneralService(page)
  await activateWithKeyboard(page, page.getByRole('button', { name: 'Join queue' }))
  await expect(page.getByTestId('ticket-number')).toHaveText('4')
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Refresh queue' }))
  await expect(operator.getByText('Ticket 4', { exact: true })).toBeVisible()
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Call next' }))
  await expect(operator.getByTestId('operator-current-ticket')).toHaveText('4')
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Skip ticket' }))
  await expect(operator.getByText('Ticket skipped.')).toBeVisible()
  await expect(operator.getByText('No customers are waiting.')).toBeFocused()

  await page.goto('/customer')
  await selectGeneralService(page)
  await page.getByRole('button', { name: 'Join queue' }).click()
  await expect(page.getByTestId('ticket-number')).toHaveText('5')
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Refresh queue' }))
  await expect(operator.getByText('Ticket 5', { exact: true })).toBeVisible()
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Call next' }))
  await expect(operator.getByTestId('operator-current-ticket')).toHaveText('5')

  const handoffReceiver = await browser.newPage({ viewport: { width: 320, height: 780 } })
  await handoffReceiver.emulateMedia({ reducedMotion: 'reduce' })
  await handoffReceiver.goto('/login')
  await handoffReceiver.waitForLoadState('networkidle')
  await handoffReceiver.getByLabel('Email').fill('handoff-operator@quevo.local')
  await handoffReceiver.getByLabel('Password').fill(process.env.QUEVO_E2E_OPERATOR_PASSWORD!)
  await handoffReceiver.getByRole('button', { name: 'Sign in' }).click()
  await activateWithKeyboard(
    handoffReceiver,
    handoffReceiver.getByRole('button', { name: 'Open navigation menu' }),
  )
  const receiverQueueLink = handoffReceiver.getByRole('link', { name: 'Open operator queue' })
  await expect(receiverQueueLink).toBeVisible()
  const receiverUpdateStream = handoffReceiver.waitForResponse(
    (response) => response.url().endsWith('/api/events/queue') && response.status() === 200,
  )
  await activateWithKeyboard(handoffReceiver, receiverQueueLink)
  await receiverUpdateStream
  await expect(handoffReceiver.getByRole('heading', { name: 'Operator queue' })).toBeVisible()

  await operator.getByRole('button', { name: 'Transfer ticket' }).click()
  const transferDialog = operator.getByRole('dialog', { name: 'Transfer ticket' })
  await expect(transferDialog).toBeVisible()
  await chooseOption(operator, transferDialog.getByLabel('Available operator'), 'Handoff Operator')
  await transferDialog.getByRole('button', { name: 'Transfer ticket' }).click()
  await expect(operator.getByRole('status')).toHaveText('Ticket 5 transferred to Handoff Operator.')
  await expect(handoffReceiver.getByTestId('operator-current-ticket')).toHaveText('5', {
    timeout: 5_000,
  })
  await handoffReceiver.close()
  await expect(operator.getByTestId('operator-current-ticket')).toHaveCount(0)
  await expect(operator.getByRole('button', { name: 'Start service' })).toHaveCount(0)
  await expect(operator.getByText('No customers are waiting.')).toBeFocused()

  await operator.getByRole('button', { name: 'Sign out' }).click()
  await expect(operator).toHaveURL(/\/$/)
  await operator.goto('/login')
  await operator.waitForLoadState('networkidle')
  await operator.getByLabel('Email').fill('handoff-operator@quevo.local')
  await operator.getByLabel('Password').fill(process.env.QUEVO_E2E_OPERATOR_PASSWORD!)
  await operator.getByRole('button', { name: 'Sign in' }).click()
  await activateWithKeyboard(
    operator,
    operator.getByRole('button', { name: 'Open navigation menu' }),
  )
  const openHandoffOperatorQueue = operator.getByRole('link', { name: 'Open operator queue' })
  await expect(openHandoffOperatorQueue).toBeVisible()
  await activateWithKeyboard(operator, openHandoffOperatorQueue)
  await expect(operator.getByRole('navigation', { name: 'Application' })).toBeVisible()
  await expect(operator.getByRole('heading', { name: 'Operator queue' })).toBeVisible()
  await expect(operator.getByTestId('operator-current-ticket')).toHaveText('5')
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Start service' }))
  await expect(operator.getByText('In service', { exact: true })).toBeVisible()
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Complete service' }))
  await expect(operator.getByText('Service completed.')).toBeVisible()

  await page.goto('/customer')
  await page.getByRole('button', { name: 'Join queue' }).click()
  await expect(page.getByTestId('ticket-number')).toHaveText('6')
  await expect(page.getByText('Waiting', { exact: true })).toBeVisible()
  await expect(operator.getByText('Ticket 6', { exact: true })).toBeVisible({ timeout: 5_000 })

  const leaveQueue = page.getByRole('button', { name: 'Leave queue' })
  await expectMinimumTouchTarget(leaveQueue)
  await activateWithKeyboard(page, leaveQueue)
  const cancelDialog = page.getByRole('dialog', { name: 'Leave this queue?' })
  await expect(cancelDialog).toBeVisible()
  await expect(cancelDialog.getByText(/Ticket 6 will be cancelled/)).toBeVisible()
  await captureQueueEvidence(page, 's2-customer-cancellation-confirmation')
  await cancelDialog.getByRole('button', { name: 'Cancel ticket' }).click()
  await expect(page.getByText('Cancelled', { exact: true })).toBeVisible()
  await expect(page.getByRole('status')).toHaveText('Ticket cancelled.')
  await expect(operator.getByText('Ticket 6', { exact: true })).toHaveCount(0, { timeout: 5_000 })
  await expect(page.getByRole('button', { name: 'Leave queue' })).toHaveCount(0)
  await captureQueueEvidence(page, 's2-customer-cancellation-persisted')

  await page.goto('/customer')
  await expect(page.getByRole('button', { name: 'Join queue' })).toBeEnabled()
  await page.getByRole('button', { name: 'Join queue' }).click()
  await expect(page.getByTestId('ticket-number')).toHaveText('7')
  await expect(page.getByText('Waiting', { exact: true })).toBeVisible()

  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Refresh queue' }))
  await expect(operator.getByText('Ticket 7', { exact: true })).toBeVisible()
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Call next' }))
  await expect(operator.getByTestId('operator-current-ticket')).toHaveText('7')
  await expect(operator.getByRole('button', { name: 'Mark no-show' })).toBeVisible()
  await captureQueueEvidence(operator, 's2-operator-ticket-before-no-show')
  await activateWithKeyboard(operator, operator.getByRole('button', { name: 'Mark no-show' }))
  await expect(operator.getByRole('status')).toHaveText('Ticket marked no-show.')
  await expect(page.getByText('No-show', { exact: true })).toBeVisible({ timeout: 5_000 })
  await captureQueueEvidence(operator, 's2-operator-ticket-no-show')
  await captureQueueEvidence(page, 's2-customer-no-show-readback')

  await operator.close()
})
