/** Insight, Path: the way by each gateway, which comes after the way itself. */
import { expect, test, type Page } from '@playwright/test';
import { card, investigation, pinned, remember } from './investigations.ts';
import { accessible, noSidewaysScroll, open, panel, problem, quiet } from './open.ts';
import {
	BOTH,
	divided,
	far,
	gate,
	held,
	hub,
	paths,
	r1,
	second,
	several,
	twoWays,
	type Gateways,
	type Schema
} from './path.ts';

const WHOLE = 'The way each direction took';
const CHANGED = 'When a route changed';
const TITLE = 'The way by each gateway';
const BELOW =
	'These are the routers of several gateways together. Where a direction took several, each one stands below.';
const ALONE = 'Not divided by gateway. "The way each direction took" has its routers.';

const way = (page: Page, title: string, name: 'Out' | 'In') =>
	panel(page, title).getByRole('region', { name: new RegExp(`^${name}: `) });
const names = (page: Page, name: 'Out' | 'In') =>
	way(page, TITLE, name).getByRole('heading', { level: 4 });
const shot = (page: Page, name: string) =>
	page.screenshot({ path: `test-results/path-gateways-${name}.png`, fullPage: true });

test('each gateway is a way of its own below the whole way, which has each router once', async ({
	page
}) => {
	await paths(page, several);
	await second(page);
	await open(page, BOTH);
	await expect(names(page, 'Out')).toHaveText([
		/^\s*By DC1\s*50%, 3.00 MB/,
		/^\s*By DC2\s*40%, 2.40 MB/,
		/^\s*Not seen at a firewall\s*10%, 600 kB/
	]);
	await expect(names(page, 'In')).toHaveText([/By DC1\s*70%/, /By DC2\s*30%/]);
	await expect(way(page, TITLE, 'Out').locator('.hop > a')).toHaveText([
		's01-wan-r01',
		'dc1-hub-r01',
		's01-wan-r01',
		'dc2-inside-r01',
		's01-wan-r01',
		'dc1-hub-r02'
	]);
	await expect(way(page, WHOLE, 'Out').locator('.hop > a')).toHaveText([
		's01-wan-r01',
		'dc1-hub-r01',
		'dc2-inside-r01',
		'dc1-hub-r02'
	]);
	await expect(panel(page, WHOLE)).toContainText(BELOW);
	// What the first answer says of a router stands at it in its direction, and not in the other one.
	for (const title of [WHOLE, TITLE]) {
		await expect(way(page, title, 'Out').getByText('Only this way')).toHaveCount(1);
		await expect(
			way(page, title, 'Out').locator('.hop', { hasText: 'Only this way' })
		).toContainText('dc2-inside-r01');
		await expect(way(page, title, 'In').getByText('Only this way')).toHaveCount(0);
	}
	// A list of regions names each one once.
	const regions = await page
		.getByRole('main')
		.getByRole('region')
		.evaluateAll((all) => all.map((e) => e.getAttribute('aria-label')));
	expect(regions).toHaveLength(8);
	expect(new Set(regions).size).toBe(8);
	await accessible(page);
	await shot(page, 'desktop');
	for (const [title, rows] of [
		[WHOLE, 7],
		[TITLE, 10]
	] as const) {
		await page.getByRole('button', { name: `Table: ${title}` }).click();
		await expect(panel(page, title).locator('tbody tr')).toHaveCount(rows);
		await expect(panel(page, title).getByRole('columnheader', { name: 'Gateway' })).toHaveCount(
			title === TITLE ? 1 : 0
		);
	}
});

