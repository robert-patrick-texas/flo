/** Insight, Path: its two questions when they are asked anew. Side by side they would slow each other down. */
import { expect, test, type Page } from '@playwright/test';
import { live, open, panel, problem, quiet } from './open.ts';
import { BOTH, divided, held, paths, second, several } from './path.ts';

const WHOLE = 'The way each direction took';
const TITLE = 'The way by each gateway';
const names = (page: Page) => panel(page, TITLE).getByRole('heading', { level: 4 });
/** A question of its own. One that the page asks by now has come before it. */
const asking = (page: Page) => page.evaluate(() => fetch('/api/v1/health'));

test('a minute later the old ways stay until the new ones are here', async ({ page }) => {
	let to = '2026-12-26T14:58:00Z';
	await paths(page, (p) => {
		several(p);
		p.info.to = to;
	});
	const later = held();
	const asked = await second(page, divided, (n) => (n === 2 ? later.until : undefined));
	const send = await live(page);
	await open(page, `${BOTH}&t=1h`);
	await expect(names(page)).toHaveCount(5);
	await quiet(page);
	to = '2026-12-26T14:59:00Z';
	await send('newest', { newest: '2026-12-26T15:01:20Z' });
	await expect.poll(() => asked.map((q) => q.time.to)).toEqual(['2026-12-26T14:58:00Z', to]);
	await expect(panel(page, TITLE).locator('.body')).toHaveClass(/\bold\b/);
	await expect(names(page)).toHaveCount(5);
	later.go();
	await expect(panel(page, TITLE).locator('.body')).not.toHaveClass(/\bold\b/);
	await expect(names(page)).toHaveCount(5);
});

test('who comes back later has the old ways, and the first question goes alone again', async ({
	page
}) => {
	const first = held();
	const whole = await paths(page, several);
	const asked = await second(page);
	await open(page, `${BOTH}&t=1h`);
	await expect(names(page)).toHaveCount(5);
	await page.getByRole('link', { name: 'Conversations between the two' }).click();
	await expect(page).toHaveURL(/conversations/);
	await page.clock.setSystemTime('2026-12-26T15:02:40Z');
	const again = page.waitForRequest('**/api/v1/path');
	await page.route('**/api/v1/path', async (route) => {
		await first.until;
		await route.fallback();
	});
	await page.goBack();
	await again;
	await expect(names(page)).toHaveCount(5);
	await asking(page);
	expect([whole.length, asked.length]).toEqual([1, 1]);
	first.go();
	await expect.poll(() => asked.length).toBe(2);
});

test('when all is asked anew, the second question waits for the first answer', async ({ page }) => {
	let to = '2026-12-26T14:58:00Z';
	const first = held();
	await paths(page, (p) => {
		several(p);
		p.info.to = to;
	});
	const asked = await second(page);
	const send = await live(page);
	await open(page, `${BOTH}&t=1h`);
	await expect(names(page)).toHaveCount(5);
	await quiet(page);
	to = '2026-12-26T15:01:00Z';
	await page.route('**/api/v1/path', async (route) => {
		await first.until;
		await route.fallback();
	});
	const again = page.waitForRequest('**/api/v1/path');
	await send('settings', { version: 7 });
	await again;
	await asking(page);
	expect(asked).toHaveLength(1);
	first.go();
	await expect.poll(() => asked.map((q) => q.time.to)).toEqual(['2026-12-26T14:58:00Z', to]);
});

test('when the first answer does not come anew, the second question is not asked again', async ({
	page
}) => {
	let fails = false;
	await paths(page, several);
	const asked = await second(page);
	await page.route('**/api/v1/path', (route) =>
		fails ? problem(route, 503, { code: 'busy', title: 'flo is busy.' }) : route.fallback()
	);
	const send = await live(page);
	await open(page, `${BOTH}&t=1h`);
	await expect(names(page)).toHaveCount(5);
	await quiet(page);
	fails = true;
	await page.clock.setSystemTime('2026-12-26T15:01:40Z'); // an answer stays fresh for 30 s
	await send('newest', { newest: '2026-12-26T15:10:00Z' });
	await expect(panel(page, WHOLE).getByRole('alert')).toContainText('flo is busy.');
	await asking(page);
	expect(asked).toHaveLength(1);
	await expect(names(page)).toHaveCount(5);
});
