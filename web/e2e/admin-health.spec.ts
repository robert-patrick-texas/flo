/** Collector health: is every router still sending, and what the collector could not know. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { changes, live, open, untilTheEnd } from './open.ts';

type Schema = components['schemas'];

test('a gap in a graph of the collector stays open, and the keys read it', async ({ page }) => {
	await changes<Schema['CollectorSeries']>(page, '/collectors/*/series*', (s) => {
		for (const key of ['records', 'peak', 'cpu', 'memory', 'disk', 'spool'] as const)
			s[key] = [10, 20, null, null, 90, 40];
	});
	await open(page, '/admin');
	const cpu = page.getByRole('slider', { name: 'Processor' });
	await expect(cpu.locator('path.line')).toHaveCount(2);
	await cpu.focus();
	await page.keyboard.press('Home');
	await expect(cpu).toHaveAttribute('aria-valuetext', /: 10%$/);
	await page.keyboard.press('ArrowRight');
	await page.keyboard.press('ArrowRight');
	await expect(cpu).toHaveAttribute('aria-valuetext', /: no data$/);
	await page.keyboard.press('End');
	await expect(cpu).toHaveAttribute('aria-valuetext', /: 40%$/);
});

test('silent routers stand on top, and nobody says what they lost', async ({ page }) => {
	await changes<Schema['RouterList']>(page, '/routers?*', (list) => {
		const last = list.items.at(-1);
		if (last)
			Object.assign(last.health, {
				state: 'silent',
				faults: ['Nothing came for 12 minutes.'],
				lost: 0
			});
	});
	await open(page, '/admin');
	const first = page
		.getByRole('region', { name: 'Routers, in records a second' })
		.getByRole('row')
		.nth(1);
	await expect(first).toContainText('Silent');
	await expect(first).toContainText('Nothing came for 12 minutes.');
	await expect(first).toContainText('not known');
});

test('nothing registered and no collector each say what to do', async ({ page }) => {
	await changes<Schema['Status']>(page, '/status', (s) => {
		s.routers_expected = 0;
		s.routers_reporting = 0;
	});
	await changes<Schema['CollectorList']>(page, '/collectors', (list) => {
		list.items = [];
		list.total = 0;
	});
	await open(page, '/admin');
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('No router is registered yet.');
	await expect(page.getByText('No collector has reported yet.')).toBeVisible();
});

test('what a collector dropped or gave up stands out', async ({ page }) => {
	await changes<Schema['CollectorList']>(page, '/collectors', (list) => {
		for (const c of list.items) {
			c.kernel_drops_hour = 1200;
			c.disk_days_left = null;
			c.buffer_got = 4_194_304;
			c.warnings = ['The kernel gave a smaller buffer than flo asked for.'];
		}
	});
	await open(page, '/admin');
	const tile = (name: string) =>
		page.locator('dl > div', { has: page.locator('dt', { hasText: name }) });
	await expect(tile('Dropped by the kernel')).toContainText('▲ 1,200');
	await expect(tile('Given up')).not.toContainText('▲');
	await expect(tile('Space for')).toContainText('Not known');
	await expect(tile('Buffer for packets')).toContainText('◆ 4 MB');
	await expect(
		page.getByText('The kernel gave a smaller buffer than flo asked for.')
	).toBeVisible();
});

const GB = 1024 ** 3;
/** The collector with a limit of the disk. */
const space = (page: Page, change: Partial<Schema['Collector']>) =>
	changes<Schema['CollectorList']>(page, '/collectors', (list) => {
		for (const c of list.items)
			Object.assign(
				c,
				{
					limit_by: 'disk_percent',
					limit_bytes: 900 * GB,
					limit_used: 812 * GB,
					disk_bytes: 1000 * GB
				},
				{ record_bytes: 500 * GB, summary_bytes: 200 * GB, record_days: 6, shortened: [] },
				change
			);
	});

