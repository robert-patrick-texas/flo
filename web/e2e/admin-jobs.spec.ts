/** Admin, Jobs: what a person may want to look at stands first, and routine work has one row for each kind. */
import { expect, test, type Page } from '@playwright/test';
import { accessible, live, noSidewaysScroll, open, panel, quiet, says } from './open.ts';

const job = (id: number, some: object) => ({
	id,
	kind: 'rebuild',
	state: 'done',
	progress: 1,
	summary: 'Counted 2026-12-14 again',
	by: 'Example admin',
	created_at: '2026-12-26T14:00:00Z',
	...some
});
const kind = (name: string, some: object = {}) => ({
	kind: name,
	runs: 4320,
	failed: 0,
	running: false,
	last_at: '2026-12-26T14:50:00Z',
	last_good_at: '2026-12-26T14:50:20Z',
	...some
});
const list = (...items: object[]) => ({ items, total: items.length });
/** What the page asks for its list of jobs, in order. */
function questions(page: Page): string[] {
	const all: string[] = [];
	page.on('request', (r) => {
		const { pathname, searchParams } = new URL(r.url());
		searchParams.delete('limit');
		if (pathname.endsWith('/api/v1/jobs')) all.push(searchParams.toString());
	});
	return all;
}

test('a kind of routine work shows its runs, and there is a way back', async ({ page }) => {
	await says(page, '/jobs/kinds', {
		...list(
			kind('clean', { failed: 1, error: 'No space is left.', last_good_at: undefined }),
			kind('host-names', { running: true })
		)
	});
	await page.route('**/api/v1/jobs?*', (route) =>
		route.fulfill({
			json: route.request().url().includes('kind=clean')
				? list(job(3, { kind: 'clean', state: 'failed', summary: '', by: 'flo' }))
				: list(job(2, { state: 'running', progress: 0.5 }), job(1, {}))
		})
	);
	const asked = questions(page);
	await open(page, '/admin/jobs');
	const routine = panel(page, 'Routine work').first();
	await expect(routine.getByRole('row')).toHaveText([
		/Kind\s*Runs\s*Failed\s*Last run\s*Last good run/,
		/clean\s*Removes old rows, such as of the audit\s*4,320\s*1\s*.*Never/,
		'▲ No space is left.',
		/host-names\s*Looks up the names of hosts\s*4,320\s*0\s*Runs now/
	]);
	const jobs = panel(page, 'Jobs').first();
	await expect(jobs.getByText('rebuild, by Example admin')).toHaveCount(2);
	// When a kind was good last stands once, in its row below.
	await expect(jobs.getByRole('row').first()).toHaveText(
		/^\s*Job\s*State\s*Asked for\s*Ended\s*Do\s*$/
	);
	expect(asked).toEqual(['view=notable']);

	await routine.getByRole('link', { name: 'clean' }).click();
	const runs = panel(page, 'Runs of clean').first();
	await expect(runs.getByText('clean, by flo')).toBeVisible();
	await expect(runs).toBeInViewport();
	// Routine work counts what flo began alone, so the two numbers can differ: the page says why.
	const also = page.getByText('the runs of this kind, also those that people asked for');
	await expect(also).toBeInViewport();
	await page.getByLabel('Show', { exact: true }).selectOption('Failed');
	await expect(page).toHaveURL(/\/admin\/jobs\?kind=clean&state=failed$/);
	await expect.poll(() => asked.slice(1)).toEqual(['kind=clean', 'kind=clean&state=failed']);
	await accessible(page);

	await page.reload();
	await expect(runs.getByText('clean, by flo')).toBeVisible();
	await page.getByRole('button', { name: 'Back to all kinds' }).click();
	await expect(jobs.getByText('rebuild, by Example admin')).toHaveCount(2);
	await expect(also).toHaveCount(0);
	await expect(page).toHaveURL(/\/admin\/jobs\?state=failed$/);
	expect(asked.at(-1)).toBe('view=notable&state=failed');
	await expect(page.getByRole('button', { name: 'Back to all kinds' })).toHaveCount(0);
});

test('a page without a job, and one with routine work alone', async ({ page }) => {
	await says(page, '/jobs?*', list());
	await says(page, '/jobs/kinds', list());
	await open(page, '/admin/jobs', { width: 390 });
	await expect(page.getByText('No job to look at.')).toBeVisible();
	await expect(page.getByText('No routine work in the past 30 days.')).toBeVisible();
	await says(page, '/jobs/kinds', list(kind('backward-search', { error: 'No space is left.' })));
	await page.reload();
	await expect(page.getByText('No job to look at.')).toBeVisible();
	await expect(page.getByRole('link', { name: 'backward-search' })).toBeVisible();
	await expect(page.getByText('No space is left.')).toBeVisible();
	await noSidewaysScroll(page);
});

test('while a job runs both lists are asked again', async ({ page }) => {
	let progress = 0.25;
	await page.route('**/api/v1/jobs?*', (route) =>
		route.fulfill({ json: list(job(1, { state: 'running', progress })) })
	);
	await page.route('**/api/v1/jobs/kinds', (route) =>
		route.fulfill({ json: list(kind('host-names', { runs: progress * 100 })) })
	);
	const say = await live(page);
	await open(page, '/admin/jobs');
	await expect(page.getByLabel('How far it is')).toHaveText('25%');
	await quiet(page);
	progress = 0.75;
	await say('job', { id: 1, state: 'running', progress });
	await expect(page.getByLabel('How far it is')).toHaveText('75%');
	await expect(panel(page, 'Routine work').first().getByRole('cell', { name: '75' })).toBeVisible();
});
