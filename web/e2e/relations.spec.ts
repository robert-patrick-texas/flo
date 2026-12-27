/** Insight: Relationships. The matrices, a pair, and the graph that opens one host at a time. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, answers, noSidewaysScroll, open } from './open.ts';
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
		'/sites/101'
	);
	await expect(panel(page, 'Traffic by application')).toBeVisible();
	await matrix.press('Enter');
	await expect(pair).toHaveCount(0);
	await page.goBack();
	await expect(pair).toBeVisible();
	await noSidewaysScroll(page);
	await accessible(page);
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
		await own.locator('td button').nth(1).click();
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