for (const width of [390, 1440])
	test(`the limit of the disk that holds, at ${width} px`, async ({ page }) => {
		const tile = (name: string) =>
			page.locator('dl > div', { has: page.locator('dt', { hasText: name }) });
		const line = page.getByRole('slider', { name: 'Disk' }).locator('path.limit');
		const wide = () =>
			page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
		const look = async (change: Partial<Schema['Collector']>): Promise<void> => {
			await page.unroute('**/api/v1/collectors');
			await space(page, change);
			await open(page, '/admin', { width });
			await expect(tile('Limit of the disk')).toBeVisible();
			expect(await wide()).toBeLessThanOrEqual(0);
		};
		await look({ disk_days_left: 4.2 });
		await expect(tile('Limit of the disk')).toContainText('812 of 900 GB');
		await expect(tile('Limit of the disk')).toContainText('retention.disk_percent');
		await expect(tile('Flow records')).toContainText('500 GB');
		await expect(tile('Flow records')).toContainText('6 of 10 days');
		await expect(tile('Summaries')).toContainText('200 GB');
		await expect(tile('Space for')).toContainText('4 days');
		await expect(line).toHaveCount(1);
		await expect(page.getByText('there flo begins to remove data early')).toBeVisible();

		await look({ limit_by: 'disk_free' });
		await expect(tile('Limit of the disk')).toContainText('retention.disk_free');
		await expect(line).toHaveCount(1);

		// This one is about the data of flo, so it has no place in the graph of the disk.
		await look({ limit_by: 'max_size' });
		await expect(tile('Limit of the disk')).toContainText('the data of flo');
		await expect(line).toHaveCount(0);

		// flo holds what its disk allows: at the limit nothing needs a look.
		await look({ limit_used: 900 * GB, disk_days_left: 0 });
		await expect(tile('Space for')).toContainText('No more days');
		await expect(tile('Space for')).toContainText('The limit of the disk is reached');
		await expect(page.locator('dl').first()).not.toContainText(/[▲◆]/);

		await look({
			shortened: [{ table: 'Hosts by 5 minutes', before: '2026-12-20T00:00:00Z' }],
			warnings: ['flo has shortened its summaries.']
		});
		await expect(tile('Summaries')).toContainText('1 summary shortened');
		await expect(tile('Summaries')).not.toContainText('▲');
		await expect(page.getByText('flo has shortened its summaries.')).toBeVisible();

		await look({
			limit_by: null,
			limit_bytes: null,
			limit_used: null,
			disk_bytes: null,
			record_bytes: null,
			summary_bytes: null,
			record_days: null,
			disk_days_left: null
		});
		for (const name of ['Limit of the disk', 'Flow records', 'Summaries', 'Space for'])
			await expect(tile(name)).toContainText('Not known');
		await expect(line).toHaveCount(0);
	});

const routers = (page: Page) => page.getByRole('region', { name: 'Routers, in records a second' });
const silent = (r: Schema['Router']): void => {
	Object.assign(r.health, { state: 'silent', faults: ['Nothing came for 12 minutes.'] });
};

test('a router that goes silent is silent in the title and in the table', async ({ page }) => {
	const say = await live(page);
	let gone = false;
	await changes<Schema['Status']>(page, '/status', (s) => {
		s.routers_expected = 5;
		s.routers_reporting = gone ? 4 : 5;
	});
	await changes<Schema['RouterList']>(page, '/routers?*', (list) => {
		for (const r of list.items) Object.assign(r.health, { state: 'reporting', faults: [] });
		if (gone && list.items[0]) silent(list.items[0]);
	});
	await open(page, '/admin');
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('All 5 routers are sending.');
	await expect(routers(page).getByText('Sending').first()).toBeVisible();
	await expect(routers(page).getByText('Silent')).toHaveCount(0);
	gone = true;
	await say('newest', { newest: '2026-12-26T15:12:30Z' });
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('4 of 5 routers are sending.');
	await expect(routers(page).getByText('Silent')).toHaveCount(1);
});

