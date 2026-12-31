/** What a panel may not claim: a number that is about other traffic or another time, and a zero that nobody measured. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { board, remember } from './boards.ts';
import { answers, bodies, open, panel, problem, quiet } from './open.ts';

type Schema = components['schemas'];
type Panel = Schema['Panel'];
const asks = (id: string, visual: Panel['visual'], query: object, more: object = {}): Panel => ({
	id,
	title: `Panel ${id}`,
	visual,
	width: 6,
	height: 5,
	query: {
		view: 'counted',
		kind: 'ranking',
		measure: 'bits_per_second',
		time: { last: '24h' },
		...query
	},
	...more
});
const withPanels = (page: Page, ...panels: Panel[]) =>
	remember(page, board({ content: { focus: { time: { last: '6h' } }, panels } }));
const parse = '**/api/v1/search/parse';
const router = { search: 'router:s01-wan-r01' };

test('a table and a heatmap are about the site that is chosen', async ({ page }) => {
	await withPanels(
		page,
		asks('p1', 'table', { group_by: ['near.site', 'app'] }),
		asks('p2', 'heatmap', { kind: 'cross', group_by: ['near.site', 'app'], limit: 5 })
	);
	const asked = bodies<Schema['Query']>(page, '/query');
	await open(page, '/dashboards/200?is=site:102');
	await expect(panel(page, 'Panel p1').getByRole('table')).toBeVisible();
	await expect(panel(page, 'Panel p2').getByRole('table')).toBeVisible();
	const both = asked.filter((q) => q.group_by?.length === 2);
	expect(both).toHaveLength(2);
	for (const q of both) expect(q.selection).toEqual([{ field: 'site', op: 'is', values: ['102'] }]);
});

test('a panel whose text names a router asks for what that router saw', async ({ page }) => {
	await withPanels(page, asks('p1', 'number', { kind: 'total', ...router }));
	const asked = bodies<Schema['Query']>(page, '/query');
	await open(page, '/dashboards/200');
	await expect(panel(page, 'Panel p1')).toContainText(/bps in/);
	expect(asked.filter((q) => q.search).map((q) => q.view)).toEqual(['interface']);
});

test('a panel whose text cannot be read asks nothing, and tries again', async ({ page }) => {
	await withPanels(page, asks('p1', 'number', { kind: 'total', ...router }));
	const asked = bodies<Schema['Query']>(page, '/query');
	await page.route(parse, (route) =>
		problem(route, 503, {
			code: 'not_ready',
			title: 'The database does not answer.',
			next: 'Try again.'
		})
	);
	await open(page, '/dashboards/200');
	const p = panel(page, 'Panel p1');
	await expect(p.getByRole('alert')).toContainText('The database does not answer.');
	expect(asked.filter((q) => q.search)).toEqual([]);
	await page.unroute(parse);
	await p.getByRole('button', { name: 'Try again' }).click();
	await expect(p).toContainText(/bps in/);
	expect(asked.filter((q) => q.search).map((q) => q.view)).toEqual(['interface']);
});

test('a site without a row is zero on the map only when nothing is missing', async ({ page }) => {
	await withPanels(page, asks('p1', 'map', { group_by: ['near.site'] }, { width: 12, height: 8 }));
	let more: Partial<Schema['Coverage']> = {};
	await answers(page, (a, q) => {
		if (q.group_by?.[0] !== 'near.site') return;
		a.rows = a.rows.filter((r) => r.key[0]?.id !== '102');
		a.rest.count = 0;
		Object.assign(a.info.coverage, more);
	});
	const map = panel(page, 'Panel p1');
	const s02 = map.locator('title').filter({ hasText: /^S02/ });
	await open(page, '/dashboards/200');
	await expect(s02).toHaveText(/\b0 bps/);
	more = { status: 'incomplete', share: 0.9 };
	await page.reload();
	await expect(s02).toHaveText(/no data/);
});

