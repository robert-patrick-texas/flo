/** What a page may not say: a ranking that leaves most out, the totals of something else, and nothing as good news. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { changes } from './admin.ts';
import { accessible, answers, noSidewaysScroll, open } from './open.ts';

type Schema = components['schemas'];
const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
const FIRST = 'Choose a router first.';

test('circuits are ranked by what their routers saw, and never by counted traffic', async ({
	page
}) => {
	const asked: Schema['Query'][] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/v1/query')) asked.push(r.postDataJSON() as Schema['Query']);
	});
	for (const path of [
		'rankings?by=circuit',
		'time?by=interface',
		'heatmap?rows=carrier',
		'sankey?via=circuit',
		'compare?by=circuit'
	]) {
		await open(page, `/explore/${path}`);
		await expect(page.getByText(FIRST), path).toBeVisible();
	}
	const ofLines = (q: Schema['Query']): boolean =>
		(q.group_by ?? []).some((f) => ['circuit', 'interface', 'carrier'].includes(f));
	expect(asked.filter((q) => ofLines(q) && q.view === 'counted' && !path(q))).toEqual([]);
	await open(page, '/explore/rankings?by=circuit');
	await accessible(page);
	await page.getByRole('button', { name: 'Show all WAN interfaces' }).click();
	await expect(panel(page, 'Circuit: in and out together')).toBeVisible();
	expect(asked.filter(ofLines).map((q) => q.view)).toContain('interface');
	await open(page, '/explore/rankings?by=router');
	await expect(page.getByText('Each flow stands at the router that counted it.')).toBeVisible();
});
/** The panel "Two periods" of Compare draws only totals. */
const path = (q: Schema['Query']): boolean => q.compare !== undefined;

test('out is explained, and the totals of all sites never stand under another name', async ({
	page
}) => {
	let hold = Promise.resolve();
	await page.route('**/api/v1/query', async (route) => {
		await hold;
		await route.continue();
	});
	await open(page, '/explore');
	const head = page.getByRole('heading', { level: 1 });
	await expect(head).toContainText('All sites:');
	await expect(page.getByText('Traffic between two sites stands at the field site')).toBeVisible();
	const totals = await page.locator('.lead').textContent();
	let go = (): void => undefined;
	hold = new Promise((done) => (go = done));
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.fill('S10');
	await box.press('Enter');
	await expect(page.getByRole('button', { name: /Site S10 .*, remove/ })).toBeVisible();
	await expect(head).toContainText('All sites:');
	expect(await page.locator('.lead').textContent()).toBe(totals);
	await expect(page.locator('.hero > .old')).toHaveCount(2);
	await expect(page.getByText(/\d{4,} days old/)).toHaveCount(0);
	go();
	await expect(head).toContainText('S10');
	await expect(page.getByText('Traffic between two sites stands')).toHaveCount(0);
});

test('a flo without a flow or a router says so, and what to do', async ({ page }) => {
	const none = (info: Schema['Info']): void => {
		Object.assign(info, { newest: '0001-01-01T00:00:00Z', age_seconds: 0 });
	};
	await changes<Schema['Quality']>(page, '/quality?*', (q) => none(q.info));
	await changes<Schema['Status']>(page, '/status', (s) => (s.routers_expected = 0));
	for (const list of ['/quality/routers?*', '/quality/unknown?*', '/interfaces?*'])
		await changes<{ items: unknown[]; total: number }>(page, list, (l) =>
			Object.assign(l, { items: [], total: 0 })
		);
	await answers(page, (a) => none(a.info));
	await open(page, '/quality');
	await expect(page.locator('dt', { hasText: 'Newest data' }).locator('..')).toContainText('None');
	await expect(page.locator('.lead')).toContainText('No flow has come yet.');
	await expect(page.getByText('Newest data: none yet.')).toBeVisible();
	for (const name of ['Routers that need attention', 'Interfaces with no role', 'Unknown traffic'])
		await expect(panel(page, name).first()).toContainText('No router yet. An admin adds them');
	await open(page, '/explore');
	await expect(page.getByText('No flow has come yet')).toBeVisible();
	await expect(page.getByText(/^0 s old$/)).toHaveCount(0);
});

test('a minute in which nothing was stored has no times', async ({ page }) => {
	await changes<{ items: Schema['Collector'][] }>(page, '/collectors', (l) => {
		for (const c of l.items) Object.assign(c, { write_ms: 0, searchable_ms: 0 });
	});
	await open(page, '/quality');
	const times = panel(page, 'Four times of a flow');
	await expect(times).toContainText('flo writes down when each packet came.');
	await expect(times).not.toContainText(/\b0 ms/);
	await open(page, '/admin');
	const tile = page.locator('dt', { hasText: 'Arrival to searchable' }).locator('..');
	await expect(tile).toContainText('Not measured');
});

test('a name of eighty letters stays in its panel', async ({ page }) => {
	const long = 'W'.repeat(80);
	await answers(page, (a) => {
		for (const row of a.rows)
			for (const k of row.key) if (k.slot === a.rows[0]?.key[0]?.slot || k.slot) k.name = long;
	});
	await open(page, '/explore/shares', { width: 390 });
	await expect(panel(page, 'Application').getByText(long).first()).toBeVisible();
	await noSidewaysScroll(page);
	await open(page, '/explore', { width: 1440 });
	const columns = panel(page, 'Traffic by application').locator('.readout .col');
	await expect(columns.last()).toContainText('Total');
	const over = await columns.evaluateAll((l) => l.map((e) => e.scrollWidth - e.clientWidth));
	expect(Math.max(...over)).toBeLessThanOrEqual(1);
	const sankey = panel(page, 'Who talks to what');
	const name = sankey.locator('svg text', { hasText: 'WWW' }).first();
	await expect(name).toContainText('…');
	await expect(name).toContainText(/[kMG]bps/);
	const [own, all] = [await name.boundingBox(), await sankey.boundingBox()];
	expect(own?.width ?? Infinity).toBeLessThan((all?.width ?? 0) / 3);
});

test('two periods of years ask for no step that the API refuses', async ({ page }) => {
	const steps: (number | undefined)[] = [];
	await page.route('**/api/v1/query', async (route) => {
		const q = route.request().postDataJSON() as Schema['Query'];
		steps.push(q.step);
		const response = await route.fetch();
		const json = (await response.json()) as Schema['Answer'];
		if (q.kind === 'series') json.info.step = 604_800;
		await route.fulfill({ response, json });
	});
	await open(page, '/explore/compare?t=3000d', { width: 1440 });
	await expect(panel(page, 'Two periods').locator('path.was').first()).toBeVisible();
	expect(steps.filter((s) => (s ?? 0) > 86_400)).toEqual([]);
	await noSidewaysScroll(page);
});

test('on a phone a conversation says its application, and its window says when', async ({
	page
}) => {
	await open(page, '/explore/conversations', { width: 390 });
	const row = panel(page, 'Conversations').getByRole('row').nth(1);
	await expect(row).toContainText(/, (TCP|UDP)/);
	await row.getByRole('button', { name: /routers?$/ }).click();
	await expect(page.getByRole('dialog')).toContainText(
		/, (TCP|UDP)\. Began .*, lasted .*Started: /
	);
	await accessible(page);
});

test('each mistake of a search has its own line, and says its word once', async ({ page }) => {
	await open(page, '/parts');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.fill('nonsense words');
	await box.press('Enter');
	const said = page.getByRole('alert').locator('div');
	await expect(said).toHaveText(['flo does not know "nonsense".', 'flo does not know "words".']);
});
