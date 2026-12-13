import { expect, test } from '@playwright/test';

// Stage 4: "Check now" pings a node through Headscale's debug listener.
// Needs the dev clients (dev/clients.sh up) and the dev debug-proxy.

test('viewer checks that a real client is connected', async ({ page }) => {
	await page.goto('/nodes');
	await page.getByLabel('Username').fill('dev-viewer');
	await page.getByLabel('Password').fill('viewer-dev-password');
	await page.getByRole('button', { name: 'Sign in' }).click();
	const link = page.getByRole('link', { name: 'client-a', exact: true });
	await expect(page.getByRole('link', { name: 'alice-laptop', exact: true })).toBeVisible();
	test.skip((await link.count()) === 0, 'dev clients not running (dev/clients.sh up)');

	await link.click();
	const check = page.getByTestId('ping-check');
	await check.getByRole('button', { name: 'Check now' }).click();
	await expect(check.getByRole('status')).toContainText(/answered in \d+ ms/, { timeout: 35_000 });
});

test('the check is not offered for an offline node', async ({ page }) => {
	await page.goto('/nodes/1');
	await page.getByLabel('Username').fill('dev-viewer');
	await page.getByLabel('Password').fill('viewer-dev-password');
	await page.getByRole('button', { name: 'Sign in' }).click();
	await expect(page.getByRole('heading', { name: 'alice-laptop' })).toBeVisible();
	await expect(page.getByTestId('ping-check')).toHaveCount(0);
});