for (const width of [1440, 390])
	test(`nothing moves when the gateways come, at ${width}`, async ({ page }) => {
		const [first, later] = [held(), held()];
		let info: Partial<Schema['Info']> = {};
		const whole = await paths(page, (p) => {
			several(p);
			info = p.info;
		});
		await page.route('**/api/v1/path', async (route) => {
			await first.until;
			await route.fallback();
		});
		const asked = await second(page, divided, () => later.until);
		await open(page, `${BOTH}&is=app:106&t=1h`, { width });
		await expect(panel(page, WHOLE).getByText('Loading')).toBeAttached();
		await expect(panel(page, TITLE)).toHaveCount(0);
		expect(asked).toEqual([]);
		first.go();
		await expect(way(page, WHOLE, 'Out')).toBeVisible();
		await expect(panel(page, TITLE).getByText('Loading')).toBeAttached();
		await expect(panel(page, WHOLE)).toContainText(BELOW);
		// The same question, about the minutes of the first answer.
		const time = { from: info.from, to: info.to };
		await expect.poll(() => asked).toEqual([{ ...whole[0], time }]);
		expect(whole[0]?.time).not.toHaveProperty('from');
		const boxes = () =>
			Promise.all([WHOLE, CHANGED].map((title) => panel(page, title).boundingBox()));
		const before = await boxes();
		await shot(page, `loading-${width}`);
		later.go();
		await expect(names(page, 'Out')).toHaveCount(3);
		await quiet(page);
		expect(await boxes()).toEqual(before);
		const below = await panel(page, TITLE).boundingBox();
		expect(below?.y).toBeGreaterThan((before[1]?.y ?? 0) + (before[1]?.height ?? 0));
		await noSidewaysScroll(page);
		await accessible(page);
		await shot(page, String(width));
	});

test('with one gateway there is nothing more to ask', async ({ page }) => {
	const asked = await paths(page, twoWays);
	const more = await second(page);
	await open(page, BOTH);
	await expect(way(page, WHOLE, 'Out')).toBeVisible();
	await quiet(page);
	expect(asked).toHaveLength(1);
	expect(more).toEqual([]);
	await expect(panel(page, TITLE)).toHaveCount(0);
	await expect(page.getByText(BELOW)).toHaveCount(0);
});

test('a direction by one gateway alone says so, and one that nobody saw does not', async ({
	page
}) => {
	const unseen = 'No router saw this direction.';
	let back = [hub, r1];
	await paths(page, (p) => {
		several(p);
		p.in = { hops: back, inferred: back.length > 0 ? p.in.inferred : unseen };
	});
	let out: Gateways['out'] = [gate('201', 'DC1', 0.6, r1, hub), gate('202', 'DC2', 0.4, r1, far)];
	await second(page, (g) => Object.assign(g, { out, in: [] }));
	await open(page, BOTH);
	await expect(names(page, 'Out')).toHaveCount(2);
	await expect(way(page, TITLE, 'In')).toContainText(ALONE);
	await expect(panel(page, TITLE).getByText(ALONE)).toHaveCount(1);
	await shot(page, 'one-alone');
	// A direction without a row would look like one without traffic.
	await page.getByRole('button', { name: `Table: ${TITLE}` }).click();
	await expect(panel(page, TITLE).getByRole('row', { name: /^In / })).toHaveText(
		/Not divided, or not seen/
	);
	out = [];
	await page.reload();
	await expect(panel(page, TITLE).getByText(ALONE)).toHaveCount(2);
	await shot(page, 'both-alone');
	back = [];
	await page.reload();
	await expect(way(page, TITLE, 'In')).toContainText(unseen);
	await expect(panel(page, TITLE).getByText(ALONE)).toHaveCount(1);
});

test('when the gateways fail, the way stays, and a click asks again', async ({ page }) => {
	const first = await paths(page, several);
	let works = false;
	await second(page);
	await page.route('**/api/v1/path/gateways', (route) =>
		works
			? route.fallback()
			: problem(route, 503, {
					code: 'too_slow',
					title: 'This took too long.',
					next: 'Choose a shorter period.'
				})
	);
	await open(page, BOTH);
	await expect(panel(page, TITLE).getByRole('alert')).toContainText('This took too long.');
	await expect(page.getByRole('alert')).toHaveCount(1);
	await expect(way(page, WHOLE, 'Out').locator('.hop')).toHaveCount(4);
	await shot(page, 'failed');
	works = true;
	await panel(page, TITLE).getByRole('button', { name: 'Try again' }).click();
	await expect(names(page, 'Out')).toHaveCount(3);
	expect(first).toHaveLength(1);
});

