/** Long lists when the API refuses an order, and when a row moves between two pages. */
import { expect, test, type Page } from '@playwright/test';
import { circuits, head, names, right, table } from './lists.ts';
import { block, changes, open, problem, quiet } from './open.ts';

test('an order that the API refuses leaves the list as it was', async ({ page }) => {
	const api = await circuits(page, 1200);
	await page.route('**/api/v1/circuits?*order=-rate_in*', (route) =>
		problem(route, 422, {
			title: 'These are too many circuits to sort by rate.',
			next: 'Choose a site first.'
		})
	);
	await open(page, '/admin/circuits');
	await expect(page.getByText('Showing 500 of 1,200')).toBeVisible();
	for (let i = 0; i < 2; i++) {
		await head(page, 'Rate in').click();
		await expect(
			page.getByText('These are too many circuits to sort by rate. Choose a site first.')
		).toHaveCount(i + 1);
		await expect(table(page).getByRole('columnheader', { name: 'Circuit' })).toHaveAttribute(
			'aria-sort',
			'ascending'
		);
		expect(await names(page)).toEqual(right(api, 'name').slice(0, 500));
	}
	expect(api.asked).toHaveLength(1);
});

/** The API refuses to sort all circuits by rate: only those that a search finds. */
const tooMany = (page: Page) =>
	page.route('**/api/v1/circuits?*order=-rate_in*', (route) =>
		new URL(route.request().url()).searchParams.get('find')
			? route.fallback()
			: problem(route, 422, { title: 'These are too many.', next: 'Choose fewer.' })
	);
const refusal = (page: Page) => page.getByText('These are too many. Choose fewer.');
const search = (page: Page) => page.getByRole('searchbox', { name: 'Find a circuit' });

test('an order from the browser that the API refuses for the long list gives way to the one before', async ({
	page
}) => {
	const api = await circuits(page, 1200);
	await tooMany(page);
	await open(page, '/admin/circuits');
	await search(page).fill('line-11');
	await expect(table(page).locator('tbody tr')).toHaveCount(111);
	await head(page, 'Rate in').click();
	await search(page).fill('');
	await expect(refusal(page)).toHaveCount(1);
	await expect(table(page).getByRole('columnheader', { name: 'Circuit' })).toHaveAttribute(
		'aria-sort',
		'ascending'
	);
	expect(await names(page)).toEqual(right(api, 'name').slice(0, 500));
	expect(api.asked).toHaveLength(2);
});

test('an order that was good for fewer rows gives way to the usual one', async ({ page }) => {
	const api = await circuits(page, 2400);
	await tooMany(page);
	await open(page, '/admin/circuits');
	await search(page).fill('line-1');
	await expect(page.getByText('Showing 500 of 1,111')).toBeVisible();
	await head(page, 'Rate in').click();
	await expect.poll(() => api.asked.at(-1)?.order).toBe('-rate_in');
	await quiet(page);
	await search(page).fill('');
	await expect(page.getByText('Showing 500 of 2,400')).toBeVisible();
	await expect(refusal(page)).toHaveCount(1);
	expect(api.asked.at(-1)).toEqual({ order: null, cursor: null, find: null });
	expect(api.asked).toHaveLength(4);
	await head(page, 'Site').click();
	await expect.poll(() => api.asked.at(-1)?.order).toBe('site');
});

test('a list that is too long for its first order comes in the usual one', async ({ page }) => {
	const asked: (string | null)[] = [];
	await page.route('**/api/v1/interfaces?*limit=500*', (route) => {
		const order = new URL(route.request().url()).searchParams.get('order');
		asked.push(order);
		return order?.endsWith('_day')
			? problem(route, 422, { title: 'These are too many.', next: 'Choose fewer.' })
			: route.fallback();
	});
	await open(page, '/admin/interfaces');
	await expect(block(page, 'Interfaces').getByRole('checkbox').first()).toBeVisible();
	await expect(refusal(page)).toHaveCount(1);
	expect(asked).toEqual(['-bytes_day', null]);
});

test('the order that was refused comes back when a filter makes the list short', async ({
	page
}) => {
	const asked: (string | null)[] = [];
	await page.route('**/api/v1/interfaces?*limit=500*', async (route) => {
		const query = new URL(route.request().url()).searchParams;
		const [order, few] = [query.get('order'), query.has('role')];
		asked.push(order);
		if (order && !few)
			return problem(route, 422, { title: 'These are too many.', next: 'Choose fewer.' });
		const response = await route.fetch();
		const list = (await response.json()) as { items: object[]; total: number };
		list.items = list.items
			.slice(0, 5)
			.map((row, i) => ({ ...row, bytes_day: ((i * 3) % 5) * 1e9 }));
		await route.fulfill({ json: few ? list : { ...list, total: 6000, next: 'more' } });
	});
	await open(page, '/admin/interfaces');
	const day = block(page, 'Interfaces').getByRole('columnheader', { name: 'Past day' });
	const role = page.getByLabel('Role', { exact: true });
	for (const times of [1, 2]) {
		await expect(page.getByText('of 6,000')).toBeVisible();
		await expect(refusal(page)).toHaveCount(times);
		await expect(day).not.toHaveAttribute('aria-sort');
		await role.selectOption('not-set');
		await expect(day).toHaveAttribute('aria-sort', 'descending');
		await expect(block(page, 'Interfaces').locator('tbody tr').first()).toContainText('4.00 GB');
		await role.selectOption('');
	}
	// Each refusal costs one request, and the short list needs none for its order.
	expect(asked.slice(0, 3)).toEqual(['-bytes_day', null, null]);
});

test('a row that moves to a later page between two requests stands in the list once', async ({
	page
}) => {
	const api = await circuits(page, 1200);
	await open(page, '/admin/circuits');
	await head(page, 'Rate in').click();
	await expect.poll(() => api.asked.at(-1)?.order).toBe('-rate_in');
	await quiet(page);
	const [first] = await names(page);
	const row = api.rows.find((c) => c.name === first);
	if (!row) throw new Error('the list has no first row');
	row.rate_in = 500.5e6;
	await page.getByRole('button', { name: 'Show more' }).click();
	await expect(page.getByText('Showing 999 of 1,200')).toBeVisible();
	const now = await names(page);
	expect(now).toHaveLength(999);
	expect(new Set(now).size).toBe(999);
});

for (const [path, title, route] of [
	['/admin/routers', 'Routers', '/routers'],
	['/admin/interfaces', 'Interfaces', '/interfaces']
] as const)
	test(`${title}: a row that came with two pages is one to choose`, async ({ page }) => {
		await changes<{ total: number; next?: string }>(page, `${route}?limit=500*`, (list) => {
			list.next = 'more';
			list.total = 900;
		});
		await open(page, path);
		const boxes = block(page, title).getByRole('checkbox');
		await expect(boxes.first()).toBeVisible();
		const count = await boxes.count();
		const second = page.waitForResponse((r) => r.url().includes('cursor=more'));
		await page.getByRole('button', { name: 'Show more' }).click();
		await second;
		await quiet(page);
		await expect(boxes).toHaveCount(count);
		await boxes.first().check();
		await expect(page.getByText('1 chosen')).toBeVisible();
	});
