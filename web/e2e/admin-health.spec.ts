/** Collector health: is every router still sending, and what the collector could not know. */
import { expect, test } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { changes } from './admin.ts';
import { open } from './open.ts';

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
	await expect(tile('Disk full in')).toContainText('Never');
	await expect(tile('Buffer for packets')).toContainText('◆ 4 MiB');
	await expect(
		page.getByText('The kernel gave a smaller buffer than flo asked for.')
	).toBeVisible();
});
