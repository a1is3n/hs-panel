import { expect, test, type Page } from '@playwright/test';

// Stage 3: policy editor against the dev Headscale. The test that changes the
// policy restores the original at the end through the history tab.

async function signIn(page: Page, user: string, password: string) {
	await page.getByLabel('Username').fill(user);
	await page.getByLabel('Password').fill(password);
	await page.getByRole('button', { name: 'Sign in' }).click();
}

const editor = (page: Page) => page.getByLabel('Policy (HuJSON)');

test('viewer reads the policy but cannot change it', async ({ page }) => {
	await page.goto('/policy');
	await signIn(page, 'dev-viewer', 'viewer-dev-password');
	await expect(editor(page)).toHaveValue(/group:admins/);
	await expect(editor(page)).toHaveAttribute('readonly', '');
	await expect(page.getByRole('button', { name: 'Check' })).toHaveCount(0);

	await page.getByRole('tab', { name: 'Structure' }).click();
	const admins = page.getByRole('cell', { name: 'group:admins', exact: true });
	await expect(admins).toHaveCount(3); // group, tag owner, rule source
	await expect(page.getByRole('cell', { name: 'internal:443,3389' })).toBeVisible();
	await page.getByLabel('Filter rows…').fill('finance');
	await expect(admins).toHaveCount(0);
	await expect(page.getByRole('cell', { name: 'group:finance', exact: true })).toHaveCount(2);
});

test.describe.configure({ mode: 'serial' });

test('admin: invalid policy is refused, valid one saved, original restored', async ({ page }) => {
	await page.goto('/policy');
	await signIn(page, 'dev-admin', 'admin-dev-password');
	await expect(editor(page)).toHaveValue(/group:admins/);
	const original = await editor(page).inputValue();

	// Invalid: a group that does not exist.
	const invalid = original.replace('"group:admins"', '"group:nope"');
	expect(invalid).not.toBe(original);
	await editor(page).fill(invalid);
	await page.getByRole('button', { name: 'Check' }).click();
	await expect(page.getByTestId('check-result')).toContainText('rejects');
	await page.getByRole('button', { name: 'Review and save' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByRole('button', { name: 'Save policy' }).click();
	await expect(dialog.getByRole('alert')).toContainText('rejects');
	await dialog.getByRole('button', { name: 'Cancel' }).click();
	await page.getByRole('button', { name: 'Discard changes' }).click();
	await page.reload();
	await expect(editor(page)).toHaveValue(original);

	// Valid change.
	const marker = `// e2e ${Date.now()}`;
	await editor(page).fill(original + marker + '\n');
	await page.getByRole('button', { name: 'Check' }).click();
	await expect(page.getByTestId('check-result')).toContainText('accepts');
	await page.getByRole('button', { name: 'Review and save' }).click();
	await expect(dialog.getByTestId('diff-summary')).toContainText('1 line(s) added, 0 removed');
	await dialog.getByLabel('Note (optional)').fill('e2e change');
	await dialog.getByRole('button', { name: 'Save policy' }).click();
	await expect(page.getByRole('status').filter({ hasText: 'Policy saved.' })).toBeVisible();
	await page.reload();
	await expect(editor(page)).toHaveValue(new RegExp(marker));

	// History: restore the version that was active before the change.
	await page.getByRole('tab', { name: 'History' }).click();
	const rows = page.locator('tbody tr');
	await expect(rows.first()).toContainText('e2e change');
	await rows.nth(1).click();
	await page.getByRole('button', { name: 'Restore' }).click();
	await expect(dialog.getByTestId('diff-summary')).toContainText('0 line(s) added, 1 removed');
	await dialog.getByRole('button', { name: 'Restore' }).click();
	await expect(page.getByRole('status').filter({ hasText: 'Version restored.' })).toBeVisible();
	await page.getByRole('tab', { name: 'Editor' }).click();
	await expect(editor(page)).toHaveValue(original);

	await page.getByRole('link', { name: 'Audit log' }).click();
	await expect(
		page.getByRole('cell', { name: 'policy.restore', exact: true }).first()
	).toBeVisible();
	await expect(
		page.getByRole('cell', { name: 'policy.update', exact: true }).first()
	).toBeVisible();
});
