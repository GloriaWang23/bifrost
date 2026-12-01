import { expect, test } from '../../core/fixtures/base.fixture'
import type { VirtualKeysPage } from './pages/virtual-keys.page'
import { createVirtualKeyData } from './virtual-keys.data'
import { expectListLoadError } from '../../core/utils/test-helpers'
import { virtualKeysApi } from '../../core/actions/api'
import { clickSortHeader, expectRowOrder, openSortMenu, pickUsageSort, rowNames } from '../../core/utils/sort-helpers'

async function skipIfConfigStoreMissing(virtualKeysPage: VirtualKeysPage): Promise<void> {
  const missingConfigStore = await virtualKeysPage.page
    .getByText('Config store setup is missing.')
    .isVisible({ timeout: 1000 })
    .catch(() => false)

  test.skip(missingConfigStore, 'Config store setup is missing; virtual-key E2E tests require a configured config store.')
}

// Track VKs created in Virtual Keys Table tests for cleanup
const tableTestVKs: string[] = []

test.describe('Virtual Keys Table', () => {
  test.beforeEach(async ({ virtualKeysPage }) => {
    await virtualKeysPage.goto()
    await skipIfConfigStoreMissing(virtualKeysPage)
  })

  test.afterEach(async ({ virtualKeysPage }) => {
    await virtualKeysPage.closeSheet()
    if (tableTestVKs.length > 0) {
      await virtualKeysPage.cleanupVirtualKeys([...tableTestVKs])
      tableTestVKs.length = 0
    }
  })

  test('should display virtual keys table', async ({ virtualKeysPage }) => {
    await virtualKeysPage.page.getByRole('heading', { name: /Virtual Keys/i }).or(virtualKeysPage.emptyState).first().waitFor({ state: 'visible', timeout: 10000 })
    const hadTable = await virtualKeysPage.table.isVisible().catch(() => false)
    if (!hadTable) {
      await expect(virtualKeysPage.emptyState).toBeVisible({ timeout: 10000 })
    } else {
      await expect(virtualKeysPage.table).toBeVisible({ timeout: 10000 })
    }
    const vkData = createVirtualKeyData({ name: `Table test VK ${Date.now()}`, description: 'For table display test' })
    tableTestVKs.push(vkData.name)
    await virtualKeysPage.createVirtualKey(vkData)
    await expect(virtualKeysPage.table).toBeVisible({ timeout: 10000 })
    await expect(virtualKeysPage.table.locator('th', { hasText: 'Name' })).toBeVisible()
    await expect(virtualKeysPage.table.locator('th', { hasText: 'Key' })).toBeVisible()
  })

  test('should show empty state when no virtual keys', async ({ virtualKeysPage }) => {
    await virtualKeysPage.page.getByRole('heading', { name: /Virtual Keys/i }).or(virtualKeysPage.emptyState).first().waitFor({ state: 'visible', timeout: 10000 })
    const tableVisible = await virtualKeysPage.table.isVisible().catch(() => false)
    if (tableVisible) {
      test.skip(true, 'Pre-existing virtual keys found; empty-state assertion requires isolated data.')
      return
    }
    await expect(virtualKeysPage.emptyState).toBeVisible({ timeout: 10000 })
  })

  test('sorts by name, budget and rate limit', async ({ page, request }) => {
    // Created b, a, c: b has no limits, a a $50 budget, c a $10 budget and a token rate limit. Budget
    // usage only grows with traffic, so the usage menus are checked for the request they send, the
    // header tag, and keys without the limit staying last.
    const prefix = `E2E VK Sort ${Date.now()}`
    const path = '/api/governance/virtual-keys'
    const names = (...suffixes: string[]) => suffixes.map((s) => `${prefix} ${s}`)
    const ids: string[] = []
    try {
      for (const [suffix, limits] of [
        ['b', {}],
        ['a', { budgets: [{ max_limit: 50, reset_duration: '1M' }] }],
        ['c', { budgets: [{ max_limit: 10, reset_duration: '1M' }], rate_limit: { token_max_limit: 1000, token_reset_duration: '1h' } }],
      ] as const) {
        const created = (await virtualKeysApi.create(request, { name: `${prefix} ${suffix}`, is_active: true, ...limits })) as {
          virtual_key: { id: string }
        }
        ids.push(created.virtual_key.id)
      }
      await page.goto(`/workspace/governance/virtual-keys?search=${encodeURIComponent(prefix)}`)
      await expectRowOrder(page, 'vk-row-', prefix, names('b', 'a', 'c'))

      expect((await clickSortHeader(page, 'vk-sort-name', path, 'name')).ok()).toBe(true)
      await expectRowOrder(page, 'vk-row-', prefix, names('a', 'b', 'c'))
      await clickSortHeader(page, 'vk-sort-name', path, 'name')
      await expectRowOrder(page, 'vk-row-', prefix, names('c', 'b', 'a'))

      for (const direction of ['desc', 'asc'] as const) {
        const res = await pickUsageSort(page, 'vk-sort-budget', path, 'budget_used', direction)
        expect(res.ok()).toBe(true)
        expect(new URL(res.url()).searchParams.get('order')).toBe(direction)
        await expect(page.getByTestId('vk-sort-budget')).toContainText('% used')
        await expect.poll(async () => (await rowNames(page, 'vk-row-', prefix)).at(-1)).toBe(`${prefix} b`)
      }

      expect((await pickUsageSort(page, 'vk-sort-budget', path, 'budget_spent', 'desc')).ok()).toBe(true)
      await expect(page.getByTestId('vk-sort-budget')).toContainText('spent')

      expect((await pickUsageSort(page, 'vk-sort-budget', path, 'budget_limit', 'desc')).ok()).toBe(true)
      await expect(page.getByTestId('vk-sort-budget')).toContainText('limit')
      await expectRowOrder(page, 'vk-row-', prefix, names('a', 'c', 'b'))

      expect((await pickUsageSort(page, 'vk-sort-rate-limit', path, 'rate_limit_tokens', 'desc')).ok()).toBe(true)
      await expect.poll(async () => (await rowNames(page, 'vk-row-', prefix))[0]).toBe(`${prefix} c`)

      expect((await pickUsageSort(page, 'vk-sort-rate-limit', path, 'rate_limit_token_limit', 'desc')).ok()).toBe(true)
      await expect(page.getByTestId('vk-sort-rate-limit')).toContainText('token limit')
      await expect.poll(async () => (await rowNames(page, 'vk-row-', prefix))[0]).toBe(`${prefix} c`)

      await openSortMenu(page, 'vk-sort-rate-limit')
      await page.getByTestId('vk-sort-rate-limit-clear').click()
      await expect(page).not.toHaveURL(/sort_by=/)
    } finally {
      for (const id of ids) await virtualKeysApi.delete(request, id).catch(() => undefined)
    }
  })

  test('should show the load error instead of the empty state when virtual keys fail to load', async ({ page }) => {
    await expectListLoadError(page, '/api/governance/virtual-keys', 'virtual-keys-load-error', 'virtual-keys-empty-state')
  })
})

