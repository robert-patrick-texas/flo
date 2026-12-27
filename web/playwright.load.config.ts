/** Writes tests/load/pages.json: what each page asks, for the load test of the pages. make load-pages runs it against the mock API. */
import base from './playwright.config.ts';

export default {
	...base,
	testDir: 'e2e-load',
	outputDir: 'test-results/load',
	timeout: 120_000,
	workers: 1,
	reporter: [['list']]
};
