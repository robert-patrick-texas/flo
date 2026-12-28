/** What stands on the first screen, what a panel cuts off, and how much of a page is empty. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { capacity } from './capacity.ts';
import { answers, noSidewaysScroll, open } from './open.ts';

type Schema = components['schemas'];
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
const headline = (page: Page) => page.getByRole('heading', { level: 1 });
const quiet = (page: Page) => expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
/** How much longer the content of a panel is than its place. */
const hidden = (page: Page, name: string) =>
	panel(page, name)
		.locator('.body')
		.evaluate((e) => e.scrollHeight - e.clientHeight);

/** How many lines a text takes. */
const linesOf = (page: Page, text: string | RegExp) =>
	page.getByText(text).evaluate((e) => {
		const range = document.createRange();
		range.selectNodeContents(e);
		const all = [...range.getClientRects()].filter((r) => r.width > 1);
		return new Set(all.map((r) => Math.round(r.y))).size;
	});

test('the text under a title uses the width, and carries no few words over', async ({ page }) => {
	for (const width of [1440, 1920]) {
		for (const path of [
			'/admin/interfaces',
			'/admin/addresses',
			'/admin/sources',
			'/admin/conflicts',
			'/admin/tokens',
			'/admin/audit',
			'/applications',
			'/tags',
			'/organizations'
		]) {
			await open(page, path, { width });
			await quiet(page);
			const lead = page.locator('.lead');
			const { height } = (await lead.boundingBox()) ?? { height: 0 };
			expect(Math.round(height / 21), `${path} at ${width}`).toBe(1);
		}
		expect(await linesOf(page, /^The traffic of an organization includes/)).toBe(1);
		expect(await linesOf(page, /^Each has its own ranges only/)).toBe(1);
		await open(page, '/admin/imports', { width });
		await quiet(page);
		const columns = await page.locator('p', { hasText: 'Columns:' }).boundingBox();
		expect(columns?.height, `the columns of an import at ${width}`).toBeLessThan(30);
		await open(page, '/groups', { width });
		await quiet(page);
		expect(await linesOf(page, /^\s*Each conversation shows only in its first group/)).toBe(2);
	}
});

test('no single word stays behind on the last line of a text', async ({ page }) => {
	await open(page, '/groups', { width: 390 });
	await quiet(page);
	const last = await page.locator('.lead').evaluate((e) => {
		const text = e.firstChild;
		const lines = new Map<number, string[]>();
		for (const word of (text?.nodeValue ?? '').matchAll(/\S+/g)) {
			const range = document.createRange();
			range.setStart(text as Node, word.index);
			range.setEnd(text as Node, word.index + word[0].length);
			const y = Math.round(range.getBoundingClientRect().y);
			lines.set(y, [...(lines.get(y) ?? []), word[0]]);
		}
		return [...lines.values()].at(-1);
	});
	expect(last?.length, last?.join(' ')).toBeGreaterThan(1);
});

test('a long text under a title leaves the buttons beside it', async ({ page }) => {
	await open(page, '/admin/sources', { width: 1150 });
	const [text, button] = [
		await page.locator('header .lead').boundingBox(),
		await page.getByRole('button', { name: 'Add a source' }).boundingBox()
	];
	expect(button?.x).toBeGreaterThan((text?.x ?? 0) + (text?.width ?? 0));
	expect(button?.y).toBeLessThan((text?.y ?? 0) + (text?.height ?? 0));
	await noSidewaysScroll(page);
});

test('the first chart begins on the first screen of a phone', async ({ page }) => {
	await page.setViewportSize({ width: 390, height: 844 });
	for (const path of ['/explore', '/sites/101']) {
		await open(page, path);
		await quiet(page);
		const box = await panel(page, 'Traffic by application').boundingBox();
		expect(box?.y, path).toBeLessThan(740);
	}
	// All views are in one row, which a finger moves.
	await page.goto('/explore');
	const tabs = page.getByRole('navigation', { name: 'Views of Explore' });
	expect((await tabs.boundingBox())?.height).toBeLessThan(60);
});

test('the headline of Relationships and of Internet stands at the top', async ({ page }) => {
	for (const path of [
		'/insight/relationships',
		'/insight/relationships?view=hosts',
		'/insight/internet'
	]) {
		await open(page, path);
		await quiet(page);
		expect((await headline(page).boundingBox())?.y, path).toBeLessThan(250);
	}
	const lead = await page.locator('.lead').boundingBox();
	expect(lead?.x).toBe((await headline(page).boundingBox())?.x);
});

test('a click on a circuit goes to it, and a page that opens with one stays at the top', async ({
	page
}) => {
	await capacity(page);
	await open(page, '/insight/capacity');
	await panel(page, 'Circuits against their rate')
		.getByRole('button', { name: 'S01 main' })
		.click();
	const chart = panel(page, 'S01 main over time');
	await expect(chart).toBeInViewport({ ratio: 0.9 });
	await page.reload();
	await expect(chart).toBeVisible();
	await quiet(page);
	expect(await page.evaluate(() => scrollY)).toBe(0);
});

