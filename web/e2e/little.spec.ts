/** What little is missing, a small screen, and the demo do to a page: nothing that misleads, and nothing out of sight. */
import { readFile } from 'node:fs/promises';
import { expect, test, type Page } from '@playwright/test';
import { answers, noSidewaysScroll, open } from './open.ts';
import { network, quiet, start } from './wall.ts';

const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true }).first();
/** As a network of many routers is nearly always. */
const nearly = (page: Page, more?: Parameters<typeof answers>[1]) =>
	answers(page, (a, q) => {
		more?.(a, q);
		for (const info of [a.info, a.before])
			if (info)
				Object.assign(info.coverage, {
					status: 'incomplete',
					share: 0.999,
					silent: [
						{
							router: { kind: 'router', id: '314', name: 's14-wan-r01' },
							site: { kind: 'site', id: '114', name: 'S14' },
							from: '2026-12-26T14:10:00Z',
							to: '2026-12-26T14:42:00Z'
						}
					]
				});
	});
const demo = (page: Page) =>
	page.route('**/api/v1/version', async (r) => {
		const json = (await (await r.fetch()).json()) as object;
		await r.fulfill({ json: { ...json, demo: true } });
	});

test('the words about a small gap wrap on a phone', async ({ page }) => {
	await nearly(page);
	for (const path of ['/explore', '/insight/internet', '/dashboards/100', '/groups']) {
		await open(page, path, { width: 390 });
		await expect(page.locator('.partial').first()).toContainText('s14-wan-r01 at S14 was silent');
		await noSidewaysScroll(page);
	}
});

test('where no router counts, the page says so and leads to the roles', async ({ page }) => {
	await answers(page, (a) => Object.assign(a.info.coverage, { status: 'none', share: null }));
	await open(page, '/explore');
	const bar = page.locator('.partial').first();
	await expect(bar).toContainText('No router that counts traffic reported in this period.');
	await expect(bar.getByRole('link', { name: 'Roles of the interfaces' })).toHaveAttribute(
		'href',
		/^\/admin\/interfaces/
	);
});

test('a double click on the slider shows the whole period again', async ({ page }) => {
	await open(page, '/explore?t=24h');
	await page.getByRole('button', { name: 'Zoom in', exact: true }).click();
	await expect(page.getByRole('button', { name: 'Whole period' })).toBeVisible();
	await page.locator('.slider .window').dblclick();
	await expect(page.getByRole('button', { name: 'Whole period' })).toHaveCount(0);
});

test('a cell without a row is none seen when little is missing, and no hatch', async ({ page }) => {
	await nearly(page, (a, q) => {
		if (q.kind === 'cross') a.rows = a.rows.filter((_, i) => i % 7 > 0);
	});
	await open(page, '/explore');
	const heat = panel(page, 'Networks by application');
	await expect(heat.locator('td .hatched')).toHaveCount(0);
	await expect(heat.locator('td').getByText('none seen').first()).toBeAttached();
	await expect(heat).toContainText('Empty: none seen');
});

test('an empty panel names only what a person chose', async ({ page }) => {
	await open(page, '/explore?is=app:106', { scene: 'state=empty,only=query' });
	const own = panel(page, 'Hosts contacting the most hosts');
	await expect(own).toContainText('No traffic matches. Remove Application');
	await expect(page.getByText('Remove Started')).toHaveCount(0);
});

test.describe('with a finger', () => {
	test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });

	test('the main menu shows all of its pages', async ({ page }) => {
		await open(page, '/explore');
		await page.getByRole('button', { name: 'Pages' }).click();
		await expect(page.locator('header .panel a').last()).toBeInViewport({ ratio: 1 });
	});

	test('the picture of the theme button stands in its middle', async ({ page }) => {
		await open(page, '/explore');
		const [outer, inner] = await Promise.all(
			['.t-menu-button', '.t-menu-button svg'].map((s) => page.locator(s).first().boundingBox())
		);
		const middle = (b: typeof outer): number => (b?.x ?? 0) + (b?.width ?? 0) / 2;
		expect(Math.abs(middle(outer ?? null) - middle(inner ?? null))).toBeLessThan(1.5);
	});

	test('Narrow stays where it was pressed', async ({ page }) => {
		await open(page, '/explore?is=site:114');
		const button = page.getByRole('button', { name: 'Narrow' });
		const before = await button.boundingBox();
		await button.click();
		await expect(button).toHaveAttribute('aria-expanded', 'true');
		expect(await button.boundingBox()).toEqual(before);
		await expect(page.getByRole('button', { name: 'Started by anyone' })).toBeVisible();
		await noSidewaysScroll(page);
	});

	test('what a person can do with a row is in sight', async ({ page }) => {
		for (const path of ['/admin/circuits', '/admin/sources', '/admin/servers']) {
			await open(page, path);
			const last = page
				.locator('tbody tr')
				.first()
				.getByRole('button', { name: /^Delete/ });
			await expect(last).toBeInViewport({ ratio: 1 });
		}
	});
});

