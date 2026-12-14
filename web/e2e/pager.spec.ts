import { expect, test } from '@playwright/test';

// The development Headscale has only a few nodes: serve 45 copies instead.
test('long lists are paged and the page size is remembered', async ({ page }) => {
	await page.route('**/api/v1/events/stream', (r) => r.abort());
	await page.route('**/api/v1/nodes', async (route) => {
		const res = await route.fetch();
		const body = await res.json();
		const base = body.nodes[0];
		body.nodes = Array.from({ length: 45 }, (_, i) => ({
			...base,
			id: i + 1,
			name: `node-${String(i + 1).padStart(2, '0')}`
		}));
		await route.fulfill({ response: res, json: body });
	});

	await page.goto('/login');
	await page.evaluate(() => localStorage.removeItem('hs-panel.pageSize'));
	await page.getByLabel('Username').fill('dev-viewer');
	await page.getByLabel('Password').fill('viewer-dev-password');
	await page.getByRole('button', { name: 'Sign in' }).click();
	await page.getByTestId('current-user').waitFor();
	await page.goto('/nodes');

	const rows = page.locator('tbody tr');
	const pager = page.getByTestId('pager');
	await expect(rows).toHaveCount(20);
	await expect(pager).toContainText('1–20 of 45');

	await pager.getByRole('button', { name: 'Next' }).click();
	await expect(pager).toContainText('21–40 of 45');
	await expect(rows.first()).toContainText('node-21');
	await pager.getByRole('button', { name: 'Next' }).click();
	await expect(rows).toHaveCount(5);
	await expect(pager.getByRole('button', { name: 'Next' })).toBeDisabled();

	// A search starts again at the first page.
	await page.getByPlaceholder(/Name, user/).fill('node-4');
	await expect(rows).toHaveCount(6); // node-40 … node-45
	await expect(pager).toBeHidden();
	await page.getByPlaceholder(/Name, user/).fill('');

	await pager.getByLabel('Per page').selectOption('50');
	await expect(rows).toHaveCount(45);
	await page.reload();
	await expect(rows).toHaveCount(45);
	await page.getByTestId('pager').getByLabel('Per page').selectOption('0');
	await expect(rows).toHaveCount(45);
});

test('nodes can be filtered and searched by location', async ({ page }) => {
	await page.goto('/login');
	await page.getByLabel('Username').fill('dev-viewer');
	await page.getByLabel('Password').fill('viewer-dev-password');
	await page.getByRole('button', { name: 'Sign in' }).click();
	await page.getByTestId('current-user').waitFor();
	await page.goto('/nodes');

	const rows = page.locator('tbody tr');
	await expect(rows.first()).toBeVisible();
	const all = await rows.count();

	await page.getByTestId('place-filter').selectOption({ label: 'Dev lab (2)' });
	await expect(rows).toHaveCount(2);
	await page.getByTestId('place-filter').selectOption('');
	await expect(rows).toHaveCount(all);

	await page.getByPlaceholder(/Name, user/).fill('dev lab');
	await expect(rows).toHaveCount(2);

	// Links from the locations report open the filtered list.
	await page.goto('/nodes?location=Dev%20lab');
	await expect(rows).toHaveCount(2);
	await expect(page.getByTestId('place-filter')).toHaveValue('Dev lab');
});
