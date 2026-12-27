/** Insight: Relationships. The matrices, a pair, and the graph that opens one host at a time. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, answers, noSidewaysScroll, open } from './open.ts';
import { investigation, remember } from './investigations.ts';
import { graphs, sites } from './relations.ts';

type Schema = components['schemas'];
const HERE = '/insight/relationships';
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
const selection = (page: Page): string => decodeURIComponent(new URL(page.url()).search);

test('a hundred sites by a hundred: read a cell, choose a pair, and one step back', async ({
	page
}) => {
	await answers(page, sites(100));
	const asked: Schema['Query'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/v1/query')) asked.push(r.postDataJSON() as Schema['Query']);
	});
	await open(page, HERE);
	await expect(page.getByRole('heading', { level: 1 })).toContainText(
		'S001 and S002 share the most: '
	);
	const own = panel(page, 'From site to site');
	await own.getByRole('button', { name: /^More sites/ }).click();
	await expect.poll(() => asked.findLast((q) => q.kind === 'cross')?.limit).toBe(100);
	const matrix = own.getByRole('application');
	await matrix.focus();
	await page.keyboard.press('ArrowRight');
	await page.keyboard.press('ArrowRight');
	await expect(own.getByRole('status')).toHaveText(/S001 to S002\s+354 Mbps\s+back 354 Mbps/);
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/is=/);
	expect(selection(page)).toContain('is=site:101');
	expect(selection(page)).toContain('is=far.site:102');
	// The matrix is not asked for the pair alone.
	expect(asked.findLast((q) => q.kind === 'cross')?.selection).toEqual([]);
	const pair = page.getByRole('region', { name: 'The chosen pair' });
	await expect(pair).toContainText('S001 to S002');
	await expect(pair.getByRole('link', { name: 'S001' }).first()).toHaveAttribute(
		'href',
		/^\/sites\/101\b/
	);
	await expect(panel(page, 'Traffic by application')).toBeVisible();
	await matrix.press('Enter');
	await expect(pair).toHaveCount(0);
	await page.goBack();
	await expect(pair).toBeVisible();
	await noSidewaysScroll(page);
	await accessible(page);
});

test('the headline names a larger pair that is not between two sites', async ({ page }) => {
	const three = sites(3);
	await answers(page, (a, q) => {
		three(a, q);
		if (q.kind !== 'cross' || !q.group_by?.includes('src.site')) return;
		const [first] = a.rows;
		if (first)
			a.rows.push({
				...first,
				key: [
					{ id: '101', name: 'S001' },
					{ id: '1', name: 'Outside' }
				],
				out: 9e9
			});
	});
	await open(page, HERE);
	const says = /Larger, but not between two sites: S001 and Outside, with /;
	await expect(page.getByRole('heading', { level: 1 })).toContainText(
		'Between sites, S001 and S00'
	);
	await expect(page.locator('.lead')).toContainText(says);
	await expect(page.getByText(says)).toHaveCount(1);
});

test('a silent router leaves no zero in the row of its site', async ({ page }) => {
	await answers(page, sites(30, '105'));
	await open(page, HERE);
	const own = panel(page, 'From site to site');
	await expect(own.locator('path[data-look="void"]')).toHaveCount(1);
	const cells = async (look: string): Promise<number> =>
		((await own.locator(`path[data-look="${look}"]`).getAttribute('d')) ?? '').split('z').length -
		1;
	expect(await cells('void')).toBe(30);
	expect(await cells('zero')).toBeGreaterThan(50);
	await expect(own).toContainText('A row sends, and a column receives');
	await own.getByRole('button', { name: 'Table: From site to site' }).click();
	await expect(own.getByRole('row', { name: /^S005 / })).toContainText('no data');
	await accessible(page);
});

for (const [view, title] of [
	['groups', 'From group to group'],
	['organizations', 'From organization to organization'],
	['regions', 'From region to region']
] as const)
	test(`${view}: a table with figures, and a click chooses both ends`, async ({ page }) => {
		await open(page, HERE);
		const name = { groups: 'Traffic groups', organizations: 'Organizations', regions: 'Regions' }[
			view
		];
		await page
			.getByRole('navigation', { name: 'Views of Relationships' })
			.getByRole('link', { name })
			.click();
		const own = panel(page, title);
		// Few enough for a figure in each cell.
		await expect(own.locator('svg tspan').first()).toHaveText(/^[kMGT]$/);
		await own.getByRole('application').press('ArrowRight');
		await page.keyboard.press('ArrowRight');
		await page.keyboard.press('Enter');
		await expect(page).toHaveURL(/is=/);
		expect(selection(page)).toMatch(
			{
				groups: /is=near\.group:\d+&is=group:\d+/,
				organizations: /is=organization:\d+&is=far\.organization:\d+/,
				regions: /is=region:\d+&is=far\.region:\d+/
			}[view]
		);
		await expect(page.getByRole('region', { name: 'The chosen pair' })).toBeVisible();
		await accessible(page);
	});

test('Inbound changes no cell, and the page says so', async ({ page }) => {
	const asked: Schema['Query'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/v1/query')) asked.push(r.postDataJSON() as Schema['Query']);
	});
	await answers(page, sites(12));
	await open(page, `${HERE}?dir=in`);
	await expect(page.locator('main')).toContainText('The table shows both ways, and not Inbound');
	expect(asked.filter((q) => q.kind === 'cross').map((q) => q.direction)).toEqual(['both']);
	await open(page, HERE);
	await expect(page.locator('main')).toContainText('share the most');
	await expect(page.locator('main')).not.toContainText('shows both ways');
	await graphs(page);
	await open(page, `${HERE}?view=hosts&dir=out`);
	await panel(page, 'Busiest hosts').locator('li button').first().click();
	await expect(page.locator('main')).toContainText('The graph shows both ways, and not Outbound');
	await accessible(page);
});

test('a chosen pair has the end near that the selection makes near, and says when the charts have less', async ({
	page
}) => {
	const all = sites(12);
	await answers(page, (a, q) => {
		all(a, q);
		// The second one is near in every cell of the first pair, as after a choice of its site by another term.
		for (const r of a.rows)
			if (q.kind === 'cross' && r.key[0]?.id === '101') [r.in, r.out] = [r.out ?? null, 0];
		if (q.kind === 'total') a.total = { key: [], in: 1e6, out: 0 };
	});
	await open(page, `${HERE}?is=region:101`);
	const matrix = panel(page, 'From site to site').getByRole('application');
	await matrix.press('ArrowRight');
	await page.keyboard.press('ArrowRight');
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/far\.site/);
	expect(selection(page)).toContain('is=site:102');
	expect(selection(page)).toContain('is=far.site:101');
	const pair = page.getByRole('region', { name: 'The chosen pair' });
	await expect(pair).toContainText('The charts below have 1.00 Mbps. The rest of the selection');
	await accessible(page);
	await matrix.press('Enter');
	await expect(pair).toHaveCount(0);
});

const PAGE = `${HERE}?view=hosts`;
test('the graph begins with one host and opens one at a time', async ({ page }) => {
	const asked = await graphs(page);
	await open(page, PAGE);
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('Choose a host to begin with');
	await accessible(page);
	await panel(page, 'Busiest hosts').locator('li button').first().click();
	const list = panel(page, 'The hosts in it');
	await expect(list.getByRole('row')).toHaveCount(1 + 1 + 12 + 1);
	expect(asked.at(-1)?.open).toHaveLength(1);
	expect(asked.at(-1)?.selection).toEqual([]);
	// No address of a host stands in the address of the page.
	expect(selection(page)).not.toMatch(/\d+\.\d+\.\d+\.\d+/);
	await expect(panel(page, 'Who talks to whom').locator('canvas')).toBeVisible();
	await list.getByRole('button', { name: 'Open server-198.51.100.11' }).click();
	await expect(list.getByRole('row')).toHaveCount(1 + 2 + 23 + 2 - 1);
	expect(asked.at(-1)?.open.at(-1)).toBe('198.51.100.11');
	await accessible(page);
	await list.getByRole('button', { name: 'Close host-198.51.100.11' }).click();
	await expect(list.getByRole('row')).toHaveCount(15);
	await list.getByRole('button', { name: 'Show more' }).click();
	await expect.poll(() => asked.at(-1)?.limit).toBe(25);
	await list.getByRole('button', { name: 'Show more' }).click();
	await expect.poll(() => asked.at(-1)?.limit).toBe(50);
	await expect(list.getByRole('button', { name: 'Show more' })).toHaveCount(0);
});

test('the first host by keyboard: the focus goes on to the graph', async ({ page }) => {
	await graphs(page);
	await open(page, PAGE);
	await panel(page, 'Busiest hosts').locator('li button').first().press('Enter');
	await expect(page.getByRole('heading', { level: 1 })).toBeFocused();
	await expect(page.getByRole('heading', { level: 1 })).toContainText(' talks to ');
	// A page that opens with a host has its focus at the start, as every page.
	await page.reload();
	await expect(page.getByRole('heading', { level: 1 })).toContainText(' talks to ');
	await expect(page.getByRole('heading', { level: 1 })).not.toBeFocused();
});

test('a pinned matrix keeps its colors and names, and the pairs beside it are a list', async ({
	page
}) => {
	const store = await remember(page, investigation());
	await answers(page, sites(30));
	await open(page, HERE);
	const pin = async (name: string): Promise<void> => {
		await page.getByRole('button', { name: `Menu: ${name}`, exact: true }).click();
		await page.getByRole('button', { name: 'Pin to an investigation' }).click();
		await page.getByRole('button', { name: 'Pin it' }).click();
		await expect(page.getByRole('dialog')).toHaveCount(0);
	};
	await pin('From site to site');
	await pin('Busiest pairs');
	expect(store.all[0]?.pins.map((p) => p.visual)).toEqual(['heatmap', 'pairs']);
	await open(page, '/investigations/200');
	const matrix = panel(page, 'From site to site');
	await expect(matrix.getByRole('application')).toBeVisible();
	expect(await matrix.locator('path[data-look]').count()).toBeGreaterThan(6);
	// One name for its row, and one for its column.
	await expect(matrix.locator('svg text', { hasText: 'S30' })).toHaveCount(2);
	const pairs = panel(page, 'Busiest pairs').first().getByRole('table');
	await expect(pairs.getByRole('row').nth(1)).toContainText(/S01.*S02/);
});

test('a click in the picture opens a host', async ({ page }) => {
	const asked = await graphs(page);
	await open(page, PAGE);
	await panel(page, 'Busiest hosts').locator('li button').first().click();
	const canvas = panel(page, 'Who talks to whom').locator('canvas');
	await expect(canvas).toBeVisible();
	// The first neighbor stands at the top of the ring.
	const box = await canvas.boundingBox();
	if (!box) throw new Error('the picture has no place');
	await expect(async () => {
		await page.mouse.click(box.x + box.width / 2, box.y + 36);
		expect(asked.at(-1)?.open).toHaveLength(2);
	}).toPass({ timeout: 10_000 });
});

const SAID = {
	empty: /no traffic|Nothing|No traffic/i,
	partial: /covered|silent/,
	failed: /does not answer/,
	refused: /Only people who are signed in/
};
for (const [state, said] of Object.entries(SAID))
	test(`${state}: the matrix and the graph say so in words`, async ({ page }) => {
		await open(page, HERE, { scene: `state=${state},only=query` });
		await expect(page.getByRole('heading', { level: 1 })).toContainText(/\w/);
		await expect(page.locator('main')).toContainText(said);
		await accessible(page);
		await open(page, PAGE, { scene: `state=${state},only=getGraph` });
		await panel(page, 'Busiest hosts').locator('li button').first().click();
		await expect(panel(page, 'Who talks to whom')).toContainText(said);
		await accessible(page);
	});

test('a phone shows the matrix and the list without a scroll to the side', async ({ page }) => {
	await graphs(page);
	await answers(page, sites(50));
	await open(page, HERE, { width: 390 });
	await expect(panel(page, 'From site to site').getByRole('application')).toBeVisible();
	await noSidewaysScroll(page);
	await page.getByRole('link', { name: 'Hosts', exact: true }).click();
	await panel(page, 'Busiest hosts').locator('li button').first().click();
	await expect(panel(page, 'Who talks to whom').locator('canvas')).toBeVisible();
	await noSidewaysScroll(page);
});