test('one step leads from a zoom back to the whole period', async ({ page }) => {
	await open(page, '/explore?t=24h');
	const search = () => new URL(page.url()).search;
	await page.getByRole('button', { name: 'Zoom in', exact: true }).click();
	const zoomed = search();
	await page.getByRole('button', { name: 'Whole period' }).click();
	await expect(page.getByRole('button', { name: 'Whole period' })).toHaveCount(0);
	expect(search()).not.toBe(zoomed);
	await page.goBack();
	await expect(page.getByRole('button', { name: 'Whole period' })).toBeVisible();
});

test('each side of a comparison has a figure, and the line between them a 0', async ({ page }) => {
	await answers(page, (a, q) => {
		if (q.kind === 'series') a.total.points_out = a.total.points_out?.map((v) => v && v * 20) ?? [];
	});
	await open(page, '/explore/compare');
	const chart = page.getByRole('slider', { name: /^Both periods/ });
	const at = async (text: string) =>
		(await chart.getByText(text, { exact: true }).boundingBox())?.y ?? 0;
	const zero = await at('0');
	const ticks = await chart
		.locator('.tick')
		.evaluateAll((all) =>
			all.filter((e) => /^[\d.]+$/.test(e.textContent)).map((e) => e.getBoundingClientRect().y)
		);
	expect(ticks.some((y) => y < zero - 8)).toBe(true);
	expect(ticks.some((y) => y > zero + 8)).toBe(true);
});

test('a small share is not 0%', async ({ page }) => {
	await answers(page, (a, q) => {
		if (q.kind === 'ranking') a.rows.slice(1).forEach((r) => (r.in = r.out = 40));
	});
	await open(page, '/explore/shares');
	const squares = page.locator('.waffle li b');
	await expect(squares.first()).toBeVisible();
	expect(
		(await squares.allTextContents()).filter((t) => t === 'under 0.1%').length
	).toBeGreaterThan(0);
	const zeros = await page
		.locator('.waffle li')
		.evaluateAll((all) =>
			all.map((e) => e.textContent).filter((t) => /\b0%/.test(t) && !/ 0 bps/.test(t))
		);
	expect(zeros).toEqual([]);
});

test('the data centers on the way are those of the chosen site', async ({ page }) => {
	const asked: string[] = [];
	await answers(page, (_, q) => {
		if (q.group_by?.includes('data_center') && q.kind === 'cross')
			asked.push(JSON.stringify(q.selection));
	});
	await open(page, '/explore/sankey?is=site:114');
	await page.getByLabel('Middle').selectOption({ label: 'Data center on the way' });
	await expect.poll(() => asked.at(-1)).toContain('"114"');
});

test('each row of a heatmap can have a scale of its own', async ({ page }) => {
	await open(page, '/explore/heatmap');
	const heat = panel(page, 'Networks by application');
	await expect(heat).toContainText(/High, /);
	await page.getByLabel('Color scale').selectOption('row');
	await expect(heat).toContainText('High in its row');
	const rows = heat.locator('tbody tr');
	await expect(rows.first()).toBeVisible();
	const strongest = await rows.evaluateAll((all) =>
		all.map((r) =>
			[...r.querySelectorAll<HTMLElement>('td .cell')].some((c) =>
				c.style.background.includes('--heat-9')
			)
		)
	);
	expect(strongest).not.toContain(false);
});

test('a file of the demo says so in its name, and a picture can be a file', async ({ page }) => {
	await demo(page);
	await open(page, '/explore');
	const save = async (item: string) => {
		await page.getByRole('button', { name: 'Menu: Busiest sites' }).click();
		const file = page.waitForEvent('download');
		await page.getByRole('button', { name: item }).click();
		return file;
	};
	await expect(panel(page, 'Busiest sites').locator('li').first()).toBeVisible();
	expect((await save('Save these numbers as CSV')).suggestedFilename()).toBe(
		'flo-demo-busiest-sites.csv'
	);
	const picture = await save('Save as picture');
	expect(picture.suggestedFilename()).toBe('flo-demo-busiest-sites.png');
	expect((await readFile(await picture.path())).subarray(1, 4).toString()).toBe('PNG');
});

test('Admin says that it shows the demo, but for the people of flo', async ({ page }) => {
	await demo(page);
	const says = page.getByText('What you add or change here goes away with it.');
	await open(page, '/admin/places');
	await expect(says).toBeVisible();
	await open(page, '/admin/users');
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	await expect(says).toHaveCount(0);
});

test('the foot and the head of a wall can be read on a phone', async ({ page }) => {
	await network(page);
	await page.setViewportSize({ width: 390, height: 844 });
	await start(page, '/wall/100');
	await quiet(page);
	const boxes = await page
		.locator('footer p > span, footer ol')
		.evaluateAll((all) =>
			all.map((e) => e.getBoundingClientRect()).map(({ left, right }) => ({ left, right }))
		);
	expect(boxes.length).toBeGreaterThan(2);
	boxes.slice(1).forEach((b, i) => expect(b.left).toBeGreaterThanOrEqual(boxes[i]?.right ?? 0));
	expect(boxes.at(-1)?.right).toBeLessThanOrEqual(390);
	const name = await page.locator('header h1').evaluate((e) => e.getBoundingClientRect().height);
	expect(name).toBeLessThan(40);
});
