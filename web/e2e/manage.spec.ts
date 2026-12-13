import { expect, test, type Page } from '@playwright/test';

// Stage 2: every Headscale operation through the UI, against the dev Headscale.
// dev/e2e.sh prepares a pending registration and passes its ID.

async function signIn(page: Page, user: string, password: string) {
	await page.getByLabel('Username').fill(user);
	await page.getByLabel('Password').fill(password);
	await page.getByRole('button', { name: 'Sign in' }).click();
}

// Click "Save routes" and wait until Headscale has answered.
async function saveRoutes(page: Page) {
	const done = page.waitForResponse(
		(r) => r.request().method() === 'PUT' && r.url().endsWith('/routes') && r.ok()
	);
	await page.getByRole('button', { name: 'Save routes' }).click();
	await done;
}

const suffix = Math.random().toString(16).slice(2, 8);

test('viewer can read but sees no write controls', async ({ page }) => {
	await page.goto('/nodes');
	await signIn(page, 'dev-viewer', 'viewer-dev-password');
	await expect(page.getByRole('link', { name: 'alice-laptop', exact: true })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Register node' })).toHaveCount(0);

	await page.getByRole('link', { name: 'alice-laptop', exact: true }).click();
	await expect(page.getByRole('heading', { name: 'alice-laptop' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Delete node' })).toHaveCount(0);

	await page.getByRole('link', { name: 'Users' }).click();
	await expect(page.getByRole('cell', { name: 'carol', exact: true })).toBeVisible();
	await expect(page.getByRole('button', { name: 'New user' })).toHaveCount(0);

	await page.getByRole('link', { name: 'Keys' }).click();
	await expect(page.getByRole('heading', { name: 'Pre-auth keys' })).toBeVisible();
	await expect(page.getByRole('heading', { name: 'API keys' })).toHaveCount(0);
});

test('admin manages users', async ({ page }) => {
	const name = `e2e-user-${suffix}`;
	await page.goto('/users');
	await signIn(page, 'dev-admin', 'admin-dev-password');

	await page.getByRole('button', { name: 'New user' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByLabel('Name', { exact: true }).fill(name);
	await dialog.getByLabel('E-mail').fill(`${name}@example.com`);
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByRole('cell', { name, exact: true })).toBeVisible();

	await page.getByRole('button', { name: `Rename ${name}` }).click();
	await dialog.getByLabel('Name', { exact: true }).fill(`${name}-r`);
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByRole('cell', { name: `${name}-r`, exact: true })).toBeVisible();

	// Users with nodes cannot be deleted.
	await expect(page.getByRole('button', { name: 'Delete alice' })).toBeDisabled();

	await page.getByRole('button', { name: `Delete ${name}-r` }).click();
	await dialog.getByRole('button', { name: 'Delete' }).click();
	await expect(page.getByRole('cell', { name: `${name}-r`, exact: true })).toHaveCount(0);
});

test('admin registers and manages a node', async ({ page }) => {
	const authID = process.env.HS_PANEL_E2E_AUTH_ID;
	const nodeName = process.env.HS_PANEL_E2E_NODE;
	test.skip(!authID || !nodeName, 'run through dev/e2e.sh');

	await page.goto('/nodes');
	await signIn(page, 'dev-admin', 'admin-dev-password');
	await page.getByRole('button', { name: 'Register node' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByLabel('User').selectOption('bob');
	await dialog
		.getByLabel('Registration ID or URL')
		.fill(`http://127.0.0.1:18080/register/${authID}`);
	await dialog.getByRole('button', { name: 'Register node' }).click();
	await expect(page.getByRole('heading', { name: nodeName! })).toBeVisible();

	const renamed = `${nodeName}-r`;
	await page.getByLabel('Name').fill(renamed);
	await page.getByRole('button', { name: 'Rename' }).click();
	await expect(page.getByRole('heading', { name: renamed })).toBeVisible();

	await page.getByLabel('Tags').fill('tag:router');
	await page
		.locator('form')
		.filter({ has: page.getByLabel('Tags') })
		.getByRole('button', { name: 'Save' })
		.click();
	await expect(page.getByLabel('Tags')).toHaveValue('tag:router');

	await page.getByRole('button', { name: 'Expire key' }).click();
	await dialog.getByRole('button', { name: 'Expire key' }).click();
	await expect(page.getByText('expired', { exact: true })).toBeVisible();

	await page.getByRole('button', { name: 'Delete node' }).click();
	await expect(dialog.getByRole('button', { name: 'Delete' })).toBeDisabled();
	await dialog.getByRole('textbox').fill(renamed);
	await dialog.getByRole('button', { name: 'Delete' }).click();
	await expect(page).toHaveURL(/\/nodes$/);
	await expect(page.getByRole('link', { name: renamed })).toHaveCount(0);

	// Every change is in the audit log.
	await page.getByRole('link', { name: 'Audit log' }).click();
	for (const action of [
		'node.register',
		'node.rename',
		'node.tags',
		'node.expire',
		'node.delete'
	]) {
		await expect(page.getByRole('cell', { name: action, exact: true }).first()).toBeVisible();
	}
});

test('admin approves a route and sees it on the routes page', async ({ page }) => {
	await page.goto('/nodes');
	await signIn(page, 'dev-admin', 'admin-dev-password');
	await page.getByRole('link', { name: 'subnet-router', exact: true }).click();
	await page.getByLabel('Approve another route').fill('10.0.0.0/8');
	await page.getByRole('button', { name: 'Add' }).click();
	await expect(page.getByRole('checkbox', { name: '10.0.0.0/8' })).toBeChecked();
	await saveRoutes(page);

	await page.getByRole('link', { name: 'Routes' }).click();
	const row = page
		.getByRole('row')
		.filter({ hasText: 'subnet-router' })
		.filter({ hasText: '10.0.0.0/8' });
	await expect(row).toContainText('approved, not advertised');

	// Restore the seeded state.
	await row.getByRole('link', { name: 'Manage' }).click();
	await page.getByRole('checkbox', { name: '10.0.0.0/8' }).uncheck();
	await saveRoutes(page);
	await expect(page.getByText('This node advertises no routes.')).toBeVisible();
});

test('admin creates, expires and deletes a pre-auth key', async ({ page }) => {
	await page.goto('/keys');
	await signIn(page, 'dev-admin', 'admin-dev-password');
	await expect(page.locator('tbody tr').first()).toBeVisible();
	// Other keys (e.g. dev/clients.sh's) may exist: find ours as the new row.
	const before = new Set(
		await page.locator('tbody tr').evaluateAll((rows) => rows.map((r) => r.dataset.testid))
	);

	await page.getByRole('button', { name: 'New key' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByLabel('User').selectOption('carol');
	await dialog.getByLabel('Valid for').selectOption('1h');
	await dialog.getByLabel(/Reusable/).check();
	await dialog.getByRole('button', { name: 'New key' }).click();

	const secret = (await dialog.getByTestId('new-key').textContent()) ?? '';
	expect(secret).toMatch(/^hskey-auth-/);
	await expect(dialog.getByText('--login-server=').first()).toBeVisible();
	await dialog.getByRole('button', { name: 'Close' }).click();
	// The secret is never shown again.
	await expect(page.getByText(secret)).toHaveCount(0);

	await expect(page.locator('tbody tr')).toHaveCount(before.size + 1);
	const ids = await page
		.locator('tbody tr')
		.evaluateAll((rows) => rows.map((r) => r.dataset.testid));
	const id = ids.find((i) => !before.has(i))!;
	const row = page.getByTestId(id);
	await expect(row).toContainText('carol');
	await row.getByRole('button', { name: 'Expire' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'yes' }).click();
	await expect(row).toContainText('expired');
	await row.getByRole('button', { name: 'Delete' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'yes' }).click();
	await expect(page.getByTestId(id)).toHaveCount(0);

	// The panel's own API key cannot be revoked.
	const own = page.getByRole('row').filter({ hasText: 'used by this panel' });
	await expect(own.getByRole('button', { name: 'Delete' })).toBeDisabled();
});
