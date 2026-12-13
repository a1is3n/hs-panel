import { expect, test, type Page } from '@playwright/test';

async function signIn(page: Page, user: string, password: string) {
	await page.getByLabel('Username').fill(user);
	await page.getByLabel('Password').fill(password);
	await page.getByRole('button', { name: 'Sign in' }).click();
}

test('anonymous visitors are sent to the login page', async ({ page }) => {
	await page.goto('/audit');
	await expect(page).toHaveURL(/\/login\?next=%2Faudit/);
	await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
});

test('wrong password and missing role are refused', async ({ page }) => {
	await page.goto('/login');
	await signIn(page, 'dev-viewer', 'wrong-password');
	await expect(page.getByRole('alert')).toHaveText('Wrong username or password.');

	await signIn(page, 'dev-nobody', 'nobody-dev-password');
	await expect(page.getByRole('alert')).toContainText('no access');
});

test('viewer sees health but not the audit log', async ({ page }) => {
	await page.goto('/');
	await signIn(page, 'dev-viewer', 'viewer-dev-password');
	await expect(page.getByTestId('current-user')).toContainText('Dev Viewer');
	await expect(page.getByText('All systems operational')).toBeVisible();
	await expect(page.getByRole('link', { name: 'Audit log' })).toHaveCount(0);
});

test('admin signs in, reads the audit log, switches language, signs out', async ({ page }) => {
	await page.goto('/audit');
	await signIn(page, 'dev-admin', 'admin-dev-password');
	await expect(page).toHaveURL(/\/audit$/);
	await expect(page.getByRole('heading', { name: 'Audit log' })).toBeVisible();
	await expect(page.getByRole('cell', { name: 'auth.login' }).first()).toBeVisible();

	await page.getByRole('combobox').selectOption('tr');
	await expect(page.getByRole('heading', { name: 'İşlem kaydı' })).toBeVisible();
	await page.getByRole('combobox').selectOption('en');

	await page.getByRole('button', { name: 'Sign out' }).click();
	await expect(page).toHaveURL(/\/login/);
	await page.goto('/');
	await expect(page).toHaveURL(/\/login/);
});
