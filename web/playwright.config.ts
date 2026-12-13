import { defineConfig } from '@playwright/test';

// Smoke tests against a running panel (see `make test-e2e`), which uses the
// dev Headscale and the dev local users in dev/users.yaml.
export default defineConfig({
	testDir: 'e2e',
	timeout: 30_000,
	retries: 0,
	reporter: [['list']],
	use: {
		baseURL: process.env.HS_PANEL_E2E_URL ?? 'http://127.0.0.1:8480',
		locale: 'en-US',
		trace: 'retain-on-failure'
	}
});
