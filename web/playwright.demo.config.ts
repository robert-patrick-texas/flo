/** M3: browser tests against a real flo that shows the demo network. packaging/tests/run.sh demo makes it and runs these. */
import base from './playwright.server.config.ts';

export default {
	...base,
	testDir: 'e2e-demo',
	outputDir: 'test-results/demo',
	timeout: 600_000,
	expect: { timeout: 60_000 }, // many pages at once on a small machine
	// Side by side, because these tests only look. All sign in with one name, so flo lets some of them wait for a moment.
	fullyParallel: true,
	workers: 4
};
