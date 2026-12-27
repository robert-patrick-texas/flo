/** How a person begins: with the last period, with examples in the search box, and without a question that flo refuses. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, answers, open } from './open.ts';

type Schema = components['schemas'];
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
const search = (page: Page) => page.getByRole('combobox', { name: 'Search' });

test('flo begins with the period that was chosen last, and one click forgets it', async ({
	page,
	context
}) => {
	await open(page, '/explore', { theme: 'dark' });
	await page.getByRole('button', { name: 'Today and yesterday' }).click();
	await page.getByRole('button', { name: 'Last 7 days' }).click();
	await expect(page).toHaveURL(/\/explore\?t=7d$/);
	const other = await context.newPage();
	await other.route('**/api/v1/welcome', (r) => r.fulfill({ json: { steps: [], demo: false } }));
	await open(other, '/');
	await expect(other).toHaveURL(/\/explore\?t=7d$/);
	// An address that says something means the same for everybody.
	await open(other, '/explore?is=site:101');
	await expect(other.getByRole('button', { name: 'Today and yesterday' })).toBeVisible();
	// A step back is a step back.
	await page.goBack();
	await expect(page.getByRole('button', { name: 'Today and yesterday' })).toBeVisible();
	await page.goForward();
	await page.getByRole('button', { name: 'Last 7 days' }).click();
	await page.getByRole('button', { name: 'Reset period and theme' }).click();
	await expect(page).toHaveURL(/\/explore$/);
	await expect(page.locator('html')).not.toHaveAttribute('data-theme');
	await other.close();
	const third = await context.newPage();
	await open(third, '/explore');
	await expect(third.getByRole('button', { name: 'Today and yesterday' })).toBeVisible();
	await expect(third).toHaveURL(/\/explore$/);
});

test('an empty search box shows examples, and each one is searched for', async ({ page }) => {
	// The mock API knows few words. TestParse in internal/query has each of these.
	const typed: string[] = [];
	await page.route('**/api/v1/search/parse', (route) => {
		typed.push((route.request().postDataJSON() as Schema['SearchText']).text);
		const terms = [{ field: 'app', op: 'is', values: ['106'] }];
		return route.fulfill({ json: { terms, chips: [], mistakes: [] } });
	});
	await open(page, '/explore');
	await expect(panel(page, 'Busiest sites')).toBeVisible();
	await page.keyboard.press('/');
	const list = page.getByRole('listbox', { name: 'Examples' });
	await expect(list.getByRole('option')).toHaveCount(5);
	await accessible(page);
	await page.keyboard.press('Escape');
	await expect(list).toBeHidden();
	for (let i = 0; i < 5; i++) {
		await search(page).click();
		await list.getByRole('option').nth(i).click();
		await expect(page).toHaveURL(/\?is=/);
		await expect(page.getByRole('alert')).toHaveCount(0);
		// What is selected leaves the box to the person: no list opens by itself.
		await page.getByRole('button', { name: 'Clear all' }).click();
		await expect(search(page)).toBeFocused();
		await expect(list).toBeHidden();
	}
	expect(typed).toEqual([
		'internet',
		'internet started:there',
		'port 445',
		'-app:backup',
		'threat'
	]);
	await search(page).fill('S01');
	await expect(page.getByRole('listbox', { name: 'Suggestions' })).toBeVisible();
});

test('a read-only account gets no example that it may not use', async ({ page }) => {
	await open(page, '/explore', { scene: 'role=read-only' });
	await search(page).click();
	const options = page.getByRole('listbox', { name: 'Examples' }).getByRole('option');
	await expect(options).toHaveCount(4);
	await expect(options.filter({ hasText: 'threat' })).toHaveCount(0);
});

test('only an admin is asked what is set up', async ({ page }) => {
	const asked: string[] = [];
	page.on('request', (r) => asked.push(new URL(r.url()).pathname));
	await open(page, '/', { scene: 'role=operator' });
	await expect(page).toHaveURL(/\/explore$/);
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	expect(asked.filter((p) => p.endsWith('/welcome'))).toEqual([]);
	expect(asked.filter((p) => p.endsWith('/session'))).toHaveLength(1);
});

for (const routers of [0, 2])
	test(`with ${routers} routers in each data center, the map asks for lines only when one can see them`, async ({
		page
	}) => {
		await page.route('**/api/v1/sites?*', async (route) => {
			const response = await route.fetch();
			const json = (await response.json()) as Schema['SiteList'];
			for (const s of json.items) if (s.kind === 'data-center') s.routers = routers;
			await route.fulfill({ response, json });
		});
		const lines: Schema['Query'][] = [];
		page.on('request', (r) => {
			if (!r.url().endsWith('/query')) return;
			const q = r.postDataJSON() as Schema['Query'];
			if (q.kind === 'ranking' && q.group_by?.includes('data_center')) lines.push(q);
		});
		await open(page, '/explore/map');
		await expect.poll(() => lines.length).toBe(routers === 0 ? 0 : 1);
		await expect(page.getByText('The lines to the data centers are not known')).toHaveCount(
			routers === 0 ? 1 : 0
		);
		expect(lines).toHaveLength(routers === 0 ? 0 : 1);
	});

test('the heatmap has the sites by the hour, and a cell narrows to its site', async ({ page }) => {
	const asked: Schema['Query'][] = [];
	await answers(page, (a, q) => {
		asked.push(q);
		// The mock API writes an hour as a plain number.
		if (a.columns[1] === 'hour')
			for (const { key } of a.rows) if (key[1]) key[1].name = `${key[1].id.padStart(2, '0')}:00`;
	});
	await open(page, '/explore/heatmap');
	await page.getByRole('link', { name: 'Sites by hour of the day' }).click();
	const map = panel(page, 'Site by hour of the day');
	await expect(map.getByRole('columnheader', { name: '03:00' })).toBeVisible();
	expect(asked.at(-1)?.group_by).toEqual(['near.site', 'hour']);
	await map.locator('button.cell').first().click();
	await expect(page).toHaveURL(/is=site%3A\d+&rows=/);
	await expect(page).not.toHaveURL(/hour%3A/);
});

test('the page of a server is in the menu', async ({ page }) => {
	await open(page, '/explore');
	await page.getByRole('button', { name: 'Insight' }).click();
	await page.getByRole('link', { name: 'Server', exact: true }).click();
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('One server');
	await search(page).fill('address:192.0.2.77');
	await search(page).press('Enter');
	await expect(page.getByRole('heading', { level: 1 })).toContainText('used it');
});
