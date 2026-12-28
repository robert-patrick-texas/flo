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
	await expect(tile('Disk full in')).toContainText('Not known');
	await expect(tile('Buffer for packets')).toContainText('◆ 4 MB');
	await expect(
		page.getByText('The kernel gave a smaller buffer than flo asked for.')
	).toBeVisible();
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
