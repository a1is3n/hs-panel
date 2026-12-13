import { expect, test, type Page } from '@playwright/test';

// Stage 5: location, cleanup and version reports. The dev config places the
// Docker client network in an office marked online_unexpected and pins the
// latest release to 1.106.5 (dev/panel.yaml).

async function signIn(page: Page, path: string, user = 'dev-viewer', pw = 'viewer-dev-password') {
	await page.goto(path);
	await page.getByLabel('Username').fill(user);
	await page.getByLabel('Password').fill(pw);
	await page.getByRole('button', { name: 'Sign in' }).click();
}

test('location report counts places and lists clients online in the office', async ({ page }) => {
	await signIn(page, '/reports/locations');
	await expect(page.getByRole('heading', { name: 'Where nodes are' })).toBeVisible();
	const table = page.getByTestId('locations-table');
	await expect(table.getByRole('row', { name: /Dev lab/ })).toBeVisible();
	await expect(table.getByRole('row', { name: /Dev VPN/ })).toBeVisible();
	// Seeded nodes never reported endpoints.
	await expect(page.getByTestId('kind-tiles')).toContainText('Unknown');

	const clients = await page.request.get('/api/v1/nodes').then((r) => r.json());
	const online = clients.nodes.filter(
		(n: { online: boolean; name: string }) => n.online && n.name.startsWith('client-')
	);
	test.skip(online.length === 0, 'dev clients not running (dev/clients.sh up)');
	const unexpected = page.getByTestId('unexpected');
	await expect(unexpected.getByRole('link', { name: online[0].name, exact: true })).toBeVisible();
});

test('version report compares with the pinned release', async ({ page }) => {
	await signIn(page, '/reports/versions');
	await expect(page.getByTestId('latest')).toContainText('1.106.5');
	await expect(page.getByText('set in the configuration (versions.latest)')).toBeVisible();
	await expect(page.getByTestId('outdated')).toBeVisible();
});

test('viewer sees the cleanup report without delete controls', async ({ page }) => {
	await signIn(page, '/reports/cleanup');
	await expect(page.getByTestId('stale')).toContainText('Long offline');
	await expect(page.getByTestId('duplicates')).toContainText('Possible duplicates');
	await expect(page.getByRole('button', { name: 'Delete selected…' })).toHaveCount(0);
});

test('admin confirms a bulk deletion node by node', async ({ page }) => {
	// The dev Headscale has no nodes offline for weeks, so this test serves
	// a report and records the deletion request; the real deletion with its
	// backup is covered by the Go integration test.
	const node = (id: number, name: string, days: number) => ({
		id,
		name,
		user: { id: 1, name: 'alice' },
		ips: [`100.64.0.${id}`],
		online: false,
		last_seen: new Date(Date.now() - days * 86400_000).toISOString(),
		expiry: null,
		expired: false,
		created_at: null,
		register_method: 'cli',
		tags: [],
		approved_routes: [],
		available_routes: [],
		subnet_routes: [],
		location: { kind: 'outside' }
	});
	let sent: unknown = null;
	await page.route('**/api/v1/reports/cleanup', (r) =>
		r.fulfill({
			json: {
				at: new Date().toISOString(),
				warn_days: 14,
				remove_days: 30,
				duplicate_days: 7,
				backups_enabled: true,
				stale: [
					{ node: node(901, 'old-kiosk', 45), offline_days: 45, remove: true },
					{ node: node(902, 'spare-laptop', 20), offline_days: 20, remove: false }
				],
				duplicates: []
			}
		})
	);
	await page.route('**/api/v1/cleanup/delete', async (r) => {
		sent = r.request().postDataJSON();
		await r.fulfill({
			json: {
				backup: 'headscale-20300101-000000.000.sqlite',
				results: [
					{ id: 901, name: 'old-kiosk', ok: true },
					{ id: 902, name: 'spare-laptop', ok: true }
				]
			}
		});
	});
	await signIn(page, '/reports/cleanup', 'dev-admin', 'admin-dev-password');
	const del = page.getByRole('button', { name: 'Delete selected…' });
	await expect(del).toBeDisabled();
	await page.getByRole('checkbox', { name: 'Select: old-kiosk' }).check();
	await page.getByRole('checkbox', { name: 'Select: spare-laptop' }).check();
	await expect(page.getByTestId('selected-count')).toHaveText('2 selected');
	await del.click();

	const dialog = page.getByRole('dialog');
	await expect(dialog.getByTestId('confirm-list')).toContainText('old-kiosk');
	await expect(dialog.getByTestId('confirm-list')).toContainText('spare-laptop');
	const go = dialog.getByRole('button', { name: 'Back up and delete' });
	await expect(go).toBeDisabled();
	await dialog.getByTestId('confirm-count').fill('1');
	await expect(go).toBeDisabled();
	await dialog.getByTestId('confirm-count').fill('2');
	await go.click();

	await expect(page.getByTestId('cleanup-result')).toContainText(
		'Backup headscale-20300101-000000.000.sqlite taken; 2 of 2 nodes deleted.'
	);
	expect(sent).toEqual({
		nodes: [
			{ id: 901, name: 'old-kiosk' },
			{ id: 902, name: 'spare-laptop' }
		]
	});
});
