import type { Locator, Page } from '@playwright/test'

export async function chooseOption(page: Page, trigger: Locator, optionName: string | RegExp) {
  await trigger.click()
  await page.keyboard.press('ArrowDown')
  await page.getByRole('option', { name: optionName }).click()
}
