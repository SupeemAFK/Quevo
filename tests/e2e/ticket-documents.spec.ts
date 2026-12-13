import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { expect, test } from '@playwright/test'
import { chooseOption } from './select-option'

const pixel = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jL1sAAAAASUVORK5CYII=',
  'base64',
)

const mib = 1024 * 1024

function pdfAttachment(name: string, size: number) {
  const buffer = Buffer.alloc(size, 0x20)
  buffer.write('%PDF-1.7\n')
  return { name, mimeType: 'application/pdf', buffer }
}

test('banking services require documents, preview images, and preserve uploads on ticket reload', async ({
  browser,
  page,
}) => {
  test.setTimeout(90_000)
  execFileSync('go', ['run', './cmd/seed', '-bank-catalog'], {
    cwd: fileURLToPath(new URL('../../apps/api', import.meta.url)),
    env: { ...process.env, DATABASE_URL: process.env.QUEVO_E2E_DATABASE_URL },
    stdio: 'inherit',
  })

  await page.goto('/login')
  await page.waitForLoadState('networkidle')
  await page.getByLabel('Email').fill('customer@quevo.local')
  await page.getByLabel('Password').fill(process.env.QUEVO_E2E_CUSTOMER_PASSWORD!)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await page.waitForURL((url) => url.pathname === '/')

  for (const scenario of [
    {
      service: 'Account Opening',
      product: ['Which account are you interested in?', 'Savings account'],
      purpose: ['Individual or joint account?', 'Individual'],
      fileName: 'demo-proof-of-address.png',
    },
    {
      service: 'Personal Loan Application',
      product: ['Which loan product would you like to discuss?', 'Personal loan'],
      purpose: ['Is this a new application or a follow-up?', 'New application'],
      fileName: 'demo-loan-document.png',
    },
  ]) {
    await page.goto('/customer')
    await page.getByRole('radio', { name: new RegExp(scenario.service) }).check()
    await chooseOption(page, page.getByLabel(scenario.product[0]), scenario.product[1])
    await chooseOption(page, page.getByLabel(scenario.purpose[0]), scenario.purpose[1])
    const picker = page.locator('#supporting-documents')
    const chooseFilesButton = page.getByRole('button', { name: 'Choose files' })
    await page.getByRole('button', { name: 'Join queue' }).click()
    await expect(page.getByText('Attach at least one supporting document to join this service.')).toBeVisible()
    await expect(chooseFilesButton).toBeFocused()

    await picker.setInputFiles({ name: 'invalid.png', mimeType: 'image/png', buffer: Buffer.from('invalid image') })
    await page.getByRole('button', { name: 'Join queue' }).click()
    await expect(page.getByText('Choose up to five PDF, PNG, or JPG files of at most 10 MiB each.')).toBeVisible()

    const documents = [{ name: scenario.fileName, mimeType: 'image/png', buffer: pixel }]
    if (scenario.service === 'Account Opening') {
      documents.push(
        pdfAttachment('supporting-one.pdf', 10 * mib),
        pdfAttachment('supporting-two.pdf', 10 * mib),
        pdfAttachment('supporting-three.pdf', 10 * mib - pixel.length),
      )
      await picker.setInputFiles([...documents, pdfAttachment('over-limit.pdf', 9)])
      await page.getByRole('button', { name: 'Join queue' }).click()
      await expect(page.getByText('Supporting documents must total 30 MiB or less.')).toBeVisible()
      await expect(page).toHaveURL(/\/customer$/)
    }

    await picker.setInputFiles(documents)
    const preview = page.getByRole('img', { name: `Preview of ${scenario.fileName}` })
    await expect.poll(() => preview.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(1)
    await page.getByRole('button', { name: 'Join queue' }).click()
    await page.waitForURL(/\/tickets\//)
    await page.reload()
    await expect(page.getByRole('img', { name: `Uploaded ${scenario.fileName}` })).toBeVisible()
    await expect(page.getByTestId('ticket-number')).toHaveText('1')
    await expect(page.getByText(scenario.product[1], { exact: true })).toBeVisible()

    const path = await page.getByRole('link', { name: `Download ${scenario.fileName}` }).getAttribute('href')
    if (!path) throw new Error('Expected a document link')
    const ownerResponse = await page.request.get(path)
    expect(ownerResponse.ok()).toBe(true)
    expect(await ownerResponse.body()).toEqual(pixel)
    expect(ownerResponse.headers()['cache-control']).toContain('no-store')
    const guest = await browser.newContext()
    try {
      const guestResponse = await guest.request.get(new URL(path, page.url()).href)
      expect(guestResponse.status()).toBe(401)
    } finally {
      await guest.close()
    }

    // A customer may hold only one active ticket at a time. End this scenario
    // through the customer UI before selecting a different service below.
    await page.getByRole('button', { name: 'Leave queue' }).click()
    const cancelDialog = page.getByRole('dialog', { name: 'Leave this queue?' })
    await expect(cancelDialog).toBeVisible()
    await cancelDialog.getByRole('button', { name: 'Cancel ticket' }).click()
    await expect(page.getByText('Cancelled', { exact: true })).toBeVisible()
  }
})