test('the ways of other ends never stand under new names', async ({ page }) => {
	const [first, later] = [held(), held()];
	await paths(page, several);
	await page.route('**/api/v1/path', async (route) => {
		if ((route.request().postDataJSON() as Schema['PathQuery']).far === 'site/102')
			await first.until;
		await route.fallback();
	});
	const asked = await second(page, divided, (n) => (n === 2 ? later.until : undefined));
	await open(page, BOTH);
	await expect(names(page, 'Out')).toHaveCount(3);
	await page.getByRole('button', { name: /^To: / }).click();
	await page.getByRole('combobox', { name: 'To: find a site' }).fill('S02');
	await page.getByRole('option', { name: 'S02' }).first().click();
	await expect(panel(page, TITLE).getByText('Loading')).toBeAttached();
	await expect(panel(page, TITLE).locator('.hop')).toHaveCount(0);
	// Those of the whole way neither: "S01 to S02" would stand over the routers of S01 to DC1.
	await expect(panel(page, WHOLE).getByText('Loading')).toBeAttached();
	await expect(panel(page, WHOLE).locator('.hop')).toHaveCount(0);
	expect(asked).toHaveLength(1);
	first.go();
	await expect.poll(() => asked.at(-1)?.far).toBe('site/102');
	await expect(panel(page, TITLE).getByText('Loading')).toBeAttached();
	await expect(panel(page, TITLE).locator('.hop')).toHaveCount(0);
	later.go();
	await expect(names(page, 'Out')).toHaveCount(3);
});

test('for another period the old way stays until the new one is there, and nothing moves', async ({
	page
}) => {
	const first = held();
	await paths(page, several);
	await second(page);
	await open(page, `${BOTH}&t=1h`);
	await expect(names(page, 'Out')).toHaveCount(3);
	await page.route('**/api/v1/path', async (route) => {
		await first.until;
		await route.fallback();
	});
	const height = async () => (await panel(page, WHOLE).boundingBox())?.height;
	const before = await height();
	await page.getByRole('button', { name: /^Closer/ }).click();
	await expect(panel(page, WHOLE).locator('.body.old .hop').first()).toBeVisible();
	expect(await height()).toBe(before);
	first.go();
	await expect(panel(page, WHOLE).locator('.body.old')).toHaveCount(0);
	await expect(names(page, 'Out')).toHaveCount(3);
});

test('it is pinned with the minutes that it shows, and the pin has the table of the page', async ({
	page
}) => {
	const store = await remember(page, investigation());
	await paths(page, several);
	const asked = await second(page);
	await open(page, `${BOTH}&t=1h`, { scene: 'role=operator' });
	await expect(names(page, 'Out')).toHaveCount(3);
	await page.getByRole('button', { name: `Menu: ${TITLE}`, exact: true }).click();
	await page.getByRole('button', { name: 'Pin to an investigation' }).click();
	await page.getByRole('button', { name: 'Pin it' }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	expect(pinned(store)).toMatchObject([{ title: TITLE, source: 'getPathGateways', ask: asked[0] }]);
	expect(Object.keys(asked[0]?.time ?? {}).toSorted()).toEqual(['from', 'to']);
	await open(page, '/investigations/200');
	await expect(card(page, TITLE).getByRole('columnheader')).toHaveText([
		'Way',
		'Gateway',
		'Its part',
		'Router',
		'Site',
		'From interface',
		'To interface',
		'Traffic',
		'Its place'
	]);
	await expect(card(page, TITLE).locator('tbody tr').first()).toContainText('DC1');
	const ends = /Site S01[^;]*; Site, other end DC1/;
	await expect(card(page, TITLE)).toContainText(ends);
	await page.goto('/investigations/200/print');
	await expect(page.getByRole('main')).toContainText(ends);
});