test('the page asks again each minute, also when the server sends no word', async ({ page }) => {
	await live(page);
	const asked: string[] = [];
	page.on('request', (r) => asked.push(new URL(r.url()).pathname.replace('/api/v1', '')));
	await open(page, '/admin');
	await expect(routers(page).getByRole('row').nth(1)).toBeVisible();
	const paths = ['/status', '/collectors', '/collectors/1/series', '/routers', '/quality'];
	const times = (path: string): number => asked.filter((p) => p === path).length;
	const before = paths.map(times);
	await page.clock.fastForward(61_000);
	await expect.poll(() => paths.every((p, i) => times(p) > (before[i] ?? 0))).toBe(true);
});

test('with more routers than one page, a silent one still stands on top', async ({ page }) => {
	await page.route(
		'**/api/v1/routers?*',
		untilTheEnd(async (route) => {
			const url = new URL(route.request().url());
			const response = await route.fetch();
			const { items } = (await response.json()) as Schema['RouterList'];
			const [one] = items;
			if (!one) return;
			const make = (id: number): Schema['Router'] => ({
				...one,
				id,
				name: `r${id}`,
				health: { ...one.health, state: 'reporting', faults: [] }
			});
			const last = make(9);
			silent(last);
			const json: Schema['RouterList'] = url.searchParams.get('trouble')
				? { items: [last], total: 1 }
				: { items: [make(1), make(2)], total: 3, next: 'more' };
			await route.fulfill({ response, json });
		})
	);
	await open(page, '/admin');
	await expect(routers(page).getByRole('row').nth(1)).toContainText('r9');
	await expect(routers(page).getByRole('row')).toHaveCount(4);
	await expect(page.getByText('Each router with a fault is here.')).toBeVisible();
});

test('a router that never sent has no clock and no rate', async ({ page }) => {
	const tile = (name: string) =>
		page.locator('dl > div', { has: page.locator('dt', { hasText: name }) });
	let health: Partial<Schema['RouterHealth']> = {
		state: 'never',
		last: null,
		lost: 0,
		clock_ms: 0,
		records_per_second: 0
	};
	await changes<Schema['Router']>(page, '/routers/301', (r) => {
		Object.assign(r.health, health);
	});
	await open(page, '/admin/routers/301');
	await expect(tile('Clock')).toContainText('Not known');
	await expect(tile('Records now')).toContainText('Not known');
	await expect(tile('Last packet')).toContainText('Never');
	health = { state: 'silent', lost: 0.02, clock_ms: 7_200_000 };
	await page.reload();
	await expect(tile('Clock')).toContainText('2 hours behind');
	await expect(tile('Lost in the past hour')).toContainText('Not known');
	await expect(tile('Lost in the past hour')).not.toContainText('▲');
});

test('each collector says up to when the servers are counted', async ({ page }) => {
	await open(page, '/admin');
	const figure = page
		.getByRole('region', { name: /^Collector / })
		.first()
		.locator('dl > div')
		.filter({ hasText: 'Servers counted' });
	await expect(figure).toContainText('Traffic by server is complete up to then');
	await changes<Schema['CollectorList']>(page, '/collectors', (list) => {
		for (const c of list.items) c.servers_counted = null;
	});
	await open(page, '/admin');
	await expect(figure).toContainText('Not yet');
});

test('each collector says what Host pairs take, and nothing of them when they are off', async ({
	page
}) => {
	let [bytes, counted] = [40 * 1024 ** 3, '2026-12-26T14:58:00Z' as string | null];
	await changes<Schema['CollectorList']>(page, '/collectors', (list) => {
		for (const c of list.items)
			Object.assign(c, { pair_bytes: bytes, pair_days: 9, pairs_counted: counted });
	});
	await open(page, '/admin');
	const collector = page.getByRole('region', { name: /^Collector / }).first();
	const figure = collector.locator('dl > div').filter({ hasText: 'Host pairs' });
	await expect(figure).toContainText('40 GB');
	await expect(figure).toContainText('9 days, counted up to');
	[bytes, counted] = [0, null];
	await page.reload();
	await expect(collector.getByText('Servers counted')).toBeVisible();
	await expect(figure).toHaveCount(0);
});