// A shared or hand-edited link can carry a metadata filter key the server refuses. The page must not
// send it (every list and export request would fail with 400) and must offer to clear it. The API is
// mocked so the shared test gateway is untouched.
test.describe('Virtual key metadata filter from the URL', () => {
  test.use({ skipAutoLogin: true })

  test('an invalid metadata_key in the link is not sent and can be cleared', async ({ page }) => {
    const listQueries: string[] = []
    await page.route('**/api/**', async route => {
      const url = new URL(route.request().url())
      if (url.pathname === '/api/governance/virtual-keys') {
        listQueries.push(url.search)
        await route.fulfill({ json: { virtual_keys: [], count: 0, total_count: 0, limit: 25, offset: 0 } })
      } else if (url.pathname === '/api/session/is-auth-enabled') {
        await route.fulfill({ json: { is_auth_enabled: false, has_valid_token: false, auth_type: 'none', inference_auth_enforced: false } })
      } else if (url.pathname === '/api/version') {
        await route.fulfill({ json: '1.0.0' })
      } else if (url.pathname === '/api/config') {
        await route.fulfill({ json: { client_config: {}, auth_config: null, framework_config: {}, is_db_connected: true, metadata: { onboarding_dismissed: true } } })
      } else {
        await route.fulfill({ json: {} })
      }
    })

    await page.goto('/workspace/governance/virtual-keys?metadata_key=cost%20center&metadata_value=cc-42')
    await expect(page.getByTestId('vk-metadata-filter-invalid-alert')).toBeVisible()
    await expect.poll(() => listQueries.length).toBeGreaterThan(0)
    expect(listQueries.every(q => !q.includes('metadata_'))).toBe(true)

    await page.getByTestId('vk-metadata-filter-invalid-clear-btn').click()
    await expect(page.getByTestId('vk-metadata-filter-invalid-alert')).toHaveCount(0)
    await expect(page).not.toHaveURL(/metadata_key=/)
  })
})
