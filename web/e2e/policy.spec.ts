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

	// Rules tab: rules shown as chips, no editing controls.
	const rules = page.getByTestId('rules');
	await expect(rules.locator('li')).toHaveCount(2);
	await expect(rules.locator('li').first()).toContainText('group:admins');
	await expect(rules.locator('li').nth(1)).toContainText('internal:443,3389');
	await expect(page.getByRole('button', { name: 'Add rule' })).toHaveCount(0);
	await expect(page.getByTestId('save-bar')).toHaveCount(0);

	await page.getByRole('tab', { name: 'Groups, tags & hosts' }).click();
	await expect(page.getByTestId('groups').locator('li')).toHaveCount(2);
	await expect(page.getByTestId('groups')).toContainText('used in 2'); // tag owner + rule source

	await page.getByRole('tab', { name: 'Policy file' }).click();
	await expect(editor(page)).toHaveValue(/group:admins/);
	await expect(editor(page)).toHaveAttribute('readonly', '');
	await expect(page.getByRole('button', { name: 'Check' })).toHaveCount(0);
});

test('admin edits rules visually; nothing is saved until review', async ({ page }) => {
	await page.goto('/policy');
	await signIn(page, 'dev-admin', 'admin-dev-password');
	await expect(page.getByTestId('save-bar')).toContainText('No unsaved changes');
	await expect(page.getByText('contains comments')).toBeVisible();

	// Add a rule: finance → tag:router on 22.
	await page.getByRole('button', { name: 'Add rule' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByTestId('rule-src').getByRole('combobox').fill('group:finance');
	await dialog.getByTestId('rule-src').getByRole('button', { name: 'Add' }).click();
	await dialog.getByTestId('rule-dst').getByRole('combobox').fill('tag:router');
	await dialog.getByLabel('Ports', { exact: true }).fill('80,x');
	await dialog.getByTestId('rule-dst').getByRole('button', { name: 'Add' }).click();
	await expect(dialog.getByRole('alert')).toContainText('Ports must be');
	await dialog.getByLabel('Ports', { exact: true }).fill('22');
	await dialog.getByTestId('rule-dst').getByRole('button', { name: 'Add' }).click();
	await dialog.getByRole('button', { name: 'Apply' }).click();

	const rules = page.getByTestId('rules').locator('li');
	await expect(rules).toHaveCount(3);
	await expect(rules.nth(2)).toContainText('tag:router:22');
	await expect(page.getByTestId('save-bar')).toContainText('Unsaved changes');

	// Reorder, then rename a group: the rules follow.
	await rules.nth(2).getByRole('button', { name: 'Move up' }).click();
	await expect(rules.nth(1)).toContainText('tag:router:22');
	await page.getByRole('tab', { name: 'Groups, tags & hosts' }).click();
	const finance = page.getByTestId('groups').locator('li').filter({ hasText: 'group:finance' });
	await finance.getByRole('button', { name: 'Edit' }).click();
	await dialog.getByLabel('Name').fill('accounting');
	await dialog.getByRole('button', { name: 'Apply' }).click();
	await page.getByRole('tab', { name: 'Rules' }).click();
	await expect(rules.nth(1)).toContainText('group:accounting');

	// Headscale accepts the draft; the review shows the change; then discard.
	await page.getByRole('button', { name: 'Check' }).click();
	await expect(page.getByTestId('check-result')).toContainText('accepts');
	await page.getByRole('tab', { name: 'Policy file' }).click();
	await expect(editor(page)).toHaveValue(/"group:accounting"/);
	await expect(editor(page)).not.toHaveValue(/group:finance/);
	await page.getByRole('button', { name: 'Discard changes' }).click();
	await expect(editor(page)).toHaveValue(/group:finance/);
	await expect(page.getByTestId('save-bar')).toContainText('No unsaved changes');
});

test('access test lists reachable nodes and Headscale confirms it', async ({ page }) => {
	await page.goto('/policy');
	await signIn(page, 'dev-admin', 'admin-dev-password');
	await page.getByRole('tab', { name: 'Access test' }).click();
	const box = page.getByTestId('access-test');
	await box.getByLabel('Node name…').fill('finance-pc01');
	// bob (group:finance) only reaches the internal network, no tailnet node.
	await expect(box).toContainText('finance-pc01 can reach (1)');
	await expect(box).toContainText('10.0.0.0/8');
	// alice (group:admins) reaches everything, including finance-pc01.
	await box.getByLabel('Node name…').fill('alice-laptop');
	await expect(box.getByRole('link', { name: 'finance-pc01' })).toBeVisible();
	await box.getByRole('button', { name: 'Confirm with Headscale' }).click();
	await expect(page.getByTestId('verdict')).toContainText('Headscale confirms');
});

test.describe.configure({ mode: 'serial' });

test('admin: invalid policy is refused, valid one saved, original restored', async ({ page }) => {
	await page.goto('/policy');
	await signIn(page, 'dev-admin', 'admin-dev-password');
	await page.getByRole('tab', { name: 'Policy file' }).click();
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
	await page.getByRole('tab', { name: 'Policy file' }).click();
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
	await page.getByRole('tab', { name: 'Policy file' }).click();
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
	await page.getByRole('tab', { name: 'Policy file' }).click();
	await expect(editor(page)).toHaveValue(original);

	await page.getByRole('link', { name: 'Audit log' }).click();
	await expect(
		page.getByRole('cell', { name: 'policy.restore', exact: true }).first()
	).toBeVisible();
	await expect(
		page.getByRole('cell', { name: 'policy.update', exact: true }).first()
	).toBeVisible();
});
