/**
 * Browser tests against a real flo: a server in a container, with flows of a made-up network in it. packaging/tests/run.sh pilot
 * makes it and runs these. The tests against the mock API are in e2e/.
 */
import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
	testDir: 'e2e-server',
	outputDir: 'test-results/server',
	// One after the other: flo lets a name that signs in several times at one moment wait, as if someone guessed its password.
	workers: 1,
	timeout: 60_000,
	expect: { timeout: 15_000 },
	reporter: [['list']],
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
	]
});
