import { expect, Page, Response } from '@playwright/test'

/**
 * The names of the rows whose `data-testid` is `${rowIdPrefix}${name}`, in the order the table shows
 * them, keeping only names that start with `namePrefix`.
 */
export async function rowNames(page: Page, rowIdPrefix: string, namePrefix: string): Promise<string[]> {
  const ids = await page
    .locator(`tr[data-testid^="${rowIdPrefix}${namePrefix}"]`)
    .evaluateAll((rows) => rows.map((row) => row.getAttribute('data-testid') ?? ''))
  return ids.map((id) => id.slice(rowIdPrefix.length))
}

/** Waits until the table shows exactly `expected`, in order. */
export async function expectRowOrder(page: Page, rowIdPrefix: string, namePrefix: string, expected: string[]): Promise<void> {
  await expect.poll(() => rowNames(page, rowIdPrefix, namePrefix), { timeout: 10000 }).toEqual(expected)
}

/** Resolves with the next successful list response from `path` that carries `sort_by=<sortBy>`. */
export function waitForSortedList(page: Page, path: string, sortBy: string): Promise<Response> {
  return page.waitForResponse((res) => {
    const url = new URL(res.url())
    return url.pathname.endsWith(path) && url.searchParams.get('sort_by') === sortBy && res.request().method() === 'GET'
  })
}

/**
 * Opens a usage sort menu and picks one mode and direction, returning the list response that follows.
 */
export async function pickUsageSort(
  page: Page,
  headerTestId: string,
  path: string,
  sortBy: string,
  direction: 'asc' | 'desc',
): Promise<Response> {
  await openSortMenu(page, headerTestId)
  const response = waitForSortedList(page, path, sortBy)
  await page.getByTestId(`${headerTestId}-${sortBy}-${direction}`).click()
  return response
}

/**
 * Opens a sort menu. A menu reopened while the last one is still animating closed shuts again, so
 * this waits for that one to go first.
 */
export async function openSortMenu(page: Page, headerTestId: string): Promise<void> {
  const menu = page.getByRole('menu')
  await expect(menu).toHaveCount(0)
  await page.getByTestId(headerTestId).click()
  await expect(menu).toBeVisible()
}

/** Clicks a plain sort header and returns the list response that follows. */
export async function clickSortHeader(page: Page, headerTestId: string, path: string, sortBy: string): Promise<Response> {
  const response = waitForSortedList(page, path, sortBy)
  await page.getByTestId(headerTestId).click()
  return response
}
