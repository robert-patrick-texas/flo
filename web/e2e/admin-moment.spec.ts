/** Collector health: the five graphs of a collector mark one moment, and each says its own value at it. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { changes } from './admin.ts';
import { open } from './open.ts';

type Schema = components['schemas'];
const GRAPHS = ['Records a second', 'Processor', 'Memory', 'Disk', 'Spool'];
/** The mock has points at 10:00 and each five minutes after it. */
const VALUES = {
	records: [1000, 2000, 3000, 4000, 5000, 6000],
	peak: [1100, 2100, 3100, 4100, 5100, 6100],
	cpu: [10, 11, 12, 13, 14, 15],
	memory: [20, 21, 22, 23, 24, 25],
	disk: [30, 31, null, 33, 34, 35],
	spool: [40, 41, 42, 43, 44, 45]
};
const collector = (page: Page, name: string) =>
	page.getByRole('region', { name: `Collector ${name}` });
const graph = (page: Page, name: string, label: string) =>
	collector(page, name).getByRole('slider', { name: label });

/** Two collectors with the same six points. */
async function two(page: Page): Promise<void> {
	await changes<Schema['CollectorList']>(page, '/collectors', (list) => {
		const [one] = list.items;
		if (one)
			list.items = [
				{ ...one, id: 1, name: 'one' },
				{ ...one, id: 2, name: 'two' }
			];
		list.total = 2;
	});
	await changes<Schema['CollectorSeries']>(page, '/collectors/*/series*', (s) => {
		Object.assign(s, VALUES);
	});
	await open(page, '/admin');
	await expect(graph(page, 'two', 'Spool')).toBeVisible();
}
/** Each graph of the collector has a mark at the point `i`, and says its own value there. */
async function marked(page: Page, name: string, i: number): Promise<void> {
	const time = `10:${String(i * 5).padStart(2, '0')}`;
	const said = [
		`mean ${i + 1},000 a second, highest 10 seconds ${i + 1},100 a second`,
		`${10 + i}%`,
		`${20 + i}%`,
		i === 2 ? 'no data' : `${30 + i}%`,
		`${40 + i}%`
	];
	for (const [k, label] of GRAPHS.entries()) {
		const one = graph(page, name, label);
		await expect(one.locator('path.at'), label).toHaveCount(1);
		await expect(one).toHaveAttribute('aria-valuenow', String(i));
		await expect(one).toHaveAttribute('aria-valuetext', new RegExp(`${time}.*: ${said[k]}$`));
		const words = collector(page, name).getByRole('figure').nth(k);
		await expect(words).toContainText(said[k] ?? '');
		await expect(words).toContainText(time);
	}
}
const unmarked = (page: Page, name: string) =>
	expect(collector(page, name).locator('path.at')).toHaveCount(0);
/** Where the point `i` of a graph stands, by the mark that the graph draws there. */
async function placeOf(page: Page, label: string, i: number): Promise<{ x: number; y: number }> {
	const one = graph(page, 'one', label);
	await one.scrollIntoViewIfNeeded();
	await one.focus();
	await page.keyboard.press('Home');
	for (let k = 0; k < i; k++) await page.keyboard.press('ArrowRight');
	const box = await one.locator('path.at').boundingBox();
	return { x: box?.x ?? 0, y: (box?.y ?? 0) + 40 };
}

test('the mouse marks one moment in all five graphs, and leaves none behind', async ({ page }) => {
	await two(page);
	const [at, other] = [await placeOf(page, 'Memory', 2), await placeOf(page, 'Memory', 4)];
	await page.mouse.move(at.x, at.y);
	await marked(page, 'one', 2);
	await unmarked(page, 'two');
	await page.mouse.move(other.x, other.y);
	await marked(page, 'one', 4);
	await page.mouse.move(2, 2);
	await unmarked(page, 'one');
	await expect(graph(page, 'one', 'Memory')).toHaveAttribute('aria-valuetext', /10:25.*: 25%$/);
});

