import { expect, test } from '@playwright/test';

test('the colour theme can be switched and is remembered', async ({ page }) => {
	await page.emulateMedia({ colorScheme: 'light' });
	await page.goto('/login');
	const html = page.locator('html');
	await expect(html).not.toHaveClass(/dark/);
	await page.getByLabel('Username').fill('dev-viewer');
	await page.getByLabel('Password').fill('viewer-dev-password');
	await page.getByRole('button', { name: 'Sign in' }).click();

	await page.getByTestId('theme').selectOption('dark');
	await expect(html).toHaveClass(/dark/);
	await page.reload();
	await expect(html).toHaveClass(/dark/);

	// "System" follows the browser setting.
	await page.getByTestId('theme').selectOption('system');
	await expect(html).not.toHaveClass(/dark/);
	await page.emulateMedia({ colorScheme: 'dark' });
	await expect(html).toHaveClass(/dark/);
});
