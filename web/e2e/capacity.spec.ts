/** Capacity: how full each circuit is, when it will be full, main beside backup, and what is usual. */
import { expect, test, type Page } from '@playwright/test';
import { capacity, CIRCUITS, type Use } from './capacity.ts';
import { investigation, remember } from './investigations.ts';
import { accessible, noSidewaysScroll, open } from './open.ts';

const block = (page: Page, name: string) => page.getByRole('region', { name, exact: true }).first();
const PAGE = '/insight/capacity';

test('the page begins with the answer, and the fullest circuit stands first', async ({ page }) => {
	await capacity(page);
	await open(page, PAGE);
	await expect(page.getByRole('heading', { level: 1 })).toHaveText(
		'All sites: S01 main and S02 main are nearly full'
	);
	const list = block(page, 'Circuits against their rate');
	await expect(list.locator('tbody tr')).toHaveCount(10);
	await expect(list.locator('tbody tr').first()).toContainText(/S01 main.*96%.*40%.*Jan 20, 2027/s);
	await expect(list).toContainText('10 of 12 circuits');
	const tile = (name: string) => page.locator('dl > div', { hasText: name }).first();
	await expect(tile('Nearly full')).toContainText('2');
	await expect(tile('Full within 90 days')).toContainText('First: S01 main, Jan 20, 2027');
	await expect(tile('Longest over 80%')).toContainText('3 hours');
	await expect(tile('Grows fastest')).toContainText('+15%');
	await expect(tile('Not known')).toContainText('2');
});

test('what nobody measured has words, and no bar and no zero', async ({ page }) => {
	await capacity(page);
	await open(page, PAGE);
	const list = block(page, 'Circuits against their rate');
	await list.getByRole('button', { name: 'More circuits' }).click();
	const row = (name: string) => list.locator('tbody tr', { hasText: name });
	await expect(row('S08 main')).toContainText(/no data.*no data.*not known.*not known/s);
	await expect(row('S08 main').locator('.track i')).toHaveCount(0);
	await expect(row('S07 main')).toContainText('rate not known');
	await expect(row('S07 main')).toContainText('200 Mbps');
	await expect(row('S06 main')).toContainText('too few days');
	await expect(row('S05 main')).toContainText('from flows');
	await expect(row('S02 main')).toContainText('about the same');
});

test('each column sorts all circuits, and not only those on the page', async ({ page }) => {
	await capacity(page);
	await open(page, PAGE);
	const list = block(page, 'Circuits against their rate');
	const names = list.locator('tbody .name');
	await list.getByRole('button', { name: 'In 30 days' }).click();
	await expect(names.first()).toHaveText('S03 main');
	await list.getByRole('button', { name: 'Circuit', exact: true }).click();
	await expect(names.first()).toHaveText('S01 backup');
	await list.getByRole('button', { name: 'Circuit', exact: true }).click();
	await expect(names.first()).toHaveText('S10 main');
});

test('a chosen circuit shows its time, its forecast and what uses it, and the list keeps its rows', async ({
	page
}) => {
	const asked = await capacity(page);
	const flows: string[] = [];
	page.on('request', (r) => {
		if (r.url().endsWith('/api/v1/query')) flows.push(r.postData() ?? '');
	});
	await open(page, PAGE);
	await block(page, 'Circuits against their rate')
		.getByRole('button', { name: 'S01 main' })
		.click();
	await expect(page).toHaveURL(/is=circuit%3A1$/);
	await expect(block(page, 'Circuits against their rate').locator('tbody tr')).toHaveCount(10);
	await expect(block(page, 'S01 main over time').getByRole('slider')).toHaveAccessibleName(
		/S01 main against its rate/
	);
	const when = block(page, 'When it will be full');
	await expect(when).toContainText('Full on Jan 20, 2027, inbound.');
	await expect(when).toContainText('Straight line through the busy hour of 43 working days');
	await when.getByRole('button', { name: 'Out' }).click();
	await expect(when).toContainText('No clear change, outbound.');
	await expect(when).not.toContainText('Straight line');
	await expect(block(page, 'Circuits of the same site')).toContainText('S01 backup');
	await expect(block(page, 'Applications on it')).toContainText('Voice and video');
	// The router of the site sees both ways of its line. The one that counts the traffic into the site stands elsewhere.
	const about = flows.filter((f) => f.includes('"circuit"'));
	expect(about.length).toBeGreaterThan(2);
	expect(about.every((f) => f.includes('"view":"interface"'))).toBe(true);
	expect(JSON.stringify(asked.list)).not.toContain('"circuit"');
	expect(JSON.stringify(asked.usual.at(-1))).toContain('"circuit"');
	await accessible(page);
});

