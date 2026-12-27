/** Wall screens: a dashboard fills the window, turns its pages, and heals by itself. */
import { expect, test } from '@playwright/test';
import { board, remember, text } from './boards.ts';
import { accessible, live, noSidewaysScroll, open } from './open.ts';
import { cut, network, note, pageNow, quiet, shown, start } from './wall.ts';

const FULL = { S14: 0.99, S61: 0.96, S22: 0.81, S70: null };

for (const [name, width, height, theme] of [
	['1080p', 1920, 1080, 'dark'],
	['4K', 3840, 2160, 'light'],
	['upright', 1080, 1920, 'light-cb'],
	['a small window', 1280, 720, 'federal'],
	['a wide screen', 3440, 1440, 'military']
] as const)
	for (const id of [100, 101])
		test(`every page of dashboard ${id} on ${name}`, async ({ page }) => {
			await network(page, { full: FULL, notes: [note(), note({ severity: 'critical' })] });
			await page.setViewportSize({ width, height });
			await open(page, `/wall/${id}`, { theme });
			const names = page.getByRole('list', { name: 'Pages of this screen' }).locator('li');
			await expect(names.first()).toHaveAttribute('aria-current', 'page');
			const count = await names.count();
			expect(count).toBeGreaterThan(1);
			for (let i = 0; i < count; i++) {
				await expect(names.nth(i)).toHaveAttribute('aria-current', 'page');
				await expect(shown(page)).toHaveCount(1);
				await quiet(page);
				await expect(shown(page).getByText('Loading')).toHaveCount(0);
				expect(await cut(page)).toEqual([]);
				await noSidewaysScroll(page);
				expect(
					await page.evaluate(() => document.documentElement.scrollHeight - innerHeight)
				).toBeLessThanOrEqual(0);
				await accessible(page);
				await page.keyboard.press('ArrowRight');
			}
			await expect(names.first()).toHaveAttribute('aria-current', 'page');
		});

test('1080p and 4K show the same, twice as large', async ({ page }) => {
	await network(page);
	const place = async (width: number, height: number) => {
		await page.setViewportSize({ width, height });
		await expect(page.getByRole('main')).toHaveCSS('zoom', String(height / 675));
		const box = await page.getByRole('region', { name: 'Traffic by provider' }).boundingBox();
		return [box?.x, box?.y, box?.width, box?.height].map((v) => ((v ?? 0) / width) * 1920);
	};
	await start(page, '/wall/101');
	await expect(page.getByRole('region', { name: 'Traffic by provider' })).toBeVisible();
	const small = await place(1920, 1080);
	const large = await place(3840, 2160);
	for (const [i, v] of small.entries()) expect(Math.abs(v - (large[i] ?? 0))).toBeLessThan(2);
});

test('the key of a chart has the full names, for nobody can point at a short one', async ({
	page
}) => {
	await network(page);
	await page.setViewportSize({ width: 1920, height: 1080 });
	await start(page, '/wall/100');
	await page.keyboard.press('ArrowRight');
	await page.keyboard.press('ArrowRight');
	const names = shown(page).locator('.readout .t');
	await expect(names.filter({ hasText: 'Voice and video' })).toBeVisible();
	expect(await names.allInnerTexts()).toEqual(
		expect.arrayContaining(['Microsoft 365', 'Voice and video', 'File services'])
	);
});

test('on an upright screen the key has a line for each name, below one head', async ({ page }) => {
	await network(page);
	await page.setViewportSize({ width: 1080, height: 1920 });
	await start(page, '/wall/100');
	await page.keyboard.press('ArrowRight');
	await page.keyboard.press('ArrowRight');
	const columns = shown(page).locator('.readout > *');
	await expect(columns.last()).toContainText('Total');
	const at = await columns.evaluateAll((all) =>
		all.map((c) => [...c.children].map((x) => x.getBoundingClientRect()))
	);
	// What stands below "In" is in, for every name.
	for (const [i, row] of at.entries()) {
		expect(row[1]?.right).toBeCloseTo(at[0]?.[1]?.right ?? 0, 0);
		expect(row[0]?.top).toBeGreaterThan(at[i - 1]?.[0]?.top ?? 0);
	}
});

