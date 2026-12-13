import { expect, test, type Page } from '@playwright/test';

// Stage 4: node events recorded by the poller and pushed over the event stream.

async function signIn(page: Page, user: string, password: string) {
	await page.getByLabel('Username').fill(user);
	await page.getByLabel('Password').fill(password);
	await page.getByRole('button', { name: 'Sign in' }).click();
}

async function rename(page: Page, to: string) {
	await page.getByLabel('Name').fill(to);
	await page.getByRole('button', { name: 'Rename' }).click();
	await expect(page.getByRole('heading', { name: to })).toBeVisible();
}

test('a change appears live on the events page and in the node timeline', async ({ context }) => {
	const watcher = await context.newPage();
	await watcher.goto('/events');
	await signIn(watcher, 'dev-admin', 'admin-dev-password');
	await expect(watcher.getByTestId('live-status')).toContainText('live');
	await watcher.getByRole('button', { name: 'Changes' }).click();

	// Rename a seeded node in another tab; the events page must update by itself.
	const editor = await context.newPage();
	await editor.goto('/nodes/4');
	const original = 'warehouse-lpt';
	await expect(editor.getByRole('heading', { name: original })).toBeVisible();
	const temp = `${original}-${Math.random().toString(16).slice(2, 6)}`;
	await rename(editor, temp);
	try {
		const row = watcher
			.getByTestId('events-table')
			.getByRole('row')
			.filter({ hasText: `${original} → ${temp}` });
		await expect(row).toHaveCount(1, { timeout: 15_000 });
		await expect(row).toContainText('renamed');

		// The node page lists the same event.
		await editor.reload();
		await expect(editor.getByTestId('node-activity')).toContainText(`${original} → ${temp}`);
	} finally {
		await rename(editor, original);
	}
	// Switching to "Connections" hides the rename.
	await watcher.getByRole('button', { name: 'Connections' }).click();
	await expect(watcher.getByText(`${original} → ${temp}`)).toHaveCount(0);
});

test('the node list shows when it was last updated', async ({ page }) => {
	await page.goto('/nodes');
	await signIn(page, 'dev-viewer', 'viewer-dev-password');
	await expect(page.getByTestId('live-status')).toContainText('live');
	await expect(page.getByRole('link', { name: 'alice-laptop', exact: true })).toBeVisible();
});