test('main and backup stand side by side, the busiest backup first', async ({ page }) => {
	await capacity(page);
	await open(page, PAGE);
	const both = block(page, 'Main and backup');
	await expect(both.locator('tbody tr')).toHaveCount(2);
	await expect(both.locator('tbody tr').first()).toContainText(
		/S04.*S04 main.*12%.*S04 backup.*55%.*66%/s
	);
	await both.getByRole('button', { name: 'S04 backup' }).click();
	await expect(block(page, 'S04 backup over time')).toBeVisible();
});

test('each hour stands beside the weeks before, by keyboard too', async ({ page }) => {
	const asked = await capacity(page);
	await open(page, PAGE);
	const usual = block(page, 'Is this usual?');
	await expect(usual).toContainText(
		'Against the range of the last 4 weeks: above it for 3 hours, of 22.'
	);
	const chart = usual.getByRole('slider');
	await chart.focus();
	await page.keyboard.press('Home');
	await expect(usual.locator('.reading')).toContainText(
		'Usual: 1.00 Gbps, from 850 Mbps to 1.15 Gbps'
	);
	for (let i = 0; i < 5; i++) await page.keyboard.press('ArrowRight');
	await expect(usual.locator('.reading')).toContainText('What is usual is not known');
	await usual.getByRole('button', { name: 'Out', exact: true }).click();
	await expect.poll(() => JSON.stringify(asked.usual.at(-1))).toContain('"direction":"out"');
});

test('the numbers behind each chart are one click away', async ({ page }) => {
	await capacity(page);
	await open(page, `${PAGE}?is=circuit:1`);
	for (const [name, words] of [
		['Circuits against their rate', 'Business hours, in'],
		['Is this usual?', 'Lowest'],
		['Main and backup', 'Share of the traffic on the backup'],
		['When it will be full', 'Dec 24, 2026']
	] as const) {
		const panel = block(page, name);
		await panel.getByRole('button', { name: `Table: ${name}` }).click();
		await expect(panel.getByRole('table')).toContainText(new RegExp(words, 'i'));
	}
});

test('gaps, no circuit and a failure each say what is wrong', async ({ page }) => {
	await capacity(page, {
		items: CIRCUITS.slice(4, 6),
		info: {
			coverage: {
				status: 'incomplete',
				share: 0.9,
				lost: 0,
				silent: [],
				notes: ['2 circuits are measured by their flows.']
			}
		}
	});
	await open(page, PAGE);
	await expect(page.getByRole('heading', { level: 1 })).toHaveText(
		'All sites: no circuit is seen nearly full'
	);
	await expect(page.getByRole('status').first()).toContainText('90.0% covered');
	await page.unrouteAll();
	await open(page, PAGE, { scene: 'state=failed,only=listCircuitUse' });
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('All sites: no answer');
	await expect(block(page, 'Circuits against their rate').getByRole('alert')).toContainText(
		'The flow database does not answer.'
	);
	await expect(block(page, 'Is this usual?')).toContainText('Within the range');
});

