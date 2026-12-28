/** Browser tests against the mock API. `make web-e2e` runs them in a container without a network. */
import { availableParallelism } from 'node:os';
import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
	testDir: 'e2e',
	outputDir: 'test-results/artifacts',
	fullyParallel: true,
	workers: Math.min(8, availableParallelism()),
	// Deadlines, not waits: a small or busy machine needs them, and a test that passes is no slower for them.
	timeout: 90_000,
	expect: { timeout: 15_000 },
	reporter: [['list'], ['html', { open: 'never', outputFolder: 'playwright-report' }]],
	use: {
		baseURL: 'http://127.0.0.1:8480',
		trace: 'retain-on-failure',
		screenshot: 'only-on-failure'
	},
	projects: [
		{
			name: 'chromium',
			use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 } }
		}
	],
	webServer: {
		command: '../bin/mockapi -listen 127.0.0.1:8480 -web build -below /flo',
		url: 'http://127.0.0.1:8480/api/v1/health'
	}
});