test('as many circuits as have room', async ({ page }) => {
	await network(page, { full: FULL });
	await page.setViewportSize({ width: 1920, height: 1080 });
	await start(page, '/wall/100');
	for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowRight');
	const panel = shown(page).getByRole('region', { name: 'Fullest circuits' });
	await expect(panel.getByText('101 circuits more, 1 of them not measured')).toBeVisible();
	await expect(panel.locator('.circuit:visible')).toHaveCount(4);
	await expect(shown(page)).toHaveCount(1);
	expect(await cut(page)).toEqual([]);
});

for (const [width, height] of [
	[1920, 1080],
	[3840, 2160]
] as const)
	test(`at ${width} the mark of the demo is as large as the last line`, async ({ page }) => {
		await page.route('**/api/v1/version', async (route) => {
			const response = await route.fetch();
			await route.fulfill({ response, json: { ...(await response.json()), demo: true } });
		});
		await page.setViewportSize({ width, height });
		await start(page, '/wall/100');
		const mark = page.getByText('Demo network', { exact: true });
		const [note, last, first] = await Promise.all(
			[mark, page.locator('footer span').first(), page.getByRole('heading', { level: 1 })].map(
				(l) => l.boundingBox()
			)
		);
		expect(note?.height).toBeGreaterThanOrEqual(last?.height ?? Infinity);
		expect((note?.y ?? 0) + (note?.height ?? 0)).toBeLessThanOrEqual(first?.y ?? 0);
	});

test('the pages turn every 20 seconds, stay when they are told to, and answer to the keys', async ({
	page
}) => {
	await network(page);
	await page.clock.install({ time: '2026-12-26T15:00:40Z' });
	await start(page, '/wall/100');
	await expect(pageNow(page)).toHaveText('Network today');
	await expect(shown(page).getByRole('heading', { level: 2 })).toContainText('of traffic is');
	await page.clock.runFor(21_000);
	await expect(pageNow(page)).toHaveText('Every site');
	await page.clock.runFor(20_000);
	await expect(pageNow(page)).toHaveText('Traffic by application');
	await page.keyboard.press(' ');
	await page.clock.runFor(100_000);
	await expect(pageNow(page)).toHaveText('Traffic by application');
	await page.keyboard.press('ArrowLeft');
	await expect(pageNow(page)).toHaveText('Every site');
	await page.mouse.move(300, 300);
	await page.getByRole('button', { name: 'Turn pages again' }).click();
	await page.clock.runFor(21_000);
	await expect(pageNow(page)).toHaveText('Traffic by application');
	await page.keyboard.press('Escape');
	await expect(page).toHaveURL(/\/dashboards\/100\?.*t=24h/);
});

test('one panel fills the window alone, with the period of the address', async ({ page }) => {
	const asked: { time: unknown }[] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/query')) asked.push(r.postDataJSON() as { time: unknown });
	});
	await open(page, '/wall/100?t=6h&panel=p5&open=1');
	await expect(
		page.getByRole('region', { name: 'Traffic by application', exact: true })
	).toBeVisible();
	await expect(page.locator('.place')).toHaveCount(1);
	await expect(page.getByRole('list', { name: 'Pages of this screen' })).toHaveCount(0);
	await expect(page.getByText('Last 6 hours')).toBeVisible();
	for (const q of asked) expect(q.time).toEqual({ last: '6h' });
});

test('two exact times stand as they are, and their last point is not called now', async ({
	page
}) => {
	await start(page, '/wall/100?t=20261225T1200/20261225T1800&open=1');
	await expect(shown(page).getByRole('heading', { level: 2 })).toContainText('of traffic is');
	await expect(page.getByRole('main').locator('header').first()).toContainText(
		'Dec 25, 07:00 to 13:00 EST'
	);
	await expect(shown(page).getByText('↑ In at')).toBeVisible();
	await expect(shown(page).getByText('In now')).toHaveCount(0);
});