test('the arrow of a row, the key of the map and the last change are whole on a dashboard', async ({
	page
}) => {
	for (const width of [1440, 1920]) {
		await open(page, '/dashboards/100', { width, scene: 'state=partial' });
		await quiet(page);
		const sites = panel(page, 'Busiest sites');
		await sites.locator('li').first().hover();
		const arrow = await sites.locator('.open').first().boundingBox();
		const body = await sites.locator('.body').boundingBox();
		expect((arrow?.x ?? 0) + (arrow?.width ?? 0)).toBeLessThanOrEqual(
			(body?.x ?? 0) + (body?.width ?? 0)
		);
		await expect(panel(page, 'Largest changes')).toContainText('Not sure');
		for (const name of ['Sites on the map', 'Largest changes'])
			expect(await hidden(page, name), `${name} at ${width}`).toBe(0);
	}
});

test('no list of changes scrolls inside its panel', async ({ page }) => {
	await answers(page, (a, q) => {
		const [row] = a.rows;
		if (q.order === 'change_percent' && row)
			a.rows = Array.from({ length: 14 }, (_, i) => ({
				...row,
				key: [{ id: String(i), name: `Number ${i}` }]
			}));
	});
	await open(page, '/explore/compare');
	const list = panel(page, 'Changed most, by percent').locator('.scroll');
	await expect(list.locator('tbody tr')).toHaveCount(14);
	expect(await list.evaluate((e) => e.scrollHeight - e.clientHeight)).toBe(0);
});

test('a name of a host is never cut to the name of another one', async ({ page }) => {
	await page.route('**/api/v1/sites/*/page', async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as Schema['SitePage'];
		for (const d of json.depends_on) d.server.name = 'backup-dc4-warehouse-001.example.com';
		await route.fulfill({ response, json });
	});
	await open(page, '/sites/101', { width: 390 });
	const name = panel(page, 'Servers at other sites that it uses most').locator('td button').first();
	await expect(name).toHaveText('backup-dc4-warehouse-001');
	expect(await name.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
});

test('short panels do not stand beside long ones', async ({ page }) => {
	for (const path of ['/insight/internet', '/sites/101', '/routers/301']) {
		await open(page, path);
		await quiet(page);
		const empty = await page.locator('section.panel').evaluateAll((all) =>
			all.flatMap((p) => {
				const last = p.querySelector('.body')?.lastElementChild;
				const free = last
					? p.getBoundingClientRect().bottom - last.getBoundingClientRect().bottom
					: 0;
				return free > 150 ? [`${p.getAttribute('aria-label')}: ${Math.round(free)}`] : [];
			})
		);
		expect(empty, path).toEqual([]);
	}
});

const nothing = (a: Schema['Answer']): void => {
	a.rows = [];
	a.rest = { ...a.rest, count: 0 };
	a.info.coverage = { ...a.info.coverage, status: 'none', share: 0 };
	for (const total of [a.total, a.rest.row])
		for (const field of ['in', 'out', 'before_in', 'before_out'] as const)
			if (total[field] !== undefined) total[field] = null;
	for (const field of ['points_in', 'points_out'] as const)
		a.total[field] = a.total[field]?.map(() => null);
};
test('a period without data reads as not known, and never as a quiet network', async ({ page }) => {
	await answers(page, nothing);
	for (const path of ['/explore', '/sites/101', '/insight/internet', '/insight/relationships']) {
		await open(page, path);
		await expect(headline(page), path).toContainText('nothing is known of this period');
		await expect(page.locator('.lead'), path).not.toContainText(/no data|Click/);
	}
	await page.route('**/api/v1/path/differences', async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as Schema['PathDifferences'];
		json.items = [];
		json.info.coverage.status = 'none';
		await route.fulfill({ response, json });
	});
	await open(page, '/insight/path');
	await expect(headline(page)).toHaveText('Nothing is known of this period');
	await expect(panel(page, 'Where the two directions differ')).toContainText(
		'Nothing is known of this period.'
	);
});

test('two periods without data are hatched, and no line stands for either', async ({ page }) => {
	await answers(page, nothing);
	await open(page, '/explore/compare');
	const chart = panel(page, 'Two periods');
	await expect(chart).toContainText('The other one has no data');
	for (const way of ['in', 'out'])
		expect((await chart.locator(`rect[data-gap="${way}"]`).boundingBox())?.height).toBeGreaterThan(
			80
		);
});

test('a column of Capacity without any answer is left out, and a phone shows another one', async ({
	page
}) => {
	await page.route('**/api/v1/capacity/circuits', async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as Schema['CircuitUses'];
		for (const u of json.items) {
			u.in.business_p95 = u.out.business_p95 = u.grows = u.full_on = null;
			delete u.fills;
		}
		await route.fulfill({ response, json });
	});
	await open(page, '/insight/capacity');
	const heads = panel(page, 'Circuits against their rate').locator('th:visible');
	await expect(heads).toHaveText([/^Circuit/, /^Site/, /In/, /Out/, /^Over 80%/]);
	await page.setViewportSize({ width: 390, height: 844 });
	await expect(heads).toHaveText([/^Circuit/, /In/, /Out/, /^Over 80%/]);
});

test('the bar of an interface has no mark that means something else on other pages', async ({
	page
}) => {
	await open(page, '/interfaces/501');
	const five = panel(page, 'Five figures');
	await expect(five.locator('.track i').first()).toBeVisible();
	await expect(five.locator('.track em')).toHaveCount(0);
	await expect(five).toContainText(/95th percentile: \d/);
});
