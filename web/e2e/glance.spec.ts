/** What a person must be able to read at once: whole names, one zero, the open view, and figures beside a graph. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { answers, open } from './open.ts';

type Schema = components['schemas'];
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
/** Changes one answer on its way to the page. */
const change = <T>(page: Page, path: string, how: (json: T) => void) =>
	page.route(`**/api/v1/${path}`, async (route) => {
		const response = await route.fetch();
		const json = (await response.json()) as T;
		how(json);
		await route.fulfill({ response, json });
	});
/** So little is missing that it changes nothing: one router was silent. */
const slight = (info: Schema['Info'], site: string, name = `S${site}`): void => {
	info.coverage = {
		status: 'incomplete',
		share: 0.999,
		lost: 0,
		notes: [],
		silent: [
			{
				router: { kind: 'router', id: '399', name: `${name.toLowerCase()}-wan-r01` },
				site: { kind: 'site', id: site, name },
				from: '2026-12-26T07:08:00Z',
				to: '2026-12-26T07:40:00Z'
			}
		]
	};
};

test('the ranges of a site are whole in the Sankey of Explore', async ({ page }) => {
	const RANGES = ['198.18.103.0/25', '198.18.103.128/26', '2001:db8:103:1::/64'];
	await answers(page, (a) => {
		const at = a.columns.indexOf('near.range');
		for (const [i, row] of at < 0 ? [] : a.rows.entries()) {
			const key = row.key[at];
			if (key && !key.rest) row.key[at] = { id: String(i % 3), name: RANGES[i % 3] ?? '' };
		}
	});
	await open(page, '/explore?is=site:103', { width: 1440 });
	const names = panel(page, 'Who talks to what').locator('.node tspan:first-child');
	await expect(
		names.filter({ hasText: '2001:db8' }).or(names.filter({ hasText: '…1::' }))
	).toHaveCount(1);
	const seen = await names.allTextContents();
	for (const name of RANGES) expect(seen).toContain(name);
});

test('the zero of all changes stands at one place', async ({ page }) => {
	await answers(page, (a, q) => {
		const [row] = a.rows;
		if (!q.compare || !row) return;
		a.rows = [2e7, 3e6, 4e5, 5e4, 6e3, 700].map((v, i) => ({
			...row,
			key: [{ id: String(900 + i), name: `Number ${i}` }],
			in: v,
			out: 0,
			before_in: i % 2 ? v * 1.9 : v * 0.1,
			before_out: 0
		}));
	});
	await open(page, '/explore');
	const tracks = panel(page, 'What changed').locator('.track');
	await expect(tracks.nth(3)).toBeVisible();
	const zeros = await tracks.evaluateAll((all) =>
		all.map((t) => {
			const box = t.getBoundingClientRect();
			return Math.round(10 * (box.x + box.width / 2)) / 10;
		})
	);
	expect(new Set(zeros).size, zeros.join()).toBe(1);
});

test('the open view of Explore is in sight on a phone', async ({ page }) => {
	for (const [path, name] of [
		['/explore/records', 'Flow records'],
		['/explore/heatmap', 'Heatmap']
	] as const) {
		await open(page, path, { width: 390 });
		const tabs = page.getByRole('navigation', { name: 'Views of Explore' });
		await expect(tabs.getByRole('link', { name })).toBeInViewport({ ratio: 1 });
	}
});

test('with little missing, a cell of the matrix without traffic is empty and says so', async ({
	page
}) => {
	await answers(page, (a) => {
		if (a.columns.join() !== 'src.site,dst.site') return;
		const keys = ['101', '102', '103'].map((id) => ({ id, name: `S${id}` }));
		const [one, two, three] = keys as [Schema['Key'], Schema['Key'], Schema['Key']];
		a.rows = [
			{ key: [one, two], in: 0, out: 5e6 },
			{ key: [two, one], in: 0, out: 3e6 },
			{ key: [one, three], in: 0, out: 2e6 }
		];
		slight(a.info, '102');
	});
	await open(page, '/insight/relationships');
	const matrix = panel(page, 'From site to site');
	const table = matrix.getByRole('application');
	await table.focus();
	// The first cell is S101 to itself. Nobody saw S103 send to S101, and S102 was silent.
	for (const key of ['ArrowDown', 'ArrowDown', 'ArrowDown']) await page.keyboard.press(key);
	await expect(matrix.getByRole('status')).toContainText(/S103 to S101\s*none seen\s*back 2/);
	await page.keyboard.press('ArrowUp');
	await page.keyboard.press('ArrowRight');
	await page.keyboard.press('ArrowRight');
	await expect(matrix.getByRole('status')).toContainText(/S102 to S103\s*no data\s*back none seen/);
	await expect(matrix.getByText('Empty: none seen')).toBeVisible();
	await expect(matrix.getByText('no data', { exact: true })).toBeVisible();
});

