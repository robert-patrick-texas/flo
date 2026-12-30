/** Lists that sort at any length: in the browser when all rows are here, and else in the API. */
import { expect, test } from '@playwright/test';
import { circuits, head, names, right, table } from './lists.ts';
import { accessible, block, noSidewaysScroll, open, quiet } from './open.ts';

test('1,200 rows sort right over three pages, both ways and with sites that are not known', async ({
	page
}) => {
	const api = await circuits(page, 1200);
	await open(page, '/admin/circuits');
	await expect(page.getByText('Showing 500 of 1,200')).toBeVisible();
	expect(await names(page)).toEqual(right(api, 'name').slice(0, 500));
	// The first request has the order that the page begins with, so nothing is asked twice.
	expect(api.asked).toEqual([{ order: 'name', cursor: null, find: null }]);
	await head(page, 'Rate in').click();
	await expect(table(page).getByRole('columnheader', { name: 'Rate in' })).toHaveAttribute(
		'aria-sort',
		'descending'
	);
	await quiet(page);
	for (const n of [1000, 1200]) {
		await page.getByRole('button', { name: 'Show more' }).click();
		await expect(table(page).locator('tbody tr')).toHaveCount(n);
	}
	expect(await names(page)).toEqual(right(api, 'rate_in', true));
	expect(api.asked.slice(1).map((a) => [a.order, a.cursor])).toEqual([
		['-rate_in', null],
		['-rate_in', '-rate_in 500'],
		['-rate_in', '-rate_in 1000']
	]);
	// All of it is here now. The browser sorts it, and what is not known stands last both ways.
	for (const down of [false, true]) {
		await head(page, 'Site').click();
		const sites = await table(page).locator('tbody tr td:nth-child(2)').allTextContents();
		const known = sites.map((s) => s.trim() !== 'Not known');
		expect(known.lastIndexOf(true)).toBeLessThan(known.indexOf(false));
		expect(sites[0]?.trim()).toBe(down ? 'S89' : 'S0');
	}
	expect(api.asked).toHaveLength(4);
});

test('a list that is whole sorts at once, and asks nothing', async ({ page }) => {
	const api = await circuits(page, 400);
	await open(page, '/admin/circuits');
	await expect(table(page).locator('tbody tr')).toHaveCount(400);
	for (const [name, order, down] of [
		['Rate in', 'rate_in', true],
		['Rate in', 'rate_in', false],
		['Circuit', 'name', false],
		['Circuit', 'name', true]
	] as const) {
		await head(page, name).click();
		expect(await names(page)).toEqual(right(api, order, down));
	}
	await expect(block(page, 'Circuits')).toHaveAttribute('aria-busy', 'false');
	expect(api.asked).toHaveLength(1);
});

test('a filter that makes the list small gives it to the browser, and back', async ({ page }) => {
	const api = await circuits(page, 1200);
	await open(page, '/admin/circuits');
	await page.getByRole('searchbox', { name: 'Find a circuit' }).fill('line-11');
	await expect(table(page).locator('tbody tr')).toHaveCount(111);
	await expect(page.getByText(/^Showing/)).toHaveCount(0);
	expect(api.asked).toHaveLength(2);
	await head(page, 'Rate in').click();
	expect(await names(page)).toEqual(
		right(api, 'rate_in', true).filter((n) => n.includes('line-11'))
	);
	expect(api.asked).toHaveLength(2);
	// The long list comes in the order that the head of the table shows.
	await page.getByRole('searchbox', { name: 'Find a circuit' }).fill('');
	await expect(page.getByText('Showing 500 of 1,200')).toBeVisible();
	expect(await names(page)).toEqual(right(api, 'rate_in', true).slice(0, 500));
	expect(api.asked[2]).toEqual({ order: '-rate_in', cursor: null, find: null });
	expect(api.asked).toHaveLength(3);
});

test('old rows stay while a new order loads, and the last click wins', async ({ page }) => {
	const api = await circuits(page, 1200);
	await open(page, '/admin/circuits');
	await page.getByRole('button', { name: 'Show more' }).click();
	await expect(table(page).locator('tbody tr')).toHaveCount(1000);
	const scrolled = () => table(page).evaluate((t) => t.parentElement?.scrollTop);
	await table(page).evaluate((t) => t.parentElement?.scrollTo(0, 9000));
	expect(await scrolled()).toBe(9000);
	let go: (value?: unknown) => void = () => undefined;
	const gate = new Promise((done) => (go = done));
	api.before = () => gate;
	await head(page, 'Rate in').focus();
	await page.keyboard.press('Enter');
	await expect.poll(() => api.asked.at(-1)?.order).toBe('-rate_in');
	await expect(block(page, 'Circuits')).toHaveAttribute('aria-busy', 'true');
	expect(await names(page)).toEqual(right(api, 'name').slice(0, 1000));
	await expect(page.getByRole('button', { name: 'Loading' })).toBeVisible();
	await expect(head(page, 'Rate in')).toBeFocused();
	await page.keyboard.press('Enter');
	await expect.poll(() => api.asked.at(-1)?.order).toBe('rate_in');
	go();
	await quiet(page);
	// It begins with the first page again, and at its top.
	await expect(page.getByText('Showing 500 of 1,200')).toBeVisible();
	expect(await names(page)).toEqual(right(api, 'rate_in').slice(0, 500));
	expect(api.asked.at(-1)).toEqual({ order: 'rate_in', cursor: null, find: null });
	expect(await scrolled()).toBe(0);
	await expect(table(page).getByRole('columnheader', { name: 'Rate in' })).toHaveAttribute(
		'aria-sort',
		'ascending'
	);
});

test('a click while a change is on its way does not bring the old rows back', async ({ page }) => {
	const api = await circuits(page, 300);
	await open(page, '/admin/circuits');
	await expect(table(page).locator('tbody tr')).toHaveCount(300);
	await page.route('**/api/v1/circuits/*', (route) => {
		api.rows = api.rows.filter((c) => c.name !== 'line-1');
		return route.fulfill({ status: 204 });
	});
	let go: (value?: unknown) => void = () => undefined;
	const gate = new Promise((done) => (go = done));
	api.before = () => gate;
	await page.getByRole('button', { name: 'Delete line-1', exact: true }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
	await expect.poll(() => api.asked.length).toBe(2);
	await head(page, 'Rate in').click();
	go();
	await expect(table(page).locator('tbody tr')).toHaveCount(299);
	expect(await names(page)).toEqual(right(api, 'rate_in', true));
});

test('a long list sorts on a phone too', async ({ page }) => {
	const api = await circuits(page, 1200);
	await open(page, '/admin/circuits', { width: 390 });
	await head(page, 'Rate in').click();
	await expect.poll(() => api.asked.length).toBe(2);
	await quiet(page);
	expect(await names(page)).toEqual(right(api, 'rate_in', true).slice(0, 500));
	await noSidewaysScroll(page);
	await accessible(page);
});