test('the keys mark it too, and go on in another graph from where it stands', async ({ page }) => {
	await two(page);
	await graph(page, 'one', 'Records a second').focus();
	await page.keyboard.press('Home');
	await marked(page, 'one', 0);
	await page.keyboard.press('ArrowRight');
	await marked(page, 'one', 1);
	await graph(page, 'one', 'Spool').focus();
	await page.keyboard.press('ArrowRight');
	await marked(page, 'one', 2);
	await unmarked(page, 'two');
	await graph(page, 'two', 'Disk').focus();
	await page.keyboard.press('End');
	await marked(page, 'two', 5);
	await marked(page, 'one', 2);
});

test('the mark keeps its time when newer points come', async ({ page }) => {
	await two(page);
	await graph(page, 'one', 'Processor').focus();
	await page.keyboard.press('End');
	await page.keyboard.press('ArrowLeft');
	await marked(page, 'one', 4);
	// Ten minutes later the first two points are gone.
	await changes<Schema['CollectorSeries']>(page, '/collectors/*/series*', (s) => {
		Object.assign(s, VALUES, { start: new Date(Date.parse(s.start) + 600_000).toISOString() });
	});
	await page.clock.fastForward(61_000);
	const cpu = graph(page, 'one', 'Processor');
	await expect(cpu).toHaveAttribute('aria-valuetext', /10:20.*: 12%$/);
	await expect(cpu).toHaveAttribute('aria-valuenow', '2');
	// It is older than the first point now.
	await changes<Schema['CollectorSeries']>(page, '/collectors/*/series*', (s) => {
		Object.assign(s, VALUES, { start: new Date(Date.parse(s.start) + 7_200_000).toISOString() });
	});
	await page.clock.fastForward(61_000);
	await expect(cpu).toHaveAttribute('aria-valuetext', /12:25.*: 15%$/);
	await unmarked(page, 'one');
});

test('another period marks the step that holds the moment, and none when it ends before it', async ({
	page
}) => {
	await two(page);
	await changes<Schema['CollectorSeries']>(page, '/collectors/*/series*', (s, asked) => {
		Object.assign(s, VALUES);
		const last = asked.searchParams.get('last');
		if (last === '24h') return;
		// Five points: the newest begins at 10:00 with steps of 30 minutes, and at 08:00 with steps of 2 hours.
		const [step, newest] = last === '7d' ? [1800, 0] : [7200, -7_200_000];
		const start = new Date(Date.parse(s.start) + newest - 4 * step * 1000).toISOString();
		const five = Object.entries(VALUES).map(([line, all]) => [line, all.slice(0, 5)]);
		Object.assign(s, { start, step }, Object.fromEntries(five));
	});
	const cpu = graph(page, 'one', 'Processor');
	const marks = collector(page, 'one').locator('path.at');
	const period = page.getByLabel('Graphs');
	await cpu.focus();
	await page.keyboard.press('End');
	await page.keyboard.press('ArrowLeft');
	await marked(page, 'one', 4);
	// 10:20 is in the second half of the step from 10:00 to 10:30.
	await period.selectOption({ label: 'Last 7 days' });
	await expect(cpu).toHaveAttribute('aria-valuetext', /10:00.*: 14%$/);
	await expect(marks).toHaveCount(5);
	// The newest step ends at 10:00: the words say it, and no mark stands where no point is.
	await period.selectOption({ label: 'Last 30 days' });
	await expect(cpu).toHaveAttribute('aria-valuetext', /08:00.*: 14%$/);
	await expect(marks).toHaveCount(0);
	await period.selectOption({ label: 'Last 24 hours' });
	await marked(page, 'one', 4);
});

test.describe('with a finger', () => {
	test.use({ hasTouch: true, isMobile: true, viewport: { width: 412, height: 839 } });
	test('a touch marks the moment in all five graphs, and it stays', async ({ page }) => {
		await two(page);
		const at = await placeOf(page, 'Disk', 3);
		await page.keyboard.press('Home');
		await marked(page, 'one', 0);
		await page.touchscreen.tap(at.x, at.y);
		await marked(page, 'one', 3);
		await unmarked(page, 'two');
	});
});