test('no circuit yet: an admin sees where to add them', async ({ page }) => {
	await capacity(page, { items: [] });
	await open(page, PAGE);
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('All sites: no circuit');
	await expect(page.getByRole('link', { name: 'Add circuits' })).toBeVisible();
	await page.context().clearCookies();
	await open(page, PAGE, { scene: 'role=read-only' });
	await expect(page.getByText('No circuit yet.')).toBeVisible();
	await expect(page.getByRole('link', { name: 'Add circuits' })).toHaveCount(0);
});

for (const theme of ['light', 'dark', 'light-cb'])
	for (const width of [390, 1100, 1440])
		test(`${theme} at ${width}: readable, and nothing leaves the page`, async ({ page }, info) => {
			await capacity(page);
			await open(page, `${PAGE}?is=circuit:1`, { theme, width });
			await expect(block(page, 'When it will be full')).toContainText('Full on');
			await expect(block(page, 'Is this usual?').getByRole('slider')).toBeVisible();
			await noSidewaysScroll(page);
			await accessible(page);
			await page.screenshot({ path: info.outputPath('page.png'), fullPage: true });
		});

test('Explore and Internet have the figures of Capacity for a circuit', async ({ page }) => {
	const main = CIRCUITS[1] as Use;
	await capacity(page, { items: [main] });
	await page.route('**/api/v1/interfaces/501', async (route) => {
		const response = await route.fetch();
		const circuit = { kind: 'circuit', id: '2', name: 'S02 main' };
		await route.fulfill({ response, json: { ...(await response.json()), circuit } });
	});
	await page.route('**/api/v1/circuits/2', (route) => route.fulfill({ json: main.circuit }));
	await page.route('**/api/v1/circuits?*', (route) =>
		route.fulfill({ json: { items: [{ ...main.circuit, internet: true }], total: 1 } })
	);
	for (const [path, name] of [
		['/explore/line?is=circuit:2', 'How full it was'],
		['/explore/line?is=interface:501', 'How full it was'],
		['/insight/internet', 'Circuits to the Internet']
	] as const) {
		await open(page, path);
		const full = page.getByRole('region', { name, exact: true });
		await expect(full, path).toContainText('310 Mbps of 1.00 Gbps');
		await expect(full, path).toContainText('830 Mbps of 1.00 Gbps');
	}
});

test('a phone can turn to the other way of a circuit, and the selection turns it too', async ({
	page
}) => {
	await capacity(page);
	await open(page, `${PAGE}?is=circuit:1`, { width: 390 });
	const trend = block(page, 'When it will be full');
	const said = trend.getByRole('img');
	await expect(said).toHaveAccessibleName(/inbound/);
	await trend.getByRole('button', { name: 'Out', exact: true }).click();
	await expect(said).toHaveAccessibleName(/outbound/);
	const usual = block(page, 'Is this usual?');
	await expect(usual.getByRole('button', { name: 'Out', exact: true })).toBeVisible();
	// The words of the scale stay inside the panel.
	const box = await trend.boundingBox();
	for (const word of await trend.locator('svg text').all())
		expect((await word.boundingBox())?.x).toBeGreaterThanOrEqual(box?.x ?? Infinity);
	await noSidewaysScroll(page);
	await open(page, `${PAGE}?is=circuit:1&dir=out`, { width: 390 });
	await expect(said).toHaveAccessibleName(/outbound/);
	await expect(trend.getByRole('group', { name: 'Which way' })).toHaveCount(0);
});

test('main and backup go into an investigation as pairs', async ({ page }) => {
	const store = await remember(page, investigation());
	await capacity(page);
	await open(page, PAGE);
	await page.getByRole('button', { name: 'Menu: Main and backup', exact: true }).click();
	await page.getByRole('button', { name: 'Pin to an investigation' }).click();
	await page.getByRole('button', { name: 'Pin it' }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	expect(store.all[0]?.pins[0]).toMatchObject({ source: 'listCircuitUse', visual: 'pairs' });
});
