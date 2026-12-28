/** A dashboard signs out when nobody touches it, unless somebody turns on "Keep open" there. */
import { expect, test, type Page } from '@playwright/test';
import { headline, live, noSidewaysScroll, open } from './open.ts';

const MINUTE = 60_000;
/** What the page tells flo with each request from now on: "touched" or "left alone". */
function told(page: Page): { path: string; left: boolean }[] {
	const all: { path: string; left: boolean }[] = [];
	page.on('request', (r) => {
		const { pathname } = new URL(r.url());
		if (pathname.startsWith('/api/v1/') && !pathname.endsWith('/live'))
			all.push({ path: pathname.slice(7), left: r.headers()['x-flo-unattended'] === '1' });
	});
	return all;
}
const keep = (page: Page) => page.getByRole('switch', { name: 'Keep open' });

test('a dashboard stays open only when somebody asks for it', async ({ page }) => {
	await page.clock.install({ time: '2026-12-26T15:00:40Z' });
	const say = await live(page);
	/** Time goes by without a touch, and new flows come: then an open page asks anew. */
	async function alone(): Promise<void> {
		await page.clock.runFor(10 * MINUTE);
		const now = await page.evaluate(() => new Date().toISOString());
		await say('newest', { newest: now });
	}
	await open(page, '/dashboards/100');
	await expect(headline(page)).toBeVisible();
	await expect(keep(page)).toHaveAttribute('aria-checked', 'false');
	const all = told(page);
	await alone();
	await expect.poll(() => all.filter((r) => r.left).length).toBeGreaterThan(0);

	await keep(page).click();
	await expect(keep(page)).toHaveAttribute('aria-checked', 'true');
	await expect(page.getByText(/^until /)).toBeVisible();
	all.length = 0;
	await alone();
	await expect.poll(() => all.filter((r) => r.path === '/session').length).toBeGreaterThan(3);
	expect(all.filter((r) => r.left)).toEqual([]);

	// Another page of flo is left alone as before, and the dashboard still knows what somebody chose.
	await page.getByRole('navigation').getByRole('link', { name: 'Data quality' }).click();
	await expect(page).toHaveURL(/\/quality/);
	await page.clock.runFor(3 * MINUTE);
	all.length = 0;
	await alone();
	await expect.poll(() => all.filter((r) => r.left).length).toBeGreaterThan(0);
	expect(all.filter((r) => r.path === '/session')).toEqual([]);
	await page.goto('/dashboards/100');
	await expect(keep(page)).toHaveAttribute('aria-checked', 'true');
	await keep(page).click();
	await page.reload();
	await expect(keep(page)).toHaveAttribute('aria-checked', 'false');
});

for (const width of [390, 1440])
	test(`the switch has its place at ${width}`, async ({ page }) => {
		await open(page, '/dashboards/100', { width });
		await keep(page).click();
		await expect(page.getByText(/^until /)).toBeVisible();
		await noSidewaysScroll(page);
		await page.screenshot({ path: `test-results/keep-open-${width}.png` });
	});