test('a small gap is said in quiet ink in a panel too', async ({ page }) => {
	await answers(page, (a, q) => {
		if (q.group_by?.join() === 'near.site') slight(a.info, '105');
	});
	await open(page, '/explore');
	const line = panel(page, 'Busiest sites').locator('.less');
	await expect(line).toContainText('was silent');
	const color = (css: string) =>
		page.evaluate((name) => {
			const probe = document.createElement('i');
			probe.style.color = `var(${name})`;
			document.body.append(probe);
			return getComputedStyle(probe).color;
		}, css);
	await expect(line).toHaveCSS('color', await color('--ink-secondary'));
});

test('Try again stays inside the low panels of a dashboard', async ({ page }) => {
	await open(page, '/dashboards/100', { scene: 'state=failed,only=query' });
	const low = panel(page, 'Traffic now');
	const again = low.getByRole('button', { name: 'Try again' });
	await expect(again).toBeVisible();
	const [card, button] = [await low.boundingBox(), await again.boundingBox()];
	if (!card || !button) throw new Error('nothing is drawn');
	expect(button.y + button.height).toBeLessThanOrEqual(card.y + card.height);
	await expect(low.getByText('The flow database does not answer.')).toBeInViewport({ ratio: 1 });
});

test('the graphs of the collector have figures at their grid', async ({ page }) => {
	await change<Schema['CollectorSeries']>(page, 'collectors/*/series*', (s) => {
		s.records = s.records.map((_, i) => 4000 + i);
		s.peak = s.peak.map(() => 30_000);
	});
	await open(page, '/admin');
	const records = page.getByRole('slider', { name: 'Records a second' });
	await expect(records.locator('text', { hasText: /^20,000$/ })).toBeVisible();
	const memory = page.getByRole('slider', { name: 'Memory' });
	await expect(memory.locator('text', { hasText: /^50%$/ })).toBeVisible();
	// The left edge of the picture is no moment.
	const box = await records.boundingBox();
	await records.hover({ position: { x: 2, y: 40 } });
	expect(await records.getAttribute('aria-valuenow')).toBe('0');
	await records.hover({ position: { x: (box?.width ?? 0) - 1, y: 40 } });
	expect(await records.getAttribute('aria-valuenow')).toBe(
		await records.getAttribute('aria-valuemax')
	);
});

test('no time breaks inside on a phone', async ({ page }) => {
	await change<Schema['SettingsVersionList']>(page, 'settings-versions?*', (list) => {
		const [one] = list.items;
		if (one)
			list.items = [15, 16, 17].map((n) => ({
				...one,
				version: n,
				at: `2026-12-26T${n}:07:00Z`,
				can_restore: true,
				loaded: false
			}));
	});
	await open(page, '/admin/settings', { width: 390 });
	const cells = page.getByRole('cell', { name: /EST$/ });
	await expect(cells).toHaveCount(3);
	for (const cell of await cells.all())
		expect((await cell.innerText()).split('\n').length).toBeLessThan(3);
	const lines = await cells.first().evaluate((td) => {
		const range = document.createRange();
		range.selectNodeContents(td);
		return new Set(Array.from(range.getClientRects(), (r) => Math.round(r.y))).size;
	});
	expect(lines).toBeLessThanOrEqual(2);
	await expect(page.getByRole('button', { name: 'Go back' }).first()).toBeInViewport({ ratio: 1 });
});