test('a selection stays, and the two pages about the whole network go', async ({ page }) => {
	await open(page, '/wall/100?is=site:102&t=6h&open=1');
	await expect(page.getByRole('main').locator('header').first()).toContainText('Site S02');
	await expect(pageNow(page)).toHaveText('Traffic by application');
	await expect(page.getByText('Every site')).toHaveCount(0);
});

test('what failed is asked again without a hand, and until then the screen says so', async ({
	page
}) => {
	await network(page);
	await page.clock.install({ time: '2026-12-26T15:00:40Z' });
	const send = await live(page);
	await start(page, '/wall/101');
	await quiet(page);
	await page.keyboard.press(' ');
	await page.route('**/api/v1/{query,status}', (route) =>
		route.fulfill({
			status: 503,
			contentType: 'application/problem+json',
			json: {
				code: 'database_away',
				status: 503,
				title: 'The flow database does not answer.',
				next: 'Try again in a minute.'
			}
		})
	);
	await send('newest', { newest: '2026-12-26T15:12:00Z' });
	await expect(page.getByText('The flow database does not answer.').first()).toBeVisible();
	await expect(page.getByRole('button', { name: 'Try again' })).toHaveCount(0);
	await expect(page.locator('footer')).toContainText(
		'The flow database does not answer. These numbers are from 10:00.'
	);
	expect(
		await page
			.locator('.place .said')
			.evaluateAll((all) => all.filter((s) => s.scrollHeight > s.clientHeight + 1).length)
	).toBe(0);
	await page.unroute('**/api/v1/{query,status}');
	await page.clock.runFor(31_000);
	await expect(page.getByText('The flow database does not answer.')).toHaveCount(0);
	await expect(page.locator('footer')).toContainText('covered');
	await expect(page.locator('footer')).not.toContainText('does not answer');
});

test('250 sites take several sheets, the worst first', async ({ page }) => {
	await network(page, { sites: 250, full: { S14: 0.99 } });
	await page.setViewportSize({ width: 1920, height: 1080 });
	await start(page, '/wall/100');
	await page.keyboard.press('ArrowRight');
	await expect(page.getByRole('heading', { level: 2, name: 'S14 is full' })).toBeVisible();
	await expect(page.locator('.every ol li').first()).toContainText('S14');
	await expect(page.getByText(/^Page 1 of 3 of all sites, worst first$/)).toBeVisible();
	await accessible(page);
});

test('hidden panels stay away, and a crowded diagram gets a page and more names', async ({
	page
}) => {
	const query = {
		view: 'counted' as const,
		kind: 'cross' as const,
		time: { last: '6h' },
		group_by: ['near.site', 'app', 'far.site'],
		limit: 11
	};
	const crowd = {
		id: 'p4',
		title: 'Who talks to what',
		visual: 'sankey' as const,
		width: 12,
		height: 7,
		query
	};
	await remember(
		page,
		board({
			content: {
				focus: { time: { last: '6h' } },
				panels: [
					text('p1', 'First'),
					{ ...text('p2', 'Secret'), wall: 'hide' },
					crowd,
					text('p5', 'Last')
				]
			}
		})
	);
	const limits: unknown[] = [];
	page.on('request', (r) => {
		const q = r.url().endsWith('/query')
			? (r.postDataJSON() as { kind: string; limit: number })
			: null;
		if (q?.kind === 'cross') limits.push(q.limit);
	});
	await page.setViewportSize({ width: 1920, height: 1080 });
	await start(page, '/wall/200');
	await expect(page.getByRole('list', { name: 'Pages of this screen' }).locator('li')).toHaveText([
		'First',
		'Who talks to what',
		'Last'
	]);
	await page.keyboard.press('ArrowRight');
	await expect(page.locator('.place')).toHaveCount(1);
	await quiet(page);
	expect(limits).toEqual([13]);
	expect(await cut(page)).toEqual([]);
	await page.setViewportSize({ width: 1080, height: 1920 });
	await expect(page.locator('.place')).toHaveCount(3);
});