test('circuits follow the selection and the period of the page', async ({ page }) => {
	const asked = bodies<Schema['Focus']>(page, '/capacity/circuits');
	await open(page, '/dashboards/100?is=site:102&t=6h');
	await expect(panel(page, 'Fullest circuits')).toContainText('main');
	expect(asked.at(-1)).toMatchObject({
		selection: [{ field: 'site', op: 'is', values: ['102'] }],
		time: { last: '6h' }
	});
});

test('a number of another day says so', async ({ page }) => {
	await open(page, '/dashboards/100?open=1&t=20261220T1500/20261220T1600');
	await expect(panel(page, 'Traffic now')).toContainText('Not now: Dec 20,');
	await page.goto('/dashboards/100?open=1&t=6h');
	await expect(panel(page, 'Traffic now')).toContainText('on average');
	await expect(panel(page, 'Traffic now')).not.toContainText('Not now');
});

test('changes that are too small are no missing traffic', async ({ page }) => {
	const query = {
		group_by: ['app'],
		order: 'change',
		compare: { with: 'day-before' },
		minimum: 1e9
	};
	await withPanels(page, asks('p1', 'table', query));
	await answers(page, (a, q) => {
		if (!q.minimum) return;
		a.rows = [];
		a.rest.count = 14;
	});
	await open(page, '/dashboards/200');
	await expect(panel(page, 'Panel p1')).toContainText('Nothing larger than 1.00 GB');
	await expect(panel(page, 'Panel p1')).toContainText('14 smaller rows left out');
	await expect(panel(page, 'Panel p1')).not.toContainText('No traffic');
});

test('a stream chart on a small screen is about the site that is chosen', async ({ page }) => {
	const fields = ['near.site', 'app', 'far.site'];
	await withPanels(page, asks('p1', 'sankey', { kind: 'cross', group_by: fields, limit: 8 }));
	await open(page, '/dashboards/200?open=1', { width: 390 });
	const heads = panel(page, 'Panel p1').locator('svg text.head');
	const stream = panel(page, 'Panel p1').locator('svg path title').first();
	await expect(heads).toHaveText(['Application', 'Site, other end']);
	const all = (await stream.textContent()) ?? '';
	await page.goto('/dashboards/200?open=1&is=site:102');
	await expect(heads).toHaveCount(2);
	const [name] = all.split(':');
	const same = panel(page, 'Panel p1')
		.locator('svg path title')
		.filter({ hasText: `${name}:` });
	await expect(same).toHaveCount(1);
	expect(await same.textContent()).not.toBe(all);
});

test('a panel that knows less than the page says from when on, and why', async ({ page }) => {
	const servers = { group_by: ['near.server'] };
	const since = 'Payroll is counted since December 20.';
	await withPanels(
		page,
		asks('p1', 'bars', servers),
		asks('p2', 'number', { kind: 'total', selection: [{ field: 'server', values: ['101'] }] }),
		asks('p3', 'bars', { ...servers, time: { last: '7d' } }, { own_focus: true }),
		asks('p4', 'bars', { group_by: ['app'] })
	);
	await answers(page, (a, q) => {
		const [term] = q.selection ?? [];
		if (a.columns[0] !== 'near.server' && term?.field !== 'server') return;
		a.info.from = '2026-12-20T14:58:00Z';
		a.info.coverage.notes = [since];
	});
	for (const width of [1440, 390]) {
		await open(page, '/dashboards/200?t=30d', { width });
		for (const id of ['p1', 'p2']) {
			const said = panel(page, `Panel ${id}`).getByText(`Only from Dec 20, 09:58 on. ${since}`);
			await expect(said).toBeVisible();
			await expect(said).toBeInViewport();
		}
		// It has a period of its own, so it can begin later than the page.
		await expect(panel(page, 'Panel p3').getByText(since)).toBeVisible();
		await quiet(page);
		await expect(panel(page, 'Panel p3')).not.toContainText('Only from');
		await expect(panel(page, 'Panel p4')).not.toContainText(/Only from|counted since/);
	}
});
