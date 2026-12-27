/** What a page says of itself is about what was chosen, about the period that was asked for, and about a flo that has just begun. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { capacity } from './capacity.ts';
import { answers, open } from './open.ts';
import { sites } from './relations.ts';

type Schema = components['schemas'];
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
const headline = (page: Page) => page.getByRole('heading', { level: 1 });
const quiet = (page: Page) => expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
/** Changes the answer of one route on its way to the page. */
const answer = <T>(page: Page, path: string, change: (a: T) => void) =>
	page.route(`**/api/v1/${path}`, async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as T;
		change(json);
		await route.fulfill({ response, json });
	});

test('the headline is about the applications that were chosen, also without traffic', async ({
	page
}) => {
	let own = 0;
	await answers(page, (a, q) => {
		a.info.coverage.status = 'complete';
		if (q.kind === 'total') a.total = { key: [], in: own, out: 0 };
	});
	await open(page, '/explore?is=app:9999');
	await expect(headline(page)).toHaveText(/^All sites: no traffic of /);
	await expect(page.locator('.lead')).not.toContainText('on average');
	own = 1e9;
	await open(page, '/explore?is=app:104,106');
	await expect(headline(page)).toHaveText(/^All sites:\s+.+ and .+ are\s+[\d.]+% of traffic$/);
	await expect(page.locator('.lead')).toContainText('1.00 Gbps in, 0 bps out on average, of ');
});

test('Path says that it compares a long period as a whole, and offers the last hour', async ({
	page
}) => {
	await answer<Schema['PathDifferences']>(page, 'path/differences', (json) => {
		json.items = [];
		json.info.coverage.status = 'complete';
		json.info.from = '2026-12-19T15:00:00Z';
		json.info.to = '2026-12-26T15:00:00Z';
	});
	await open(page, '/insight/path?t=7d');
	await expect(headline(page)).toHaveText(
		'No two sites are known to use different routers each way over the period as a whole'
	);
	await expect(panel(page, 'Where the two directions differ')).toContainText(
		'None over the period as a whole. A shorter one can show more.'
	);
	await page.getByRole('button', { name: 'Show the last hour' }).click();
	await expect(page).toHaveURL(/z=20261226T1400%2F20261226T1500/);
});

test('Relationships is about the site that was chosen', async ({ page }) => {
	await answers(page, sites(20));
	await open(page, '/insight/relationships?is=site:103');
	await expect(headline(page)).toHaveText(/^S03 [^:]+:\s+S001 and\s+S003 share the most: /);
	const pairs = panel(page, 'Busiest pairs').getByRole('listitem');
	await expect(pairs.first()).toContainText('S003');
	expect((await pairs.allTextContents()).filter((t) => !t.includes('S003'))).toEqual([]);
});

test('Capacity shows the highest mean, what the mark is, and both ways over 80%', async ({
	page
}) => {
	await capacity(page);
	await answer<Schema['CircuitUses']>(page, 'capacity/circuits', (json) => {
		const [first] = json.items;
		if (!first) return;
		first.in.peak = 1.02 * first.in.rate;
		first.in.minutes_over_80 = 1440;
		first.out.minutes_over_80 = 5;
	});
	await open(page, '/insight/capacity');
	const row = panel(page, 'Circuits against their rate').locator('tbody tr').first();
	const highest = row.getByText('highest').first();
	await expect(highest).toContainText('102%');
	expect((await highest.boundingBox())?.width).toBeGreaterThan(40);
	await expect(row).toContainText('24 hours in, 5 minutes out');
	await expect(page.locator('.lead')).toContainText('the mark is the highest mean of 5 minutes');
});

test('no page of charts opens before the first flow, and the others do', async ({ page }) => {
	await answer<Schema['Status']>(page, 'status', (s) => (s.newest = '0001-01-01T00:00:00Z'));
	for (const path of [
		'/explore',
		'/explore/map',
		'/insight/internet',
		'/insight/relationships',
		'/insight/path',
		'/dashboards/100',
		'/apps/101',
		'/hosts/192.0.2.9',
		'/routers/301'
	]) {
		await open(page, path);
		await expect(headline(page), path).toHaveText('No router sends flows yet');
		await expect(page.getByRole('link', { name: 'Open Welcome' })).toBeVisible();
		await expect(page.locator('section.panel')).toHaveCount(0);
	}
	await open(page, '/quality');
	await expect(headline(page)).not.toHaveText('No router sends flows yet');
	await open(page, '/explore', { scene: 'role=read-only' });
	await expect(page.getByText('An admin adds the routers')).toBeVisible();
	await expect(page.getByRole('link', { name: 'Open Welcome' })).toHaveCount(0);
});

test('Explore of a flo that has just begun opens with the last hour, and two days can be chosen', async ({
	page
}) => {
	await answers(page, (a) => {
		a.covered = a.covered?.map((_, i, all) => (i < all.length - 1 ? 0 : 1)) ?? [];
	});
	await open(page, '/explore');
	await expect(page).toHaveURL(/\?t=1h$/);
	await page.getByRole('button', { name: 'Last hour' }).click();
	await page.getByRole('button', { name: 'Today and yesterday' }).click();
	await expect(page).toHaveURL(/\/explore$/);
	await quiet(page);
	await expect(page).toHaveURL(/\/explore$/);
});

test('a thing that is not there gives one message', async ({ page }) => {
	for (const [path, route] of [
		['/sites/99999', 'sites/99999/page'],
		['/routers/99999', 'routers/99999/page'],
		['/interfaces/99999', 'interfaces/99999/page'],
		['/apps/999', 'categories/999/page']
	] as const) {
		await page.route(`**/api/v1/${route}`, (r) =>
			r.fulfill({
				status: 404,
				contentType: 'application/problem+json',
				json: { status: 404, title: 'It is not there.', next: 'Choose another one.' }
			})
		);
		await open(page, path);
		await expect(page.getByRole('alert')).toHaveCount(1);
		await expect(page.getByRole('alert')).toContainText('It is not there. Choose another one.');
		await expect(page.getByRole('button', { name: 'Try again' })).toHaveCount(0);
		await expect(page.locator('section.panel')).toHaveCount(0);
	}
});

test('Address data has its import and its new range on the page that Welcome opens', async ({
	page
}) => {
	const csv = 'CSV and edits in flo';
	await answer<Schema['RangeList']>(page, 'ranges?*', (json) => {
		for (const r of json.items)
			r.sources = { class: csv, site: 'Infoblox', scope: csv, organization: csv };
	});
	await open(page, '/admin/addresses');
	await expect(page.getByRole('cell', { name: `${csv}; site: Infoblox` }).first()).toBeVisible();
	await expect(page.getByRole('link', { name: 'Import a file' })).toHaveAttribute(
		'href',
		'/admin/imports?kind=ranges'
	);
	await page.getByRole('button', { name: 'Add a range' }).click();
	await expect(page.getByRole('dialog')).toBeVisible();
	await expect(page).toHaveURL(/show=entries/);
});

test('a site with a line of its own says why it is in the list of exits', async ({ page }) => {
	const says = 'The site has a line of its own, but most of this traffic crosses DC2.';
	await answer<Schema['SiteExits']>(page, 'internet/exits', (json) => {
		const [first] = json.items;
		if (!first) return;
		first.own_line = 'part';
		first.through = { kind: 'site', id: '202', name: 'DC2' };
	});
	await open(page, '/insight/internet');
	await expect(
		panel(page, 'Sites that would gain from their own Internet exit').getByText(says)
	).toBeVisible();
});
